package server

// Ideas, goals and permanent memory: what the user wants ATLAS to keep.
import (
	"context"
	"fmt"
	"log"

	"atlas/pkg/database"
	"atlas/pkg/nlu"
)

func (s *Server) saveIdea(ctx context.Context, intent *nlu.IntentResult) string {
	summary := intent.SumaIdeia
	if summary == "" {
		summary = intent.Conteudo
	}
	id, err := s.db.InsertIdeia(ctx, intent.Titulo, intent.Conteudo, summary, intent.PerguntaSocratica)
	if err != nil {
		log.Printf("[Erro DB Ideia] %v\n", err)
		return "⚠️ Falha ao registrar ideia no banco."
	}
	return fmt.Sprintf("💡 *Ideia #%d Registrada com Sucesso!*\n📌 *Título:* %s\n\n📋 *Suma da Ideia:*\n%s\n\n⚔️ *Provocação Socrática:*\n%s\n\n_Para adicionar mais pontos a essa ideia, basta continuar falando ou digitar `/ideia %d`._",
		id, intent.Titulo, summary, intent.PerguntaSocratica, id)
}

// appendIdea adds a point to the given idea, or to the latest one.
func (s *Server) appendIdea(ctx context.Context, intent *nlu.IntentResult, latest *database.Ideia) string {
	target := intent.ID
	if target == 0 && latest != nil {
		target = latest.ID
	}
	if target == 0 {
		id, _ := s.db.InsertIdeia(ctx, "Pensamento em Desenvolvimento", intent.Conteudo, intent.SumaIdeia, intent.PerguntaSocratica)
		return fmt.Sprintf("💡 *Nova Ideia #%d Registrada!*\n📋 *Suma:*\n%s", id, intent.SumaIdeia)
	}
	_ = s.db.AppendToIdeia(ctx, target, intent.Conteudo, intent.SumaIdeia)
	return fmt.Sprintf("💡 *Ideia #%d Atualizada!*\n📌 *Novo ponto adicionado:* %s\n\n📋 *Suma Acumulada da Ideia:*\n%s\n\n⚔️ *Ponto de Atenção:*\n%s\n\n_Consulte a suma completa a qualquer momento com `/ideia %d`._",
		target, intent.Conteudo, intent.SumaIdeia, intent.PerguntaSocratica, target)
}

func (s *Server) saveGoal(ctx context.Context, intent *nlu.IntentResult) string {
	var deadline *string
	if intent.Prazo != "" {
		deadline = &intent.Prazo
	}
	if _, err := s.db.InsertObjetivo(ctx, intent.Titulo, deadline); err != nil {
		log.Printf("[Erro DB Objetivo] %v\n", err)
		return "⚠️ Falha ao registrar objetivo."
	}
	info := ""
	if deadline != nil {
		info = fmt.Sprintf(" (Prazo: %s)", *deadline)
	}
	return fmt.Sprintf("🎯 *Meta Registrada:* %s%s\n\nQual é o primeiro passo concreto hoje?", intent.Titulo, info)
}
