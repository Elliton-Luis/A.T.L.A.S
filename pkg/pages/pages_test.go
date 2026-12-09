package pages

import (
	"strings"
	"testing"
	"time"
)

func TestSignedLinks(t *testing.T) {
	link := BriefingLink("http://localhost:8080", "segredo", "2026-12-09")
	sig := Signature("segredo", "briefing", "2026-12-09")
	if link != DefaultBaseURL+"/briefing/2026-12-09?k="+sig {
		t.Fatal(link)
	}
	if !ValidSignature("segredo", "briefing", "2026-12-09", sig) {
		t.Fatal("assinatura válida recusada")
	}
	for _, bad := range [][3]string{{"segredo", "2026-12-10", sig}, {"outro", "2026-12-09", sig}, {"segredo", "2026-12-09", ""}, {"", "2026-12-09", Signature("", "briefing", "2026-12-09")}} {
		if ValidSignature(bad[0], "briefing", bad[1], bad[2]) {
			t.Errorf("assinatura indevida aceita: %v", bad)
		}
	}
	if BriefingLink("", "", "2026-12-09") != "" {
		t.Fatal("link sem segredo deve ficar desativado")
	}
}

func TestRenderBriefingConvertsChatTextSafely(t *testing.T) {
	page := string(RenderBriefing(time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), []Section{
		{Title: "Palavra do dia", Body: "*intexto* (in·tex·to) — _adjectivo_\n1. Que está entrelaçado.\nhttps://dicionario.priberam.org/intexto"},
		{Title: "Notícias — economia", Body: "*Síntese das manchetes*\nJuros caem.\n\n• Manchete <script>alert(1)</script>\nter, 09 dez\nhttps://news.example/a_b?x=1&y=2"},
	}, RenderOptions{Signature: "abc"}))
	for _, want := range []string{
		"quarta-feira, 9 de dezembro de 2026",
		`<details id="s1"><summary><span class="t">Palavra do dia</span><span class="h">intexto (in·tex·to) — adjectivo</span>`,
		`<a href="?k=abc&amp;abrir=1">Abrir tudo</a>`, "2 seções",
		"<strong>intexto</strong>", "<em>adjectivo</em>",
		"<li>Que está entrelaçado.", `href="https://dicionario.priberam.org/intexto"`,
		"<li>Manchete &lt;script&gt;alert(1)&lt;/script&gt;<br>ter, 09 dez<br>",
		`href="https://news.example/a_b?x=1&amp;y=2"`,
		`name="robots" content="noindex, nofollow"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("faltou %s", want)
		}
	}
	if strings.Contains(page, "<script>") || strings.Contains(page, "a<em>b") {
		t.Fatal("HTML ou ênfase indevida na página")
	}
}

func TestRenderBriefingOpenAll(t *testing.T) {
	page := string(RenderBriefing(time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), []Section{{Title: "Dólar", Body: "*R$ 5,71*"}}, RenderOptions{OpenAll: true, Signature: "abc"}))
	if !strings.Contains(page, `<details id="s1" open>`) || !strings.Contains(page, `<a href="?k=abc">Fechar tudo</a>`) || !strings.Contains(page, "1 seção") {
		t.Fatal(page)
	}
	if strings.Contains(page, "%!") {
		t.Fatal("formatação quebrada no modelo da página")
	}
}
