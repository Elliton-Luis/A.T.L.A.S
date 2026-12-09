package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"atlas/pkg/config"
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
	if _, ok := (&Server{cfg: &config.Config{Location: time.UTC}}).briefingTitle("palavra_do_dia"); !ok {
		t.Fatal("item de briefing sem título")
	}
}

func TestBriefingRequestWithNewsTopicsAndDollar(t *testing.T) {
	steps := func(text string) string {
		intent, ok := parseSimpleBriefing(text)
		if !ok {
			t.Fatalf("não interpretado: %s", text)
		}
		var parts []string
		for _, step := range intent.Acoes {
			parts = append(parts, strings.TrimSuffix(step.Acao+":"+step.Termo, ":"))
		}
		return strings.Join(parts, ",")
	}
	cases := map[string]string{
		"mas o briefing só tem a liturgia do dia eu queria que tivesse tudo que falamos, as principais noticias sobre, valor do dolar, noticias financeiras, vaticano, palavra do dia, santo do dia, liturgia diária": "liturgia,noticias_resumo:principais,mercado,noticias_resumo:mercado financeiro,noticias_resumo:vaticano,palavra_do_dia,santo_do_dia",
		"Configure meu briefing com liturgia e notícias sobre tecnologia às sete":                                "liturgia,noticias_resumo:tecnologia",
		"Configure meu briefing com as principais notícias sobre economia, notícias do Vaticano e o dólar às 7h": "noticias_resumo:economia,noticias_resumo:vaticano,mercado",
		"quero meu briefing com notícias de hoje e santo do dia":                                                 "noticias_resumo:principais,santo_do_dia",
	}
	for text, want := range cases {
		if got := steps(text); got != want {
			t.Errorf("%s\n => %s\n esperado %s", text, got, want)
		}
	}
	if intent, _ := parseSimpleBriefing("Configure meu briefing com as principais notícias sobre economia, notícias do Vaticano e o dólar às 7h"); intent.Horario != "07:00" {
		t.Fatal(intent.Horario)
	}
	if !isTopHeadlines("principais") || isTopHeadlines("vaticano") {
		t.Fatal("manchetes principais")
	}
}
