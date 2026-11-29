package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

var ErrResetConfirmation = errors.New("confirmação de reset inválida ou expirada")

func resetKey(chatID int64) string { return fmt.Sprintf("maintenance:reset:%d", chatID) }

func (db *DB) RequestSchemaReset(ctx context.Context, chatID int64, code string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO execucoes (chave, estado) VALUES (?, ?)
		ON CONFLICT(chave) DO UPDATE SET estado=excluded.estado, criado_em=CURRENT_TIMESTAMP`, resetKey(chatID), code)
	return err
}

func (db *DB) ConfirmSchemaReset(ctx context.Context, chatID int64, code string) error {
	return resetSchema(ctx, db.DB, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `DELETE FROM execucoes WHERE chave=? AND estado=?
			AND criado_em > datetime('now', '-5 minutes')`, resetKey(chatID), code)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrResetConfirmation
		}
		return nil
	})
}

// ResetLocalSchema replaces all user tables and views in an existing, dedicated SQLite database.
func ResetLocalSchema(ctx context.Context, path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("informe o arquivo SQLite")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	uri := url.URL{Scheme: "file", Path: abs, RawQuery: "mode=rw&_pragma=foreign_keys(OFF)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return err
	}
	defer db.Close()
	return resetSchema(ctx, db, nil)
}

// ResetTursoSchema only opens a remote database when its configured hostname
// matches the one explicitly selected by the operator. Never return DSN errors.
func ResetTursoSchema(ctx context.Context, rawURL, token, host string) error {
	uri, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || host == "" || !strings.EqualFold(uri.Host, host) || uri.User != nil || (uri.Path != "" && uri.Path != "/") ||
		(uri.Scheme != "libsql" && uri.Scheme != "https" && uri.Scheme != "wss") {
		return fmt.Errorf("o host informado deve corresponder ao TURSO_DATABASE_URL remoto")
	}
	db, err := sql.Open("libsql", tursoDSN(rawURL, token))
	if err == nil {
		defer db.Close()
		err = resetSchema(ctx, db, nil)
	}
	if err != nil {
		return fmt.Errorf("reset Turso não confirmado; verifique as permissões e o estado do banco antes de repetir")
	}
	return nil
}

func resetSchema(ctx context.Context, db *sql.DB, authorize func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if authorize != nil {
		if err := authorize(tx); err != nil {
			return err
		}
	}
	// Remove views first and tables in reverse creation order (children before
	// parents in the ATLAS schema). Attached indexes and triggers drop with them.
	rows, err := tx.QueryContext(ctx, `SELECT type, name FROM sqlite_schema
		WHERE type IN ('view', 'table') AND name NOT GLOB 'sqlite_*'
		ORDER BY type DESC, rowid DESC`)
	if err != nil {
		return err
	}
	var drops []string
	for rows.Next() {
		var kind, name string
		if err := rows.Scan(&kind, &name); err != nil {
			rows.Close()
			return err
		}
		drops = append(drops, `DROP `+kind+` IF EXISTS "`+strings.ReplaceAll(name, `"`, `""`)+`"`)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, ddl := range drops {
		if _, err := tx.ExecContext(ctx, ddl); err != nil {
			return fmt.Errorf("remover estrutura antiga: %w", err)
		}
	}
	// libSQL can wrap multi-statement calls in its own transaction. Send one
	// statement at a time; the shared bootstrap SQL contains only simple DDL.
	for _, ddl := range strings.Split(schema+expensesSchema, ";") {
		if ddl = strings.TrimSpace(ddl); ddl != "" {
			if _, err := tx.ExecContext(ctx, ddl); err != nil {
				return fmt.Errorf("recriar estrutura do ATLAS: %w", err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, defaultRoutinesSQL); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO execucoes (chave, estado) VALUES (?, 'enviado')`, routineBootstrapKey); err != nil {
		return err
	}
	return tx.Commit()
}
