package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"atlas/pkg/database"
	"atlas/pkg/pages"
	"atlas/pkg/schedule"
)

const briefingPageKey = "pagina"

// BuildBriefing composes configured sources, retaining their order and
// isolating failures. Every build also stores the sections as the day's page
// snapshot, so the link sent to the user shows exactly what was composed.
func (e *Engine) BuildBriefing(ctx context.Context, date string) (string, error) {
	body, err := e.db.GetBriefingConfig(ctx)
	if err != nil {
		return "", err
	}
	if body == "" {
		text, err := e.BuildDefaultBriefing(ctx, date)
		if err == nil {
			content := text
			if _, rest, ok := strings.Cut(text, "\n\n"); ok {
				content = rest
			}
			e.saveBriefingPage(ctx, date, []pages.Section{{Title: "Agenda, checklist, envios, metas e contas", Body: content}})
		}
		return text, err
	}
	var items []ActionRoutine
	if err := json.Unmarshal([]byte(body), &items); err != nil {
		return "", err
	}
	if len(items) == 0 || len(items) > 12 {
		return "", fmt.Errorf("composição de briefing inválida")
	}
	day, err := time.ParseInLocation("2006-01-02", date, e.cfg.Location)
	if err != nil {
		return "", err
	}
	for i := range items {
		// Older compositions saved the dollar alone; it is now the market summary.
		if items[i].Action == "cotacao_dolar" {
			items[i].Action = "mercado"
			if items[i].Title == "Dólar" {
				items[i].Title = "Mercado"
			}
		}
	}
	sections := make([]pages.Section, len(items))
	semaphore := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Add(1)
		go func(i int, item ActionRoutine) {
			defer wg.Done()
			select {
			case semaphore <- struct{}{}:
			case <-ctx.Done():
				sections[i] = pages.Section{Title: item.Title, Body: "⚠️ Tempo de consulta esgotado."}
				return
			}
			defer func() { <-semaphore }()
			sectionCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			content, err := e.briefingSection(sectionCtx, day, item)
			if err != nil || strings.TrimSpace(content) == "" {
				log.Printf("[Briefing] Falha em %s: %v", item.Action, err)
				content = "⚠️ Fonte indisponível neste envio."
			}
			sections[i] = pages.Section{Title: item.Title, Body: content}
		}(i, item)
	}
	wg.Wait()
	e.saveBriefingPage(ctx, date, sections)
	parts := make([]string, len(sections))
	for i, section := range sections {
		parts[i] = "*" + section.Title + "*\n" + section.Body
	}
	return fmt.Sprintf("☀️ *ATLAS — Briefing Pessoal*\n📅 %s\n\n%s", day.Format("02/01/2006"), strings.Join(parts, "\n\n")), nil
}

func (e *Engine) saveBriefingPage(ctx context.Context, date string, sections []pages.Section) {
	body, err := json.Marshal(sections)
	if err != nil {
		return
	}
	// Kept for a month so links to previous days keep working.
	if err := e.db.SaveBriefingCache(ctx, date, briefingPageKey, string(body), time.Now().AddDate(0, 0, 31)); err != nil {
		log.Printf("[Briefing] Página %s: %v", date, err)
	}
}

// BriefingPage returns the stored sections of a day's briefing, if any.
func (e *Engine) BriefingPage(ctx context.Context, date string) ([]pages.Section, error) {
	body, err := e.db.GetBriefingCache(ctx, date, briefingPageKey)
	if err != nil || body == "" {
		return nil, err
	}
	var sections []pages.Section
	err = json.Unmarshal([]byte(body), &sections)
	return sections, err
}

// BriefingMessage is what the chat receives: the page link and the section
// list. Without a configured link secret it falls back to the full text.
func (e *Engine) BriefingMessage(ctx context.Context, date string) (string, error) {
	text, err := e.BuildBriefing(ctx, date)
	if err != nil {
		return "", err
	}
	link := pages.BriefingLink(e.cfg.PublicURL, e.cfg.TelegramSecretToken, date)
	sections, pageErr := e.BriefingPage(ctx, date)
	if link == "" || pageErr != nil || len(sections) == 0 {
		return text, nil
	}
	day, err := time.ParseInLocation("2006-01-02", date, e.cfg.Location)
	if err != nil {
		return text, nil
	}
	var titles []string
	for _, section := range sections {
		titles = append(titles, section.Title)
	}
	return fmt.Sprintf("☀️ *Briefing de %s pronto*\n%s\n\n%s", day.Format("02/01"), strings.Join(titles, " · "), link), nil
}

func (e *Engine) briefingSection(ctx context.Context, day time.Time, item ActionRoutine) (string, error) {
	if item.Action == "pensamento" {
		return item.Term, nil
	}
	if item.Action == "agenda_completa" {
		text, err := e.BuildDefaultBriefing(ctx, day.Format("2006-01-02"))
		if _, body, ok := strings.Cut(text, "\n\n"); ok {
			text = body
		}
		return text, err
	}
	cacheable := item.Action == "liturgia" || item.Action == "santo_do_dia" || item.Action == "palavra_do_dia" || item.Action == "versiculo_biblico" || item.Action == "noticias_resumo"
	key := item.Action + ":" + item.Term
	date := day.Format("2006-01-02")
	if cacheable {
		cached, err := e.db.GetBriefingCache(ctx, date, key)
		if err == nil && cached != "" {
			return cached, nil
		}
	}
	if e.ExecuteAction == nil {
		return "", fmt.Errorf("executor de briefing indisponível")
	}
	content, err := e.ExecuteAction(ctx, item)
	if err != nil {
		return "", err
	}
	if cacheable && strings.TrimSpace(content) != "" && !strings.HasPrefix(content, "⚠️") {
		expires := day.AddDate(0, 0, 1)
		if item.Action == "noticias_resumo" && time.Now().Add(30*time.Minute).Before(expires) {
			expires = time.Now().Add(30 * time.Minute)
		}
		if err := e.db.SaveBriefingCache(ctx, date, key, content, expires); err != nil {
			log.Printf("[Briefing] Cache %s: %v", item.Action, err)
		}
	}
	return content, nil
}

// BuildDefaultBriefing renders stored facts without requiring an AI provider.
func (e *Engine) BuildDefaultBriefing(ctx context.Context, date string) (string, error) {
	day, err := time.ParseInLocation("2006-01-02", date, e.cfg.Location)
	if err != nil {
		return "", err
	}
	byDay, err := e.db.EventsForRange(ctx, date, 1, e.cfg.Location)
	if err != nil {
		return "", err
	}
	events := byDay[date]
	goals, err := e.db.GetActiveGoals(ctx, 100)
	if err != nil {
		return "", err
	}
	routines, err := e.db.GetActiveRoutines(ctx)
	if err != nil {
		return "", err
	}
	bills, err := e.db.GetActiveContas(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "☀️ *ATLAS — Briefing Matinal*\n📅 %s\n\n", day.Format("02/01/2006"))
	b.WriteString(schedule.Format(events, "Agenda", e.cfg.Location))
	tasks, err := e.db.DailyTasks(ctx, date)
	if err != nil {
		return "", err
	}
	b.WriteString("\n*Checklist diário*\n")
	if len(tasks) == 0 {
		b.WriteString("Nenhuma tarefa anotada.\n")
	}
	for _, task := range tasks {
		mark := "☐"
		if task.Done {
			mark = "☑"
		}
		fmt.Fprintf(&b, "%s %s\n", mark, task.Description)
		if task.Minutes > 0 {
			fmt.Fprintf(&b, "  %d min | %s | Resultado: %s\n", task.Minutes, task.Difficulty, task.Completion)
		}
	}
	for _, kind := range []string{"lembrete", "automacao"} {
		if kind == "lembrete" {
			b.WriteString("\n*Lembretes de hoje — mensagens fixas*\n")
		} else {
			b.WriteString("\n*Automações de hoje — ações programadas*\n")
		}
		for _, routine := range routines {
			if RoutineKind(routine) != kind || !routineMatchesDay(routine, day) {
				continue
			}
			fmt.Fprintf(&b, "• %s — %s\n", routine.Horario, routine.Nome)
		}
	}
	b.WriteString("\n*Metas ativas*\n")
	if len(goals) == 0 {
		b.WriteString("Nenhuma meta registrada.\n")
	}
	for _, goal := range goals {
		fmt.Fprintf(&b, "• %s — %d%%", goal.Titulo, goal.ProgressoPct)
		if goal.Prazo != nil {
			fmt.Fprintf(&b, " | Prazo: %s", *goal.Prazo)
		}
		b.WriteByte('\n')
	}
	b.WriteString("\n*Contas próximas do vencimento*\n")
	for _, bill := range bills {
		if bill.UltimoMesPago != nil && *bill.UltimoMesPago == day.Format("2006-01") {
			continue
		}
		last := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, day.Location()).Day()
		dueDay := bill.DiaVencimento
		if dueDay > last {
			dueDay = last
		}
		due := time.Date(day.Year(), day.Month(), dueDay, 0, 0, 0, 0, day.Location())
		if bill.DataEspecifica != nil {
			parsed, err := time.ParseInLocation("2006-01-02", *bill.DataEspecifica, day.Location())
			if err != nil {
				continue
			}
			due = parsed
		}
		if !due.After(day.AddDate(0, 0, 3)) {
			fmt.Fprintf(&b, "• %s — %s | R$ %.2f\n", bill.Descricao, due.Format("02/01"), bill.Valor)
		}
	}
	return strings.TrimSpace(b.String()), nil
}

// ActionRoutine is persisted as JSON; it is interpreted once, when created.
type ActionRoutine struct {
	Action string `json:"acao"`
	Term   string `json:"termo,omitempty"`
	Days   []int  `json:"dias_semana,omitempty"`
	Title  string `json:"titulo,omitempty"`
}

func routineMatchesDay(r database.RotinaProativa, day time.Time) bool {
	matches, err := ScheduledForDay(r, day)
	return err == nil && matches
}
