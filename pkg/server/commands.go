package server

// Slash commands. Registered tools answer their own commands; this table
// holds the rest: flows with several steps, help and command-only syntax.
import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"atlas/pkg/finance"
	"atlas/pkg/nlu"
	"atlas/pkg/tools"
)

// command handles one slash command. It returns the reply to send and keep
// in history; an empty reply means the handler already answered.
type command func(ctx context.Context, chatID int64, name, argument string) string

func (s *Server) commands() map[string]command {
	table := map[string]command{
		"/oi": func(ctx context.Context, _ int64, _, _ string) string {
			return s.executeAppAction(ctx, &nlu.IntentResult{Acao: "saudacao"})
		},
		"/pausar_envio": func(ctx context.Context, _ int64, _, argument string) string {
			intent := &nlu.IntentResult{Acao: "pausar_envio"}
			if fields := strings.Fields(argument); len(fields) > 1 {
				intent.Categoria, intent.Termo = fields[0], strings.Join(fields[1:], " ")
			}
			return s.executeAppAction(ctx, intent)
		},
		"/gastos": func(ctx context.Context, _ int64, _, argument string) string { return s.expensesTotal(ctx, argument) },
		"/salario": func(ctx context.Context, _ int64, _, argument string) string {
			if argument != "" {
				return s.setSalary(ctx, argument)
			}
			if value, ok := s.savedSalary(ctx); ok {
				return "Salário mensal salvo: " + finance.Money(value)
			}
			return "Informe seu salário mensal, por exemplo: /salario 5000"
		},
		"/conta": s.billCommand,
		"/meta": func(ctx context.Context, _ int64, _, argument string) string {
			if argument == "" {
				return "Uso: `/meta ler a liturgia todo dia` (diária, a cada 3h), `/meta ler a liturgia todo dia a cada 2 horas` ou `/meta entregar relatório até 20/12`."
			}
			request, ok := parseGoalRequest("/meta "+argument, time.Now().In(s.cfg.Location))
			if !ok {
				return "Não entendi a meta. Exemplo: `/meta ler a liturgia todo dia`."
			}
			return s.createGoal(ctx, request)
		},
		"/compromisso": func(ctx context.Context, _ int64, _, argument string) string { return s.eventCommand(ctx, argument) },
		"/capacidades": func(_ context.Context, _ int64, _, argument string) string { return s.describeCapabilities(argument) },
		"/briefing":    func(ctx context.Context, _ int64, _, argument string) string { return s.briefingCommand(ctx, argument) },
		"/horas":       s.hoursCommand,
		"/pesquisa":    s.researchCommand,
		"/review":      s.reviewCommand,
		"/email":       s.emailCommand,
		"/hud":         s.panelCommand,
		"/resumo": func(ctx context.Context, _ int64, _, argument string) string {
			if action, _ := routineAction(argument); action == "ler_emails" {
				text, err := s.emailResult(ctx, argument, true)
				if err != nil {
					return fmt.Sprintf("⚠️ Falha ao consultar e resumir e-mails: %v", err)
				}
				return text
			}
			return s.summarize(ctx, argument)
		},
		"/esquecer": func(ctx context.Context, _ int64, _, argument string) string {
			fields := strings.Fields(argument)
			if len(fields) == 0 {
				return "Uso: `/esquecer <chave>` (ex: `/esquecer profissao`)"
			}
			_ = s.db.DeleteUserMemory(ctx, fields[0])
			return fmt.Sprintf("🧠 Informação sobre *'%s'* removida da memória permanente.", fields[0])
		},
		"/rotinas": func(ctx context.Context, _ int64, _, _ string) string {
			return "Envios programados (nome antigo: rotinas).\n\n" + s.scheduledList(ctx, "")
		},
		"/lembrete": func(ctx context.Context, _ int64, name, argument string) string {
			return s.scheduledCommand(ctx, strings.TrimPrefix(name, "/"), argument)
		},
		"/limpar_lembretes": func(ctx context.Context, chatID int64, name, _ string) string {
			kind := "lembrete"
			if name == "/limpar_automacoes" {
				kind = "automacao"
			}
			return s.requestClearScheduled(ctx, chatID, kind)
		},
		"/simular_compra": func(ctx context.Context, chatID int64, _, argument string) string {
			return s.purchaseCommand(ctx, chatID, argument)
		},
		"/pdf": func(ctx context.Context, chatID int64, _, argument string) string {
			return s.pdfCommand(ctx, chatID, argument)
		},
		"/planejar": func(ctx context.Context, chatID int64, _, argument string) string {
			return s.planningCommand(ctx, chatID, argument)
		},
		"/tarefas": func(ctx context.Context, _ int64, name, argument string) string {
			return s.taskCommand(ctx, name, argument)
		},
		"/ajuda":     func(_ context.Context, _ int64, _, argument string) string { return sectorHelp(argument) },
		"/organizar": func(_ context.Context, _ int64, name, _ string) string { return sectorHelp(name) },
	}
	// Guidance for ambiguous or retired commands: nothing is changed.
	for name, text := range map[string]string{
		"/apagar":         "Indique o tipo: /lembrete <ID> excluir ou /automacao <ID> excluir. Para compromissos, diga o nome/dia ou ID de /agenda. Nenhum item foi excluído.",
		"/limpar":         "Escolha /limpar_agenda, /limpar_lembretes ou /limpar_automacoes. Nenhuma categoria foi alterada.",
		"/limpar_rotinas": "Escolha /limpar_lembretes ou /limpar_automacoes. Nenhuma categoria foi alterada.",
		"/rotina":         "Rotina é uma visão do dia: /dia. Para alterar um envio, use /lembrete <ID> horario HH:MM ou /automacao <ID> horario HH:MM. Nenhum cadastro foi alterado.",
	} {
		text := text
		table[name] = func(context.Context, int64, string, string) string { return text }
	}
	for alias, name := range map[string]string{
		"/automacao": "/lembrete", "/limpar_automacoes": "/limpar_lembretes",
		"/capabilities": "/capacidades", "/recursos": "/capacidades",
		"/comprar": "/simular_compra", "/exportar_pdf": "/pdf",
		"/planejar_dia": "/planejar", "/plano": "/planejar",
		"/checklist": "/tarefas", "/metas_hoje": "/tarefas", "/tarefa": "/tarefas", "/feito": "/tarefas",
		"/start": "/ajuda", "/help": "/ajuda", "/menu": "/ajuda", "/comandos": "/ajuda",
		"/proatividade": "/organizar", "/correio": "/organizar", "/fe": "/organizar", "/conhecimento": "/organizar",
		"/ferramentas": "/organizar", "/financas": "/organizar", "/sistema": "/organizar",
		"/liturgiadashoras": "/horas", "/emails": "/email", "/painel": "/hud",
		"/resumir": "/resumo", "/sintese": "/resumo", "/remover": "/apagar", "/del": "/apagar",
	} {
		table[alias] = table[name]
	}
	return table
}

func (s *Server) handleCommand(ctx context.Context, chatID int64, cmdText string) {
	name, argument, _ := strings.Cut(strings.TrimSpace(cmdText), " ")
	name = strings.ToLower(name)
	argument = strings.TrimSpace(argument)

	if tool, ok := s.toolset().Command(name); ok {
		s.runToolCommand(ctx, chatID, tool, argument)
		return
	}
	handler, ok := s.commands()[name]
	if !ok {
		_ = s.tg.SendMessage(ctx, chatID, "Comando não reconhecido. Digite `/ajuda` para ver as opções.")
		return
	}
	if text := handler(ctx, chatID, name, argument); text != "" {
		s.reply(ctx, chatID, text)
	}
}

func (s *Server) runToolCommand(ctx context.Context, chatID int64, tool *tools.Tool, argument string) {
	if argument == "" && tool.Usage != "" {
		_ = s.tg.SendMessage(ctx, chatID, tool.Usage)
		return
	}
	if notice := tool.NoticeFor(argument); notice != "" {
		_ = s.tg.SendMessage(ctx, chatID, notice)
	}
	if tool.Typing {
		_ = s.tg.SendChatAction(ctx, chatID, "typing")
	}
	text, _ := s.toolset().Reply(ctx, tool.Name, tool.CommandInput(argument))
	s.reply(ctx, chatID, text)
}

var (
	billDay   = regexp.MustCompile(`(?i)(?:dia\s+|vence\s+|todo\s+dia\s+)(\d{1,2})`)
	billValue = regexp.MustCompile(`(?i)(?:r\$\s*|valor\s*)?(\d+(?:[.,]\d{2})?)`)
)

// billCommand parses "/conta Netflix dia 10 55.90".
func (s *Server) billCommand(ctx context.Context, _ int64, _, argument string) string {
	if argument == "" {
		return "⚠️ Uso: `/conta <nome> dia <dia> [valor]`\nEx: `/conta Netflix dia 10 55.90` ou `/conta Cartão Nubank dia 15`"
	}
	description, day, value := argument, 10, 0.0
	if m := billDay.FindStringSubmatch(argument); len(m) >= 2 {
		if d, err := strconv.Atoi(m[1]); err == nil && d >= 1 && d <= 31 {
			day = d
		}
		description = strings.TrimSpace(billDay.ReplaceAllString(description, ""))
	}
	if m := billValue.FindStringSubmatch(description); len(m) >= 2 {
		if v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64); err == nil {
			value = v
			description = strings.TrimSpace(billValue.ReplaceAllString(description, ""))
		}
	}
	if description == "" {
		description = "Conta Mensal"
	}
	return s.createBill(ctx, description, day, value, "outros")
}

func (s *Server) researchCommand(ctx context.Context, chatID int64, _, topic string) string {
	if topic == "" {
		return "⚠️ Uso correto: `/pesquisa <tema ou pergunta>`"
	}
	_ = s.tg.SendMessage(ctx, chatID, fmt.Sprintf("🔬 *Pesquisa e síntese aprofundada*\n\nTema: *%s*...", topic))
	res, err := s.nluClient.ResearchAnalyze(ctx, topic, nil)
	if err != nil {
		log.Printf("[Erro Comando /pesquisa] %v\n", err)
		return "⚠️ Falha ao executar pesquisa aprofundada."
	}
	s.recordTokens(ctx, res)
	return nlu.SanitizeHumanResponse(res.Text)
}

func (s *Server) reviewCommand(ctx context.Context, chatID int64, _, _ string) string {
	today := s.today()
	events, _ := s.db.GetEventsForDay(ctx, today)
	goals, _ := s.db.GetActiveGoals(ctx, 5)
	_ = s.tg.SendMessage(ctx, chatID, "🌙 *Compilando sua Auditoria do Dia...*")
	review, err := s.nluClient.GenerateReview(ctx, today, events, goals)
	if err != nil || review == "" {
		review = "O dia está encerrando. Suas tarefas foram cumpridas ou houve procrastinação hoje?"
	}
	return "🌙 *ATLAS — Fechamento do Dia*\n\n" + review
}

func (s *Server) emailCommand(ctx context.Context, chatID int64, _, query string) string {
	if !s.emailReader.IsConfigured() {
		return "📬 *Configuração de E-mail (Somente Leitura)*\n\nPara o ATLAS monitorar seus e-mails e destacar assuntos importantes, adicione no seu arquivo `.env`:\n\n```env\nIMAP_HOST=imap.gmail.com\nIMAP_PORT=993\nIMAP_USER=seu_email@gmail.com\nIMAP_PASS=sua_senha_de_app\n```\n\n*(Dica Gmail: gere uma Senha de App em: Gerenciar Conta Google ➔ Segurança ➔ Senhas de App)*"
	}
	_ = s.tg.SendMessage(ctx, chatID, "📬 *Acessando sua caixa de entrada (modo seguro somente-leitura)...*")
	text, err := s.readEmails(ctx, query)
	if err != nil {
		log.Printf("[Erro Email] %v\n", err)
		return fmt.Sprintf("⚠️ Falha ao ler e-mails: %v", err)
	}
	return text
}

// panelCommand opens the HUD as a Telegram Web App, or sends the link.
func (s *Server) panelCommand(ctx context.Context, chatID int64, _, _ string) string {
	hudURL := fmt.Sprintf("%s/hud?token=%s", s.getPublicURL(), s.cfg.CalendarToken)
	msg := "⚡ *ATLAS — Painel Visual (HUD)*\n\nToque no botão abaixo ou acesse pelo link direto:\n" + hudURL
	if err := s.tg.SendMessageWithWebApp(ctx, chatID, msg, "⚡ Abrir Painel HUD", hudURL); err != nil {
		log.Printf("[HUD] Botão WebApp falhou: %v. Enviando link direto.\n", err)
		_ = s.tg.SendMessage(ctx, chatID, "⚡ *ATLAS — Painel Visual (HUD)*\n\nAcesse seu painel pelo link:\n"+hudURL)
	}
	return ""
}

// hoursCommand prays an hour on demand or turns the daily sends on/off.
func (s *Server) hoursCommand(ctx context.Context, chatID int64, _, argument string) string {
	switch strings.ToLower(strings.Fields(argument + " _")[0]) {
	case "ativar", "ligar", "on", "enable":
		return s.enableLiturgyHours(ctx)
	case "desativar", "desligar", "off", "disable":
		routines, _ := s.db.GetAllRoutines(ctx)
		for _, r := range routines {
			if strings.Contains(r.Nome, "Liturgia das Horas") {
				_ = s.db.DeleteRoutine(ctx, r.ID)
			}
		}
		return "🔕 *Liturgia das Horas Desativada.*\n\nO envio automático foi suspenso. Você ainda pode rezar sob demanda digitando:\n👉 `/horas` (hora atual)\n👉 `/horas laudes`\n👉 `/horas vesperas`\n👉 `/horas completas`"
	case "status":
		routines, _ := s.db.GetAllRoutines(ctx)
		var active []string
		for _, r := range routines {
			if strings.Contains(r.Nome, "Liturgia das Horas") && r.Ativo == 1 {
				active = append(active, fmt.Sprintf("• *%s* às %s", r.Nome, r.Horario))
			}
		}
		if len(active) == 0 {
			return "🔕 *Liturgia das Horas: DESATIVADA 🔴*\n\nO envio automático está desligado.\n\n_Para ativar o envio diário (06h, 18h e 21h30): /horas ativar_"
		}
		return "🔔 *Liturgia das Horas: ATIVADA 🟢*\n\nHorários diários programados:\n" + strings.Join(active, "\n") + "\n\n_Para desligar: /horas desativar_"
	}
	_ = s.tg.SendChatAction(ctx, chatID, "typing")
	text, _ := s.toolset().Reply(ctx, "liturgia_das_horas", tools.Input{Term: argument})
	return text
}

// enableLiturgyHours creates (or reactivates) Lauds, Vespers and Compline.
func (s *Server) enableLiturgyHours(ctx context.Context) string {
	hours := []struct{ name, key, clock string }{
		{"Laudes", "Laudes", "06:00"},
		{"Vésperas", "speras", "18:00"},
		{"Completas", "Completas", "21:30"},
	}
	present := map[string]bool{}
	routines, _ := s.db.GetAllRoutines(ctx)
	for _, r := range routines {
		if !strings.Contains(r.Nome, "Liturgia das Horas") {
			continue
		}
		for _, hour := range hours {
			if strings.Contains(r.Nome, hour.key) {
				present[hour.name] = true
			}
		}
		if r.Ativo == 0 {
			_, _ = s.db.ToggleRoutine(ctx, r.ID)
		}
	}
	for _, hour := range hours {
		if !present[hour.name] {
			prompt := "Liturgia das Horas — " + hour.name
			_, _ = s.db.InsertRoutine(ctx, "Liturgia das Horas ("+hour.name+")", hour.clock, "custom", &prompt)
		}
	}
	return "🔔 *Liturgia das Horas Ativada!*\n\nVocê receberá diariamente as orações nos momentos canônicos:\n• 🌅 *06:00* — Laudes (Oração da Manhã)\n• 🌇 *18:00* — Vésperas (Oração da Tarde)\n• 🌙 *21:30* — Completas (Oração da Noite)\n\n_Para desativar a qualquer momento: /horas desativar_"
}
