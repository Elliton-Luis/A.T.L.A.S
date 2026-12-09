package server

// Reading tools: e-mail (read-only) and web pages.
import (
	"context"
	"errors"
	"fmt"
	"log"

	"atlas/pkg/tools"
	"atlas/pkg/web"
)

func (s *Server) mailTools() []tools.Tool {
	return []tools.Tool{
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
			Name: "resumir_link", Failure: "%v",
			Run: s.summarizeLink,
		},
	}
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
	summary, err := s.nluClient.DeepAnalyze(ctx, fmt.Sprintf("Resuma este artigo/página em tópicos executivos diretos e concisos (máx 3 parágrafos):\n\n%s", pageText), nil)
	if err != nil || summary == nil || summary.Text == "" {
		return fmt.Sprintf("📄 *Conteúdo da Página:*\n\n%s", pageText), nil
	}
	s.recordTokens(ctx, summary)
	return fmt.Sprintf("📄 *Resumo Executivo do Link:*\n\n%s\n\n🔗 *Fonte:* %s", summary.Text, link), nil
}
