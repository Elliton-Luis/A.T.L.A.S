package server

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"atlas/pkg/database"
	"atlas/pkg/synonyms"
	"atlas/pkg/telegram"
)

const resetInstructions = "Para iniciar, envie /reset_banco na conversa privada com o ATLAS."

func requestsDatabaseReset(text string) bool {
	if strings.EqualFold(strings.TrimSpace(text), "/reset_banco") {
		return true
	}
	tokens := synonyms.TokenizeAndCanonicalize(text)
	for len(tokens) > 0 {
		switch tokens[0] {
		case "atlas", "quero", "pode", "preciso", "por", "favor":
			tokens = tokens[1:]
		default:
			switch strings.Join(tokens, " ") {
			case "apagar o banco", "apagar meu banco", "apagar banco", "apagar o banco de dados", "apagar banco de dados", "apagar o banco do atlas":
				return true
			}
			return false
		}
	}
	return false
}

// Called before command dispatch and NLU so destructive confirmation cannot
// originate from an intent, attachment, forwarded content or chat history.
func (s *Server) handleDatabaseReset(ctx context.Context, msg *telegram.Message, transcript string) bool {
	args := strings.Fields(msg.Text)
	confirm := len(args) > 0 && strings.EqualFold(args[0], "/confirmar_reset")
	start := requestsDatabaseReset(msg.Text) || (msg.Text == "" && transcript != "" && requestsDatabaseReset(transcript))
	if !start && !confirm {
		return false
	}
	if msg.Chat.Type != "private" || msg.Chat.ID != s.cfg.TelegramChatID || msg.From == nil || msg.From.ID != msg.Chat.ID ||
		msg.ForwardFrom != nil || msg.ForwardSenderName != "" || msg.ForwardDate != 0 || len(msg.ForwardOrigin) != 0 {
		return true
	}
	reply := func(text string) { _ = s.tg.SendPlainMessage(ctx, msg.Chat.ID, text) }
	if age := time.Since(time.Unix(msg.Date, 0)); age > 5*time.Minute || age < -time.Minute {
		reply("Mensagem expirada. " + resetInstructions)
		return true
	}
	if start {
		code := rand.Text()
		if err := s.db.RequestSchemaReset(ctx, msg.Chat.ID, code); err != nil {
			reply("Não foi possível preparar o reset.")
			return true
		}
		kind := "SQLite"
		if s.cfg.TursoDatabaseURL != "" {
			kind = "Turso"
		}
		reply("Isso apaga todos os dados do banco " + kind + " usado por este bot e recria o esquema. Se esse banco é dedicado ao ATLAS, pause o cron e confirme em até 5 minutos, por texto:\n/confirmar_reset " + code)
		return true
	}
	if len(args) != 2 {
		reply(resetInstructions)
		return true
	}
	switch err := s.db.ConfirmSchemaReset(ctx, msg.Chat.ID, args[1]); {
	case errors.Is(err, database.ErrResetConfirmation):
		reply("Código inválido ou expirado. " + resetInstructions)
	case err != nil:
		reply("Não consegui confirmar o resultado do reset. Verifique os dados antes de tentar novamente.")
	default:
		reply("Banco zerado. Esquema recriado e rotinas padrão restauradas. Você já pode reativar o cron.")
	}
	return true
}
