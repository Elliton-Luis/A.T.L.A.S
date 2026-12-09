package scheduler

import (
	"context"
	"strings"
	"testing"
	"time"

	"atlas/pkg/database"
)

func TestGoalDueAsksEveryIntervalUntilConfirmed(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	at := func(clock string) time.Time {
		parsed, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-09 "+clock, loc)
		return parsed
	}
	habit := database.GoalCheckin{Titulo: "Ler a liturgia", Frequencia: database.GoalDaily, IntervaloHoras: 3}
	cases := []struct {
		name  string
		goal  func() database.GoalCheckin
		clock string
		want  bool
	}{
		{"antes da janela", func() database.GoalCheckin { return habit }, "07:59", false},
		{"primeira pergunta do dia", func() database.GoalCheckin { return habit }, "08:00", true},
		{"depois da janela", func() database.GoalCheckin { return habit }, "22:00", false},
		{"intervalo ainda não passou", func() database.GoalCheckin {
			g := habit
			g.UltimaCobranca = "2026-12-09 08:00:00"
			return g
		}, "10:59", false},
		{"intervalo passou", func() database.GoalCheckin {
			g := habit
			g.UltimaCobranca = "2026-12-09 08:00:00"
			return g
		}, "11:00", true},
		{"pergunta de ontem não conta", func() database.GoalCheckin {
			g := habit
			g.UltimaCobranca = "2026-12-08 21:00:00"
			return g
		}, "08:30", true},
		{"cumprida hoje", func() database.GoalCheckin {
			g := habit
			g.CumpridaEm = "2026-12-09"
			return g
		}, "15:00", false},
		{"cumprida ontem volta a perguntar", func() database.GoalCheckin {
			g := habit
			g.CumpridaEm = "2026-12-08"
			return g
		}, "15:00", true},
		{"meta com prazo em outro dia", func() database.GoalCheckin {
			deadline := "2026-12-20 23:59:00"
			return database.GoalCheckin{Titulo: "Relatório", Prazo: &deadline, IntervaloHoras: 3}
		}, "15:00", false},
		{"meta com prazo hoje", func() database.GoalCheckin {
			deadline := "2026-12-09 23:59:00"
			return database.GoalCheckin{Titulo: "Relatório", Prazo: &deadline, IntervaloHoras: 3}
		}, "15:00", true},
		{"meta sem prazo nem frequência", func() database.GoalCheckin {
			return database.GoalCheckin{Titulo: "Piano", IntervaloHoras: 3}
		}, "15:00", false},
	}
	for _, tc := range cases {
		if got := GoalDue(tc.goal(), at(tc.clock)); got != tc.want {
			t.Errorf("%s: %v, esperado %v", tc.name, got, tc.want)
		}
	}
	if q := GoalQuestion(habit); !strings.Contains(q, "Ler a liturgia") || !strings.Contains(q, "3h") {
		t.Fatal(q)
	}
}

func TestGoalCheckinsSendOnceAndKeepOtherPendingFlows(t *testing.T) {
	e, sender := routineEngine(t)
	ctx := context.Background()
	id, err := e.db.InsertGoal(ctx, "Ler a liturgia", database.GoalDaily, nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	morning := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	e.processGoalCheckins(ctx, morning)
	e.processGoalCheckins(ctx, morning.Add(time.Minute)) // next cron tick: not again
	if len(sender.messages) != 1 || !strings.Contains(sender.messages[0], "Ler a liturgia") {
		t.Fatalf("%q", sender.messages)
	}
	pending, _ := e.db.GetPendingConfirmation(ctx, 1)
	if pending == nil || pending.Tipo != PendingGoalCheckin || pending.EventoID != id {
		t.Fatalf("%+v", pending)
	}

	// Another flow waiting for an answer is not overwritten by the question.
	_ = e.db.SavePendingConfirmation(ctx, 1, "limpar_agenda", 0, "")
	e.processGoalCheckins(ctx, morning.Add(3*time.Hour))
	if len(sender.messages) != 2 {
		t.Fatalf("segunda cobrança não enviada: %q", sender.messages)
	}
	if pending, _ := e.db.GetPendingConfirmation(ctx, 1); pending.Tipo != "limpar_agenda" {
		t.Fatalf("pendência de outro fluxo sobrescrita: %+v", pending)
	}
}
