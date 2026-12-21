// Package errtrack concentra tudo que toca o SDK do Sentry: iniciar, limpar o
// evento antes de enviar, o slog.Handler que reporta erros, o middleware de
// panics e a proteção das goroutines. O resto do código não importa o SDK.
//
// Sem DSN nada é iniciado: nenhum tráfego, nenhum custo.
package errtrack

import (
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/getsentry/sentry-go"
)

const (
	flushTimeout    = 2 * time.Second
	serverName      = "backend"
	defaultEnvLabel = "development"
)

var enabled atomic.Bool

// Options configura Init. Transport existe para os testes; nulo usa o padrão.
type Options struct {
	DSN         string
	Environment string
	Release     string
	Transport   sentry.Transport
}

// Init inicia o SDK global. DSN vazio não inicia nada. DSN inválido devolve
// erro e deixa tudo desligado (o servidor segue subindo). flush espera o envio
// por até 2 s e é seguro chamar com o SDK desligado.
func Init(opts Options) (flush func(), isEnabled bool, err error) {
	noop := func() {}
	enabled.Store(false)
	if opts.DSN == "" {
		return noop, false, nil
	}
	env := opts.Environment
	if env == "" {
		env = defaultEnvLabel
	}
	release := opts.Release
	if release == "" {
		release = defaultRelease()
	}
	panics := newThrottle() // limita tempestades de panics repetidos (HTTP e segundo plano)
	err = sentry.Init(sentry.ClientOptions{
		Dsn:            opts.DSN,
		Environment:    env,
		Release:        release,
		ServerName:     serverName, // nunca o nome da máquina
		SendDefaultPII: false,
		EnableTracing:  false,
		MaxBreadcrumbs: -1, // sem migalhas de pão: não carregam dados dos usuários
		BeforeSend: func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			return limitRepeatedPanics(panics, scrubEvent(e), time.Now())
		},
		Transport: opts.Transport,
	})
	if err != nil {
		_ = sentry.Init(sentry.ClientOptions{})
		return noop, false, fmt.Errorf("sentry: %w", err)
	}
	enabled.Store(true)
	return func() { sentry.Flush(flushTimeout) }, true, nil
}

// Enabled diz se o SDK foi ligado por Init.
func Enabled() bool { return enabled.Load() }

// disable volta ao estado desligado (usado pelos testes).
func disable() {
	enabled.Store(false)
	_ = sentry.Init(sentry.ClientOptions{})
}

// allowedHeaders são os únicos cabeçalhos de requisição que seguem no evento.
// Lista permitida de propósito: cabeçalhos de proxy e túnel (X-Forwarded-For,
// Cf-Connecting-Ip...) carregam o IP dos amigos, e um padrão do SDK que mude
// no futuro não pode passar a enviá-los.
var allowedHeaders = map[string]bool{"Content-Type": true, "Host": true}

// scrubEvent tira do evento tudo que possa identificar alguém ou carregar
// segredos: cabeçalhos (só os da lista permitida ficam), cookies, corpo, query
// string e o usuário.
func scrubEvent(e *sentry.Event) *sentry.Event {
	if e == nil {
		return nil
	}
	if r := e.Request; r != nil {
		r.Data = ""
		r.QueryString = ""
		r.Cookies = ""
		r.URL = scrubURL(r.URL)
		for k := range r.Headers {
			if !allowedHeaders[http.CanonicalHeaderKey(k)] {
				delete(r.Headers, k)
			}
		}
	}
	e.User = sentry.User{}
	return e
}

// scrubURL deixa só o caminho, trocando os trechos numéricos por {id}: uma rota
// como /api/admin/sessions/42/events carrega o id de uma sessão.
func scrubURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "" // melhor sem URL do que com um pedaço que não se sabe limpar
	}
	parts := strings.Split(u.Path, "/")
	for i, p := range parts {
		if p != "" && strings.Trim(p, "0123456789") == "" {
			parts[i] = "{id}"
		}
	}
	// montada à mão: URL.String() escaparia as chaves de {id}; usuário, query e
	// fragmento ficam de fora de propósito
	var b strings.Builder
	if u.Scheme != "" {
		b.WriteString(u.Scheme + "://")
	}
	b.WriteString(u.Host)
	b.WriteString(strings.Join(parts, "/"))
	return b.String()
}

// limitRepeatedPanics deixa passar no máximo um evento por minuto para o mesmo
// panic (tipo e valor), nas requisições e em segundo plano. Os eventos que vêm
// do slog já têm o seu próprio limite e passam direto.
func limitRepeatedPanics(th *throttle, e *sentry.Event, now time.Time) *sentry.Event {
	if e == nil {
		return nil
	}
	if _, fromSlog := e.Contexts["slog"]; fromSlog {
		return e
	}
	key := e.Message
	if n := len(e.Exception); n > 0 {
		key = e.Exception[n-1].Type + ": " + e.Exception[n-1].Value
	}
	ok, suppressed := th.allow(key, now)
	if !ok {
		return nil
	}
	if suppressed > 0 {
		if e.Contexts == nil {
			e.Contexts = map[string]sentry.Context{}
		}
		e.Contexts["repeticoes"] = sentry.Context{"suprimidos": suppressed}
	}
	return e
}

// defaultRelease devolve a revisão do git embutida no binário, se houver.
func defaultRelease() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && len(s.Value) >= 12 {
			return s.Value[:12]
		}
	}
	return ""
}

// Disable desliga o SDK global. Existe para os testes (errtracktest); o
// servidor nunca desliga o Sentry depois de ligar.
func Disable() { disable() }
