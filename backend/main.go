package main

import (
	"bufio"
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"videocall/internal/admin"
	"videocall/internal/config"
	"videocall/internal/httpx"
	"videocall/internal/ingest"
	"videocall/internal/metrics"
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
func newServer(cfg config.Config, st *store.Store, q *worker.Queue, log *slog.Logger, m *metrics.Metrics) http.Handler {
	cors := func(h http.Handler) http.Handler { return httpx.CORS(cfg.AllowedOrigin, h) }

	mux := http.NewServeMux()
	mux.Handle("/api/token", cors(httpx.RateLimit(10, token.NewHandler(cfg))))
	mux.Handle("/api/events", cors(ingest.NewEventsHandler(cfg, st, q, log, m)))
	mux.Handle("/api/admin/login", cors(httpx.RateLimit(5, admin.NewLoginHandler(cfg, m))))
	mux.Handle("/api/admin/sessions", cors(admin.RequireAdmin(cfg, admin.NewSessionsHandler(st))))
	mux.Handle("/api/admin/sessions/{id}/events", cors(admin.RequireAdmin(cfg, admin.NewSessionEventsHandler(st))))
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
	return httpx.Logging(log, metrics.HTTP(m, mux))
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
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Error("abrir banco", "err", err)
		os.Exit(1)
	}

	// O worker e o reaper têm um contexto próprio: só são cancelados depois que o
	// servidor HTTP parou de aceitar, para esvaziar a fila antes de fechar o banco.
	bgCtx, stopBackground := context.WithCancel(context.Background())
	queue := worker.NewQueue(cfg.QueueSize)
	m := metrics.New(metrics.NewRegistry())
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

	srv := &http.Server{
		Addr: ":" + cfg.Port, Handler: newServer(cfg, st, queue, log, m),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second,
	}
	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	log.Info("ouvindo", "addr", srv.Addr, "room", cfg.RoomName, "db", cfg.DBPath)

	select {
	case <-sigCtx.Done():
		log.Info("encerrando")
	case err := <-serveErr:
		log.Error("servidor parou", "err", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("encerrar servidor", "err", err)
	}
	stopBackground() // agora a fila é esvaziada
	bg.Wait()
	if err := st.Close(); err != nil {
		log.Error("fechar banco", "err", err)
	}
	log.Info("encerrado")
}
