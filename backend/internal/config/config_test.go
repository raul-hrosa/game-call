package config

import (
	"strings"
	"testing"
	"time"
)

const goodSecret = "0123456789abcdef0123456789abcdef"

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
		"ADMIN_PASSWORD":     "admin-segredo",
		"ADMIN_JWT_SECRET":   goodSecret,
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
		AdminPassword: "admin-segredo", AdminJWTSecret: goodSecret,
		DBPath: "./data/videocall.db", StaleAfter: 12 * time.Hour, QueueSize: 256, RetentionDays: 90,
		MetricsAddr: "127.0.0.1:9090", SentryEnvironment: "development",
		ReconcileEvery: 5 * time.Minute,
	}
	if cfg != want {
		t.Fatalf("got %+v, want %+v", cfg, want)
	}
}

func TestLoad_missing(t *testing.T) {
	env := fullEnv()
	delete(env, "ALLOWED_ORIGIN")
	delete(env, "LIVEKIT_API_SECRET")
	_, err := Load(envFrom(env))
	if err == nil {
		t.Fatal("esperava erro")
	}
	for _, name := range []string{"ALLOWED_ORIGIN", "LIVEKIT_API_SECRET"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("erro %q deveria citar %s", err, name)
		}
	}
}

func TestLoad_adminObrigatorio(t *testing.T) {
	env := fullEnv()
	delete(env, "ADMIN_PASSWORD")
	delete(env, "ADMIN_JWT_SECRET")
	_, err := Load(envFrom(env))
	if err == nil {
		t.Fatal("esperava erro")
	}
	for _, name := range []string{"ADMIN_PASSWORD", "ADMIN_JWT_SECRET"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("erro %q deveria citar %s", err, name)
		}
	}
}

func TestLoad_padroes(t *testing.T) {
	cfg, err := Load(envFrom(fullEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBPath != "./data/videocall.db" || cfg.StaleAfter != 12*time.Hour || cfg.QueueSize != 256 || cfg.RetentionDays != 90 {
		t.Fatalf("padrões inesperados: %+v", cfg)
	}
}

func TestLoad_sobrescreve(t *testing.T) {
	env := fullEnv()
	env["DB_PATH"] = "/tmp/x.db"
	env["STALE_AFTER"] = "90m"
	env["QUEUE_SIZE"] = "8"
	env["RETENTION_DAYS"] = "7"
	cfg, err := Load(envFrom(env))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBPath != "/tmp/x.db" || cfg.StaleAfter != 90*time.Minute || cfg.QueueSize != 8 || cfg.RetentionDays != 7 {
		t.Fatalf("got %+v", cfg)
	}
}

func TestLoad_valoresInvalidos(t *testing.T) {
	cases := map[string]string{
		"STALE_AFTER":      "abc",
		"QUEUE_SIZE":       "0",
		"RETENTION_DAYS":   "-1",
		"ADMIN_JWT_SECRET": "curto",
	}
	for name, val := range cases {
		env := fullEnv()
		env[name] = val
		_, err := Load(envFrom(env))
		if err == nil {
			t.Errorf("%s=%q: esperava erro", name, val)
			continue
		}
		if !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%q: erro %q deveria citar a variável", name, val, err)
		}
	}
}

func TestLoad_segredosDoAdminNaoPodemSerOsDaSala(t *testing.T) {
	env := fullEnv()
	env["ADMIN_PASSWORD"] = env["ROOM_PASSWORD"]
	if _, err := Load(envFrom(env)); err == nil || !strings.Contains(err.Error(), "ADMIN_PASSWORD") {
		t.Errorf("ADMIN_PASSWORD igual a ROOM_PASSWORD deveria dar erro citando ADMIN_PASSWORD, veio %v", err)
	}
	env = fullEnv()
	env["LIVEKIT_API_SECRET"] = goodSecret
	if _, err := Load(envFrom(env)); err == nil || !strings.Contains(err.Error(), "ADMIN_JWT_SECRET") {
		t.Errorf("ADMIN_JWT_SECRET igual a LIVEKIT_API_SECRET deveria dar erro citando ADMIN_JWT_SECRET, veio %v", err)
	}
}

func TestLoad_metricsPadrao(t *testing.T) {
	cfg, err := Load(envFrom(fullEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MetricsAddr != "127.0.0.1:9090" {
		t.Fatalf("MetricsAddr = %q, quero 127.0.0.1:9090", cfg.MetricsAddr)
	}
}

func TestLoad_metricsSobrescreveEOff(t *testing.T) {
	for _, v := range []string{":9100", "127.0.0.1:9100", "off"} {
		e := fullEnv()
		e["METRICS_ADDR"] = v
		cfg, err := Load(envFrom(e))
		if err != nil {
			t.Fatalf("%q: %v", v, err)
		}
		if cfg.MetricsAddr != v {
			t.Errorf("MetricsAddr = %q, quero %q", cfg.MetricsAddr, v)
		}
	}
}

func TestLoad_metricsInvalido(t *testing.T) {
	for _, v := range []string{"abc", "127.0.0.1", "127.0.0.1:", "127.0.0.1:0", "127.0.0.1:70000", "127.0.0.1:x"} {
		e := fullEnv()
		e["METRICS_ADDR"] = v
		_, err := Load(envFrom(e))
		if err == nil || !strings.Contains(err.Error(), "METRICS_ADDR") {
			t.Errorf("%q: erro = %v, quero citar METRICS_ADDR", v, err)
		}
	}
}

func TestLoad_metricsNaoPodeSerAPortaPublica(t *testing.T) {
	cases := map[string]map[string]string{
		"PORT explícita":   {"PORT": "9000", "METRICS_ADDR": "127.0.0.1:9000"},
		"PORT padrão 8080": {"METRICS_ADDR": "127.0.0.1:8080"},
		"em todas as ifs":  {"PORT": "9000", "METRICS_ADDR": ":9000"},
	}
	for name, extra := range cases {
		e := fullEnv()
		for k, v := range extra {
			e[k] = v
		}
		_, err := Load(envFrom(e))
		if err == nil || !strings.Contains(err.Error(), "METRICS_ADDR") {
			t.Errorf("%s: erro = %v, quero recusar METRICS_ADDR igual à porta pública", name, err)
		}
	}
}

func TestLoad_sentryOpcionalEPadrao(t *testing.T) {
	cfg, err := Load(envFrom(fullEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SentryDSN != "" || cfg.SentryEnvironment != "development" {
		t.Fatalf("SentryDSN=%q SentryEnvironment=%q", cfg.SentryDSN, cfg.SentryEnvironment)
	}
}

func TestLoad_sentrySobrescreve(t *testing.T) {
	e := fullEnv()
	e["SENTRY_DSN"] = " https://public@o1.ingest.sentry.io/2 "
	e["SENTRY_ENVIRONMENT"] = "production"
	cfg, err := Load(envFrom(e))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SentryDSN != "https://public@o1.ingest.sentry.io/2" || cfg.SentryEnvironment != "production" {
		t.Fatalf("SentryDSN=%q SentryEnvironment=%q", cfg.SentryDSN, cfg.SentryEnvironment)
	}
}

func TestLoad_reconcilePadraoEDesligar(t *testing.T) {
	cases := map[string]time.Duration{"": 5 * time.Minute, "off": 0, "OFF": 0, "90s": 90 * time.Second, "2m": 2 * time.Minute}
	for val, want := range cases {
		env := fullEnv()
		if val != "" {
			env["RECONCILE_EVERY"] = val
		}
		cfg, err := Load(envFrom(env))
		if err != nil {
			t.Fatalf("RECONCILE_EVERY=%q: %v", val, err)
		}
		if cfg.ReconcileEvery != want {
			t.Errorf("RECONCILE_EVERY=%q: got %v, want %v", val, cfg.ReconcileEvery, want)
		}
	}
}

func TestLoad_reconcileInvalido(t *testing.T) {
	for _, val := range []string{"abc", "-1m", "0"} {
		env := fullEnv()
		env["RECONCILE_EVERY"] = val
		_, err := Load(envFrom(env))
		if err == nil || !strings.Contains(err.Error(), "RECONCILE_EVERY") {
			t.Errorf("RECONCILE_EVERY=%q: esperava erro citando a variável, veio %v", val, err)
		}
	}
}

func TestLoad_salaInicialEOpcional(t *testing.T) {
	env := fullEnv()
	delete(env, "ROOM_NAME")
	delete(env, "ROOM_PASSWORD")
	cfg, err := Load(envFrom(env))
	if err != nil || cfg.RoomPassword != "" || cfg.RoomName != "" {
		t.Fatalf("sem sala inicial deveria carregar: cfg=%+v err=%v", cfg, err)
	}

	env = fullEnv()
	delete(env, "ROOM_NAME")
	if cfg, err = Load(envFrom(env)); err != nil || cfg.RoomName != "sala-dos-amigos" {
		t.Fatalf("ROOM_NAME ausente deveria usar o padrão: cfg=%+v err=%v", cfg, err)
	}

	env = fullEnv()
	env["ROOM_NAME"] = "Sala Com Espaço"
	if _, err = Load(envFrom(env)); err == nil || !strings.Contains(err.Error(), "ROOM_NAME") {
		t.Errorf("ROOM_NAME inválido deveria dar erro citando ROOM_NAME, veio %v", err)
	}
}
