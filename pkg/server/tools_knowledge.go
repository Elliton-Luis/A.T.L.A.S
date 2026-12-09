package server

// Goals, ideas and permanent memory.
import (
	"context"
	"errors"
	"fmt"
	"strings"

	"atlas/pkg/database"
	"atlas/pkg/tools"
)

func (s *Server) knowledgeTools() []tools.Tool {
	return []tools.Tool{
		{
			Name: "listar_metas", Commands: []string{"/metas"}, Failure: "⚠️ Não foi possível consultar metas.",
			Run: s.goalList,
		},
		{
			Name: "listar_ideias", Commands: []string{"/ideias"}, Failure: "⚠️ Não foi possível consultar ideias.",
			Run: s.ideaList,
		},
		{
			Name: "ver_ideia", Commands: []string{"/ideia"}, Failure: "⚠️ Ideia não encontrada. Digite `/ideias` para ver a lista.",
			Run: s.ideaDetail,
		},
		{
			Name: "ver_perfil", Commands: []string{"/perfil", "/memoria"}, Query: true,
			Run: s.memoryList,
		},
	}
}

func (s *Server) goalList(ctx context.Context, _ tools.Input) (string, error) {
	goals, err := s.db.GetActiveGoals(ctx, 10)
	if err != nil {
		return "", err
	}
	if len(goals) == 0 {
		return "🎯 Nenhuma meta ativa cadastrada.", nil
	}
	var out strings.Builder
	out.WriteString("🎯 *Metas e Objetivos Ativos:*\n\n")
	for _, g := range goals {
		deadline := "Sem prazo definido"
		if g.Prazo != nil && *g.Prazo != "" {
			deadline = *g.Prazo
		}
		fmt.Fprintf(&out, "• *%s*\n  ⏳ Prazo: %s | Progresso: %d%%\n\n", g.Titulo, deadline, g.ProgressoPct)
	}
	return out.String(), nil
}

func (s *Server) ideaList(ctx context.Context, _ tools.Input) (string, error) {
	ideas, err := s.db.GetRecentIdeas(ctx, 10)
	if err != nil {
		return "", err
	}
	if len(ideas) == 0 {
		return "💡 Nenhuma ideia registrada ainda. Basta me contar uma ideia no chat!", nil
	}
	var out strings.Builder
	out.WriteString("💡 *Suas Ideias e Projetos:*\n\n")
	for _, idea := range ideas {
		summary := idea.SumaExecutiva
		if summary == "" {
			summary = idea.Conteudo
		}
		if len(summary) > 120 {
			summary = summary[:117] + "..."
		}
		fmt.Fprintf(&out, "• *[%d]* *%s*\n  📋 %s\n  _Ver completa: `/ideia %d`_\n\n", idea.ID, idea.Titulo, summary, idea.ID)
	}
	return out.String(), nil
}

// ideaDetail shows one idea (ID from the AI or the command) or the latest.
func (s *Server) ideaDetail(ctx context.Context, in tools.Input) (string, error) {
	var idea *database.Ideia
	if id := recordID(in); id > 0 {
		idea, _ = s.db.GetIdeiaByID(ctx, id)
	} else {
		idea, _ = s.db.GetLatestActiveIdeia(ctx)
	}
	if idea == nil {
		return "", errors.New("ideia não encontrada")
	}
	summary := idea.SumaExecutiva
	if summary == "" {
		summary = idea.Conteudo
	}
	return fmt.Sprintf("💡 *Ideia #%d: %s*\nStatus: _%s_ | Atualizada: %s\n\n📋 *Suma Executiva da Ideia:*\n%s\n\n📝 *Histórico de Pensamentos Anotados:*\n%s\n\n⚔️ *Provocação Socrática:*\n_%s_",
		idea.ID, idea.Titulo, idea.Status, idea.AtualizadoEm, summary, idea.Conteudo, idea.QuestionamentoSocratico), nil
}

func (s *Server) memoryList(ctx context.Context, _ tools.Input) (string, error) {
	mems, err := s.db.GetAllUserMemories(ctx)
	if err != nil || len(mems) == 0 {
		return "🧠 Minha memória permanente sobre você ainda está vazia.\n\nBasta me contar algo no chat, por exemplo:\n👉 _\"Lembre-se que sou desenvolvedor\"_\n👉 _\"Guarde isto: acordo todo dia às 06:30\"_", nil
	}
	var out strings.Builder
	out.WriteString("🧠 *O Que o ATLAS Lembra Sobre Você (Memória Permanente):*\n\n")
	for _, m := range mems {
		fmt.Fprintf(&out, "• *%s:* %s\n", strings.Title(m.Chave), m.Valor)
	}
	out.WriteString("\n_Para apagar qualquer fato: `/esquecer <chave>`_")
	return out.String(), nil
}
