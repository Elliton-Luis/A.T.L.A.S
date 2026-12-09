package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	"atlas/pkg/catholic"
	"atlas/pkg/web"
)

// Queries are read-only adapters over external sources (liturgy, Bible,
// dictionary, markets, news). They need no database or chat state.
func Queries(loc *time.Location) []Tool {
	return []Tool{
		{
			Name: "liturgia", Commands: []string{"/liturgia"},
			Title: "Liturgia do dia", Routine: "Liturgia diária", Query: true, Daily: true, Typing: true,
			Failure: "⚠️ Não foi possível carregar a liturgia diária no momento.",
			Run:     func(ctx context.Context, _ Input) (string, error) { return web.FetchLiturgiaDiaria(ctx) },
		},
		{
			Name: "liturgia_das_horas", Aliases: []string{"horas"},
			Title: "Liturgia das Horas", Routine: "Liturgia das Horas", Query: true,
			Failure: "⚠️ Falha ao carregar a Liturgia das Horas: %v",
			Run: func(ctx context.Context, in Input) (string, error) {
				return catholic.FetchLiturgiaDasHoras(ctx, in.Term, loc)
			},
		},
		{
			Name: "santo_do_dia", Aliases: []string{"santo"}, Commands: []string{"/santo"},
			Title: "Santo do dia", Routine: "Santo do dia", Query: true, Daily: true, Typing: true,
			Failure: "⚠️ Não foi possível carregar as informações do Santo do Dia no momento.",
			Run:     func(ctx context.Context, _ Input) (string, error) { return catholic.FetchSantoDoDia(ctx) },
		},
		{
			Name: "versiculo_biblico", Aliases: []string{"versiculo", "biblia"}, Commands: []string{"/versiculo", "/biblia"},
			Title: "Versículo", Routine: "Versículo", Query: true, Daily: true, Typing: true,
			Failure: "⚠️ Erro ao consultar a Bíblia: %v",
			Run:     func(ctx context.Context, in Input) (string, error) { return catholic.FetchPassage(ctx, in.Term) },
		},
		{
			Name: "palavra_do_dia", Aliases: []string{"palavra"}, Commands: []string{"/palavra"},
			Title: "Palavra do dia", Routine: "Palavra do dia", Query: true, Daily: true, Typing: true,
			Heading: "📖 *Palavra do dia*\n",
			Failure: "⚠️ Não foi possível carregar a palavra do dia no momento.",
			Run:     func(ctx context.Context, _ Input) (string, error) { return web.FetchPalavraDoDia(ctx) },
		},
		{
			// cotacao_dolar: name used by briefings saved before bitcoin and Ibovespa.
			Name: "mercado", Aliases: []string{"cotacao_dolar", "dolar", "cotacao", "bitcoin", "ibovespa"},
			Commands: []string{"/mercado", "/dolar", "/bitcoin", "/ibovespa"},
			Title:    "Mercado", Routine: "Mercado (dólar, bitcoin e Ibovespa)", Query: true, Typing: true,
			Heading: "📈 *Mercado*\n",
			Failure: "⚠️ Não foi possível consultar as cotações no momento.",
			Run:     func(ctx context.Context, _ Input) (string, error) { return web.FetchMercado(ctx) },
		},
		{
			Name: "noticias", Commands: []string{"/noticias"},
			Routine: "Notícias", Query: true, Typing: true,
			Failure: "⚠️ %v",
			Run:     newsList,
		},
	}
}

// newsList answers a direct request: headlines about a topic with links.
func newsList(ctx context.Context, in Input) (string, error) {
	topic := strings.TrimSpace(in.Term)
	if topic == "" {
		topic = "brasil"
	}
	news, err := web.SearchNews(ctx, topic, 4)
	if err != nil || len(news) == 0 {
		return "", fmt.Errorf("Nenhuma notícia recente encontrada para '%s'.", topic)
	}
	var out strings.Builder
	fmt.Fprintf(&out, "📰 *Principais Notícias sobre '%s':*\n\n", topic)
	for _, item := range news {
		fmt.Fprintf(&out, "• *%s*\n  🔗 [Abrir Notícia](%s)\n\n", item.Title, item.Link)
	}
	return out.String(), nil
}
