package store

import (
	"context"
	"path/filepath"
	"testing"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpen_criaEsquema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "t.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	for _, tbl := range []string{"events_raw", "sessions", "session_events", "schema_version"} {
		var n int
		err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&n)
		if err != nil || n != 1 {
			t.Errorf("tabela %s ausente (n=%d, err=%v)", tbl, n, err)
		}
	}
}

func TestOpen_migracaoIdempotente(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	for i := 0; i < 2; i++ {
		s, err := Open(path)
		if err != nil {
			t.Fatalf("Open #%d: %v", i, err)
		}
		s.Close()
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var rows, version int
	if err := s.db.QueryRow(`SELECT count(*), max(version) FROM schema_version`).Scan(&rows, &version); err != nil {
		t.Fatal(err)
	}
	// uma linha por migração (001, 002, 003), cada uma aplicada uma vez só
	if rows != 3 || version != 3 {
		t.Fatalf("schema_version: rows=%d version=%d, queria 3 e 3", rows, version)
	}
}

func TestOpen_fechadoFalhaNoPing(t *testing.T) {
	s := openTemp(t)
	s.Close()
	if err := s.Ping(context.Background()); err == nil {
		t.Fatal("Ping num banco fechado deveria falhar")
	}
}

// Os pragmas vão na string de conexão e um erro de digitação ali seria ignorado
// em silêncio: sem WAL, sem chaves estrangeiras ou sem espera por trava o banco
// funciona nos testes e falha sob carga.
func TestOpen_aplicaOsPragmas(t *testing.T) {
	s := openTemp(t)
	for pragma, want := range map[string]string{
		"journal_mode": "wal",
		"foreign_keys": "1",
		"busy_timeout": "5000",
	} {
		var got string
		if err := s.db.QueryRow(`PRAGMA ` + pragma).Scan(&got); err != nil {
			t.Fatalf("PRAGMA %s: %v", pragma, err)
		}
		if got != want {
			t.Errorf("PRAGMA %s = %q, quero %q", pragma, got, want)
		}
	}
}
