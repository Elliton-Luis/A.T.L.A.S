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
		"<li><span class=\"li\">Que está entrelaçado.", `href="https://dicionario.priberam.org/intexto"`,
		"<li><span class=\"li\">Manchete &lt;script&gt;alert(1)&lt;/script&gt;</span><span class=\"meta\">ter, 09 dez</span>",
		"<h3><strong>Síntese das manchetes</strong></h3>",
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

func TestRenderBriefingLiturgyIsReadable(t *testing.T) {
	body := "📜 *1ª Leitura (Is 40,25-31)*\nfala o Santo. 26Levantai os olhos. 27Então, por que dizes?; 29ele dá coragem às 10h\n_– Bendize, ó minha alma\n– Pois ele te perdoa_\n🔗 [Acessar Liturgia Completa](https://liturgia.cancaonova.com/)\n**Juros** caem."
	page := string(RenderBriefing(time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), []Section{{Title: "Liturgia", Body: body}}, RenderOptions{}))
	for _, want := range []string{
		"<h3>📜 <strong>1ª Leitura (Is 40,25-31)</strong></h3>",
		"Santo. <sup>26</sup>Levantai os olhos. <sup>27</sup>Então", "; <sup>29</sup>ele dá coragem às 10h",
		"<em>Bendize, ó minha alma</em>", "<em>Pois ele te perdoa</em>",
		`href="https://liturgia.cancaonova.com/" rel="noopener noreferrer" target="_blank">Acessar Liturgia Completa ↗</a>`,
		"<strong>Juros</strong> caem.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("faltou %s", want)
		}
	}
	if strings.Contains(page, "_–") || strings.Contains(page, "perdoa_") || strings.Contains(page, "](") || strings.Contains(page, "**") {
		t.Fatal("marcação crua na página")
	}
	long := strings.Repeat("Frase de teste com algumas palavras para alongar o texto. ", 20)
	if got := len(paragraphs(long)); got < 3 {
		t.Fatalf("leitura longa não foi dividida: %d parágrafos", got)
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
