package server

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"atlas/pkg/database"
	"atlas/pkg/nlu"
	"atlas/pkg/synonyms"
)

// Match the requested operation before inspecting words in its subject. For
// example, "debate sobre apagar lembretes" must not start a bulk deletion.
var debateRequest = regexp.MustCompile(`(?i)^(?:debata|vamos debater|quero debater|(?:fa[çc]a|inicie|quero|promova) (?:um )?debate|debate)(?:\s+(?:sobre\s+)?(.+))?$`)
var scheduledDelete = regexp.MustCompile(`(?i)^(?:apague|apagar|exclua|excluir|remova|remover|cancele|cancelar|delete)\s+(?:o |a )?(lembrete|compromisso|evento|automa[çc][aã]o)\s+(?:id\s*)?#?(\d+)[.!]?$`)
var namedPause = regexp.MustCompile(`(?i)^(?:cancele|cancela|cancelar|pause|pausa|pausar|desative|desativa|desativar|suspenda|suspende|suspender)\s+(?:o\s+|a\s+)?(aviso|lembrete|notifica[çc][aã]o|envio|automa[çc][aã]o)\s+(?:(?:de|do|da|para|pra)\s+)?(.+)$`)
var scheduledEdit = regexp.MustCompile(`(?i)^(?:mude|altere|troque|ajuste)\s+(?:o hor[aá]rio d[oa] |o |a )?(lembrete|automa[çc][aã]o)\s+(?:id\s*)?#?(\d+)\s+para\s+(?:[àa]s\s+)?(\d{1,2}(?::\d{2}|h(?:\d{2})?)?)[.!]?$`)

const reminderPrefix = `(?i)^(?:me (?:lembre|lembra|avise)|lembre-me|(?:crie|criar|quero) (?:um )?lembrete)\s+`
const reminderDay = `(?:(?:s[oó]|apenas|somente)\s+)?(?:(?:para|pra)\s+)?(hoje|amanh[ãa])`
const reminderHour = `(?:\s+[àa]s)?\s+(\d{1,2}(?::\d{2}|h(?:\d{2})?)?)`

var reminderFirst = regexp.MustCompile(reminderPrefix + reminderDay + reminderHour + `\s+(?:de |para |pra )?(.+)$`)
var messageFirst = regexp.MustCompile(reminderPrefix + `(?:de |para |pra )?(.+?)\s+` + reminderDay + reminderHour + `[.!]?$`)
var recurringWords = regexp.MustCompile(`\b(todo[s]?|toda[s]?|diariamente|diari[oa]|semanal(?:mente)?|segundas|tercas|quartas|quintas|sextas|sabados|domingos)\b`)
var relativeReminderDay = regexp.MustCompile(`\b(hoje|amanha)\b`)

func spokenCommand(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if m := debateRequest.FindStringSubmatch(text); m != nil {
		return strings.TrimSpace("/swarm " + m[1]), true
	}
	if m := scheduledDelete.FindStringSubmatch(text); m != nil {
		kind := synonyms.RemoveAccents(strings.ToLower(m[1]))
		if kind == "evento" {
			kind = "compromisso"
		}
		return "/" + kind + " " + m[2] + " excluir", true
	}
	if m := namedPause.FindStringSubmatch(text); m != nil {
		kind := synonyms.RemoveAccents(strings.ToLower(m[1]))
		if kind != "lembrete" && kind != "automacao" {
			kind = "envio"
		}
		name := scheduledName(m[2])
		// Keep the existing parser for requests qualifying an automated feed
		// by frequency, such as "cancele o envio diário da liturgia".
		if !strings.HasPrefix(name, "diario ") && !strings.HasPrefix(name, "diaria ") && !strings.HasPrefix(name, "semanal ") {
			return "/pausar_envio " + kind + " " + m[2], true
		}
	}
	if m := scheduledEdit.FindStringSubmatch(text); m != nil {
		if hour := extractRoutineTime("as " + m[3]); hour != "" {
			return "/" + synonyms.RemoveAccents(strings.ToLower(m[1])) + " " + m[2] + " horario " + hour, true
		}
	}
	clean := synonyms.RemoveAccents(strings.ToLower(text))
	switch strings.Join(synonyms.TokenizeAndCanonicalize(clean), " ") {
	case "saudacao", "saudacao atlas", "atlas saudacao", "bom dia", "boa tarde", "boa noite", "e ai", "tudo bem":
		return "/oi", true
	}
	if !recurringWords.MatchString(clean) && !strings.Contains(clean, "depois de amanha") {
		if lead := reminderLead.FindStringIndex(text); lead != nil {
			argument := text[lead[1]:]
			if _, _, ok := parseRelativeReminder(argument); ok {
				return "/lembrete criar " + argument, true
			}
		}
		var day, clock, msg string
		if m := reminderFirst.FindStringSubmatch(text); m != nil {
			day, clock, msg = m[1], m[2], m[3]
		} else if m := messageFirst.FindStringSubmatch(text); m != nil {
			day, clock, msg = m[2], m[3], m[1]
		}
		// Leave day periods and more complex expressions to NLU rather than
		// stripping "da noite" from the time and treating it as message content.
		if day != "" && !strings.HasPrefix(strings.ToLower(msg), "da ") {
			if h := extractRoutineTime("as " + clock); h != "" {
				return "/lembrete criar " + strings.ToLower(day) + " " + h + " " + msg, true
			}
		}
	}
	// Broader natural phrasing: any creation verb, spoken clocks ("meio dia e
	// vinte", "às duas e quinze da tarde"), commas from transcription and no day.
	if cmd, ok := parseSpokenReminder(text); ok {
		return cmd, true
	}
	return "", false
}

func (s *Server) reminderFromText(ctx context.Context, chat int64, i *nlu.IntentResult, text string) string {
	clean := synonyms.RemoveAccents(strings.ToLower(text))
	if extractRoutineTime(clean) == "" && !strings.Contains(clean, "daqui") {
		i.Horario = ""
	}
	if !recurringWords.MatchString(clean) {
		if day := relativeReminderDay.FindString(clean); day != "" && !strings.Contains(clean, "depois de amanha") {
			i.Frequencia = "pontual"
			i.Data = day
			i.DiasSemana = nil
			i.DiaSemana = nil
		}
		if i.Frequencia == "" || i.Frequencia == "diario" {
			i.Frequencia = "pontual"
		}
	}
	if i.Frequencia == "pontual" && i.Data != "" {
		if day, err := s.taskDate(i.Data); err == nil {
			i.Data = day
		}
	}
	return s.advanceReminder(ctx, chat, i, false)
}

func (s *Server) advanceReminder(ctx context.Context, chat int64, i *nlu.IntentResult, pending bool) string {
	slot, question := "", ""
	_, err := time.Parse("15:04", i.Horario)
	switch {
	case strings.TrimSpace(i.Mensagem) == "":
		slot, question = "mensagem_lembrete", "Qual mensagem quer receber?"
	case i.Frequencia == "pontual" && i.Data == "":
		slot, question = "data_lembrete", "Em qual dia devo enviar o lembrete?"
	case err != nil:
		slot, question = "hora_lembrete", "A que horas devo enviar o lembrete?"
	}
	if slot != "" {
		body, err := json.Marshal(i)
		if err != nil || s.db.SavePendingConfirmation(ctx, chat, slot, 0, string(body)) != nil {
			return "⚠️ Não foi possível guardar o lembrete."
		}
		return question + " Para desistir, diga cancelar."
	}
	reply := s.createReminder(ctx, i)
	if pending && strings.HasPrefix(reply, "✅") {
		_ = s.db.DeletePendingConfirmation(ctx, chat)
	}
	return reply
}

func (s *Server) handleReminderSlot(ctx context.Context, chat int64, text string, p *database.ConfirmacaoPendente) string {
	clean := synonyms.RemoveAccents(strings.ToLower(strings.TrimSpace(text)))
	if clean == "cancelar" || clean == "cancela" || clean == "nao" {
		_ = s.db.DeletePendingConfirmation(ctx, chat)
		return "Lembrete cancelado."
	}
	var i nlu.IntentResult
	if err := json.Unmarshal([]byte(p.NovoEventoJSON), &i); err != nil {
		return "⚠️ Não foi possível recuperar o lembrete."
	}
	switch p.Tipo {
	case "mensagem_lembrete":
		i.Mensagem = text
	case "data_lembrete":
		day, err := s.taskDate(clean)
		if err != nil {
			return "Informe hoje, amanhã ou uma data AAAA-MM-DD."
		}
		i.Data = day
	case "hora_lembrete":
		i.Horario = slotClock(clean)
	}
	return s.advanceReminder(ctx, chat, &i, true)
}
