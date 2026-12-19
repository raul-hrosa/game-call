package main

import (
	"bufio"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"videocall/internal/config"
	"videocall/internal/httpx"
	"videocall/internal/token"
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

func main() {
	loadDotEnv(".env")
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro de configuração:", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.Handle("/api/token", httpx.CORS(cfg.AllowedOrigin, httpx.RateLimit(10, token.NewHandler(cfg))))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("ouvindo em %s (sala %q)", srv.Addr, cfg.RoomName)
	log.Fatal(srv.ListenAndServe())
}
