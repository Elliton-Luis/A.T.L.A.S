package server

// Tool registry wiring: every adapter group is registered here once.
import (
	"context"
	"errors"
	"strconv"
	"strings"

	"atlas/pkg/nlu"
	"atlas/pkg/tools"
)

// toolset builds the registry once. Lazy so tests that assemble a Server by
// hand get the same tools as New.
func (s *Server) toolset() *tools.Registry {
	s.toolsOnce.Do(func() {
		registry := tools.NewRegistry()
		groups := [][]tools.Tool{
			tools.Queries(s.cfg.Location),
			s.briefingTools(),
			s.agendaTools(),
			s.financeTools(),
			s.knowledgeTools(),
			s.mailTools(),
			s.systemTools(),
			s.ebookTools(),
		}
		for _, group := range groups {
			for _, tool := range group {
				registry.Add(tool)
			}
		}
		s.tools = registry
	})
	return s.tools
}

// toolInput maps an AI intent to a tool input.
// Code and long text may come in conteudo instead of termo.
func toolInput(intent *nlu.IntentResult) tools.Input {
	term := intent.Termo
	if strings.TrimSpace(term) == "" {
		term = intent.Conteudo
	}
	return tools.Input{Term: term, URL: intent.URL, Date: intent.Data, ID: intent.ID}
}

// asResult adapts chat-style helpers that report failure as a "⚠️" reply.
func asResult(text string) (string, error) {
	if strings.HasPrefix(text, "⚠️") {
		return "", errors.New(text)
	}
	return text, nil
}

// reply wraps a chat-style helper as a tool function.
func reply(f func(ctx context.Context, in tools.Input) string) func(context.Context, tools.Input) (string, error) {
	return func(ctx context.Context, in tools.Input) (string, error) { return asResult(f(ctx, in)) }
}

// recordID is the AI's ID or a numeric argument ("/ideia 5").
func recordID(in tools.Input) int64 {
	if in.ID > 0 {
		return in.ID
	}
	id, _ := strconv.ParseInt(strings.TrimSpace(in.Term), 10, 64)
	return id
}
