package server

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"atlas/pkg/synonyms"
)

// Spoken reminder requests are the most frequent voice command. They are
// resolved here, without an LLM round trip, whenever the clock is explicit:
// "Adicione um lembrete, meio dia e vinte, almoçar com o Gago".

const (
	reminderNoun  = `(?:um\s+|uns\s+|o\s+|novo\s+)*(?:lembrete|lembretinho|aviso|alerta|alarme|notifica[çc][ãa]o)`
	reminderVerbs = `crie|cria|criar|adicione|adiciona|adicionar|acrescente|acrescenta|coloque|coloca|colocar|ponha|p[õo]e|bote|bota|anote|anota|anotar|marque|marca|marcar|agende|agenda|agendar|programe|programa|programar|registre|registra|salve|salva|fa[çc]a|faz|quero|queria|preciso\s+de|cadastre|cadastra|defina|define|configure|configura|ative|ativa`
	minuteWords   = `meia|cinquenta\s+e\s+cinco|cinquenta|quarenta\s+e\s+cinco|quarenta|trinta\s+e\s+cinco|trinta|vinte\s+e\s+cinco|vinte|quinze|dez|cinco|\d{1,2}`
	hourWords     = `vinte\s+e\s+tr[êe]s|vinte\s+e\s+duas|vinte\s+e\s+dois|vinte\s+e\s+uma|vinte\s+e\s+um|vinte|dezenove|dezoito|dezessete|dezesseis|quinze|quatorze|catorze|treze|doze|onze|dez|nove|oito|sete|seis|cinco|quatro|tr[êe]s|duas|dois|uma|um`
	clockPeriod   = `(?:\s+(?:da|de|à|a)\s+(manh[ãa]|tarde|noite|madrugada))?`
	clockLeft     = `(?:^|[\s,;:])`
	clockRight    = `(?:$|[\s,;:.!?])`
	clockPrefix   = `(?:(?:para|pra|ao|até|ate)\s+)?(?:(?:[àa]s|pelas|pelo|lá\s+pel[ao]s)\s+)?`
)

var (
	spokenReminderLead = regexp.MustCompile(`(?i)^(?:(?:por\s+favor|atlas|ei|oi)[\s,]+)*(?:` +
		`(?:(?:voc[êe]\s+)?(?:pode|poderia|consegue)\s+)?(?:me\s+(?:lembre|lembra|lembrar|avise|avisa|avisar|alerte|alerta)|(?:lembre|lembra|avise|avisa)-me)(?:\s+(?:de|que|para|pra))?|` +
		`(?:` + reminderVerbs + `)(?:\s+(?:para\s+mim|pra\s+mim|a[ií]))?\s+` + reminderNoun + `|` +
		reminderNoun + `)[\s,;:.\-–—]+`)

	noonClock  = regexp.MustCompile(`(?i)` + clockLeft + clockPrefix + `(meio[\s-]+dia|meia[\s-]+noite)(?:\s+e\s+(` + minuteWords + `)(?:\s+minutos?)?)?` + clockRight)
	digitClock = regexp.MustCompile(`(?i)` + clockLeft + clockPrefix + `(\d{1,2})(?::(\d{2})|\s*h(?:oras?|rs?)?\s*(\d{2})?|\s+horas?)(?:\s+e\s+(` + minuteWords + `)(?:\s+minutos?)?)?` + clockPeriod + clockRight)
	bareClock  = regexp.MustCompile(`(?i)` + clockLeft + `(?:(?:para|pra)\s+)?(?:[àa]s|pelas)\s+(\d{1,2})(?:\s+e\s+(` + minuteWords + `)(?:\s+minutos?)?)?` + clockPeriod + clockRight)
	wordClock  = regexp.MustCompile(`(?i)` + clockLeft + `(?:(?:para|pra)\s+)?(?:[àa]s|pelas)\s+(` + hourWords + `)(?:\s+horas?)?(?:\s+e\s+(` + minuteWords + `)(?:\s+minutos?)?)?` + clockPeriod + clockRight)

	reminderDayWord   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])((?:(?:s[óo]|apenas|somente)\s+)?(?:(?:para|pra|de)\s+)?(?:hoje|amanh[ãa]))(?:$|[^\p{L}])`)
	reminderEdgeWords = regexp.MustCompile(`(?i)^(?:(?:de|para|pra|que|e|me\s+lembrar\s+de|lembrar\s+de|lembrar|avisar\s+de|avisar)\s+)+|(?:\s+(?:de|para|pra|que|e|às|as))+$`)
	reminderSpaces    = regexp.MustCompile(`\s+`)
)

var minuteValues = map[string]int{"meia": 30, "cinco": 5, "dez": 10, "quinze": 15, "vinte": 20, "vinte e cinco": 25, "trinta": 30, "trinta e cinco": 35, "quarenta": 40, "quarenta e cinco": 45, "cinquenta": 50, "cinquenta e cinco": 55}

// spokenClock is one time expression found in a sentence.
type spokenClock struct {
	start, end int
	hour, min  int
	// ambiguous marks 12-hour speech ("às três") without a day period.
	ambiguous bool
}

func spokenWords(s string) string {
	return reminderSpaces.ReplaceAllString(synonyms.RemoveAccents(strings.ToLower(strings.TrimSpace(s))), " ")
}

func parseMinutes(s string) (int, bool) {
	s = spokenWords(s)
	if s == "" {
		return 0, true
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, n >= 0 && n <= 59
	}
	n, ok := minuteValues[s]
	return n, ok
}

func applyPeriod(hour int, period string) int {
	switch spokenWords(period) {
	case "tarde", "noite":
		if hour > 0 && hour < 12 {
			return hour + 12
		}
	case "manha", "madrugada":
		if hour == 12 {
			return 0
		}
	}
	return hour
}

// findSpokenClock returns the earliest explicit time expression in text.
func findSpokenClock(text string) (spokenClock, bool) {
	var best spokenClock
	found := false
	consider := func(c spokenClock) {
		if c.hour < 0 || c.hour > 23 || c.min < 0 || c.min > 59 {
			return
		}
		if !found || c.start < best.start {
			best, found = c, true
		}
	}
	if m := noonClock.FindStringSubmatchIndex(text); m != nil {
		minutes, ok := parseMinutes(groupText(text, m, 2))
		hour := 12
		if strings.HasPrefix(spokenWords(groupText(text, m, 1)), "meia") {
			hour = 0
		}
		if ok {
			consider(spokenClock{start: m[0], end: m[1], hour: hour, min: minutes})
		}
	}
	if m := digitClock.FindStringSubmatchIndex(text); m != nil {
		hour, _ := strconv.Atoi(groupText(text, m, 1))
		minuteText := groupText(text, m, 2)
		if minuteText == "" {
			minuteText = groupText(text, m, 3)
		}
		if minuteText == "" {
			minuteText = groupText(text, m, 4)
		}
		minutes, ok := parseMinutes(minuteText)
		if ok {
			consider(spokenClock{start: m[0], end: m[1], hour: applyPeriod(hour, groupText(text, m, 5)), min: minutes})
		}
	}
	for _, re := range []*regexp.Regexp{bareClock, wordClock} {
		m := re.FindStringSubmatchIndex(text)
		if m == nil {
			continue
		}
		hourText := spokenWords(groupText(text, m, 1))
		hour, err := strconv.Atoi(hourText)
		if err != nil {
			value, ok := clockWords[hourText]
			if !ok {
				continue
			}
			hour = value
		}
		minutes, ok := parseMinutes(groupText(text, m, 2))
		if !ok {
			continue
		}
		period := groupText(text, m, 3)
		consider(spokenClock{start: m[0], end: m[1], hour: applyPeriod(hour, period), min: minutes, ambiguous: period == "" && hour >= 1 && hour <= 11})
	}
	return best, found
}

func groupText(text string, m []int, group int) string {
	if 2*group+1 >= len(m) || m[2*group] < 0 {
		return ""
	}
	return text[m[2*group]:m[2*group+1]]
}

// parseSpokenReminder turns a natural one-off reminder into the internal
// "/lembrete criar <dia> <horários> <mensagem>" command. Day is hoje, amanha or
// proximo (next occurrence); ambiguous 12-hour speech carries both candidates,
// as in "03:00/15:00", and is resolved against the clock when executed.
func parseSpokenReminder(text string) (string, bool) {
	text = strings.TrimSpace(text)
	clean := spokenWords(text)
	if recurringWords.MatchString(clean) || strings.Contains(clean, "depois de amanha") {
		return "", false
	}
	lead := spokenReminderLead.FindStringIndex(text)
	if lead == nil {
		return "", false
	}
	rest := strings.TrimSpace(text[lead[1]:])
	if _, _, ok := parseRelativeReminder(rest); ok {
		return "/lembrete criar " + rest, true
	}
	clock, ok := findSpokenClock(rest)
	if !ok {
		return "", false
	}
	day := "proximo"
	message := rest[:clock.start] + " " + rest[clock.end:]
	if m := reminderDayWord.FindStringSubmatchIndex(message); m != nil {
		if strings.Contains(spokenWords(groupText(message, m, 1)), "amanha") {
			day = "amanha"
		} else {
			day = "hoje"
		}
		message = message[:m[2]] + " " + message[m[3]:]
	}
	message = strings.Trim(reminderSpaces.ReplaceAllString(message, " "), " ,;:.!?-–—")
	for previous := ""; previous != message; {
		previous = message
		message = strings.Trim(reminderEdgeWords.ReplaceAllString(message, ""), " ,;:.!?-–—")
	}
	if message == "" {
		return "", false
	}
	clocks := fmt.Sprintf("%02d:%02d", clock.hour, clock.min)
	if clock.ambiguous && day != "amanha" {
		clocks += fmt.Sprintf("/%02d:%02d", clock.hour+12, clock.min)
	}
	return "/lembrete criar " + day + " " + clocks + " " + message, true
}

// resolveReminderSlot chooses the reminder date and time for a parsed command.
// "proximo" means today when the time is still ahead, otherwise tomorrow.
func resolveReminderSlot(day, clocks string, now time.Time) (string, string, bool) {
	var candidates []time.Time
	for _, value := range strings.Split(clocks, "/") {
		at, err := time.ParseInLocation("2006-01-02 15:04", now.Format("2006-01-02")+" "+value, now.Location())
		if err != nil {
			return "", "", false
		}
		candidates = append(candidates, at)
	}
	switch day {
	case "amanha", "amanhã":
		at := candidates[0].AddDate(0, 0, 1)
		return at.Format("2006-01-02"), at.Format("15:04"), true
	case "hoje", "proximo":
		for _, at := range candidates {
			if at.After(now) {
				return at.Format("2006-01-02"), at.Format("15:04"), true
			}
		}
		if day == "hoje" {
			// Past time today: keep the first reading so the user gets the
			// usual "horário futuro" validation instead of a silent shift.
			return candidates[0].Format("2006-01-02"), candidates[0].Format("15:04"), true
		}
		at := candidates[0].AddDate(0, 0, 1)
		return at.Format("2006-01-02"), at.Format("15:04"), true
	}
	return "", "", false
}

// describeReminderCommand renders a parsed reminder for the AI reviewer.
func describeReminderCommand(command string) string {
	parts := strings.Fields(strings.TrimPrefix(command, "/lembrete criar "))
	if len(parts) < 3 {
		return "criar lembrete: " + strings.TrimPrefix(command, "/lembrete criar ")
	}
	day := map[string]string{"proximo": "na próxima ocorrência desse horário (hoje, ou amanhã se já passou)", "hoje": "hoje", "amanha": "amanhã", "amanhã": "amanhã"}[parts[0]]
	if day == "" {
		// Relative form ("daqui a 10 minutos de ...") keeps the user's words.
		return "criar lembrete único: " + strings.Join(parts, " ")
	}
	clock := strings.ReplaceAll(parts[1], "/", " ou ")
	return fmt.Sprintf("criar lembrete único %s às %s com a mensagem %q", day, clock, strings.Join(parts[2:], " "))
}

// confirmLocalCommand lets the AI review, with the conversation context, a
// reminder parsed locally from natural language before it runs. A rejection
// sends the request to full intent parsing; when the AI is unavailable the
// local parse still runs, so a provider outage never blocks a clear request.
func (s *Server) confirmLocalCommand(ctx context.Context, text, command string) bool {
	if !strings.HasPrefix(command, "/lembrete criar ") || s.nluClient == nil || !s.nluClient.HasProvider() {
		return true
	}
	history, _ := s.db.GetRecentHistory(ctx, s.cfg.HistoryLimit)
	approved, reason, err := s.nluClient.ConfirmCommand(ctx, text, describeReminderCommand(command), history)
	if err != nil {
		log.Printf("[Validação IA] indisponível, executando interpretação local: %v", err)
		return true
	}
	if !approved {
		log.Printf("[Validação IA] reprovou %q: %s", command, reason)
	}
	return approved
}
