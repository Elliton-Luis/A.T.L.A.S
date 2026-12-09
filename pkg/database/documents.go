package database

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// LastDocument is the last convertible file the user sent, so "/epub" can
// convert it after the fact. Telegram keeps the file; only its ID is stored.
type LastDocument struct {
	FileID     string
	Name       string
	Size       int64
	ReceivedAt string
}

const lastDocumentTable = `CREATE TABLE IF NOT EXISTS ultimo_documento (
	chat_id INTEGER PRIMARY KEY,
	file_id TEXT NOT NULL,
	nome TEXT NOT NULL,
	tamanho INTEGER NOT NULL DEFAULT 0,
	recebido_em TEXT NOT NULL
)`

func (db *DB) SaveLastDocument(ctx context.Context, chatID int64, doc LastDocument) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO ultimo_documento (chat_id, file_id, nome, tamanho, recebido_em) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(chat_id) DO UPDATE SET file_id = excluded.file_id, nome = excluded.nome,
			tamanho = excluded.tamanho, recebido_em = excluded.recebido_em`,
		chatID, doc.FileID, doc.Name, doc.Size, FormatDateTime(time.Now()))
	return err
}

// GetLastDocument returns nil when nothing was sent yet.
func (db *DB) GetLastDocument(ctx context.Context, chatID int64) (*LastDocument, error) {
	var doc LastDocument
	err := db.QueryRowContext(ctx, `SELECT file_id, nome, tamanho, recebido_em FROM ultimo_documento WHERE chat_id = ?`, chatID).
		Scan(&doc.FileID, &doc.Name, &doc.Size, &doc.ReceivedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &doc, nil
}
