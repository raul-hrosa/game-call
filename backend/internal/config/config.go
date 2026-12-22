// Package config lê a configuração do servidor a partir de variáveis de ambiente.
package config

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,39}$`)

const (
	minAdminSecretLen  = 32
	defaultMetricsAddr = "127.0.0.1:9090"
)

type Config struct {
	LiveKitURL string
	APIKey     string
	APISecret  string
	// RoomName e RoomPassword são opcionais: se RoomPassword está definida, na
	// subida a sala RoomName é criada no banco (se ainda não existir). Depois
	// disso as salas são gerenciadas pelo /admin.
	RoomName      string
	RoomPassword  string
	Port          string
	AllowedOrigin string

	AdminPassword  string
	AdminJWTSecret string
	DBPath         string
	StaleAfter     time.Duration
	QueueSize      int
	RetentionDays  int
	// MetricsAddr é onde escuta o servidor interno de /metrics e pprof; "off" o desliga.
	MetricsAddr string
	// ReconcileEvery é o intervalo da reconciliação das sessões com o LiveKit;
	// 0 (RECONCILE_EVERY=off) a desliga.
	ReconcileEvery time.Duration
	// SentryDSN é o endereço do projeto no Sentry; vazio desliga o envio de erros.
	SentryDSN         string
	SentryEnvironment string
	// TrustProxy (TRUST_PROXY=true) manda o limite por IP ler o IP real do
	// cabeçalho X-Forwarded-For. Só ligue com um proxy seu na frente (Caddy).
	TrustProxy bool
}

// Load lê a configuração usando getenv. PORT, DB_PATH, STALE_AFTER, QUEUE_SIZE,
// RETENTION_DAYS, RECONCILE_EVERY, METRICS_ADDR, SENTRY_DSN e SENTRY_ENVIRONMENT têm padrão ou são opcionais; as demais variáveis são obrigatórias e o erro
// lista todas as que faltam ou estão inválidas.
func Load(getenv func(string) string) (Config, error) {
	var missing, invalid []string
	req := func(name string) string {
		v := strings.TrimSpace(getenv(name))
		if v == "" {
			missing = append(missing, name)
		}
		return v
	}
	cfg := Config{
		LiveKitURL:    req("LIVEKIT_URL"),
		APIKey:        req("LIVEKIT_API_KEY"),
		APISecret:     req("LIVEKIT_API_SECRET"),
		RoomName:      strings.TrimSpace(getenv("ROOM_NAME")),
		RoomPassword:  strings.TrimSpace(getenv("ROOM_PASSWORD")),
		AllowedOrigin: req("ALLOWED_ORIGIN"),
		Port:          strings.TrimSpace(getenv("PORT")),

		AdminPassword:  req("ADMIN_PASSWORD"),
		AdminJWTSecret: req("ADMIN_JWT_SECRET"),
		DBPath:         strings.TrimSpace(getenv("DB_PATH")),
	}
	if cfg.Port == "" {
		cfg.Port = "8080"
	}
	if cfg.RoomPassword != "" {
		if cfg.RoomName == "" {
			cfg.RoomName = "sala-dos-amigos"
		}
		if !slugRe.MatchString(cfg.RoomName) {
			invalid = append(invalid, "ROOM_NAME (3 a 40 letras minúsculas, números ou hifens)")
		}
		if len(cfg.RoomPassword) < 4 || len(cfg.RoomPassword) > 72 {
			invalid = append(invalid, "ROOM_PASSWORD (de 4 a 72 caracteres)")
		}
	}
	if cfg.DBPath == "" {
		cfg.DBPath = "./data/videocall.db"
	}
	if cfg.AdminJWTSecret != "" && len(cfg.AdminJWTSecret) < minAdminSecretLen {
		invalid = append(invalid, fmt.Sprintf("ADMIN_JWT_SECRET (mínimo %d caracteres)", minAdminSecretLen))
	}

	if cfg.AdminPassword != "" && cfg.AdminPassword == cfg.RoomPassword {
		invalid = append(invalid, "ADMIN_PASSWORD (não pode ser igual a ROOM_PASSWORD)")
	}
	if cfg.AdminJWTSecret != "" && cfg.AdminJWTSecret == cfg.APISecret {
		invalid = append(invalid, "ADMIN_JWT_SECRET (não pode ser igual a LIVEKIT_API_SECRET)")
	}

	cfg.StaleAfter = 12 * time.Hour
	if v := strings.TrimSpace(getenv("STALE_AFTER")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			invalid = append(invalid, "STALE_AFTER (duração positiva, ex.: 12h)")
		} else {
			cfg.StaleAfter = d
		}
	}
	cfg.QueueSize = positiveInt(getenv, "QUEUE_SIZE", 256, &invalid)
	cfg.RetentionDays = positiveInt(getenv, "RETENTION_DAYS", 90, &invalid)

	cfg.TrustProxy = strings.EqualFold(strings.TrimSpace(getenv("TRUST_PROXY")), "true")

	cfg.MetricsAddr = strings.TrimSpace(getenv("METRICS_ADDR"))
	if cfg.MetricsAddr == "" {
		cfg.MetricsAddr = defaultMetricsAddr
	}
	if reason := checkMetricsAddr(cfg.MetricsAddr, cfg.Port); reason != "" {
		invalid = append(invalid, "METRICS_ADDR ("+reason+")")
	}

	cfg.ReconcileEvery = 5 * time.Minute
	if v := strings.TrimSpace(getenv("RECONCILE_EVERY")); v != "" {
		if strings.EqualFold(v, "off") {
			cfg.ReconcileEvery = 0
		} else if d, err := time.ParseDuration(v); err != nil || d <= 0 {
			invalid = append(invalid, "RECONCILE_EVERY (duração positiva, ex.: 5m, ou off)")
		} else {
			cfg.ReconcileEvery = d
		}
	}

	cfg.SentryDSN = strings.TrimSpace(getenv("SENTRY_DSN"))
	cfg.SentryEnvironment = strings.TrimSpace(getenv("SENTRY_ENVIRONMENT"))
	if cfg.SentryEnvironment == "" {
		cfg.SentryEnvironment = "development"
	}

	if len(missing) > 0 {
		return Config{}, fmt.Errorf("variáveis de ambiente ausentes: %s", strings.Join(missing, ", "))
	}
	if len(invalid) > 0 {
		return Config{}, fmt.Errorf("variáveis de ambiente inválidas: %s", strings.Join(invalid, ", "))
	}
	return cfg, nil
}

// positiveInt lê um inteiro > 0 de name; vazio devolve def e valor inválido
// é anotado em invalid.
func positiveInt(getenv func(string) string, name string, def int, invalid *[]string) int {
	v := strings.TrimSpace(getenv(name))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		*invalid = append(*invalid, name+" (inteiro positivo)")
		return def
	}
	return n
}

// checkMetricsAddr devolve o motivo de addr ser inválido, ou "" se serve. "off"
// desliga o servidor interno. A porta não pode ser a pública: /metrics e pprof
// ficariam expostos junto com o webhook.
func checkMetricsAddr(addr, publicPort string) string {
	if addr == "off" {
		return ""
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "use host:porta, ex.: 127.0.0.1:9090, ou off"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "porta de 1 a 65535"
	}
	if pub, err := strconv.Atoi(publicPort); err == nil && pub == n {
		return "não pode ser a porta pública " + publicPort
	}
	return ""
}
