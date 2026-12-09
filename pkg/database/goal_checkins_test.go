package database

import (
	"context"
	"path/filepath"
	"testing"
)

func TestGoalCheckinsDailyAndSingle(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "atlas.db"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	daily, err := db.InsertGoal(ctx, "Ler a liturgia", GoalDaily, nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	deadline := "2026-12-20 23:59:00"
	single, _ := db.InsertGoal(ctx, "Entregar o relatório", GoalSingle, &deadline, 0)
	_, _ = db.InsertGoal(ctx, "Aprender piano", GoalSingle, nil, 3) // no deadline: never asked

	goals, err := db.GoalsWithCheckins(ctx)
	if err != nil || len(goals) != 2 {
		t.Fatalf("%+v %v", goals, err)
	}
	if found, _ := db.FindActiveGoal(ctx, "liturgia"); found == nil || found.ID != daily {
		t.Fatalf("busca por palavra falhou: %+v", found)
	}
	if err := db.MarkGoalAsked(ctx, daily, "2026-12-09 08:00:00"); err != nil {
		t.Fatal(err)
	}
	_ = db.ConfirmGoal(ctx, daily, "2026-12-09")
	_ = db.ConfirmGoal(ctx, single, "2026-12-20")
	got, _ := db.GetGoalCheckin(ctx, daily)
	if got.CumpridaEm != "2026-12-09" || got.UltimaCobranca != "2026-12-09 08:00:00" || got.IntervaloHoras != 3 {
		t.Fatalf("%+v", got)
	}
	// The daily goal stays active for tomorrow; the single one is done.
	goals, _ = db.GoalsWithCheckins(ctx)
	if len(goals) != 1 || goals[0].ID != daily {
		t.Fatalf("%+v", goals)
	}
}
