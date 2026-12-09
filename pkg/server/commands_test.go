package server

import (
	"testing"
	"time"

	"atlas/pkg/config"
)

// Every slash command that existed before the command table must still be
// answered, either by a registered tool or by the table.
func TestEveryLegacyCommandIsStillRecognized(t *testing.T) {
	s := &Server{cfg: &config.Config{Location: time.UTC}}
	table := s.commands()
	for _, name := range []string{"$", "/agenda", "/ajuda", "/apagar", "/apagar_conta", "/automacao", "/automacoes", "/backup", "/biblia", "/bitcoin", "/briefing", "/calendario", "/capabilities", "/capacidades", "/checklist", "/comandos", "/comprar", "/compromisso", "/conhecimento", "/conselho", "/conta", "/contas", "/correio", "/crawl", "/del", "/delete_tudo", "/deliberar", "/dia", "/dolar", "/email", "/emails", "/esquecer", "/exportar_pdf", "/fe", "/feito", "/ferramentas", "/financas", "/gastos", "/help", "/hoje", "/horas", "/hud", "/ibovespa", "/ideia", "/ideias", "/lembrete", "/lembretes", "/limpar", "/limpar_agenda", "/limpar_agenda_envios", "/limpar_automacoes", "/limpar_eventos", "/limpar_lembretes", "/limpar_rotinas", "/limpar_tudo", "/liturgia", "/liturgiadashoras", "/memoria", "/menu", "/mercado", "/mes", "/metas", "/metas_hoje", "/noticias", "/oi", "/organizar", "/pagar", "/painel", "/palavra", "/pausar_envio", "/pdf", "/perfil", "/pesquisa", "/planejar", "/planejar_dia", "/plano", "/proatividade", "/py", "/python", "/rastrear", "/recursos", "/remover", "/reset_agenda", "/resumir", "/resumo", "/review", "/rotina", "/rotinas", "/salario", "/santo", "/simular_compra", "/sintese", "/sistema", "/sonar", "/start", "/swarm", "/tarefa", "/tarefas", "/tokens", "/versiculo"} {
		if _, ok := s.toolset().Command(name); ok {
			continue
		}
		if _, ok := table[name]; !ok {
			t.Errorf("comando %s deixou de ser reconhecido", name)
		}
	}
}

func TestCommandsAndToolsDoNotOverlap(t *testing.T) {
	s := &Server{cfg: &config.Config{Location: time.UTC}}
	for name := range s.commands() {
		if tool, ok := s.toolset().Command(name); ok {
			t.Errorf("%s está na tabela e na ferramenta %s: a tabela nunca seria usada", name, tool.Name)
		}
	}
}
