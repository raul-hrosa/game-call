// Package config lê a configuração do servidor a partir de variáveis de ambiente.
package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const minAdminSecretLen = 32

type Config struct {
	LiveKitURL    string
	APIKey        string
	APISecret     string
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
}

// Load lê a configuração usando getenv. PORT, DB_PATH, STALE_AFTER, QUEUE_SIZE
// e RETENTION_DAYS têm padrão; as demais variáveis são obrigatórias e o erro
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
		RoomName:      req("ROOM_NAME"),
		RoomPassword:  req("ROOM_PASSWORD"),
		AllowedOrigin: req("ALLOWED_ORIGIN"),
		Port:          strings.TrimSpace(getenv("PORT")),

		AdminPassword:  req("ADMIN_PASSWORD"),
		AdminJWTSecret: req("ADMIN_JWT_SECRET"),
		DBPath:         strings.TrimSpace(getenv("DB_PATH")),
	}
	if cfg.Port == "" {
		cfg.Port = "8080"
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
