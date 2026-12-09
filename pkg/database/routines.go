package database

// Proactive routines: reminders and automations.

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

type RotinaProativa struct {
	ID             int64
	Nome           string
	Horario        string
	Tipo           string
	PromptCustom   *string
	Ativo          int
	UltimaExecucao *string
	CriadoEm       string
}

// GetActiveRoutines returns all active proactive routines.
func (db *DB) GetActiveRoutines(ctx context.Context) ([]RotinaProativa, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, nome, horario, tipo, prompt_custom, ativo, ultima_execucao, criado_em
		FROM rotinas_proativas
		WHERE ativo = 1
		ORDER BY horario ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []RotinaProativa
	for rows.Next() {
		var r RotinaProativa
		if err := rows.Scan(&r.ID, &r.Nome, &r.Horario, &r.Tipo, &r.PromptCustom, &r.Ativo, &r.UltimaExecucao, &r.CriadoEm); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, nil
}

// GetAllRoutines returns all proactive routines (active or inactive).
func (db *DB) GetAllRoutines(ctx context.Context) ([]RotinaProativa, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, nome, horario, tipo, prompt_custom, ativo, ultima_execucao, criado_em
		FROM rotinas_proativas
		ORDER BY horario ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []RotinaProativa
	for rows.Next() {
		var r RotinaProativa
		if err := rows.Scan(&r.ID, &r.Nome, &r.Horario, &r.Tipo, &r.PromptCustom, &r.Ativo, &r.UltimaExecucao, &r.CriadoEm); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, nil
}

// InsertRoutine adds a new daily routine / custom reminder.
func (db *DB) InsertRoutine(ctx context.Context, nome, horario, tipo string, promptCustom *string) (int64, error) {
	if _, err := time.Parse("15:04", horario); err != nil {
		return 0, fmt.Errorf("horário inválido: %s", horario)
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO rotinas_proativas (nome, horario, tipo, prompt_custom, ativo)
		VALUES (?, ?, ?, ?, 1)
	`, nome, horario, tipo, promptCustom)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// DeleteRoutineByName searches and removes a routine by matching text.
func (db *DB) DeleteRoutineByName(ctx context.Context, term string) (string, error) {
	var id int64
	var nome string
	err := db.QueryRowContext(ctx, "SELECT id, nome FROM rotinas_proativas WHERE nome LIKE ? OR prompt_custom LIKE ? LIMIT 1", "%"+term+"%", "%"+term+"%").Scan(&id, &nome)
	if err != nil {
		return "", err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM rotinas_proativas WHERE id = ?", id)
	return nome, err
}

// GetLatestRoutine returns the most recently created routine.
func (db *DB) GetLatestRoutine(ctx context.Context) (*RotinaProativa, error) {
	var r RotinaProativa
	err := db.QueryRowContext(ctx, `
		SELECT id, nome, horario, tipo, prompt_custom, ativo, ultima_execucao, criado_em
		FROM rotinas_proativas
		ORDER BY id DESC LIMIT 1
	`).Scan(&r.ID, &r.Nome, &r.Horario, &r.Tipo, &r.PromptCustom, &r.Ativo, &r.UltimaExecucao, &r.CriadoEm)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// DeleteRoutine deletes a routine by ID.
func (db *DB) DeleteRoutine(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, "DELETE FROM rotinas_proativas WHERE id = ?", id)
	return err
}

// CountAllRoutines returns total number of active/inactive routines in the database.
func (db *DB) CountAllRoutines(ctx context.Context) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM rotinas_proativas").Scan(&count)
	return count, err
}

// ClearAllRoutines deletes all routines/lembretes from database.
func (db *DB) ClearAllRoutines(ctx context.Context) (int64, error) {
	res, err := db.ExecContext(ctx, "DELETE FROM rotinas_proativas")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UpdateReminderText preserves the schedule and restricts the update to literal reminders.
func (db *DB) UpdateReminderText(ctx context.Context, id int64, name, payload string) error {
	res, err := db.ExecContext(ctx, "UPDATE rotinas_proativas SET nome=?,prompt_custom=? WHERE id=? AND tipo='lembrete'", name, payload, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}

// UpdateRoutineTime changes the scheduled hour of a routine.
func (db *DB) UpdateRoutineTime(ctx context.Context, id int64, newTime string) error {
	if _, err := time.Parse("15:04", newTime); err != nil {
		return fmt.Errorf("horário inválido: %s", newTime)
	}
	_, err := db.ExecContext(ctx, "UPDATE rotinas_proativas SET horario = ? WHERE id = ?", newTime, id)
	return err
}

func (db *DB) SetRoutineActive(ctx context.Context, id int64, active bool) error {
	value := 0
	if active {
		value = 1
	}
	result, err := db.ExecContext(ctx, "UPDATE rotinas_proativas SET ativo = ? WHERE id = ?", value, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ToggleRoutine enables or disables a routine.
func (db *DB) ToggleRoutine(ctx context.Context, id int64) (bool, error) {
	var current int
	if err := db.QueryRowContext(ctx, "SELECT ativo FROM rotinas_proativas WHERE id = ?", id).Scan(&current); err != nil {
		return false, err
	}
	newStatus := 1
	if current == 1 {
		newStatus = 0
	}
	_, err := db.ExecContext(ctx, "UPDATE rotinas_proativas SET ativo = ? WHERE id = ?", newStatus, id)
	return newStatus == 1, err
}

// MarkRoutineExecuted sets the last execution date for today to prevent multiple executions.
func (db *DB) MarkRoutineExecuted(ctx context.Context, id int64, execDate string) error {
	_, err := db.ExecContext(ctx, "UPDATE rotinas_proativas SET ultima_execucao = ? WHERE id = ?", execDate, id)
	return err
}
