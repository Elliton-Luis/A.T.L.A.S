package server

// AI actions that are not registered tools: writes that use several intent
// fields (bills, events, routines, goals) and conversational flows.
import (
	"context"
	"fmt"
	"strings"

	"atlas/pkg/database"
	"atlas/pkg/nlu"
)

func (s *Server) executeAppAction(ctx context.Context, intent *nlu.IntentResult) string {
	if reply, ok := s.toolset().Reply(ctx, intent.Acao, toolInput(intent)); ok {
		return reply
	}
	switch intent.Acao {
	case "saudacao":
		return "Olá! Como posso ajudar?"
	case "ajuda", "ajuda_setor":
		return sectorHelp(intent.Termo)
	case "ver_capacidades":
		return s.describeCapabilities(intent.Termo)
	case "orientar_reset_banco":
		return resetInstructions

	// Finances
	case "registrar_gastos":
		return s.recordExpenses(ctx, intent.Despesas)
	case "total_gastos":
		return s.expensesTotal(ctx, intent.Data)
	case "simular_compra", "definir_salario":
		return s.purchaseAction(ctx, s.cfg.TelegramChatID, intent)
	case "cadastrar_conta":
		return s.createBillFromIntent(ctx, intent)

	// Agenda and checklist
	case "alterar_evento":
		return s.alterEvents(ctx, intent, "")
	case "concluir_evento":
		return s.completeEvent(ctx, intent)
	case "apagar_evento":
		return s.deleteEvent(ctx, intent)
	case "planejar_dia":
		return s.startDayPlan(ctx, s.cfg.TelegramChatID, intent)
	case "exportar_pdf":
		return s.exportPDF(ctx, s.cfg.TelegramChatID, intent)
	case "anotar_tarefas", "concluir_tarefa":
		return s.taskAction(ctx, intent)
	case "atualizar_meta":
		return s.updateGoal(ctx, intent)

	// Reminders and automations
	case "pausar_envio":
		return s.pauseNamedSend(ctx, intent.Categoria, intent.Termo)
	case "alterar_rotina":
		if intent.Mensagem != "" && intent.Horario == "" {
			return s.manageScheduled(ctx, intent.Categoria, "mensagem", intent.ID, intent.Termo, intent.Mensagem)
		}
		if intent.Mensagem != "" {
			return "Qual campo deseja alterar primeiro, mensagem ou horário? Nenhuma alteração foi feita."
		}
		return s.manageScheduled(ctx, intent.Categoria, "horario", intent.ID, intent.Termo, intent.Horario)
	case "toggle_rotina":
		return s.manageScheduled(ctx, intent.Categoria, "toggle", intent.ID, intent.Termo, "")
	case "apagar_rotina":
		return s.manageScheduled(ctx, intent.Categoria, "excluir", intent.ID, intent.Termo, "")
	case "limpar_lembretes":
		return s.requestClearScheduled(ctx, s.cfg.TelegramChatID, "lembrete")
	case "limpar_automacoes":
		return s.requestClearScheduled(ctx, s.cfg.TelegramChatID, "automacao")

	// Briefing and summaries
	case "configurar_briefing", "adicionar_briefing", "remover_briefing", "alterar_briefing":
		return s.configureBriefing(ctx, intent)
	case "ver_briefing":
		return s.showBriefingConfig(ctx)
	case "resumir", "resumo":
		return s.summarize(ctx, intent.Termo)
	}
	return "⚠️ Ação não reconhecida. Nenhuma alteração foi realizada."
}

func (s *Server) createBillFromIntent(ctx context.Context, intent *nlu.IntentResult) string {
	description := intent.Termo
	if description == "" {
		description = intent.Descricao
	}
	day := intent.DiaVencimento
	if day <= 0 {
		day = 10
	}
	category := intent.Categoria
	if category == "" {
		category = "outros"
	}
	return s.createBill(ctx, description, day, intent.Valor, category)
}

func (s *Server) updateGoal(ctx context.Context, intent *nlu.IntentResult) string {
	// A daily goal is not "100% done" forever: it is done for today.
	if goal, _ := s.db.FindActiveGoal(ctx, intent.Termo); goal != nil && goal.Frequencia == database.GoalDaily && (intent.Progresso <= 0 || intent.Progresso >= 100) {
		return s.confirmGoal(ctx, goal)
	}
	if intent.Termo != "" {
		if id, title, err := s.db.FindGoalByTitle(ctx, intent.Termo); err == nil {
			progress := intent.Progresso
			if progress <= 0 {
				progress = 100
			}
			_ = s.db.UpdateGoalProgress(ctx, id, progress)
			return fmt.Sprintf("🎯 Meta *%s* atualizada para *%d%%* de progresso.", title, progress)
		}
	}
	return "⚠️ Não localizei a meta ativa para atualizar."
}

func (s *Server) completeEvent(ctx context.Context, intent *nlu.IntentResult) string {
	date, err := s.taskDate(intent.Data)
	if err != nil {
		return "⚠️ " + err.Error()
	}
	if intent.ID > 0 {
		if err := s.db.CompleteEvent(ctx, intent.ID, date); err != nil {
			return "⚠️ Não foi possível concluir esse compromisso."
		}
		return fmt.Sprintf("✅ Compromisso [%d] marcado como concluído.", intent.ID)
	}
	if intent.Termo != "" {
		if id, desc, err := s.db.FindEventoByDesc(ctx, intent.Termo); err == nil {
			if err := s.db.CompleteEvent(ctx, id, date); err != nil {
				return "⚠️ Não foi possível concluir esse compromisso."
			}
			return fmt.Sprintf("✅ Compromisso *%s* marcado como concluído com sucesso.", desc)
		}
	}
	return "⚠️ Não localizei o compromisso pendente para marcar como concluído."
}

// deleteEvent removes an event by ID, "the last one", or name; a recurring
// event loses every occurrence (AGENTS.md §3).
func (s *Server) deleteEvent(ctx context.Context, intent *nlu.IntentResult) string {
	if intent.ID > 0 {
		if err := s.db.DeleteEvento(ctx, intent.ID); err != nil {
			return "⚠️ Não foi possível excluir esse compromisso. Consulte /agenda."
		}
		return fmt.Sprintf("🗑️ Compromisso [%d] excluído da sua agenda.", intent.ID)
	}
	term := strings.ToLower(strings.TrimSpace(intent.Termo))
	switch term {
	case "":
		return "Qual compromisso deseja excluir? Indique o nome ou ID de /agenda."
	case "isso", "esse", "este", "ultimo", "o ultimo":
		latest, err := s.db.GetLatestPendingEvento(ctx)
		if err != nil || latest == nil {
			return "⚠️ Não encontrei nenhum compromisso recente pendente para excluir."
		}
		if err := s.db.DeleteEvento(ctx, latest.ID); err != nil {
			return "⚠️ Não foi possível excluir o compromisso."
		}
		return fmt.Sprintf("🗑️ Último compromisso agendado (*%s*) foi excluído.", latest.Descricao)
	}
	affected, desc, err := s.db.DeleteEventosByDesc(ctx, term)
	if err == nil && affected > 1 {
		return fmt.Sprintf("🗑️ Compromisso *%s* excluído da sua agenda (%d ocorrências removidas).", desc, affected)
	}
	if err == nil && affected == 1 {
		return fmt.Sprintf("🗑️ Compromisso *%s* excluído da sua agenda.", desc)
	}
	return fmt.Sprintf("⚠️ Não foi possível identificar uma única atividade para '%s'. Consulte /agenda e indique o ID. Lembretes e automações não foram alterados.", intent.Termo)
}
