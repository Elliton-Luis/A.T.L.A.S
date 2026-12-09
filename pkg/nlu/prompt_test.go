package nlu

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"atlas/pkg/capabilities"
	"atlas/pkg/database"
)

func capturePrompt(t *testing.T, text string, events []database.Evento, extra ...IntentContext) string {
	t.Helper()
	client := NewClient("test", "", "", 450, 350, 500)
	client.SetCapabilitySource(func() capabilities.Runtime {
		return capabilities.Runtime{AI: true, Email: true, Telegram: true, ScheduledChat: true}
	})
	var system string
	client.httpClient.Transport = catalogTransport(func(r *http.Request) (*http.Response, error) {
		var request ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		system = request.Messages[0].Content
		return providerResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"tipo\":\"conversa\"}"}}]}`), nil
	})
	if _, err := client.ParseIntent(context.Background(), text, "2026-12-08 12:00:00", nil, nil, nil, events, extra...); err != nil {
		t.Fatal(err)
	}
	return system
}

// The monolithic prompt alone exceeded the provider limit (HTTP 413).
func TestIntentPromptStaysSmallAndKnowsEveryAction(t *testing.T) {
	prompt := capturePrompt(t, "Adicione um lembrete, meio dia e vinte, almoçar com o gago", nil)
	if size := len([]rune(prompt)); size > 7000 {
		t.Fatalf("prompt de lembrete com %d caracteres", size)
	}
	if !strings.Contains(prompt, `"tipo":"lembrete_diario"`) {
		t.Fatal("regras de lembrete ausentes")
	}
	for _, action := range []string{"ideia", "adicionar_ideia", "lembrar_fato", "esquecer_fato", "evento", "listar_agenda", "listar_agenda_hoje", "ver_calendario", "ver_dia", "alterar_evento", "apagar_evento", "concluir_evento", "limpar_agenda", "objetivo", "atualizar_meta", "listar_metas", "lembrete_diario", "listar_lembretes", "alterar_rotina", "toggle_rotina", "apagar_rotina", "pausar_envio", "limpar_lembretes", "limpar_tudo", "acao_programada", "listar_automacoes", "limpar_automacoes", "sequencia", "briefing", "configurar_briefing", "adicionar_briefing", "remover_briefing", "alterar_briefing", "ver_briefing", "anotar_tarefas", "concluir_tarefa", "listar_tarefas", "planejar_dia", "cadastrar_conta", "listar_contas", "pagar_conta", "apagar_conta", "registrar_gastos", "total_gastos", "definir_salario", "simular_compra", "ler_emails", "resumir_emails", "resumir", "resumir_link", "liturgia", "liturgia_das_horas", "santo_do_dia", "versiculo_biblico", "noticias", "ver_perfil", "exportar_pdf", "executar_codigo", "executar_terminal", "rastrear_site", "deliberar", "abrir_painel", "ver_tokens", "listar_ideias", "ver_ideia", "fazer_backup", "ajuda_setor", "ver_capacidades", "orientar_reset_banco", "saudacao", "conversa", "pesquisa"} {
		if !strings.Contains(prompt, action) {
			t.Errorf("índice sem %s", action)
		}
	}
}

func TestIntentPromptSendsContextOnlyWhenRelevant(t *testing.T) {
	events := []database.Evento{{ID: 7, Descricao: "Aula de Go", Frequencia: "diario", HorarioOficial: "2026-12-08 19:00:00", Status: "pendente"}}
	extra := IntentContext{Tasks: []database.DailyTask{{ID: 3, Description: "Treinar"}}}
	reminder := capturePrompt(t, "crie um lembrete às 15h de ligar pro banco", events, extra)
	if strings.Contains(reminder, "COMPROMISSOS ATIVOS") || strings.Contains(reminder, "CHECKLIST DO DIA") {
		t.Fatal("lembrete recebeu contexto de agenda ou checklist")
	}
	agenda := capturePrompt(t, "mude a aula de sexta para 8h30", events, extra)
	if !strings.Contains(agenda, "COMPROMISSOS ATIVOS") || !strings.Contains(agenda, "alterar_evento") {
		t.Fatal("alteração de agenda sem compromissos reais")
	}
	tasks := capturePrompt(t, "fiz o treino", events, extra)
	if !strings.Contains(tasks, "CHECKLIST DO DIA") || !strings.Contains(tasks, "Treinar") {
		t.Fatal("conclusão de tarefa sem checklist")
	}
	chat := capturePrompt(t, "oi, tudo bem? me conta uma curiosidade", events, extra)
	if strings.Contains(chat, "GASTOS REALIZADOS") || !strings.Contains(chat, "CATÁLOGO DO APLICATIVO") {
		t.Fatal("conversa livre com módulo errado ou sem catálogo")
	}
}

// Command synonyms select modules even without the keyword stems.
func TestIntentModulesFollowCommandSynonyms(t *testing.T) {
	cases := map[string]string{
		"bota um alarme às 7h pra reunião": "lembrete",
		"quero um alerta pras 15h":         "lembrete",
		"mostre meus afazeres":             "checklist",
		"quanto devo de fatura":            "financas",
		"anota um insight":                 "ideia",
	}
	for text, module := range cases {
		if !detectIntentModules(text, nil)[module] {
			t.Errorf("%q não selecionou %s", text, module)
		}
	}
	if modules := detectIntentModules("oi, tudo bem? me conta uma curiosidade", nil); len(modules) != 0 {
		t.Errorf("conversa livre selecionou %v", modules)
	}
}
