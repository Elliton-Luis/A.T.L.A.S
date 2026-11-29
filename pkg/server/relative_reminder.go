package server

import (
	"context"
	"regexp"
	"strings"
	"time"

	"atlas/pkg/duration"
	"atlas/pkg/nlu"
)

const relativeTime = `(?:daqui\s+(?:a\s+)?|dentro\s+de\s+|em\s+)`

var relativeFirst = regexp.MustCompile(`(?i)^` + relativeTime + `(.+?)\s+(?:de|para|pra)\s+(.+)$`)
var relativeLast = regexp.MustCompile(`(?i)^(.+)\s+` + relativeTime + `(.+)$`)
var reminderLead = regexp.MustCompile(reminderPrefix + `(?:de\s+|para\s+|pra\s+)?`)

func parseRelativeReminder(text string) (int, string, bool) {
	text = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(text), ".!?"))
	var interval, message string
	if m := relativeFirst.FindStringSubmatch(text); m != nil {
		interval, message = m[1], m[2]
	} else if m := relativeLast.FindStringSubmatch(text); m != nil {
		message, interval = m[1], m[2]
	} else {
		return 0, "", false
	}
	minutes, rest, found, err := duration.Parse(interval)
	if !found || err != nil || rest != "" {
		return 0, "", false
	}
	return minutes, message, true
}

func (s *Server) createRelativeReminder(ctx context.Context, text string, now time.Time) (string, bool) {
	minutes, message, ok := parseRelativeReminder(text)
	if !ok {
		return "", false
	}
	at := now.Add(time.Duration(minutes) * time.Minute)
	// Stored schedules have minute precision. Never dispatch before the requested time.
	if floor := at.Truncate(time.Minute); !at.Equal(floor) {
		at = floor.Add(time.Minute)
	}
	return s.createReminderAt(ctx, &nlu.IntentResult{
		Frequencia: "pontual", Data: at.Format("2006-01-02"), Horario: at.Format("15:04"), Mensagem: message,
	}, now), true
}
