// Package config lê a configuração do servidor a partir de variáveis de ambiente.
package config

import (
	"fmt"
	"strings"
)

type Config struct {
	LiveKitURL    string
	APIKey        string
	APISecret     string
	RoomName      string
	RoomPassword  string
	Port          string
	AllowedOrigin string
}

// Load lê a configuração usando getenv. PORT tem padrão 8080; as demais
// variáveis são obrigatórias e o erro lista todas as que faltam.
func Load(getenv func(string) string) (Config, error) {
	var missing []string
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
	}
	if cfg.Port == "" {
		cfg.Port = "8080"
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("variáveis de ambiente ausentes: %s", strings.Join(missing, ", "))
	}
	return cfg, nil
}
