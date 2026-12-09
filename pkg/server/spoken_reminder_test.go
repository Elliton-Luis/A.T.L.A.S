package server

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSpokenReminderFastPath(t *testing.T) {
	cases := map[string]string{
		"Adicione um lembrete, meio dia e vinte, almoçar com o gago":    "/lembrete criar proximo 12:20 almoçar com o gago",
		"Crie um lembrete para meio dia e vinte, almoçar com o Gago.":   "/lembrete criar proximo 12:20 almoçar com o Gago",
		"Lembrete: almoçar com o Gago ao meio-dia e meia":               "/lembrete criar proximo 12:30 almoçar com o Gago",
		"coloca um lembrete amanhã às duas e quinze da tarde, dentista": "/lembrete criar amanha 14:15 dentista",
		"me lembre de ligar pro João às 15h30":                          "/lembrete criar proximo 15:30 ligar pro João",
		"Atlas, cria um aviso pra hoje às 18 horas: buscar as crianças": "/lembrete criar hoje 18:00 buscar as crianças",
		"adiciona um lembrete às três, tomar remédio":                   "/lembrete criar proximo 03:00/15:00 tomar remédio",
		"você pode me lembrar de pagar o boleto às 9h":                  "/lembrete criar proximo 09:00 pagar o boleto",
		"Crie um lembrete daqui a 10 minutos de tirar o bolo":           "/lembrete criar daqui a 10 minutos de tirar o bolo",
	}
	for input, want := range cases {
		got, ok := matchFastPath(input)
		if !ok || got != want {
			t.Errorf("%q => %q, %v; esperado %q", input, got, ok, want)
		}
	}
	// Facts, recurrences and requests without an explicit time stay with NLU.
	for _, input := range []string{
		"lembra que eu acordo às 6h",
		"crie um lembrete todo dia às 7h de beber água",
		"crie um lembrete de comprar pão",
		"me lembre depois de amanhã às 10h do médico",
		"adicione um lembrete às 15h",
	} {
		if got, ok := parseSpokenReminder(input); ok {
			t.Errorf("%q não deveria virar lembrete local: %q", input, got)
		}
	}
}

func TestResolveReminderSlot(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	morning := time.Date(2026, 12, 8, 10, 0, 0, 0, loc)
	evening := time.Date(2026, 12, 8, 22, 31, 0, 0, loc)
	cases := []struct {
		day, clocks string
		now         time.Time
		date, clock string
	}{
		{"proximo", "12:20", morning, "2026-12-08", "12:20"},
		{"proximo", "12:20", evening, "2026-12-09", "12:20"},
		{"proximo", "03:00/15:00", morning, "2026-12-08", "15:00"},
		{"proximo", "03:00/15:00", evening, "2026-12-09", "03:00"},
		{"hoje", "08:00/20:00", morning, "2026-12-08", "20:00"},
		{"amanha", "14:15", evening, "2026-12-09", "14:15"},
	}
	for _, c := range cases {
		date, clock, ok := resolveReminderSlot(c.day, c.clocks, c.now)
		if !ok || date != c.date || clock != c.clock {
			t.Errorf("%s %s @%s => %s %s %v; esperado %s %s", c.day, c.clocks, c.now.Format("15:04"), date, clock, ok, c.date, c.clock)
		}
	}
}

func TestExtractRoutineTimeNoonMinutes(t *testing.T) {
	if got := extractRoutineTime("meio dia e vinte"); got != "12:20" {
		t.Fatalf("meio dia e vinte => %q", got)
	}
	if got := extractRoutineTime("ao meio-dia"); got != "12:00" {
		t.Fatalf("meio-dia => %q", got)
	}
}

func TestSpokenReminderCreatesOneOffReminder(t *testing.T) {
	s := automationServer(t)
	ctx := context.Background()
	cmd, ok := matchFastPath("Crie um lembrete para meio dia e vinte, almoçar com o Gago.")
	if !ok || !strings.HasPrefix(cmd, "/lembrete ") {
		t.Fatalf("rota incorreta: %q", cmd)
	}
	reply := s.scheduledCommand(ctx, "lembrete", strings.TrimPrefix(cmd, "/lembrete "))
	if !strings.Contains(reply, "uma única vez") {
		t.Fatal(reply)
	}
	view := s.scheduledList(ctx, "lembrete")
	for _, want := range []string{"12:20", "almoçar com o Gago"} {
		if !strings.Contains(view, want) {
			t.Fatal(view)
		}
	}
}

func TestDescribeReminderCommandForReview(t *testing.T) {
	got := describeReminderCommand("/lembrete criar proximo 03:00/15:00 tomar remédio")
	for _, want := range []string{"próxima ocorrência", "03:00 ou 15:00", `"tomar remédio"`} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	// Without a provider the local parse runs unchanged.
	s := automationServer(t)
	if !s.confirmLocalCommand(context.Background(), "crie um lembrete às 15h de x", "/lembrete criar proximo 15:00 x") {
		t.Fatal("sem IA configurada o comando local deve executar")
	}
}
