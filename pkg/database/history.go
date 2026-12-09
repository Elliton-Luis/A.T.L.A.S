package database

// Conversation history, token usage and pending confirmations.

import (
	"context"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

type ChatMessage struct {
	ID       int64
	Role     string
	Content  string
	CriadoEm string
}

type TokenStats struct {
	TotalHoje int
	TotalMes  int
	TotalGroq int
	TotalNv   int
}

// RecordHistory stores conversation context for LLM sliding window.
func (db *DB) RecordHistory(ctx context.Context, role, content string) error {
	_, err := db.ExecContext(ctx, "INSERT INTO historico_chat (role, content) VALUES (?, ?)", role, content)
	return err
}

// GetRecentHistory fetches the last N messages for LLM context.
func (db *DB) GetRecentHistory(ctx context.Context, limit int) ([]ChatMessage, error) {
	rows, err := db.QueryContext(ctx, "SELECT id, role, content, criado_em FROM historico_chat ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []ChatMessage
	for rows.Next() {
		var m ChatMessage
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &m.CriadoEm); err != nil {
			return nil, err
		}
		list = append(list, m)
	}

	// Reverse so oldest is first
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	return list, nil
}

// RecordTokenUsage logs tokens consumed by a request.
func (db *DB) RecordTokenUsage(ctx context.Context, provedor, modelo string, inTok, outTok, totalTok int) error {
	if totalTok <= 0 {
		totalTok = inTok + outTok
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO uso_tokens (provedor, modelo, tokens_entrada, tokens_saida, total_tokens)
		VALUES (?, ?, ?, ?, ?)
	`, provedor, modelo, inTok, outTok, totalTok)
	return err
}

// GetTokenStats calculates token consumption for today, this month, and per provider.
func (db *DB) GetTokenStats(ctx context.Context, todayStr, monthStr string) (*TokenStats, error) {
	stats := &TokenStats{}

	// Total today
	_ = db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(total_tokens), 0)
		FROM uso_tokens
		WHERE DATE(criado_em) = DATE(?)
	`, todayStr).Scan(&stats.TotalHoje)

	// Total this month
	_ = db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(total_tokens), 0)
		FROM uso_tokens
		WHERE strftime('%Y-%m', criado_em) = ?
	`, monthStr).Scan(&stats.TotalMes)

	// Groq total
	_ = db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(total_tokens), 0)
		FROM uso_tokens
		WHERE provedor = 'groq'
	`).Scan(&stats.TotalGroq)

	// NVIDIA total
	_ = db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(total_tokens), 0)
		FROM uso_tokens
		WHERE provedor = 'nvidia'
	`).Scan(&stats.TotalNv)

	return stats, nil
}

// ConfirmacaoPendente guarda uma confirmação pendente de substituição ou ação sensível.
type ConfirmacaoPendente struct {
	ChatID         int64  `json:"chat_id"`
	Tipo           string `json:"tipo"`
	EventoID       int64  `json:"evento_id"`
	NovoEventoJSON string `json:"novo_evento_json"`
	CriadoEm       string `json:"criado_em"`
}

// SavePendingConfirmation grava ou atualiza uma confirmação pendente para o chat.
func (db *DB) SavePendingConfirmation(ctx context.Context, chatID int64, tipo string, eventoID int64, novoEventoJSON string) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO confirmacoes_pendentes (chat_id, tipo, evento_id, novo_evento_json, criado_em)
		VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(chat_id) DO UPDATE SET
			tipo = excluded.tipo,
			evento_id = excluded.evento_id,
			novo_evento_json = excluded.novo_evento_json,
			criado_em = CURRENT_TIMESTAMP
	`, chatID, tipo, eventoID, novoEventoJSON)
	return err
}

// GetPendingConfirmation recupera a confirmação pendente do chat.
func (db *DB) GetPendingConfirmation(ctx context.Context, chatID int64) (*ConfirmacaoPendente, error) {
	var c ConfirmacaoPendente
	err := db.QueryRowContext(ctx, `
		SELECT chat_id, tipo, evento_id, novo_evento_json, criado_em
		FROM confirmacoes_pendentes
		WHERE chat_id = ?
	`, chatID).Scan(&c.ChatID, &c.Tipo, &c.EventoID, &c.NovoEventoJSON, &c.CriadoEm)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// DeletePendingConfirmation remove a confirmação pendente do chat.
func (db *DB) DeletePendingConfirmation(ctx context.Context, chatID int64) error {
	_, err := db.ExecContext(ctx, "DELETE FROM confirmacoes_pendentes WHERE chat_id = ?", chatID)
	return err
}
