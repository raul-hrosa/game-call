package main

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"videocall/internal/admin"
	"videocall/internal/chat"
	"videocall/internal/config"
	"videocall/internal/errtrack"
	"videocall/internal/httpx"
	"videocall/internal/ingest"
	"videocall/internal/lkroom"
	"videocall/internal/metrics"
	"videocall/internal/reconcile"
	"videocall/internal/store"
	"videocall/internal/token"
	"videocall/internal/worker"
)

// loadDotEnv lê KEY=VALUE de path (se existir) sem sobrescrever variáveis já definidas.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
}

// newServer monta todas as rotas. As do navegador levam CORS; o webhook do
// LiveKit não (a credencial dele é a assinatura). Os métodos ficam nos
// handlers, não nos padrões, para o preflight do CORS chegar até o middleware.
func newServer(cfg config.Config, st *store.Store, q *worker.Queue, lk *lkroom.Client, log *slog.Logger, m *metrics.Metrics) http.Handler {
	cors := func(h http.Handler) http.Handler { return httpx.CORS(cfg.AllowedOrigin, h) }
	rateLimit := httpx.RateLimit
	if cfg.TrustProxy {
		rateLimit = httpx.RateLimitBehindProxy
	}

	mux := http.NewServeMux()
	// um *lkroom.Client nulo (testes) vira Counter nulo, e não uma interface com ponteiro nulo
	var counter token.Counter
	if lk != nil {
		counter = lk
	}
	mux.Handle("/api/token", cors(rateLimit(10, token.NewHandler(cfg, st, counter, log))))
	mux.Handle("/api/rooms/{slug}", cors(rateLimit(60, admin.NewPublicRoomHandler(st, log))))
	mux.Handle("/api/chat", cors(chat.NewHandler(cfg, st, log)))
	mux.Handle("/api/events", cors(ingest.NewEventsHandler(cfg, st, q, log, m)))
	mux.Handle("/api/admin/login", cors(rateLimit(5, admin.NewLoginHandler(cfg, m))))
	mux.Handle("/api/admin/sessions", cors(admin.RequireAdmin(cfg, admin.NewSessionsHandler(st))))
	mux.Handle("/api/admin/sessions/{id}/events", cors(admin.RequireAdmin(cfg, admin.NewSessionEventsHandler(st))))
	mux.Handle("/api/admin/rooms", cors(admin.RequireAdmin(cfg, admin.NewRoomsHandler(st, log))))
	mux.Handle("/api/admin/rooms/{slug}", cors(admin.RequireAdmin(cfg, admin.NewRoomHandler(st, lk, log))))
	mux.Handle("/api/admin/rooms/{slug}/end", cors(admin.RequireAdmin(cfg, admin.NewRoomEndHandler(st, lk, log))))
	mux.Handle("/api/livekit/webhook", ingest.NewWebhookHandler(cfg, st, q, log, m))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := st.Ping(ctx); err != nil {
			log.Error("readyz: banco indisponível", "err", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	// O Sentry fica por fora de tudo: ele troca a requisição por uma cópia, e o
	// middleware de métricas precisa receber a cópia que o mux preenche (r.Pattern).
	return errtrack.Middleware(httpx.Logging(log, metrics.HTTP(m, mux)))
}

// registerMetrics liga ao registro as métricas lidas na hora da coleta: o
// tamanho da fila e as estatísticas do banco (uma consulta por coleta).
func registerMetrics(m *metrics.Metrics, st *store.Store, q *worker.Queue) {
	m.RegisterQueue(q)
	m.RegisterDB(func(ctx context.Context) (metrics.DBStats, error) {
		s, err := st.Stats(ctx)
		if err != nil {
			return metrics.DBStats{}, err
		}
		var age time.Duration
		if s.OldestPendingAt != nil {
			if age = time.Since(*s.OldestPendingAt); age < 0 {
				age = 0
			}
		}
		return metrics.DBStats{Pending: s.Pending, OldestPendingAge: age, OpenSessions: s.OpenSessions}, nil
	})
}

// isLoopbackAddr diz se addr (host:porta) só aceita conexões da própria máquina.
// ":9090" e "0.0.0.0:9090" escutam em todas as interfaces, então não contam.
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// serveInternal roda o servidor interno de métricas. Se a porta estiver
// ocupada, só registra o erro: o servidor principal segue de pé.
func serveInternal(srv *http.Server, log *slog.Logger) {
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("servidor interno de métricas parou", "addr", srv.Addr, "err", err)
	}
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	loadDotEnv(".env")
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		log.Error("erro de configuração", "err", err)
		os.Exit(1)
	}

	// Sentry: DSN vazio desliga; um DSN inválido só registra e o servidor sobe.
	// O log passa a ser embrulhado ANTES de worker, reaper e servidores o
	// receberem, para todo erro deles chegar ao Sentry.
	flush, _, sentryErr := errtrack.Init(errtrack.Options{DSN: cfg.SentryDSN, Environment: cfg.SentryEnvironment})
	if sentryErr != nil {
		log.Warn("sentry desligado", "err", sentryErr)
	}
	log = slog.New(errtrack.NewHandler(log.Handler()))
	slog.SetDefault(log)

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Error("abrir banco", "err", err)
		flush() // os.Exit não roda defers
		os.Exit(1)
	}

	// A sala do .env (se houver) vira a primeira sala do banco; depois disso o
	// /admin manda. Uma sala que já existe não é alterada.
	if cfg.RoomPassword != "" {
		if err := st.EnsureRoom(context.Background(), cfg.RoomName, cfg.RoomName, cfg.RoomPassword); err != nil {
			log.Error("criar sala inicial", "err", err)
			flush()
			os.Exit(1)
		}
	}
	lk := lkroom.New(cfg.LiveKitURL, cfg.APIKey, cfg.APISecret)

	// O worker e o reaper têm um contexto próprio: só são cancelados depois que o
	// servidor HTTP parou de aceitar, para esvaziar a fila antes de fechar o banco.
	bgCtx, stopBackground := context.WithCancel(context.Background())
	queue := worker.NewQueue(cfg.QueueSize)
	reg := metrics.NewRegistry()
	m := metrics.New(reg)
	registerMetrics(m, st, queue)
	runner := &worker.Runner{
		Store: st, Queue: queue, SweepEvery: 30 * time.Second, Log: log,
		Proc: &worker.Processor{Store: st, Log: log, Metrics: m},
	}
	reaper := &worker.Reaper{
		Store: st, StaleAfter: cfg.StaleAfter, Retention: time.Duration(cfg.RetentionDays) * 24 * time.Hour,
		Every: time.Minute, Log: log, Metrics: m,
	}
	var bg sync.WaitGroup
	bg.Add(2)
	go func() { defer bg.Done(); _ = runner.Run(bgCtx) }()
	go func() { defer bg.Done(); reaper.Run(bgCtx) }()
	// A reconciliação fecha as sessões que perderam o aviso de saída (o LiveKit só
	// reenvia um webhook por cerca de 50 s). RECONCILE_EVERY=off a desliga.
	if cfg.ReconcileEvery > 0 {
		reconciler := &reconcile.Reconciler{
			Store: st, Roster: reconcile.NewLiveKitRoster(cfg.LiveKitURL, cfg.APIKey, cfg.APISecret, st.RoomSlugs),
			Every: cfg.ReconcileEvery, Log: log, Metrics: m,
		}
		bg.Add(1)
		go func() { defer bg.Done(); reconciler.Run(bgCtx) }()
	}

	srv := &http.Server{
		Addr: ":" + cfg.Port, Handler: newServer(cfg, st, queue, lk, log, m),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second,
	}
	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	log.Info("ouvindo", "addr", srv.Addr, "db", cfg.DBPath)

	// /metrics e pprof ficam num servidor à parte, em loopback: a porta pública
	// atende o túnel do webhook e não pode expô-los.
	var internal *http.Server
	if cfg.MetricsAddr != "off" {
		if !isLoopbackAddr(cfg.MetricsAddr) {
			log.Warn("METRICS_ADDR fora do loopback: /metrics e pprof ficam acessíveis pela rede", "addr", cfg.MetricsAddr)
		}
		internal = &http.Server{
			Addr: cfg.MetricsAddr, Handler: metrics.NewInternalHandler(reg),
			ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 60 * time.Second,
		}
		go serveInternal(internal, log)
		log.Info("métricas e pprof", "addr", cfg.MetricsAddr)
	}

	exitCode := 0
	select {
	case <-sigCtx.Done():
		log.Info("encerrando")
	case err := <-serveErr:
		// não conseguiu ouvir (porta ocupada) ou caiu: sai com erro, para o
		// supervisor (Docker, systemd) perceber e reiniciar.
		log.Error("servidor parou", "err", err)
		exitCode = 1
	}
	// devolve o Ctrl+C ao comportamento padrão: um segundo aperta durante o
	// encerramento mata o processo em vez de ser engolido.
	stopSignals()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("encerrar servidor", "err", err)
	}
	if internal != nil {
		// Close, não Shutdown: um perfil do pprof (30 s) em andamento seguraria os
		// 10 s do encerramento e atrasaria a drenagem da fila.
		if err := internal.Close(); err != nil {
			log.Error("encerrar servidor interno", "err", err)
		}
	}
	stopBackground() // agora a fila é esvaziada
	bg.Wait()
	if err := st.Close(); err != nil {
		log.Error("fechar banco", "err", err)
	}
	log.Info("encerrado")
	flush()
	if exitCode != 0 {
		os.Exit(exitCode) // os.Exit não roda defers; já se fez tudo acima
	}
}
