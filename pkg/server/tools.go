package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"atlas/pkg/database"
	"atlas/pkg/nlu"
	"atlas/pkg/tools"
	"atlas/pkg/web"
)

// toolset builds the registry once. Lazy so tests that assemble a Server by
// hand get the same tools as New.
func (s *Server) toolset() *tools.Registry {
	s.toolsOnce.Do(func() {
		registry := tools.NewRegistry()
		for _, tool := range tools.Queries(s.cfg.Location) {
			registry.Add(tool)
		}
		for _, tool := range s.localTools() {
			registry.Add(tool)
		}
		s.tools = registry
	})
	return s.tools
}

// asResult adapts chat-style helpers that report failure as a "⚠️" reply.
func asResult(text string) (string, error) {
	if strings.HasPrefix(text, "⚠️") {
		return "", errors.New(text)
	}
	return text, nil
}

// localTools are adapters over the assistant's own data and services.
func (s *Server) localTools() []tools.Tool {
	return []tools.Tool{
		{
			Name: "briefing", Routine: "Briefing matinal", Query: true,
			Failure: "⚠️ Não foi possível consultar os dados do briefing.",
			Run: func(ctx context.Context, _ tools.Input) (string, error) {
				return s.engine.BriefingMessage(ctx, s.today())
			},
		},
		{
			Name: "agenda_completa", Title: "Agenda, checklist, envios, metas e contas",
			Failure: "⚠️ Não foi possível consultar o dia.",
			Run: func(ctx context.Context, _ tools.Input) (string, error) {
				return s.engine.BuildDefaultBriefing(ctx, s.today())
			},
		},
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
			Run: func(ctx context.Context, in tools.Input) (string, error) { return asResult(s.agendaView(ctx, in.Date)) },
		},
		{
			Name: "listar_agenda_hoje", Commands: []string{"/hoje"}, Failure: "%v",
			Run: func(ctx context.Context, _ tools.Input) (string, error) {
				return asResult(s.agendaView(ctx, s.today()))
			},
		},
		{
			Name: "listar_lembretes", Commands: []string{"/lembretes"}, Title: "Lembretes", Query: true, Failure: "%v",
			Run: func(ctx context.Context, _ tools.Input) (string, error) {
				return asResult(s.scheduledList(ctx, "lembrete"))
			},
		},
		{
			Name: "listar_automacoes", Commands: []string{"/automacoes"}, Title: "Automações", Failure: "%v",
			Run: func(ctx context.Context, _ tools.Input) (string, error) {
				return asResult(s.scheduledList(ctx, "automacao"))
			},
		},
		{
			Name: "listar_contas", Aliases: []string{"contas"}, Commands: []string{"/contas"}, Title: "Contas", Query: true, Failure: "%v",
			Run: func(ctx context.Context, _ tools.Input) (string, error) { return asResult(s.formatContasList(ctx)) },
		},
		{
			Name: "listar_tarefas", Title: "Checklist diário", Query: true, Failure: "%v",
			Run: func(ctx context.Context, in tools.Input) (string, error) {
				return asResult(s.taskAction(ctx, &nlu.IntentResult{Acao: "listar_tarefas", Data: in.Date}))
			},
		},
		{
			Name: "ver_perfil", Query: true,
			Run: func(ctx context.Context, _ tools.Input) (string, error) {
				mems, err := s.db.GetAllUserMemories(ctx)
				if err != nil || len(mems) == 0 {
					return "🧠 Minha memória permanente sobre você ainda está vazia.", nil
				}
				var out strings.Builder
				out.WriteString("🧠 *O Que o ATLAS Lembra Sobre Você:*\n\n")
				for _, m := range mems {
					fmt.Fprintf(&out, "• *%s:* %s\n", strings.Title(m.Chave), m.Valor)
				}
				return out.String(), nil
			},
		},
		{
			Name: "ler_emails", Aliases: []string{"emails"}, Routine: "Radar de emails", Query: true,
			Failure: "⚠️ Falha ao ler e-mails: %v",
			Run:     func(ctx context.Context, in tools.Input) (string, error) { return s.readEmails(ctx, in.Term) },
		},
		{
			Name: "resumir_emails", Title: "Resumo dos e-mails",
			Failure: "⚠️ Falha ao consultar e resumir e-mails: %v",
			Run:     func(ctx context.Context, in tools.Input) (string, error) { return s.emailResult(ctx, in.Term, true) },
		},
		{
			Name: "noticias_resumo", Title: "Notícias", Daily: true, Failure: "⚠️ %v",
			Run: func(ctx context.Context, in tools.Input) (string, error) { return s.briefingNews(ctx, in.Term) },
		},
		{
			Name: "resumir_link", Failure: "%v",
			Run: s.summarizeLink,
		},
		{
			Name: "pensamento", Title: "Meu pensamento",
			Run: func(_ context.Context, in tools.Input) (string, error) { return in.Term, nil },
		},
		{
			Name: "ideia", Title: "Pensamento registrado", Failure: "⚠️ Não foi possível consultar o pensamento registrado.",
			Run: s.ideaTool,
		},
	}
}

// ideaTool shows a recorded idea: the latest one, or the ID given in Term.
func (s *Server) ideaTool(ctx context.Context, in tools.Input) (string, error) {
	var idea *database.Ideia
	var err error
	if in.Term == "" {
		idea, err = s.db.GetLatestActiveIdeia(ctx)
	} else {
		var id int64
		if id, err = strconv.ParseInt(in.Term, 10, 64); err == nil {
			idea, err = s.db.GetIdeiaByID(ctx, id)
		}
	}
	if err != nil {
		return "", err
	}
	if idea == nil {
		return "Nenhum pensamento registrado ainda.", nil
	}
	return idea.Titulo + "\n" + idea.Conteudo, nil
}

// toolInput maps an AI intent to a tool input.
func toolInput(intent *nlu.IntentResult) tools.Input {
	return tools.Input{Term: intent.Termo, URL: intent.URL, Date: intent.Data}
}

// summarizeLink reads a page and returns an executive summary (or the page
// text itself when the AI is unavailable).
func (s *Server) summarizeLink(ctx context.Context, in tools.Input) (string, error) {
	link := in.URL
	if link == "" {
		link = in.Term
	}
	if link == "" {
		return "", errors.New("⚠️ Envie ou especifique o link (URL) que deseja resumir.")
	}
	pageText, err := web.FetchPageText(ctx, link, 2500)
	if err != nil {
		log.Printf("[Erro FetchPage] %v\n", err)
		return "", fmt.Errorf("⚠️ Não foi possível ler o link informado: %v", err)
	}
	summaryPrompt := fmt.Sprintf("Resuma este artigo/página em tópicos executivos diretos e concisos (máx 3 parágrafos):\n\n%s", pageText)
	summary, err := s.nluClient.DeepAnalyze(ctx, summaryPrompt, nil)
	if err != nil || summary == nil || summary.Text == "" {
		return fmt.Sprintf("📄 *Conteúdo da Página:*\n\n%s", pageText), nil
	}
	if summary.TotalTokens > 0 {
		_ = s.db.RecordTokenUsage(ctx, summary.Provider, summary.Model, summary.PromptTokens, summary.ComplTokens, summary.TotalTokens)
	}
	return fmt.Sprintf("📄 *Resumo Executivo do Link:*\n\n%s\n\n🔗 *Fonte:* %s", summary.Text, link), nil
}
