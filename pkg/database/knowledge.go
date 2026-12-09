package database

// Ideas, goals and permanent user memory.

import (
	"context"
	"fmt"
	"strings"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

type Objetivo struct {
	ID           int64
	Titulo       string
	Prazo        *string
	ProgressoPct int
	Status       string
	CriadoEm     string
}

type Ideia struct {
	ID                      int64
	Titulo                  string
	Conteudo                string
	SumaExecutiva           string
	QuestionamentoSocratico string
	Status                  string
	CriadoEm                string
	AtualizadoEm            string
}

type MemoriaUsuario struct {
	ID           int64
	Chave        string
	Valor        string
	AtualizadoEm string
}

// InsertIdeia saves an idea with socratic questioning and executive summary.
func (db *DB) InsertIdeia(ctx context.Context, titulo, conteudo, suma, socraticQuestion string) (int64, error) {
	if suma == "" {
		suma = conteudo
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO ideias (titulo, conteudo, suma_executiva, questionamento_socratico)
		VALUES (?, ?, ?, ?)
	`, titulo, conteudo, suma, socraticQuestion)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// AppendToIdeia concatenates a new thought bullet and updates the accumulated executive summary.
func (db *DB) AppendToIdeia(ctx context.Context, id int64, novoPonto, novaSuma string) error {
	var currentConteudo string
	_ = db.QueryRowContext(ctx, "SELECT conteudo FROM ideias WHERE id = ?", id).Scan(&currentConteudo)

	updatedConteudo := currentConteudo
	if updatedConteudo != "" {
		updatedConteudo += "\n"
	}
	updatedConteudo += "• " + novoPonto

	_, err := db.ExecContext(ctx, `
		UPDATE ideias
		SET conteudo = ?, suma_executiva = ?, atualizado_em = CURRENT_TIMESTAMP
		WHERE id = ?
	`, updatedConteudo, novaSuma, id)
	return err
}

// GetLatestActiveIdeia returns the most recently updated idea.
func (db *DB) GetLatestActiveIdeia(ctx context.Context) (*Ideia, error) {
	row := db.QueryRowContext(ctx, `
		SELECT id, titulo, conteudo, COALESCE(suma_executiva, ''), questionamento_socratico, status, criado_em, COALESCE(atualizado_em, criado_em)
		FROM ideias
		WHERE status != 'descartada'
		ORDER BY id DESC
		LIMIT 1
	`)
	var i Ideia
	if err := row.Scan(&i.ID, &i.Titulo, &i.Conteudo, &i.SumaExecutiva, &i.QuestionamentoSocratico, &i.Status, &i.CriadoEm, &i.AtualizadoEm); err != nil {
		return nil, err
	}
	return &i, nil
}

// GetIdeiaByID returns an idea by its numeric ID.
func (db *DB) GetIdeiaByID(ctx context.Context, id int64) (*Ideia, error) {
	row := db.QueryRowContext(ctx, `
		SELECT id, titulo, conteudo, COALESCE(suma_executiva, ''), questionamento_socratico, status, criado_em, COALESCE(atualizado_em, criado_em)
		FROM ideias
		WHERE id = ?
	`, id)
	var i Ideia
	if err := row.Scan(&i.ID, &i.Titulo, &i.Conteudo, &i.SumaExecutiva, &i.QuestionamentoSocratico, &i.Status, &i.CriadoEm, &i.AtualizadoEm); err != nil {
		return nil, err
	}
	return &i, nil
}

// InsertObjetivo saves a goal.
func (db *DB) InsertObjetivo(ctx context.Context, titulo string, prazo *string) (int64, error) {
	res, err := db.ExecContext(ctx, `
		INSERT INTO objetivos (titulo, prazo)
		VALUES (?, ?)
	`, titulo, prazo)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// FindGoalByTitle searches an active goal by title term.
func (db *DB) FindGoalByTitle(ctx context.Context, term string) (int64, string, error) {
	var id int64
	var title string
	err := db.QueryRowContext(ctx, "SELECT id, titulo FROM objetivos WHERE titulo LIKE ? AND status = 'ativo' ORDER BY id DESC LIMIT 1", "%"+term+"%").Scan(&id, &title)
	return id, title, err
}

// GetActiveGoals returns active goals.
func (db *DB) GetActiveGoals(ctx context.Context, limit int) ([]Objetivo, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, titulo, prazo, progresso_pct, status, criado_em
		FROM objetivos
		WHERE status = 'ativo'
		ORDER BY prazo ASC NULLS LAST
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Objetivo
	for rows.Next() {
		var g Objetivo
		if err := rows.Scan(&g.ID, &g.Titulo, &g.Prazo, &g.ProgressoPct, &g.Status, &g.CriadoEm); err != nil {
			return nil, err
		}
		list = append(list, g)
	}
	return list, nil
}

// GetRecentIdeas returns recent ideas.
func (db *DB) GetRecentIdeas(ctx context.Context, limit int) ([]Ideia, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, titulo, conteudo, COALESCE(suma_executiva, ''), questionamento_socratico, status, criado_em, COALESCE(atualizado_em, criado_em)
		FROM ideias
		ORDER BY id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Ideia
	for rows.Next() {
		var i Ideia
		if err := rows.Scan(&i.ID, &i.Titulo, &i.Conteudo, &i.SumaExecutiva, &i.QuestionamentoSocratico, &i.Status, &i.CriadoEm, &i.AtualizadoEm); err != nil {
			return nil, err
		}
		list = append(list, i)
	}
	return list, nil
}

// SaveUserMemory persists a fact or preference about the user into long-term memory.
func (db *DB) SaveUserMemory(ctx context.Context, chave, valor string) error {
	chave = strings.ToLower(strings.TrimSpace(chave))
	valor = strings.TrimSpace(valor)
	if chave == "" || valor == "" {
		return fmt.Errorf("chave e valor de memoria nao podem ser vazios")
	}

	_, err := db.ExecContext(ctx, `
		INSERT INTO memoria_usuario (chave, valor, atualizado_em)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(chave) DO UPDATE SET valor = excluded.valor, atualizado_em = CURRENT_TIMESTAMP
	`, chave, valor)
	return err
}

// GetAllUserMemories returns all stored facts about the user.
func (db *DB) GetAllUserMemories(ctx context.Context) ([]MemoriaUsuario, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, chave, valor, atualizado_em
		FROM memoria_usuario
		ORDER BY chave ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []MemoriaUsuario
	for rows.Next() {
		var m MemoriaUsuario
		if err := rows.Scan(&m.ID, &m.Chave, &m.Valor, &m.AtualizadoEm); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, nil
}

// DeleteUserMemory removes a stored memory key.
func (db *DB) DeleteUserMemory(ctx context.Context, chave string) error {
	chave = strings.ToLower(strings.TrimSpace(chave))
	_, err := db.ExecContext(ctx, "DELETE FROM memoria_usuario WHERE chave = ?", chave)
	return err
}

// UpdateGoalProgress updates a goal's completion percentage.
func (db *DB) UpdateGoalProgress(ctx context.Context, id int64, progress int) error {
	if progress > 100 {
		progress = 100
	}
	if progress < 0 {
		progress = 0
	}
	status := "ativo"
	if progress == 100 {
		status = "concluido"
	}
	_, err := db.ExecContext(ctx, "UPDATE objetivos SET progresso_pct = ?, status = ? WHERE id = ?", progress, status, id)
	return err
}
