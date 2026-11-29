package database

import (
	"context"
	"path/filepath"
	"testing"
)

func TestExpensesSurviveDatabaseReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "atlas.sqlite")
	db, err := Open(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.InsertExpense(ctx, "2026-11-20", "almoço", "alimentação", 1501); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.InsertExpense(ctx, "2026-11-20", "inválido", "outros", -1); err == nil {
		db.Close()
		t.Fatal("banco aceitou despesa negativa")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got, err := db.ExpenseTotal(ctx, "2026-11-20"); err != nil || got != 1501 {
		t.Fatalf("total=%d erro=%v", got, err)
	}
}
