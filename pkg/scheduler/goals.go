package scheduler

// Goal check-ins: daily habits are asked about every few hours during the
// day until the user confirms them; goals with a deadline are asked about on
// the deadline day. The question leaves a pending "meta_cobranca" so a plain
// "sim"/"feito" answers it.
import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"atlas/pkg/database"
)

const (
	goalWindowStart = 8  // first question of the day, local hour
	goalWindowEnd   = 22 // no questions from this hour on
	// PendingGoalCheckin is the pending-confirmation type of a goal question.
	PendingGoalCheckin = "meta_cobranca"
)

// GoalDue reports whether a goal should be asked about at now (local time).
func GoalDue(goal database.GoalCheckin, now time.Time) bool {
	if now.Hour() < goalWindowStart || now.Hour() >= goalWindowEnd {
		return false
	}
	today := now.Format("2006-01-02")
	if goal.CumpridaEm == today {
		return false
	}
	if goal.Frequencia != database.GoalDaily {
		if goal.Prazo == nil || len(*goal.Prazo) < 10 || (*goal.Prazo)[:10] != today {
			return false
		}
	}
	if goal.UltimaCobranca == "" {
		return true
	}
	last, err := time.ParseInLocation("2006-01-02 15:04:05", goal.UltimaCobranca, now.Location())
	if err != nil || last.Format("2006-01-02") != today {
		return true
	}
	interval := goal.IntervaloHoras
	if interval < 1 {
		interval = 3
	}
	return now.Sub(last) >= time.Duration(interval)*time.Hour
}

// GoalQuestion is the check-in message for a goal.
func GoalQuestion(goal database.GoalCheckin) string {
	interval := goal.IntervaloHoras
	if interval < 1 {
		interval = 3
	}
	when := "hoje"
	if goal.Frequencia != database.GoalDaily {
		when = "— o prazo é hoje"
	}
	return fmt.Sprintf("🎯 *Meta:* %s %s\nJá cumpriu? Responda *sim* (ou \"feito\") quando concluir. Se não, pergunto de novo em %dh.", goal.Titulo, when, interval)
}

func (e *Engine) processGoalCheckins(ctx context.Context, now time.Time) {
	goals, err := e.db.GoalsWithCheckins(ctx)
	if err != nil {
		log.Printf("[Metas] %v", err)
		return
	}
	for _, goal := range goals {
		if !GoalDue(goal, now) {
			continue
		}
		if err := e.tg.SendMessage(ctx, e.cfg.TelegramChatID, GoalQuestion(goal)); err != nil {
			log.Printf("[Metas] envio da meta %d: %v", goal.ID, err)
			continue
		}
		_ = e.db.MarkGoalAsked(ctx, goal.ID, database.FormatDateTime(now))
		// Do not overwrite another flow that is waiting for an answer.
		// No pending row comes back as sql.ErrNoRows.
		if pending, err := e.db.GetPendingConfirmation(ctx, e.cfg.TelegramChatID); errors.Is(err, sql.ErrNoRows) || err == nil && (pending == nil || pending.Tipo == PendingGoalCheckin) {
			_ = e.db.SavePendingConfirmation(ctx, e.cfg.TelegramChatID, PendingGoalCheckin, goal.ID, "")
		}
	}
}
