package config

import (
	"strings"
	"testing"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func fullEnv() map[string]string {
	return map[string]string{
		"LIVEKIT_URL":        "wss://x.livekit.cloud",
		"LIVEKIT_API_KEY":    "key",
		"LIVEKIT_API_SECRET": "secret",
		"ROOM_NAME":          "sala",
		"ROOM_PASSWORD":      "segredo",
		"ALLOWED_ORIGIN":     "http://localhost:5173",
	}
}

func TestLoad_ok(t *testing.T) {
	cfg, err := Load(envFrom(fullEnv()))
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	want := Config{
		LiveKitURL: "wss://x.livekit.cloud", APIKey: "key", APISecret: "secret",
		RoomName: "sala", RoomPassword: "segredo", Port: "8080",
		AllowedOrigin: "http://localhost:5173",
	}
	if cfg != want {
		t.Fatalf("got %+v, want %+v", cfg, want)
	}
}

func TestLoad_missing(t *testing.T) {
	env := fullEnv()
	delete(env, "ROOM_PASSWORD")
	delete(env, "LIVEKIT_API_SECRET")
	_, err := Load(envFrom(env))
	if err == nil {
		t.Fatal("esperava erro")
	}
	for _, name := range []string{"ROOM_PASSWORD", "LIVEKIT_API_SECRET"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("erro %q deveria citar %s", err, name)
		}
	}
}
