package server

// Creating agenda events and the monthly calendar view.
import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"atlas/pkg/calculator"
	"atlas/pkg/calendar"
	"atlas/pkg/database"
	"atlas/pkg/nlu"
)

func (s *Server) createEventoFromIntent(ctx context.Context, intent *nlu.IntentResult) string {
	if intent.DuracaoMin < 1 {
		return "Quanto tempo esse compromisso vai durar? Informe a duração antes de cadastrar."
	}
	deslocamento, preparo := 25, 35
	if intent.EstimativaDeslocamentoMin != nil && *intent.EstimativaDeslocamentoMin >= 0 {
		deslocamento = *intent.EstimativaDeslocamentoMin
	}
	if intent.EstimativaPreparoMin != nil && *intent.EstimativaPreparoMin >= 0 {
		preparo = *intent.EstimativaPreparoMin
	}
	now := time.Now().In(s.cfg.Location)

	switch intent.Frequencia {
	case "diario":
		horarioHM := intent.Horario
		if horarioHM == "" && intent.HorarioOficial != "" {
			if t, err := parseTimeFlexible(intent.HorarioOficial, s.cfg.Location); err == nil {
				horarioHM = t.Format("15:04")
			}
		}
		if horarioHM == "" {
			return "⚠️ Para compromissos diários, por favor informe o horário (ex: 'todo dia às 08:30')."
		}
		if _, err := time.Parse("15:04", horarioHM); err != nil {
			return "⚠️ Informe horário válido, como 08:30."
		}

		parts := strings.Split(horarioHM, ":")
		hh, _ := strconv.Atoi(parts[0])
		mm := 0
		if len(parts) > 1 {
			mm, _ = strconv.Atoi(parts[1])
		}
		refTime := time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, s.cfg.Location)
		buffers := calculator.Calculate(refTime, deslocamento, preparo, calculator.DefaultDelayMargin)

		id, err := s.db.InsertEventoCompleto(ctx, intent.Descricao, "", buffers.BufferPrep.Format("15:04"), buffers.BufferLeave.Format("15:04"), "diario", nil, nil, horarioHM, deslocamento, preparo, &intent.DuracaoMin)
		if err != nil {
			log.Printf("[Erro DB Evento Diario] %v\n", err)
			return eventSaveFailure(err)
		}
		return s.createdEventsReply(ctx, []int64{id})

	case "semanal":
		horarioHM := intent.Horario
		if horarioHM == "" && intent.HorarioOficial != "" {
			if t, err := parseTimeFlexible(intent.HorarioOficial, s.cfg.Location); err == nil {
				horarioHM = t.Format("15:04")
			}
		}
		if horarioHM == "" {
			return "⚠️ Para compromissos semanais, especifique o dia e o horário (ex: 'toda segunda às 14:00' ou 'toda semana exceto domingo às 08:00')."
		}
		if _, err := time.Parse("15:04", horarioHM); err != nil {
			return "⚠️ Informe horário válido, como 08:30."
		}

		parts := strings.Split(horarioHM, ":")
		hh, _ := strconv.Atoi(parts[0])
		mm := 0
		if len(parts) > 1 {
			mm, _ = strconv.Atoi(parts[1])
		}
		refTime := time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, s.cfg.Location)
		buffers := calculator.Calculate(refTime, deslocamento, preparo, calculator.DefaultDelayMargin)

		// Múltiplos dias da semana ou exceções (ex: "exceto domingo e segunda", "segunda a sexta", "terça e quinta")
		if len(intent.DiasSemana) > 0 {
			var occurrences []database.Evento
			seenDays := map[int]bool{}
			for _, d := range intent.DiasSemana {
				if d < 0 || d > 6 {
					return "⚠️ Dia da semana inválido; nenhum registro foi alterado."
				}
				if seenDays[d] {
					continue
				}
				seenDays[d] = true
				dayVal := d
				occurrences = append(occurrences, database.Evento{Descricao: intent.Descricao, Frequencia: "semanal", DiaSemana: &dayVal, HorarioTime: horarioHM, HorarioBuffer1: buffers.BufferPrep.Format("15:04"), HorarioBuffer2: buffers.BufferLeave.Format("15:04"), DeslocamentoMin: deslocamento, PreparoMin: preparo, DuracaoMin: &intent.DuracaoMin})
			}
			if len(occurrences) == 0 {
				return "⚠️ Não foi possível identificar os dias da semana solicitados."
			}
			ids, err := s.db.InsertEventSet(ctx, occurrences)
			if err != nil {
				return eventSaveFailure(err)
			}
			return s.createdEventsReply(ctx, ids)
		}

		if intent.DiaSemana == nil || *intent.DiaSemana < 0 || *intent.DiaSemana > 6 {
			return "Qual dia da semana para esse compromisso? Não vou escolher um dia por você."
		}
		diaSem := 0
		if intent.DiaSemana != nil && *intent.DiaSemana >= 0 && *intent.DiaSemana <= 6 {
			diaSem = *intent.DiaSemana
		}

		id, err := s.db.InsertEventoCompleto(ctx, intent.Descricao, "", buffers.BufferPrep.Format("15:04"), buffers.BufferLeave.Format("15:04"), "semanal", &diaSem, nil, horarioHM, deslocamento, preparo, &intent.DuracaoMin)
		if err != nil {
			log.Printf("[Erro DB Evento Semanal] %v\n", err)
			return eventSaveFailure(err)
		}
		return s.createdEventsReply(ctx, []int64{id})

	case "mensal":
		horarioHM := intent.Horario
		if horarioHM == "" && intent.HorarioOficial != "" {
			if t, err := parseTimeFlexible(intent.HorarioOficial, s.cfg.Location); err == nil {
				horarioHM = t.Format("15:04")
			}
		}
		if horarioHM == "" {
			return "⚠️ Para compromissos mensais, especifique o dia do mês e o horário (ex: 'todo dia 5 às 10:00')."
		}
		if _, err := time.Parse("15:04", horarioHM); err != nil {
			return "⚠️ Informe horário válido, como 08:30."
		}
		if intent.DiaMes == nil || *intent.DiaMes < 1 || *intent.DiaMes > 31 {
			return "Qual dia do mês para esse compromisso?"
		}
		diaMes := 0
		if intent.DiaMes != nil && *intent.DiaMes >= 1 && *intent.DiaMes <= 31 {
			diaMes = *intent.DiaMes
		}

		parts := strings.Split(horarioHM, ":")
		hh, _ := strconv.Atoi(parts[0])
		mm := 0
		if len(parts) > 1 {
			mm, _ = strconv.Atoi(parts[1])
		}
		refTime := time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, s.cfg.Location)
		buffers := calculator.Calculate(refTime, deslocamento, preparo, calculator.DefaultDelayMargin)

		id, err := s.db.InsertEventoCompleto(ctx, intent.Descricao, "", buffers.BufferPrep.Format("15:04"), buffers.BufferLeave.Format("15:04"), "mensal", nil, &diaMes, horarioHM, deslocamento, preparo, &intent.DuracaoMin)
		if err != nil {
			log.Printf("[Erro DB Evento Mensal] %v\n", err)
			return eventSaveFailure(err)
		}
		return s.createdEventsReply(ctx, []int64{id})

	default: // "pontual"
		parsedTime, err := parseTimeFlexible(intent.HorarioOficial, s.cfg.Location)
		if err != nil {
			return fmt.Sprintf("⚠️ Não compreendi o horário '%s'. Especifique no formato YYYY-MM-DD HH:MM.", intent.HorarioOficial)
		}
		buffers := calculator.Calculate(parsedTime, deslocamento, preparo, calculator.DefaultDelayMargin)
		b1Str := database.FormatDateTime(buffers.BufferPrep)
		b2Str := database.FormatDateTime(buffers.BufferLeave)
		oficialStr := database.FormatDateTime(buffers.OfficialTime)

		id, err := s.db.InsertEventoCompleto(ctx, intent.Descricao, oficialStr, b1Str, b2Str, "pontual", nil, nil, parsedTime.Format("15:04"), deslocamento, preparo, &intent.DuracaoMin)
		if err != nil {
			log.Printf("[Erro DB Evento Pontual] %v\n", err)
			return eventSaveFailure(err)
		}
		return s.createdEventsReply(ctx, []int64{id})
	}
}

func (s *Server) formatMonthlyCalendarView(ctx context.Context) string {
	now := time.Now().In(s.cfg.Location)
	counts, _ := s.db.GetMonthEventCounts(ctx, now.Year(), now.Month())
	grid := calendar.RenderEmojiCalendar(now.Year(), now.Month(), now, counts)

	var sb strings.Builder
	sb.WriteString(grid)

	lastDay := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, s.cfg.Location).Day()
	var monthEvents []string
	for d := 1; d <= lastDay; d++ {
		dateStr := fmt.Sprintf("%04d-%02d-%02d", now.Year(), int(now.Month()), d)
		evts, err := s.db.GetEventsForDay(ctx, dateStr)
		if err == nil && len(evts) > 0 {
			for _, ev := range evts {
				badge := ""
				switch ev.Frequencia {
				case "diario":
					badge = " 🔄"
				case "semanal":
					badge = " 🔁"
				case "mensal":
					badge = " 🗓️"
				}
				horarioDisplay := ev.HorarioTime
				if horarioDisplay == "" && ev.HorarioOficial != "" {
					if t, parseErr := parseTimeFlexible(ev.HorarioOficial, s.cfg.Location); parseErr == nil {
						horarioDisplay = t.Format("15:04")
					}
				}
				monthEvents = append(monthEvents, fmt.Sprintf("• *%02d/%02d* às *%s* — %s%s", d, int(now.Month()), horarioDisplay, ev.Descricao, badge))
			}
		}
	}

	if len(monthEvents) > 0 {
		sb.WriteString("\n\n📌 *Compromissos Agendados Deste Mês:*\n")
		maxShow := 15
		if len(monthEvents) > maxShow {
			for i := 0; i < maxShow; i++ {
				sb.WriteString(monthEvents[i] + "\n")
			}
			sb.WriteString(fmt.Sprintf("_... e mais %d compromisso(s) recorrente(s)_\n", len(monthEvents)-maxShow))
		} else {
			for _, me := range monthEvents {
				sb.WriteString(me + "\n")
			}
		}
	} else {
		sb.WriteString("\n\n✨ _Nenhum compromisso agendado para este mês._")
	}

	calURL := fmt.Sprintf("%s/calendar.ics?token=%s", s.getPublicURL(), s.cfg.CalendarToken)
	sb.WriteString(fmt.Sprintf("\n\n🔗 _Sync Google/Apple Calendar:_ `%s`", calURL))

	return sb.String()
}

func parseTimeFlexible(timeStr string, loc *time.Location) (time.Time, error) {
	timeStr = strings.TrimSpace(timeStr)
	formats := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
	}

	for _, f := range formats {
		if t, err := time.ParseInLocation(f, timeStr, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("could not parse date: %s", timeStr)
}
