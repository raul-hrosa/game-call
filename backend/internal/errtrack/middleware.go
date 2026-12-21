package errtrack

import (
	"net/http"

	sentryhttp "github.com/getsentry/sentry-go/http"
)

// Middleware captura panics de requisições e os relança, para o servidor HTTP
// se comportar como sempre (a conexão fecha, o processo segue). Sem Sentry
// ligado devolve next sem mexer.
//
// Ele deve ficar POR FORA dos demais middlewares: o do Sentry troca a
// requisição por uma cópia (r.WithContext) e o mux só preenche r.Pattern na
// cópia que recebe. Por fora, quem está por dentro vê o Pattern certo (as
// métricas por rota dependem disso).
func Middleware(next http.Handler) http.Handler {
	h := sentryhttp.New(sentryhttp.Options{Repanic: true}).Handle(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !Enabled() {
			next.ServeHTTP(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}
