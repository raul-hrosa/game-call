// Package errtrack concentra tudo que toca o SDK do Sentry: iniciar, limpar o
// evento antes de enviar, o slog.Handler que reporta erros, o middleware de
// panics e a proteção das goroutines. O resto do código não importa o SDK.
//
// Sem DSN nada é iniciado: nenhum tráfego, nenhum custo.
package errtrack

import (
	"fmt"
	"net/http"
	"runtime/debug"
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
	err = sentry.Init(sentry.ClientOptions{
		Dsn:            opts.DSN,
		Environment:    env,
		Release:        release,
		ServerName:     serverName, // nunca o nome da máquina
		SendDefaultPII: false,
		EnableTracing:  false,
		MaxBreadcrumbs: -1, // sem migalhas de pão: não carregam dados dos usuários
		BeforeSend: func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			return scrubEvent(e)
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

// scrubEvent tira do evento tudo que possa identificar alguém ou carregar
// segredos: cabeçalhos de autorização e cookies, cookies, corpo, query
// string e o usuário.
func scrubEvent(e *sentry.Event) *sentry.Event {
	if e == nil {
		return nil
	}
	if r := e.Request; r != nil {
		r.Data = ""
		r.QueryString = ""
		r.Cookies = ""
		for k := range r.Headers {
			switch http.CanonicalHeaderKey(k) {
			case "Authorization", "Cookie", "Set-Cookie":
				delete(r.Headers, k)
			}
		}
	}
	e.User = sentry.User{}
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
