package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"atlas/pkg/scheduler"
)

func TestRelativeReminderPersistsInBotTimezone(t *testing.T) {
	s := automationServer(t)
	ctx := context.Background()
	now := time.Date(2030, 4, 5, 23, 30, 20, 0, s.cfg.Location)
	cmd, ok := matchFastPath("Me lembra de estender a roupa daqui a duas horas.")
	if !ok || !strings.HasPrefix(cmd, "/lembrete criar ") {
		t.Fatalf("rota: %q", cmd)
	}
	reply, handled := s.createRelativeReminder(ctx, strings.TrimPrefix(cmd, "/lembrete criar "), now)
	if !handled || !strings.HasPrefix(reply, "✅") {
		t.Fatal(reply)
	}
	routines, err := s.db.GetAllRoutines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range routines {
		if r.Tipo != "lembrete" {
			continue
		}
		reminder, err := scheduler.DecodeReminder(r)
		if err != nil || reminder.Message != "estender a roupa" || reminder.Date != "2030-04-06" || r.Horario != "01:31" {
			t.Fatalf("lembrete: %+v %+v %v", r, reminder, err)
		}
		return
	}
	t.Fatal("lembrete não gravado")
}

func TestRelativeReminderDoesNotConsumeOtherIntents(t *testing.T) {
	for _, text := range []string{
		"Me lembra de comprar pão daqui a duas horas e paguei a internet",
		"Me lembra de comprar pão daqui a duas horas todo sábado",
	} {
		if cmd, ok := spokenCommand(text); ok {
			t.Errorf("%q capturado como %q", text, cmd)
		}
	}
}
