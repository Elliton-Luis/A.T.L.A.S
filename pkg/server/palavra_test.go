package server

import (
	"context"
	"strings"
	"testing"
)

func TestPalavraDoDiaRouting(t *testing.T) {
	for _, text := range []string{"qual a palavra do dia?", "Palavra de hoje", "vocabulário"} {
		if cmd, ok := matchFastPath(text); !ok || cmd != "/palavra" {
			t.Errorf("%q => %q, %v", text, cmd, ok)
		}
	}
	// A daily delivery keeps its schedule instead of answering once.
	if cmd, ok := matchFastPath("me mande a palavra do dia todo dia às 7h"); ok {
		t.Fatalf("envio diário capturado como consulta: %q", cmd)
	}
	s := automationServer(t)
	reply, handled := s.handleAutomation(context.Background(), "me mande a palavra do dia todo dia às 7h")
	if !handled || !strings.Contains(reply, "Palavra do dia") || !strings.Contains(reply, "07:00") {
		t.Fatal(reply, handled)
	}
	intent, ok := parseSimpleBriefing("Configure meu briefing com liturgia, palavra do dia e santo do dia às 7h")
	if !ok {
		t.Fatal("briefing com palavra do dia não interpretado")
	}
	var actions []string
	for _, step := range intent.Acoes {
		actions = append(actions, step.Acao)
	}
	if got := strings.Join(actions, ","); got != "liturgia,palavra_do_dia,santo_do_dia" {
		t.Fatal(got)
	}
	if _, ok := briefingTitles["palavra_do_dia"]; !ok {
		t.Fatal("item de briefing sem título")
	}
}
