package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"atlas/pkg/nlu"
	"atlas/pkg/scheduler"
)

func TestSpokenPauseMatchesFullMessageWithoutAI(t *testing.T) {
	s := automationServer(t)
	ctx := context.Background()
	payload := `{"mensagem":"Enviar as atividades"}`
	first, err := s.db.InsertRoutine(ctx, "Título curto", "08:00", "lembrete", &payload)
	if err != nil {
		t.Fatal(err)
	}
	command, ok := matchFastPath("Cancele o aviso de enviar as atividades")
	if !ok || !strings.HasPrefix(command, "/pausar_envio envio ") {
		t.Fatalf("a frase não segue o fluxo local: %q", command)
	}
	if command, ok := matchFastPath("Olá!"); !ok || command != "/oi" {
		t.Fatalf("saudação foi parar na IA: %q", command)
	}
	for i := 0; i < 2; i++ {
		if reply := s.pauseNamedSend(ctx, "envio", "enviar as atividades"); !strings.HasPrefix(reply, "✅") {
			t.Fatal(reply)
		}
	}
	second, err := s.db.InsertRoutine(ctx, "Enviar as atividades", "09:00", "custom", nil)
	if err != nil {
		t.Fatal(err)
	}
	if reply := s.pauseNamedSend(ctx, "envio", "enviar as atividades"); !strings.Contains(reply, "Qual devo pausar?") {
		t.Fatal(reply)
	}
	routines, err := s.db.GetAllRoutines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	states := map[int64]int{}
	for _, routine := range routines {
		states[routine.ID] = routine.Ativo
	}
	if active, exists := states[first]; !exists || active != 0 || states[second] != 1 {
		t.Fatalf("estados após repetir pausa e receber pedido ambíguo: %v", states)
	}
}

func TestScheduledCategoriesAreSeparateAndCannotCrossEdit(t *testing.T) {
	s := automationServer(t)
	ctx := context.Background()
	result := s.createReminder(ctx, &nlu.IntentResult{Mensagem: "liturgia", Horario: "07:00"})
	if !strings.HasPrefix(result, "✅") {
		t.Fatal(result)
	}
	routines, _ := s.db.GetAllRoutines(ctx)
	var reminderID, automationID int64
	for _, r := range routines {
		if scheduler.RoutineKind(r) == "lembrete" {
			reminderID = r.ID
		} else {
			automationID = r.ID
		}
	}
	if reminderID == 0 || automationID == 0 {
		t.Fatal("categorias não identificadas")
	}
	result = s.executeAppAction(ctx, &nlu.IntentResult{Acao: "apagar_evento", Termo: "liturgia"})
	still, _ := s.db.GetAllRoutines(ctx)
	if len(still) != len(routines) {
		t.Fatal("exclusão de compromisso atingiu lembrete", result)
	}
	for text, want := range map[string]string{"minhas tarefas hoje": "/tarefas", "meus lembretes hoje": "/lembretes", "minhas automações": "/automacoes", "minha rotina": "/dia"} {
		command, ok := matchFastPath(text)
		if !ok || command != want {
			t.Errorf("conceito misturado: %s => %s", text, command)
		}
	}
	if strings.Contains(s.scheduledList(ctx, "lembrete"), "briefing_matinal") || strings.Contains(s.scheduledList(ctx, "automacao"), fmt.Sprintf("[%d]", reminderID)) {
		t.Fatal("listagens misturadas")
	}
	result = s.scheduledCommand(ctx, "lembrete", fmt.Sprintf("%d excluir", automationID))
	if !strings.Contains(result, "não lembrete") {
		t.Fatal(result)
	}
	after, _ := s.db.GetAllRoutines(ctx)
	if len(after) != len(routines) {
		t.Fatal("comando de categoria errada excluiu item")
	}
	ids, _ := s.scheduledIDs(ctx, "lembrete")
	payload, _ := json.Marshal(ids)
	s.createReminder(ctx, &nlu.IntentResult{Mensagem: "Novo lembrete posterior à confirmação", Horario: "08:00"})
	result = s.clearScheduledConfirmation(ctx, "lembrete", string(payload))
	if !strings.Contains(result, "1 item") {
		t.Fatal(result)
	}
	remaining, _ := s.db.GetAllRoutines(ctx)
	if len(remaining) != len(routines) {
		t.Fatal("limpeza excluiu automação ou lembrete criado depois", remaining)
	}
}
