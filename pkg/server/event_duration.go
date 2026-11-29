package server

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"atlas/pkg/database"
	"atlas/pkg/duration"
	"atlas/pkg/nlu"
	"atlas/pkg/schedule"
	"atlas/pkg/synonyms"
)

// Only fill a slot from a standalone reply. An unrelated sentence containing
// "20 minutos" must not complete the pending appointment.
func slotMinutes(text string, zero bool) (int, bool) {
	if zero {
		switch text {
		case "zero", "nenhum", "nenhuma", "0 minutos", "0 min", "sem deslocamento", "sem preparo", "nao preciso":
			return 0, true
		}
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		var rest string
		var found bool
		n, rest, found, err = duration.Parse(text)
		if err != nil || !found || strings.TrimSpace(strings.ReplaceAll(" "+rest+" ", " e ", " ")) != "" {
			return 0, false
		}
	}
	return n, (n > 0 || n == 0 && zero) && n <= 366*1440
}

var tripCue = regexp.MustCompile(`\b(deslocamento|locomocao|trajeto|viagem|chegar|online|remot[oa]|em casa|caminho|transito|transporte)\b`)
var prepCue = regexp.MustCompile(`\b(preparo|preparar|preparacao|arrumar|arrumo|pronto|banho)\b`)
var eventTimeOnly = regexp.MustCompile(`^(?:(?:as|pelas)\s+)?(?:\d{1,2}(?::\d{2}|h(?:\d{2})?)?|[a-z]+(?: e [a-z]+)?)(?: horas?)?(?: da (?:tarde|noite|manha))?$`)
var eventDateCue = regexp.MustCompile(`\b(?:hoje|amanha|domingo|segunda|terca|quarta|quinta|sexta|sabado|dia\s+\d|daqui a|proxima semana|semana que vem|\d{4}-\d\d-\d\d|\d{1,2}/\d{1,2})\b`)
var explicitClock = regexp.MustCompile(`\b(?:as|das|pelas)\s+(?:\d|uma|duas|tres|quatro|cinco|seis|sete|oito|nove|dez|onze|doze|treze|catorze|quatorze|quinze|dezesseis|dezessete|dezoito|dezenove|vinte)|\b\d{1,2}:\d{2}\b|\bme(?:ia[ -]noite|io[ -]dia)\b`)

func (s *Server) startEvent(ctx context.Context, chat int64, i *nlu.IntentResult, text string) string {
	clean := synonyms.RemoveAccents(strings.ToLower(text))
	if !tripCue.MatchString(clean) {
		i.EstimativaDeslocamentoMin = nil
	}
	if !prepCue.MatchString(clean) {
		i.EstimativaPreparoMin = nil
	}
	// Date and clock are independent: "consulta amanhã" is not midnight.
	if t, err := parseTimeFlexible(i.HorarioOficial, s.cfg.Location); err == nil {
		if i.Data == "" {
			i.Data = t.Format("2006-01-02")
		}
		if i.Horario == "" {
			i.Horario = t.Format("15:04")
		}
	}
	if !explicitClock.MatchString(clean) && (i.DuracaoMin > 0 || extractRoutineTime(clean) != i.Horario) {
		i.Horario = ""
	}
	if i.Frequencia == "" {
		i.Frequencia = "pontual"
	}
	switch i.Frequencia {
	case "pontual", "diario", "semanal", "mensal":
	default:
		return "Essa frequência de compromisso não está disponível. Use pontual, diário, semanal ou mensal."
	}
	if i.Frequencia == "pontual" {
		if !eventDateCue.MatchString(clean) {
			i.Data = ""
		}
		for _, w := range strings.Fields(clean) {
			if w == "hoje" || w == "amanha" && !strings.Contains(clean, "depois de amanha") {
				i.Data, _ = s.taskDate(w)
				break
			}
		}
	}
	return s.advanceEvent(ctx, chat, i, false)
}

func eventSlot(i *nlu.IntentResult) (string, string) {
	_, timeErr := time.Parse("15:04", i.Horario)
	_, dateErr := time.Parse("2006-01-02", i.Data)
	switch {
	case strings.TrimSpace(i.Descricao) == "":
		return "nome_evento", "Qual é o compromisso?"
	case i.Frequencia == "pontual" && dateErr != nil:
		return "data_evento", "Em qual dia? Pode dizer hoje, amanhã ou uma data (AAAA-MM-DD)."
	case i.Frequencia == "semanal" && len(i.DiasSemana) == 0 && i.DiaSemana == nil:
		return "dia_semana_evento", "Em qual dia da semana?"
	case i.Frequencia == "mensal" && i.DiaMes == nil:
		return "dia_mes_evento", "Em qual dia do mês?"
	case timeErr != nil:
		return "hora_evento", "A que horas começa?"
	case i.DuracaoMin <= 0:
		return "duracao_evento", "Quanto tempo vai durar? Pode dizer 90 minutos ou 2-3 horas."
	case i.EstimativaDeslocamentoMin == nil || *i.EstimativaDeslocamentoMin < 0 || *i.EstimativaDeslocamentoMin > 1440:
		return "trajeto_evento", "Quanto tempo de deslocamento? Diga 0 se não precisar sair."
	case i.EstimativaPreparoMin == nil || *i.EstimativaPreparoMin < 0 || *i.EstimativaPreparoMin > 1440:
		return "preparo_evento", "Quanto tempo precisa para se preparar? Pode ser 0."
	}
	return "", ""
}

func (s *Server) advanceEvent(ctx context.Context, chat int64, i *nlu.IntentResult, pending bool) string {
	slot, question := eventSlot(i)
	if slot != "" {
		data, err := json.Marshal(i)
		if err != nil || s.db.SavePendingConfirmation(ctx, chat, slot, 0, string(data)) != nil {
			return "⚠️ Não foi possível guardar o rascunho."
		}
		return fmt.Sprintf("%s — %s Ainda não foi criado. Para desistir, diga cancelar.", i.Descricao, question)
	}
	if i.Frequencia == "pontual" {
		i.HorarioOficial = i.Data + " " + i.Horario + ":00"
	}
	reply := s.createEventoFromIntent(ctx, i)
	if pending && strings.HasPrefix(reply, "✅") {
		_ = s.db.DeletePendingConfirmation(ctx, chat)
	}
	return reply
}

func (s *Server) handleEventSlot(ctx context.Context, chat int64, text string, p *database.ConfirmacaoPendente) (bool, string) {
	clean := strings.Trim(synonyms.RemoveAccents(strings.ToLower(text)), " .!?")
	if clean == "cancelar" || clean == "cancele" || clean == "cancela" || clean == "nao" {
		_ = s.db.DeletePendingConfirmation(ctx, chat)
		return true, "Cadastro cancelado. Nenhum compromisso foi criado."
	}
	var i nlu.IntentResult
	if err := json.Unmarshal([]byte(p.NovoEventoJSON), &i); err != nil {
		return true, "⚠️ Não foi possível recuperar o compromisso."
	}
	switch p.Tipo {
	case "nome_evento":
		i.Descricao = strings.TrimSpace(text)
	case "data_evento":
		day, err := s.taskDate(clean)
		if err != nil {
			return true, "Informe hoje, amanhã ou uma data AAAA-MM-DD."
		}
		i.Data = day
	case "dia_semana_evento":
		for d, name := range schedule.Weekdays {
			if strings.TrimSuffix(synonyms.RemoveAccents(strings.ToLower(name)), "-feira") == strings.TrimSuffix(clean, "-feira") {
				i.DiasSemana = []int{d}
				break
			}
		}
	case "dia_mes_evento":
		d, err := strconv.Atoi(clean)
		if err != nil || d < 1 || d > 31 {
			return true, "Informe um dia de 1 a 31."
		}
		i.DiaMes = &d
	case "hora_evento":
		i.Horario = slotClock(clean)
		if _, err := time.Parse("15:04", i.Horario); err != nil {
			return true, "Qual o horário de início? Exemplo: 14:30."
		}
	case "duracao_evento", "trajeto_evento", "preparo_evento":
		minutes, ok := slotMinutes(clean, p.Tipo != "duracao_evento")
		if !ok {
			_, q := eventSlot(&i)
			return true, q + " Responda só com o tempo ou diga cancelar."
		}
		switch p.Tipo {
		case "duracao_evento":
			i.DuracaoMin = minutes
		case "trajeto_evento":
			i.EstimativaDeslocamentoMin = &minutes
		case "preparo_evento":
			i.EstimativaPreparoMin = &minutes
		}
	default:
		return false, ""
	}
	return true, s.advanceEvent(ctx, chat, &i, true)
}

func slotClock(clean string) string {
	if clean == "meia-noite" || clean == "meio-dia" {
		return extractRoutineTime(clean)
	}
	if !eventTimeOnly.MatchString(clean) {
		return ""
	}
	return extractRoutineTime("as " + strings.TrimPrefix(strings.TrimPrefix(clean, "as "), "pelas "))
}
