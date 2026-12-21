package errtrack

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"
)

// allowedKeys são os únicos atributos do slog que chegam ao Sentry. Qualquer
// outro (identidade, nome, token...) é descartado: um atributo novo no futuro
// só sai do servidor por decisão consciente, acrescentando-o aqui.
var allowedKeys = map[string]bool{
	"err": true, "type": true, "raw_id": true, "addr": true, "count": true, "db": true,
}

const (
	throttleWindow  = time.Minute
	maxThrottleKeys = 1000
)

// throttle deixa passar no máximo um evento por mensagem por janela e conta o
// que foi engolido. É compartilhado entre os clones do handler.
type throttle struct {
	mu         sync.Mutex
	last       map[string]time.Time
	suppressed map[string]int
}

func newThrottle() *throttle {
	return &throttle{last: map[string]time.Time{}, suppressed: map[string]int{}}
}

// allow diz se msg pode gerar um evento agora; se puder, devolve quantos
// registros iguais foram engolidos desde o último evento.
func (t *throttle) allow(msg string, now time.Time) (ok bool, suppressed int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if last, seen := t.last[msg]; seen && now.Sub(last) < throttleWindow {
		t.suppressed[msg]++
		return false, 0
	}
	if len(t.last) >= maxThrottleKeys { // mensagens dinâmicas não podem crescer o mapa sem limite
		t.last = map[string]time.Time{}
		t.suppressed = map[string]int{}
	}
	t.last[msg] = now
	suppressed = t.suppressed[msg]
	delete(t.suppressed, msg)
	return true, suppressed
}

type kv struct {
	key string // já com o prefixo dos grupos
	val slog.Value
}

type handler struct {
	next   slog.Handler
	now    func() time.Time
	th     *throttle
	groups []string // grupos abertos por WithGroup
	pre    []kv     // atributos de WithAttrs, já achatados
}

// NewHandler embrulha next: tudo é repassado a ele e, quando o Sentry está
// ligado, todo registro de nível Error ou acima vira também um evento.
func NewHandler(next slog.Handler) slog.Handler { return newHandler(next, time.Now) }

func newHandler(next slog.Handler, now func() time.Time) *handler {
	return &handler{next: next, now: now, th: newThrottle()}
}

func (h *handler) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	err := h.next.Handle(ctx, r)
	if r.Level >= slog.LevelError && Enabled() {
		h.capture(r)
	}
	return err
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.next = h.next.WithAttrs(attrs)
	c.pre = append(append([]kv(nil), h.pre...), flatten(h.prefix(), attrs)...)
	return &c
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	c := *h
	c.next = h.next.WithGroup(name)
	c.groups = append(append([]string(nil), h.groups...), name)
	return &c
}

func (h *handler) prefix() string {
	if len(h.groups) == 0 {
		return ""
	}
	return strings.Join(h.groups, ".") + "."
}

// flatten achata grupos em chaves com ponto e resolve os valores.
func flatten(prefix string, attrs []slog.Attr) []kv {
	var out []kv
	for _, a := range attrs {
		v := a.Value.Resolve()
		if v.Kind() == slog.KindGroup {
			p := prefix
			if a.Key != "" {
				p = prefix + a.Key + "."
			}
			out = append(out, flatten(p, v.Group())...)
			continue
		}
		if a.Key == "" {
			continue
		}
		out = append(out, kv{key: prefix + a.Key, val: v})
	}
	return out
}

func allowed(key string) bool {
	if i := strings.LastIndex(key, "."); i >= 0 {
		key = key[i+1:]
	}
	return allowedKeys[key]
}

// capture cria o evento. Nunca deixa um erro ou panic do SDK subir ao slog.
func (h *handler) capture(r slog.Record) {
	defer func() { _ = recover() }()

	ok, suppressed := h.th.allow(r.Message, h.now())
	if !ok {
		return
	}
	attrs := append([]kv(nil), h.pre...)
	r.Attrs(func(a slog.Attr) bool {
		attrs = append(attrs, flatten(h.prefix(), []slog.Attr{a})...)
		return true
	})

	ctx := map[string]any{}
	ev := sentry.NewEvent()
	ev.Level = sentry.LevelError
	ev.Message = r.Message
	ev.Fingerprint = []string{r.Message} // um problema por mensagem distinta
	for _, a := range attrs {
		if !allowed(a.key) {
			continue
		}
		if e, isErr := a.val.Any().(error); isErr && e != nil {
			ctx[a.key] = e.Error()
			if len(ev.Exception) == 0 {
				ev.Exception = []sentry.Exception{{
					Type: fmt.Sprintf("%T", e), Value: e.Error(), Stacktrace: sentry.NewStacktrace(),
				}}
			}
			continue
		}
		ctx[a.key] = a.val.String()
	}
	if suppressed > 0 {
		ctx["suprimidos"] = suppressed
	}
	ev.Contexts = map[string]sentry.Context{"slog": ctx}
	sentry.CaptureEvent(ev)
}
