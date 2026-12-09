package server

// Goals with check-ins. A daily goal ("ler a liturgia todo dia") is asked
// about every few hours until confirmed for the day; a goal with a deadline
// is asked about on that day. A reminder has a time; a goal has a period.
import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"atlas/pkg/database"
	"atlas/pkg/nlu"
	"atlas/pkg/scheduler"
	"atlas/pkg/synonyms"
	"atlas/pkg/tools"
)

type goalRequest struct {
	title     string
	frequency string
	deadline  *string
	interval  int
}

var (
	goalDaily    = regexp.MustCompile(`\b(?:todo dia|todos os dias|diariamente|diaria|diario|cada dia)\b`)
	goalInterval = regexp.MustCompile(`\b(?:a cada|de)\s+(\d{1,2}|uma|duas|tres|quatro|cinco|seis)\s+(?:em\s+(?:\d{1,2}|uma|duas|tres|quatro|cinco|seis)\s+)?horas?\b`)
	goalDeadline = regexp.MustCompile(`\b(?:ate|prazo(?: ate)?|para)\s+(?:o dia\s+|dia\s+)?(hoje|amanha|(\d{1,2})/(\d{1,2})(?:/(\d{2,4}))?)\b`)
	goalLead     = regexp.MustCompile(`^(?:/meta\s+|(?:(?:eu\s+)?(?:quero|queria|gostaria de)\s+(?:ter\s+|criar\s+|cadastrar\s+)?|(?:crie|criar|cadastre|cadastrar|adicione|adicionar|anote|registre|nova|novo)\s+)?(?:uma\s+|a\s+|um\s+|o\s+)?(?:nova\s+)?(?:meta|habito|objetivo)(?:\s+(?:diaria|diario))?(?:\s*:\s*|\s+de\s+|\s+que\s+e\s+|\s+)?)`)
	goalWords    = map[string]int{"uma": 1, "duas": 2, "tres": 3, "quatro": 4, "cinco": 5, "seis": 6}
)

// parseGoalRequest understands "/meta ler a liturgia todo dia",
// "quero a meta de ler a liturgia todo dia a cada 2 horas",
// "meta: entregar o relatório até 20/12". The title keeps the user's words.
func parseGoalRequest(text string, now time.Time) (goalRequest, bool) {
	request := goalRequest{frequency: database.GoalSingle, interval: 3}
	words := strings.Fields(strings.TrimSpace(text))
	if len(words) == 0 {
		return request, false
	}
	// Match on an unaccented copy, remembering where each word starts.
	starts := make([]int, len(words))
	var cleanWords []string
	offset := 0
	for i, word := range words {
		starts[i] = offset
		w := synonyms.RemoveAccents(strings.ToLower(word))
		cleanWords = append(cleanWords, w)
		offset += len(w) + 1
	}
	clean := strings.Join(cleanWords, " ")
	lead := goalLead.FindStringIndex(clean)
	if lead == nil || lead[1] == 0 {
		return request, false
	}
	drop := make([]bool, len(words))
	dropSpan := func(start, end int) {
		for i := range words {
			wordEnd := starts[i] + len(cleanWords[i])
			if starts[i] < end && wordEnd > start {
				drop[i] = true
			}
		}
	}
	dropSpan(0, lead[1])
	if m := goalDaily.FindStringIndex(clean); m != nil {
		request.frequency = database.GoalDaily
		dropSpan(m[0], m[1])
	}
	if m := goalInterval.FindStringSubmatchIndex(clean); m != nil {
		value := clean[m[2]:m[3]]
		if n, err := strconv.Atoi(value); err == nil {
			request.interval = n
		} else {
			request.interval = goalWords[value]
		}
		dropSpan(m[0], m[1])
	}
	if m := goalDeadline.FindStringSubmatchIndex(clean); m != nil {
		day := now
		switch {
		case clean[m[2]:m[3]] == "amanha":
			day = now.AddDate(0, 0, 1)
		case m[4] >= 0:
			d, _ := strconv.Atoi(clean[m[4]:m[5]])
			mo, _ := strconv.Atoi(clean[m[6]:m[7]])
			year := now.Year()
			if m[8] >= 0 {
				year, _ = strconv.Atoi(clean[m[8]:m[9]])
				if year < 100 {
					year += 2000
				}
			}
			day = time.Date(year, time.Month(mo), d, 0, 0, 0, 0, now.Location())
			if m[8] < 0 && day.Before(now.AddDate(0, 0, -1)) {
				day = day.AddDate(1, 0, 0)
			}
		}
		deadline := day.Format("2006-01-02") + " 23:59:00"
		request.deadline = &deadline
		dropSpan(m[0], m[1])
	}
	if request.frequency != database.GoalDaily && request.deadline == nil && !strings.HasPrefix(clean, "/meta") {
		// Plain talk about goals ("como vão minhas metas") is not a request.
		return request, false
	}
	var title []string
	for i, word := range words {
		if !drop[i] {
			title = append(title, word)
		}
	}
	request.title = strings.Trim(strings.Join(title, " "), " .,;:!?-")
	if request.title == "" {
		return request, false
	}
	first := []rune(request.title)
	request.title = strings.ToUpper(string(first[0])) + string(first[1:])
	if request.interval < 1 || request.interval > 12 {
		request.interval = 3
	}
	return request, true
}

// createGoal saves a goal and explains when ATLAS will ask about it.
func (s *Server) createGoal(ctx context.Context, request goalRequest) string {
	if _, err := s.db.InsertGoal(ctx, request.title, request.frequency, request.deadline, request.interval); err != nil {
		return "⚠️ Falha ao registrar a meta."
	}
	switch {
	case request.frequency == database.GoalDaily:
		return fmt.Sprintf("🎯 *Meta diária registrada:* %s\nEntre 08h e 22h pergunto a cada %dh se você já cumpriu, até você confirmar. No dia seguinte recomeça.", request.title, request.interval)
	case request.deadline != nil:
		return fmt.Sprintf("🎯 *Meta registrada:* %s\nPrazo: %s. No dia do prazo pergunto a cada %dh até você confirmar.", request.title, (*request.deadline)[:10], request.interval)
	}
	return fmt.Sprintf("🎯 *Meta registrada:* %s\nSem prazo nem frequência, não farei cobranças. Para cobrar todo dia, diga \"%s todo dia\".", request.title, request.title)
}

// saveGoalIntent creates a goal understood by the AI.
func (s *Server) saveGoalIntent(ctx context.Context, intent *nlu.IntentResult) string {
	request := goalRequest{title: intent.Titulo, frequency: database.GoalSingle, interval: intent.IntervaloHoras}
	if f := synonyms.RemoveAccents(strings.ToLower(intent.Frequencia)); strings.HasPrefix(f, "diari") {
		request.frequency = database.GoalDaily
	}
	if intent.Prazo != "" {
		request.deadline = &intent.Prazo
	}
	if request.interval < 1 || request.interval > 12 {
		request.interval = 3
	}
	if strings.TrimSpace(request.title) == "" {
		return "Qual é a meta? Exemplo: \"ler a liturgia todo dia\"."
	}
	return s.createGoal(ctx, request)
}

var (
	goalYes = []string{"sim", "s", "ja", "feito", "fiz", "ja fiz", "li", "ja li", "cumpri", "ja cumpri", "conclui", "terminei", "pronto", "ok", "certo", "claro", "fiz sim", "li sim"}
	goalNo  = []string{"nao", "n", "ainda nao", "nao ainda", "depois", "mais tarde", "agora nao"}
)

func oneOf(text string, options []string) bool {
	for _, option := range options {
		if text == option {
			return true
		}
	}
	return false
}

// handleGoalAnswer answers the last check-in question ("sim", "ainda não").
func (s *Server) handleGoalAnswer(ctx context.Context, chatID int64, input string, pending *database.ConfirmacaoPendente) (bool, string) {
	clean := strings.Trim(synonyms.RemoveAccents(strings.ToLower(strings.TrimSpace(input))), ".!?,;: ")
	goal, err := s.db.GetGoalCheckin(ctx, pending.EventoID)
	// A question left unanswered for hours (or about a goal already done)
	// must not capture an unrelated "sim" later.
	asked, parseErr := time.Parse("2006-01-02 15:04:05", pending.CriadoEm)
	stale := parseErr == nil && time.Since(asked) > 6*time.Hour
	if err != nil || goal == nil || stale || goal.CumpridaEm == s.today() {
		_ = s.db.DeletePendingConfirmation(ctx, chatID)
		return false, ""
	}
	switch {
	case oneOf(clean, goalYes):
		_ = s.db.DeletePendingConfirmation(ctx, chatID)
		return true, s.confirmGoal(ctx, goal)
	case oneOf(clean, goalNo):
		_ = s.db.DeletePendingConfirmation(ctx, chatID)
		interval := goal.IntervaloHoras
		if interval < 1 {
			interval = 3
		}
		return true, fmt.Sprintf("Combinado. Pergunto de novo sobre *%s* em %dh.", goal.Titulo, interval)
	}
	return false, ""
}

func (s *Server) confirmGoal(ctx context.Context, goal *database.GoalCheckin) string {
	if err := s.db.ConfirmGoal(ctx, goal.ID, s.today()); err != nil {
		return "⚠️ Não foi possível registrar a meta como cumprida."
	}
	if goal.Frequencia == database.GoalDaily {
		return fmt.Sprintf("✅ Meta *%s* cumprida hoje. Não pergunto mais até amanhã.", goal.Titulo)
	}
	return fmt.Sprintf("🎉 Meta *%s* concluída!", goal.Titulo)
}

// completeGoalTool confirms a goal by name, or the one last asked about.
func (s *Server) completeGoalTool(ctx context.Context, in tools.Input) (string, error) {
	var goal *database.GoalCheckin
	if term := strings.TrimSpace(in.Term); term != "" {
		goal, _ = s.db.FindActiveGoal(ctx, term)
	} else if pending, err := s.db.GetPendingConfirmation(ctx, s.cfg.TelegramChatID); err == nil && pending != nil && pending.Tipo == scheduler.PendingGoalCheckin {
		goal, _ = s.db.GetGoalCheckin(ctx, pending.EventoID)
		_ = s.db.DeletePendingConfirmation(ctx, s.cfg.TelegramChatID)
	}
	if goal == nil {
		return "Qual meta você cumpriu? Veja os nomes em /metas.", nil
	}
	return s.confirmGoal(ctx, goal), nil
}

// goalDone recognizes "já li a liturgia" / "cumpri a meta de ler" for an
// active goal whose significant words appear in the message.
func (s *Server) goalDone(ctx context.Context, text string) (string, bool) {
	clean := " " + synonyms.RemoveAccents(strings.ToLower(text)) + " "
	if strings.Contains(clean, " nao ") || strings.Contains(clean, " ainda ") || strings.Contains(clean, "?") {
		return "", false
	}
	done := false
	for _, marker := range []string{" ja li ", " ja fiz ", " cumpri ", " ja cumpri ", " terminei ", " conclui ", " ja rezei ", " ja estudei ", " ja treinei ", " ja corri ", " ja ", " fiz ", " li "} {
		if strings.Contains(clean, marker) {
			done = true
			break
		}
	}
	if !done {
		return "", false
	}
	goals, err := s.db.ActiveGoals(ctx)
	if err != nil {
		return "", false
	}
	for i := range goals {
		matched := false
		for _, word := range strings.Fields(synonyms.RemoveAccents(strings.ToLower(goals[i].Titulo))) {
			if len(word) >= 5 && strings.Contains(clean, " "+word) {
				matched = true
				break
			}
		}
		if matched && goals[i].CumpridaEm != s.today() {
			return s.confirmGoal(ctx, &goals[i]), true
		}
	}
	return "", false
}

// goalList shows every active goal with how ATLAS follows it.
func (s *Server) goalList(ctx context.Context, _ tools.Input) (string, error) {
	goals, err := s.db.ActiveGoals(ctx)
	if err != nil {
		return "", err
	}
	if len(goals) == 0 {
		return "🎯 Nenhuma meta ativa cadastrada.\n\nExemplo: \"meta: ler a liturgia todo dia\".", nil
	}
	today := s.today()
	var out strings.Builder
	out.WriteString("🎯 *Metas e Objetivos Ativos:*\n\n")
	for _, g := range goals {
		switch {
		case g.Frequencia == database.GoalDaily:
			status := "pendente hoje ⏳"
			if g.CumpridaEm == today {
				status = "cumprida hoje ✅"
			}
			fmt.Fprintf(&out, "• *%s*\n  Diária — %s · pergunto a cada %dh\n\n", g.Titulo, status, g.IntervaloHoras)
		default:
			deadline := "Sem prazo definido"
			if g.Prazo != nil && *g.Prazo != "" {
				deadline = *g.Prazo
				if len(deadline) >= 10 {
					deadline = deadline[:10]
				}
			}
			fmt.Fprintf(&out, "• *%s*\n  ⏳ Prazo: %s | Progresso: %d%%\n\n", g.Titulo, deadline, g.ProgressoPct)
		}
	}
	out.WriteString("_Cumpriu? Responda à pergunta ou diga \"/cumpri <meta>\"._")
	return out.String(), nil
}
