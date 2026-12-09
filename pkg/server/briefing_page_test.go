package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"atlas/pkg/nlu"
	"atlas/pkg/pages"
)

func TestBriefingPageIsSignedAndShowsSections(t *testing.T) {
	s := automationServer(t)
	s.cfg.TelegramSecretToken = "segredo-de-teste"
	ctx := context.Background()
	reply := s.configureBriefing(ctx, &nlu.IntentResult{Acao: "configurar_briefing", Acoes: []nlu.ActionStep{{Acao: "pensamento", Termo: "Estudar com <calma>"}, {Acao: "listar_tarefas"}}})
	if !strings.Contains(reply, "✅") {
		t.Fatal(reply)
	}
	today := s.today()
	message := s.briefingCommand(ctx, "")
	link := pages.BriefingLink(s.cfg.PublicURL, s.cfg.TelegramSecretToken, today)
	if !strings.Contains(message, link) || !strings.Contains(message, "Meu pensamento · Checklist diário") {
		t.Fatalf("mensagem sem link ou seções:\n%s", message)
	}
	path := strings.TrimPrefix(link, pages.DefaultBaseURL)
	get := func(target string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		return w
	}
	page := get(path)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Estudar com &lt;calma&gt;") || !strings.Contains(page.Body.String(), "Checklist diário") {
		t.Fatalf("%d\n%s", page.Code, page.Body.String())
	}
	if page.Header().Get("X-Robots-Tag") == "" || !strings.Contains(page.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatal("cabeçalhos de privacidade ausentes")
	}
	for _, target := range []string{"/briefing/" + today, "/briefing/" + today + "?k=errada", "/briefing/2026-01-01?k=" + pages.Signature("segredo-de-teste", "briefing", today)} {
		if code := get(target).Code; code != http.StatusNotFound {
			t.Errorf("%s respondeu %d", target, code)
		}
	}
	// Past day with a valid signature but no snapshot: not found, nothing built.
	past := "2026-01-01"
	if code := get("/briefing/" + past + "?k=" + pages.Signature("segredo-de-teste", "briefing", past)).Code; code != http.StatusNotFound {
		t.Errorf("dia sem briefing respondeu %d", code)
	}
}

func TestBriefingWithoutSecretKeepsFullText(t *testing.T) {
	s := automationServer(t)
	message := s.briefingCommand(context.Background(), "")
	if strings.Contains(message, "/briefing/") || !strings.Contains(message, "Briefing") {
		t.Fatal(message)
	}
}
