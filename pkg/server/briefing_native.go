package server

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"atlas/pkg/database"
	"atlas/pkg/nlu"
	"atlas/pkg/synonyms"
)

// Known unparameterized sources do not need an LLM just to select tools.
// Topic searches, quotations, exclusions and edits retain the richer NLU path.
func parseSimpleBriefing(text string) (*nlu.IntentResult, bool) {
	clean := synonyms.RemoveAccents(strings.ToLower(text))
	if !strings.Contains(clean, "briefing") && !strings.Contains(clean, "resumo matinal") {
		return nil, false
	}
	tokens := synonyms.TokenizeAndCanonicalize(clean)
	if synonyms.MatchCanonical(tokens, "semana") || strings.Contains(clean, "semanal") || strings.Contains(clean, "mensal") || strings.Contains(clean, "a cada ") {
		return nil, false
	}
	if synonyms.MatchCanonical(tokens, "apagar") || synonyms.MatchCanonical(tokens, "nao") {
		return nil, false
	}
	for _, complex := range []string{"versiculo", "biblia", "pensamento", "ideia", "email", "e-mail", "inbox", "clima", "previsao", "temperatura", "exceto", "menos ", "segunda", "terca", "quarta", "quinta", "sexta", "sabado", "domingo", "retire", "remova", "mude", "altere", "troque", "alterar", "remover", "liturgia das horas", "laudes", "vesperas", "completas"} {
		if strings.Contains(clean, complex) {
			return nil, false
		}
	}
	requested := false
	for _, word := range []string{"criar", "crie", "configure", "configurar", "quero", "mande", "mandar", "envie", "enviar", "adicionar", "adicione", "inclua", "incluir", "coloque", "deve conter", "deve ter", "queria", "gostaria", "tivesse", "tenha", "contenha"} {
		if strings.Contains(clean, word) {
			requested = true
			break
		}
	}
	if !requested {
		return nil, false
	}
	operation := "configurar_briefing"
	for _, word := range []string{"adicione", "adicionar", "inclua", "incluir", "acrescente"} {
		if strings.Contains(clean, word) {
			operation = "adicionar_briefing"
			break
		}
	}
	type candidate struct {
		action   string
		aliases  []string
		position int
		term     string
	}
	candidates := []candidate{
		{action: "liturgia", aliases: []string{"liturgia", "evangelho", "leituras do dia"}},
		{action: "santo_do_dia", aliases: []string{"santo do dia", "santo de hoje", "santo"}},
		{action: "mercado", aliases: []string{"dolar", "cotacao", "cambio", "bitcoin", "ibovespa", "bolsa de valores", "mercado de acoes"}},
		{action: "palavra_do_dia", aliases: []string{"palavra do dia", "palavra de hoje", "palavra diaria", "vocabulario"}},
		{action: "agenda_completa", aliases: []string{"tudo o que eu tenho que fazer", "tudo que eu tenho que fazer", "tudo o que tenho que fazer", "tudo que tenho que fazer", "tudo o que vou fazer", "tudo que vou fazer", "tudo do meu dia"}},
		{action: "listar_agenda", aliases: []string{"compromissos", "agenda"}},
		{action: "listar_tarefas", aliases: []string{"tarefas", "checklist", "metas diarias"}},
		{action: "listar_contas", aliases: []string{"contas", "faturas", "vencimentos"}},
		{action: "listar_lembretes", aliases: []string{"lembretes"}},
		{action: "listar_automacoes", aliases: []string{"automacoes"}},
	}
	var selected []candidate
	complete := false
	for _, item := range candidates {
		item.position = -1
		for _, alias := range item.aliases {
			if at := strings.Index(clean, alias); at >= 0 && (item.position < 0 || at < item.position) {
				item.position = at
			}
		}
		if item.position >= 0 {
			selected = append(selected, item)
			if item.action == "agenda_completa" {
				complete = true
			}
		}
	}
	for _, topic := range briefingNewsTopics(clean) {
		selected = append(selected, candidate{action: "noticias_resumo", term: topic.term, position: topic.position})
	}
	if len(selected) == 0 {
		return nil, false
	}
	sort.SliceStable(selected, func(i, j int) bool { return selected[i].position < selected[j].position })
	intent := &nlu.IntentResult{Tipo: "acao", Acao: operation, Horario: extractRoutineTime(clean)}
	for _, item := range selected {
		if complete && (item.action == "listar_agenda" || item.action == "listar_tarefas" || item.action == "listar_contas" || item.action == "listar_lembretes" || item.action == "listar_automacoes") {
			continue
		}
		intent.Acoes = append(intent.Acoes, nlu.ActionStep{Acao: item.action, Termo: item.term})
	}
	return intent, true
}

type newsTopic struct {
	term     string
	position int
}

var (
	newsAboutTopic = regexp.MustCompile(`noticias?\s+(?:sobre|de|do|da|dos|das)\s+(?:o\s+|a\s+|os\s+|as\s+)?([a-z0-9][a-z0-9 ]*?)\s*(?:,|;|\.|:|$|\s+e\s+|\s+(?:as|ao|pelas)\s+|\s+a\s+partir|\s+tod[oa]s?\s)`)
	newsFinance    = regexp.MustCompile(`noticias?\s+(?:financeiras?|economicas?|do\s+mercado(?:\s+financeiro)?|de\s+economia|da\s+economia|de\s+financas)`)
	newsTop        = regexp.MustCompile(`principais\s+(?:noticias|manchetes)|noticias\s+(?:principais|gerais|de\s+hoje|do\s+dia)|manchetes\s+do\s+dia`)
	newsListSplit  = regexp.MustCompile(`\s*(?:,|;|:|\s+e\s+)\s*`)
	newsLeadWords  = regexp.MustCompile(`^(?:(?:e|as|os|o|a|do|da|dos|das|de|sobre|tambem)\s+)+`)
	newsDayWords   = map[string]bool{"hoje": true, "ontem": true, "dia": true, "manha": true, "agora": true}
	newsFiller     = []string{"briefing", "configur", "quero", "queria", "gostaria", "crie", "criar", "meu", "minha", "todo", "toda", "todos", "dia", "manha", "hora", "horas", "tivesse", "tenha", "tem", "falamos", "tudo", "que", "com", "mande", "envie", "inclu", "adicion", "coloque", "resumo", "deve", "noticia", "noticias", "manchete", "isso", "mas", "valor", "principais", "eu", "so", "um", "uma", "no", "na", "nos", "ao", "pra", "para"}
)

// briefingNewsTopics finds news sections in a briefing request: "notícias
// sobre X", "notícias do X", "principais notícias", "notícias financeiras" and,
// in a list that asks for news, bare themes such as "vaticano".
func briefingNewsTopics(clean string) []newsTopic {
	var topics []newsTopic
	var spans [][2]int
	overlaps := func(a, b int) bool {
		for _, s := range spans {
			if a < s[1] && b > s[0] {
				return true
			}
		}
		return false
	}
	add := func(term string, start, end int) {
		if overlaps(start, end) {
			return
		}
		spans = append(spans, [2]int{start, end})
		topics = append(topics, newsTopic{term: term, position: start})
	}
	for _, m := range newsAboutTopic.FindAllStringSubmatchIndex(clean, -1) {
		term := strings.TrimSpace(clean[m[2]:m[3]])
		if newsDayWords[term] {
			add("principais", m[0], m[3])
		} else {
			add(term, m[0], m[3])
		}
	}
	for _, m := range newsFinance.FindAllStringIndex(clean, -1) {
		add("mercado financeiro", m[0], m[1])
	}
	for _, m := range newsTop.FindAllStringIndex(clean, -1) {
		add("principais", m[0], m[1])
	}
	if !strings.Contains(clean, "noticia") && !strings.Contains(clean, "manchete") {
		return topics
	}
	aliases := []string{"liturgia", "evangelho", "santo", "palavra", "vocabulario", "dolar", "cotacao", "cambio", "bitcoin", "ibovespa", "agenda", "compromisso", "tarefa", "checklist", "conta", "fatura", "vencimento", "lembrete", "automac"}
	offset := 0
	for _, segment := range newsListSplit.Split(clean, -1) {
		start := strings.Index(clean[offset:], segment) + offset
		end := start + len(segment)
		offset = end
		theme := strings.TrimSpace(newsLeadWords.ReplaceAllString(strings.TrimSpace(segment), ""))
		words := strings.Fields(theme)
		if len(words) == 0 || len(words) > 3 || strings.ContainsAny(theme, "0123456789") || overlaps(start, end) {
			continue
		}
		skip := false
		for _, word := range words {
			for _, filler := range append(aliases, newsFiller...) {
				filler = strings.TrimSpace(filler)
				// Short words must match exactly; longer ones cover inflections.
				if word == filler || len(filler) > 4 && strings.HasPrefix(word, filler) {
					skip = true
				}
			}
		}
		if !skip {
			add(theme, start, end)
		}
	}
	return topics
}

func wantsDailyBriefing(text string) bool {
	clean := synonyms.RemoveAccents(strings.ToLower(text))
	for _, phrase := range []string{"todo dia", "todos os dias", "diariamente", "toda manha"} {
		if strings.Contains(clean, phrase) {
			return true
		}
	}
	return false
}

func (s *Server) handleSimpleBriefing(ctx context.Context, chatID int64, text string) (string, bool) {
	intent, ok := parseSimpleBriefing(text)
	if !ok {
		return "", false
	}
	if wantsDailyBriefing(text) && intent.Horario == "" {
		body, err := json.Marshal(intent)
		if err != nil {
			return "⚠️ Não foi possível guardar a composição.", true
		}
		if err := s.db.SavePendingConfirmation(ctx, chatID, "briefing_horario", 0, string(body)); err != nil {
			return "⚠️ Não foi possível guardar a composição.", true
		}
		return "Qual horário para esse briefing diário? A composição foi guardada; pode responder ‘sete horas da manhã’ ou ‘07:00’.", true
	}
	return s.configureBriefing(ctx, intent), true
}

func (s *Server) handleBriefingHour(ctx context.Context, chatID int64, text string, pending *database.ConfirmacaoPendente) (bool, string) {
	clean := strings.Trim(synonyms.RemoveAccents(strings.ToLower(text)), " .!?")
	if clean == "cancele" || clean == "cancelar" || clean == "cancela" {
		_ = s.db.DeletePendingConfirmation(ctx, chatID)
		return true, "Configuração do briefing cancelada."
	}
	hour := extractRoutineTime(text)
	if hour == "" {
		hour = extractRoutineTime("as " + text)
	}
	if hour == "" {
		return false, ""
	}
	var intent nlu.IntentResult
	if json.Unmarshal([]byte(pending.NovoEventoJSON), &intent) != nil {
		return true, "⚠️ Não foi possível recuperar a composição."
	}
	intent.Horario = hour
	reply := s.configureBriefing(ctx, &intent)
	if strings.HasPrefix(reply, "✅") {
		_ = s.db.DeletePendingConfirmation(ctx, chatID)
	}
	return true, reply
}
