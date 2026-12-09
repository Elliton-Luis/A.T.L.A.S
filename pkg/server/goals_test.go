package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"atlas/pkg/database"
	"atlas/pkg/scheduler"
	"atlas/pkg/tools"
)

func TestParseGoalRequest(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		text, title, frequency, deadline string
		interval                         int
	}{
		{"/meta ler a liturgia todo dia", "Ler a liturgia", database.GoalDaily, "", 3},
		{"Quero a meta de ler a liturgia todo dia", "Ler a liturgia", database.GoalDaily, "", 3},
		{"meta diária: rezar o terço", "Rezar o terço", database.GoalDaily, "", 3},
		{"crie uma meta de beber 2 litros de água todos os dias a cada 2 horas", "Beber 2 litros de água", database.GoalDaily, "", 2},
		{"meta: entregar o relatório até 20/12", "Entregar o relatório", database.GoalSingle, "2026-12-20", 3},
		{"nova meta estudar inglês até amanhã", "Estudar inglês", database.GoalSingle, "2026-12-10", 3},
		{"quero o hábito de treinar diariamente", "Treinar", database.GoalDaily, "", 3},
		{"/meta aprender piano", "Aprender piano", database.GoalSingle, "", 3},
	}
	for _, tc := range cases {
		got, ok := parseGoalRequest(tc.text, now)
		deadline := ""
		if got.deadline != nil {
			deadline = (*got.deadline)[:10]
		}
		if !ok || got.title != tc.title || got.frequency != tc.frequency || deadline != tc.deadline || got.interval != tc.interval {
			t.Errorf("%q => %+v (prazo %q, ok %v)", tc.text, got, deadline, ok)
		}
	}
	for _, text := range []string{"como vão minhas metas?", "minhas metas", "me mande a liturgia todo dia às 7:00", "atualize a meta de inglês para 50%"} {
		if got, ok := parseGoalRequest(text, now); ok {
			t.Errorf("%q não é pedido de meta: %+v", text, got)
		}
	}
}

func TestDailyGoalCheckinConversation(t *testing.T) {
	s := automationServer(t)
	s.cfg.TelegramChatID = 42
	ctx := context.Background()

	// "meta: ler a liturgia todo dia" must create a goal, not an automation.
	request, ok := parseGoalRequest("meta: ler a liturgia todo dia", time.Now())
	if !ok {
		t.Fatal("pedido de meta não reconhecido")
	}
	if reply := s.createGoal(ctx, request); !strings.Contains(reply, "Meta diária registrada") {
		t.Fatal(reply)
	}
	goal, _ := s.db.FindActiveGoal(ctx, "liturgia")
	if goal == nil {
		t.Fatal("meta não salva")
	}

	// The scheduler asked; the user answers "ainda não", then "li".
	_ = s.db.SavePendingConfirmation(ctx, 42, scheduler.PendingGoalCheckin, goal.ID, "")
	pending, _ := s.db.GetPendingConfirmation(ctx, 42)
	if handled, reply := s.handleGoalAnswer(ctx, 42, "ainda não", pending); !handled || !strings.Contains(reply, "3h") {
		t.Fatal(reply)
	}
	if handled, _ := s.handleGoalAnswer(ctx, 42, "qual o tempo amanhã?", pending); handled {
		t.Fatal("pergunta qualquer tratada como resposta da meta")
	}
	if handled, reply := s.handleGoalAnswer(ctx, 42, "Li!", pending); !handled || !strings.Contains(reply, "cumprida hoje") {
		t.Fatal(reply)
	}
	goal, _ = s.db.GetGoalCheckin(ctx, goal.ID)
	if goal.CumpridaEm != s.today() {
		t.Fatalf("meta não marcada para hoje: %+v", goal)
	}
	list, _ := s.goalList(ctx, tools.Input{})
	if !strings.Contains(list, "cumprida hoje ✅") {
		t.Fatal(list)
	}
}

func TestGoalDoneFromNaturalSentence(t *testing.T) {
	s := automationServer(t)
	ctx := context.Background()
	_, _ = s.db.InsertGoal(ctx, "Ler a liturgia", database.GoalDaily, nil, 3)
	for _, text := range []string{"ainda não li a liturgia", "já li a liturgia?", "a liturgia de hoje"} {
		if reply, ok := s.goalDone(ctx, text); ok {
			t.Fatalf("%q confirmou a meta: %s", text, reply)
		}
	}
	if reply, ok := s.goalDone(ctx, "já li a liturgia de hoje"); !ok || !strings.Contains(reply, "cumprida hoje") {
		t.Fatal(reply, ok)
	}
	if _, ok := s.goalDone(ctx, "já li a liturgia"); ok {
		t.Fatal("meta já cumprida hoje foi confirmada de novo")
	}
}
