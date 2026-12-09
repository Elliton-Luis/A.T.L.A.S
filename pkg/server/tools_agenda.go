package server

// Agenda, day view, reminders, automations and checklist tools.
import (
	"context"
	"fmt"
	"strings"

	"atlas/pkg/nlu"
	"atlas/pkg/tools"
)

func (s *Server) agendaTools() []tools.Tool {
	return []tools.Tool{
		{
			Name: "ver_dia", Commands: []string{"/dia"},
			Failure: "⚠️ Não foi possível consultar o dia.",
			Run: func(ctx context.Context, _ tools.Input) (string, error) {
				text, err := s.engine.BuildDefaultBriefing(ctx, s.today())
				return strings.Replace(text, "Briefing Matinal", "Visão do dia", 1), err
			},
		},
		{
			Name: "listar_agenda", Commands: []string{"/agenda"}, DateArg: true, Title: "Compromissos do dia", Query: true, Failure: "%v",
			Run: reply(func(ctx context.Context, in tools.Input) string { return s.agendaView(ctx, in.Date) }),
		},
		{
			Name: "listar_agenda_hoje", Commands: []string{"/hoje"}, Failure: "%v",
			Run: reply(func(ctx context.Context, _ tools.Input) string { return s.agendaView(ctx, s.today()) }),
		},
		{
			Name: "ver_calendario", Aliases: []string{"calendario", "ver_mes"}, Commands: []string{"/calendario", "/mes"}, Failure: "%v",
			Run: reply(func(ctx context.Context, _ tools.Input) string { return s.formatMonthlyCalendarView(ctx) }),
		},
		{
			Name: "listar_lembretes", Commands: []string{"/lembretes"}, Title: "Lembretes", Query: true, Failure: "%v",
			Run: reply(func(ctx context.Context, _ tools.Input) string { return s.scheduledList(ctx, "lembrete") }),
		},
		{
			Name: "listar_automacoes", Commands: []string{"/automacoes"}, Title: "Automações", Failure: "%v",
			Run: reply(func(ctx context.Context, _ tools.Input) string { return s.scheduledList(ctx, "automacao") }),
		},
		{
			Name: "listar_tarefas", Title: "Checklist diário", Query: true, Failure: "%v",
			Run: reply(func(ctx context.Context, in tools.Input) string {
				return s.taskAction(ctx, &nlu.IntentResult{Acao: "listar_tarefas", Data: in.Date})
			}),
		},
		{
			Name: "limpar_agenda", Commands: []string{"/limpar_agenda", "/limpar_eventos", "/reset_agenda"}, Failure: "%v",
			Run: reply(s.requestClearAgenda),
		},
		{
			Name: "limpar_tudo", Aliases: []string{"delete_tudo"}, Commands: []string{"/limpar_tudo", "/delete_tudo", "/limpar_agenda_envios"}, Failure: "%v",
			Run: reply(s.requestClearEverything),
		},
	}
}

// requestClearAgenda asks for confirmation before deleting every event.
func (s *Server) requestClearAgenda(ctx context.Context, _ tools.Input) string {
	count, _ := s.db.CountAllEventos(ctx)
	if count == 0 {
		return "📅 Sua agenda já está limpa. Não há nenhum compromisso registrado."
	}
	_ = s.db.SavePendingConfirmation(ctx, s.cfg.TelegramChatID, "limpar_agenda", 0, "")
	return fmt.Sprintf("⚠️ *Atenção:* Você tem certeza de que deseja *apagar todos os %d compromissos* da sua agenda?\n\nEsta ação é permanente e irreversível.\n\n👉 Responda com *Sim* para confirmar ou *Não* para cancelar.", count)
}

// requestClearEverything asks before deleting the agenda and every send.
func (s *Server) requestClearEverything(ctx context.Context, _ tools.Input) string {
	events, _ := s.db.CountAllEventos(ctx)
	routines, _ := s.db.CountAllRoutines(ctx)
	if events == 0 && routines == 0 {
		return "✨ O sistema já está completamente limpo. Não há compromissos nem lembretes registrados."
	}
	_ = s.db.SavePendingConfirmation(ctx, s.cfg.TelegramChatID, "limpar_tudo", 0, "")
	return fmt.Sprintf("Excluir a agenda (%d compromissos) e os envios programados (%d lembretes/automações)? Tarefas, planos, memória e finanças ficam preservados. Responda Sim ou Não.", events, routines)
}
