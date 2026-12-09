package server

// Briefing tools: the briefing itself and the items only it uses.
import (
	"context"

	"atlas/pkg/database"
	"atlas/pkg/tools"
)

func (s *Server) briefingTools() []tools.Tool {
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
			Name: "noticias_resumo", Title: "Notícias", Daily: true, Failure: "⚠️ %v",
			Run: func(ctx context.Context, in tools.Input) (string, error) { return s.briefingNews(ctx, in.Term) },
		},
		{
			Name: "pensamento", Title: "Meu pensamento",
			Run: func(_ context.Context, in tools.Input) (string, error) { return in.Term, nil },
		},
		{
			Name: "ideia", Title: "Pensamento registrado", Failure: "⚠️ Não foi possível consultar o pensamento registrado.",
			Run: s.briefingIdea,
		},
	}
}

// briefingIdea shows a recorded idea: the latest one, or the ID in Term.
func (s *Server) briefingIdea(ctx context.Context, in tools.Input) (string, error) {
	var idea *database.Ideia
	var err error
	if id := recordID(in); id > 0 {
		idea, err = s.db.GetIdeiaByID(ctx, id)
	} else {
		idea, err = s.db.GetLatestActiveIdeia(ctx)
	}
	if err != nil {
		return "", err
	}
	if idea == nil {
		return "Nenhum pensamento registrado ainda.", nil
	}
	return idea.Titulo + "\n" + idea.Conteudo, nil
}
