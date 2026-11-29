package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"atlas/pkg/nlu"
	"atlas/pkg/telegram"
)

func TestAppointmentConversationUsesOnlyUserTimes(t *testing.T) {
	s := automationServer(t)
	ctx := context.Background()
	s.nluClient = nlu.NewClient("test", "", "", 450, 350, 500)
	calls := mockPersonalAPI(t, `{"tipo":"evento","descricao":"Dentista","frequencia":"pontual","horario_oficial":"2030-04-05 09:00","duracao_min":90,"estimativa_preparo_min":35,"estimativa_deslocamento_min":25}`)
	send := func(text string) {
		s.processIncomingMessage(ctx, &telegram.Message{Chat: telegram.Chat{ID: 7}, Text: text})
	}
	for _, step := range []struct{ input, slot string }{{"Marque dentista amanhã", "hora_evento"}, {"14:00", "duracao_evento"}, {"-10 minutos", "duracao_evento"}, {"1 hora", "trajeto_evento"}, {"20 minutos", "preparo_evento"}} {
		send(step.input)
		p, err := s.db.GetPendingConfirmation(ctx, 7)
		if err != nil || p == nil || p.Tipo != step.slot {
			t.Fatalf("%q: pendência %+v (%v)", step.input, p, err)
		}
		events, _ := s.db.ActiveEvents(ctx)
		if len(events) != 0 {
			t.Fatal("cadastro antecipado")
		}
	}
	send("10 min")
	events, err := s.db.ActiveEvents(ctx)
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
	e := events[0]
	day, _ := s.taskDate("amanhã")
	if e.HorarioOficial != day+" 14:00:00" || e.HorarioBuffer1 != day+" 13:25:00" || e.HorarioBuffer2 != day+" 13:37:00" || e.DuracaoMin == nil || *e.DuracaoMin != 60 || *calls != 1 {
		t.Fatal(e, *calls)
	}
}

func TestSpokenReminderLifecycle(t *testing.T) {
	s := automationServer(t)
	ctx := context.Background()
	run := func(text string) string {
		cmd, ok := matchFastPath(text)
		if !ok || !strings.HasPrefix(cmd, "/lembrete ") {
			t.Fatalf("rota incorreta: %q => %q", text, cmd)
		}
		return s.scheduledCommand(ctx, "lembrete", strings.TrimPrefix(cmd, "/lembrete "))
	}
	reply := run("Me lembre de pagar a conta amanhã às 19h")
	if !strings.Contains(reply, "uma única vez") {
		t.Fatal(reply)
	}
	ids, _ := s.scheduledIDs(ctx, "lembrete")
	if len(ids) != 1 {
		t.Fatal(ids)
	}
	id := ids[0]
	run(fmt.Sprintf("Mude o lembrete %d para 20h", id))
	s.scheduledCommand(ctx, "lembrete", fmt.Sprintf("%d mensagem pagar a internet", id))
	view := s.scheduledList(ctx, "lembrete")
	day, _ := s.taskDate("amanhã")
	for _, want := range []string{day, "20:00", "pagar a internet"} {
		if !strings.Contains(view, want) {
			t.Fatal(view)
		}
	}
	run(fmt.Sprintf("Exclua o lembrete %d", id))
	ids, _ = s.scheduledIDs(ctx, "lembrete")
	if len(ids) != 0 {
		t.Fatal(ids)
	}
	if cmd, _ := matchFastPath("Faça um debate sobre apagar todos os lembretes hoje"); cmd != "/swarm apagar todos os lembretes hoje" {
		t.Fatal(cmd)
	}
	if reply = s.scheduledCommand(ctx, "lembrete", "criar 2000-01-01 15:00 atrasado"); !strings.Contains(reply, "passou") {
		t.Fatal(reply)
	}
}

func TestMissingWebhookCredentialsRejectUpdates(t *testing.T) {
	s := automationServer(t)
	for _, tc := range []struct {
		chat   int64
		secret string
	}{{0, "configured"}, {1, ""}} {
		s.cfg.TelegramChatID = tc.chat
		s.cfg.TelegramSecretToken = tc.secret
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(`{}`)))
		if w.Code != 503 {
			t.Fatal(w.Code)
		}
	}
}

func TestOneTimeReminderMissingClockKeepsContext(t *testing.T) {
	s := automationServer(t)
	ctx := context.Background()
	i := &nlu.IntentResult{Mensagem: "água", Frequencia: "diario", Horario: "09:00"}
	reply := s.reminderFromText(ctx, 3, i, "Me lembre amanhã de beber água")
	if !strings.Contains(reply, "horas") {
		t.Fatal(reply)
	}
	p, err := s.db.GetPendingConfirmation(ctx, 3)
	if err != nil || p == nil || p.Tipo != "hora_lembrete" {
		t.Fatal(p, err)
	}
	reply = s.handleReminderSlot(ctx, 3, "às nove da noite", p)
	if !strings.Contains(reply, "uma única vez") || !strings.Contains(reply, "21:00") {
		t.Fatal(reply)
	}
	if cmd, ok := matchFastPath("Me lembre só hoje às 19h de beber água"); !ok || cmd != "/lembrete criar hoje 19:00 beber água" {
		t.Fatal(cmd)
	}
	if cmd, ok := matchFastPath("apagar compromisso 5"); !ok || cmd != "/compromisso 5 excluir" {
		t.Fatal(cmd)
	}
}
