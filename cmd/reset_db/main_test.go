package main

import (
	"context"
	"database/sql"
	"io"
	"path/filepath"
	"testing"

	"atlas/pkg/database"
)

func TestResetReplacesIncompatibleSchemaAndData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atlas antigo.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE eventos (legado TEXT);
		INSERT INTO eventos VALUES ('antigo');
		CREATE TABLE "histórico""antigo" (id INTEGER);
		CREATE VIEW agenda_legada AS SELECT legado FROM eventos;`); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-sqlite", path}, io.Discard); err == nil {
		t.Fatal("aceitou reset sem confirmação")
	}
	var legacy string
	if err := db.QueryRow(`SELECT legado FROM eventos`).Scan(&legacy); err != nil || legacy != "antigo" {
		t.Fatalf("registro mudou sem confirmação: %q, %v", legacy, err)
	}
	if err := run([]string{"-sqlite", path, "-confirmar"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_schema WHERE name IN ('agenda_legada', 'histórico"antigo')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("objetos antigos: %d, %v", count, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM eventos WHERE descricao IS NOT NULL`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("eventos após reset: %d, %v", count, err)
	}
	current, err := database.Open(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	if err := current.InsertExpense(context.Background(), "2026-11-29", "almoço", "alimentação", 2000); err != nil {
		t.Fatal(err)
	}
}

func TestTursoResetRejectsMismatchedHost(t *testing.T) {
	t.Setenv("TURSO_DATABASE_URL", "libsql://atlas.example.invalid")
	if err := run([]string{"-turso", "outro.example.invalid", "-confirmar"}, io.Discard); err == nil {
		t.Fatal("aceitou alvo remoto diferente da configuração")
	}
}
