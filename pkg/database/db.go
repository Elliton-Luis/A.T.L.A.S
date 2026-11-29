package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
}

type Evento struct {
	ID                  int64
	Descricao           string
	HorarioOficial      string
	HorarioBuffer1      string
	HorarioBuffer2      string
	NotificadoBuffer1   int
	NotificadoBuffer2   int
	NotificadoConclusao int
	Status              string
	CriadoEm            string
	Frequencia          string // 'pontual', 'diario', 'semanal', 'mensal'
	DiaSemana           *int   // 0 = Domingo, 1 = Segunda, ..., 6 = Sábado
	DiaMes              *int   // 1 a 31 (com validação do último dia do mês)
	HorarioTime         string // "HH:MM"
	DeslocamentoMin     int
	PreparoMin          int
	UltimaNotificacaoB1 *string // "YYYY-MM-DD"
	UltimaNotificacaoB2 *string // "YYYY-MM-DD"
	UltimaConclusaoData *string // "YYYY-MM-DD"
	DuracaoMin          *int
}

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

type TokenStats struct {
	TotalHoje int
	TotalMes  int
	TotalGroq int
	TotalNv   int
}

type ChatMessage struct {
	ID       int64
	Role     string
	Content  string
	CriadoEm string
}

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

type ContaAPagar struct {
	ID              int64
	Descricao       string
	DiaVencimento   int
	DataEspecifica  *string
	Valor           float64
	Recorrente      int
	Categoria       string
	UltimoMesPago   *string
	UltimoAvisoData *string
	Ativo           int
	CriadoEm        string
}

type ContaAlert struct {
	Conta         ContaAPagar
	DiasRestantes int
	DataVenc      time.Time
}

// Open initializes the database.
// If tursoURL is non-empty, it connects to Turso (libSQL) in the cloud.
// Otherwise, it opens the local SQLite file in WAL mode.
func Open(dbPath, tursoURL, tursoToken string) (*DB, error) {
	if strings.TrimSpace(tursoURL) != "" {
		dsn := strings.TrimSpace(tursoURL)
		if strings.TrimSpace(tursoToken) != "" && !strings.Contains(dsn, "authToken=") {
			sep := "?"
			if strings.Contains(dsn, "?") {
				sep = "&"
			}
			dsn = fmt.Sprintf("%s%sauthToken=%s", dsn, sep, strings.TrimSpace(tursoToken))
		}

		db, err := sql.Open("libsql", dsn)
		if err != nil {
			return nil, fmt.Errorf("failed to open turso database: %w", err)
		}
		db.SetMaxOpenConns(10)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(time.Hour)

		wrapper := &DB{db}
		if err := wrapper.migrate(context.Background(), true); err != nil {
			db.Close()
			return nil, fmt.Errorf("failed turso database migration: %w", err)
		}
		return wrapper, nil
	}

	// Local SQLite mode
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create db directory: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL&_foreign_keys=ON", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database: %w", err)
	}

	// SQLite connection limits for file locking safety
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	// Ensure file permissions are restrictive (0600)
	if fileInfo, err := os.Stat(dbPath); err == nil {
		if fileInfo.Mode().Perm() != 0600 {
			_ = os.Chmod(dbPath, 0600)
		}
	}

	wrapper := &DB{db}
	if err := wrapper.migrate(context.Background(), false); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed database migration: %w", err)
	}

	return wrapper, nil
}

func (db *DB) migrate(ctx context.Context, isRemote bool) error {
	if !isRemote {
		_, _ = db.ExecContext(ctx, "PRAGMA journal_mode = WAL;")
	}

	schema := `
	CREATE TABLE IF NOT EXISTS eventos (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		descricao TEXT NOT NULL,
		horario_oficial DATETIME NOT NULL,
		horario_buffer_1 DATETIME,
		horario_buffer_2 DATETIME,
		notificado_buffer_1 INTEGER DEFAULT 0,
		notificado_buffer_2 INTEGER DEFAULT 0,
		notificado_conclusao INTEGER DEFAULT 0,
		status TEXT CHECK(status IN ('pendente', 'em_andamento', 'concluido', 'esquecido')) DEFAULT 'pendente',
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP,
		frequencia TEXT DEFAULT 'pontual',
		dia_semana INTEGER,
		dia_mes INTEGER,
		horario_time TEXT,
		deslocamento_min INTEGER DEFAULT 25,
		preparo_min INTEGER DEFAULT 35,
		ultima_notificacao_b1 TEXT,
		ultima_notificacao_b2 TEXT,
		ultima_conclusao_data TEXT
		,duracao_min INTEGER
	);

	CREATE TABLE IF NOT EXISTS objetivos (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		titulo TEXT NOT NULL,
		prazo DATETIME,
		progresso_pct INTEGER DEFAULT 0,
		status TEXT CHECK(status IN ('ativo', 'concluido', 'pausado')) DEFAULT 'ativo',
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS ideias (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		titulo TEXT NOT NULL,
		conteudo TEXT NOT NULL,
		suma_executiva TEXT NOT NULL DEFAULT '',
		questionamento_socratico TEXT,
		status TEXT CHECK(status IN ('bruta', 'refinada', 'descartada', 'em_execucao')) DEFAULT 'bruta',
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP,
		atualizado_em DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS memoria_usuario (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		chave TEXT UNIQUE NOT NULL,
		valor TEXT NOT NULL,
		atualizado_em DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS uso_tokens (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		provedor TEXT NOT NULL,
		modelo TEXT NOT NULL,
		tokens_entrada INTEGER DEFAULT 0,
		tokens_saida INTEGER DEFAULT 0,
		total_tokens INTEGER DEFAULT 0,
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS historico_chat (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		role TEXT CHECK(role IN ('user', 'assistant')) NOT NULL,
		content TEXT NOT NULL,
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS rotinas_proativas (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		nome TEXT NOT NULL,
		horario TEXT NOT NULL, -- HH:MM
		tipo TEXT NOT NULL,    -- briefing, checkin, review, custom
		prompt_custom TEXT,
		ativo INTEGER DEFAULT 1,
		ultima_execucao TEXT,
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS confirmacoes_pendentes (
		chat_id INTEGER PRIMARY KEY,
		tipo TEXT NOT NULL,
		evento_id INTEGER NOT NULL,
		novo_evento_json TEXT NOT NULL,
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_eventos_notificacao ON eventos(
		notificado_buffer_1,
		notificado_buffer_2,
		horario_buffer_1,
		horario_buffer_2
	);

	CREATE INDEX IF NOT EXISTS idx_rotinas_ativo ON rotinas_proativas(ativo, horario);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_rotinas_action_nome ON rotinas_proativas(nome) WHERE tipo = 'action';
	CREATE TABLE IF NOT EXISTS execucoes (
		chave TEXT PRIMARY KEY,
		estado TEXT NOT NULL,
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS ocorrencias_concluidas (
		evento_id INTEGER NOT NULL REFERENCES eventos(id) ON DELETE CASCADE,
		data TEXT NOT NULL,
		PRIMARY KEY(evento_id, data)
	);
	CREATE INDEX IF NOT EXISTS idx_ocorrencias_data ON ocorrencias_concluidas(data);
	CREATE TABLE IF NOT EXISTS briefing_config (
		id INTEGER PRIMARY KEY CHECK(id = 1),
		itens_json TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS briefing_cache (
		data TEXT NOT NULL,
		chave TEXT NOT NULL,
		conteudo TEXT NOT NULL,
		expira_em TEXT NOT NULL,
		PRIMARY KEY(data, chave)
	);
	CREATE TABLE IF NOT EXISTS tarefas_diarias (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		data TEXT NOT NULL,
		descricao TEXT NOT NULL,
		chave TEXT NOT NULL,
		concluida INTEGER NOT NULL DEFAULT 0,
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP,
		concluido_em DATETIME,
		UNIQUE(data, chave)
	);
	CREATE INDEX IF NOT EXISTS idx_tarefas_data ON tarefas_diarias(data, id);
	CREATE TABLE IF NOT EXISTS planos_diarios (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		data TEXT NOT NULL,
		objetivo TEXT NOT NULL,
		chave TEXT NOT NULL,
		minutos INTEGER NOT NULL,
		dificuldade TEXT NOT NULL,
		base_tarefa_id INTEGER,
		UNIQUE(data, chave)
	);
	CREATE TABLE IF NOT EXISTS passos_plano (
		plano_id INTEGER NOT NULL REFERENCES planos_diarios(id),
		tarefa_id INTEGER PRIMARY KEY REFERENCES tarefas_diarias(id),
		ordem INTEGER NOT NULL,
		minutos INTEGER NOT NULL,
		conclusao TEXT NOT NULL,
		recurso TEXT NOT NULL DEFAULT '',
		UNIQUE(plano_id, ordem)
	);

	CREATE TABLE IF NOT EXISTS contas_a_pagar (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		descricao TEXT NOT NULL,
		dia_vencimento INTEGER NOT NULL,
		data_especifica TEXT,
		valor REAL DEFAULT 0,
		recorrente INTEGER DEFAULT 1,
		categoria TEXT DEFAULT 'outros',
		ultimo_mes_pago TEXT,
		ultimo_aviso_data TEXT,
		ativo INTEGER DEFAULT 1,
		criado_em DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_contas_ativo ON contas_a_pagar(ativo, dia_vencimento);
	`

	if _, err := db.ExecContext(ctx, schema); err != nil {
		return err
	}

	// Safe column additions for existing tables
	_, _ = db.ExecContext(ctx, "ALTER TABLE ideias ADD COLUMN suma_executiva TEXT NOT NULL DEFAULT '';")
	_, _ = db.ExecContext(ctx, "ALTER TABLE ideias ADD COLUMN atualizado_em DATETIME DEFAULT CURRENT_TIMESTAMP;")
	_, _ = db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN frequencia TEXT DEFAULT 'pontual';")
	_, _ = db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN dia_semana INTEGER;")
	_, _ = db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN dia_mes INTEGER;")
	_, _ = db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN horario_time TEXT;")
	_, _ = db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN deslocamento_min INTEGER DEFAULT 25;")
	_, _ = db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN preparo_min INTEGER DEFAULT 35;")
	_, _ = db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN ultima_notificacao_b1 TEXT;")
	_, _ = db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN ultima_notificacao_b2 TEXT;")
	_, _ = db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN ultima_conclusao_data TEXT;")
	// Existing schedules keep an unknown duration; never backfill a guessed hour.
	columns, err := db.QueryContext(ctx, "PRAGMA table_info(eventos)")
	if err != nil {
		return err
	}
	hasDuration := false
	for columns.Next() {
		var cid, notnull, pk int
		var name, typ string
		var value interface{}
		if err := columns.Scan(&cid, &name, &typ, &notnull, &value, &pk); err != nil {
			columns.Close()
			return err
		}
		if name == "duracao_min" {
			hasDuration = true
		}
	}
	err = columns.Err()
	columns.Close()
	if err != nil {
		return err
	}
	if !hasDuration {
		if _, err := db.ExecContext(ctx, "ALTER TABLE eventos ADD COLUMN duracao_min INTEGER"); err != nil {
			// Another cold-start may have added the column after our inspection.
			check, checkErr := db.QueryContext(ctx, "SELECT duracao_min FROM eventos LIMIT 0")
			if checkErr != nil {
				return err
			}
			check.Close()
		}
	}

	// Seed default routines if table is empty
	var count int
	seed, err := db.ClaimExecution(ctx, "bootstrap:rotinas:v1")
	if err != nil {
		return err
	}
	if seed {
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM rotinas_proativas").Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			defaultRoutines := []struct {
				Nome    string
				Horario string
				Tipo    string
			}{
				{"briefing_matinal", "08:00", "briefing"},
				{"checkin_tarde", "14:00", "checkin"},
				{"review_noturno", "21:30", "review"},
			}
			for _, r := range defaultRoutines {
				if _, err := db.ExecContext(ctx, `
				INSERT INTO rotinas_proativas (nome, horario, tipo, ativo)
				VALUES (?, ?, ?, 1)
			`, r.Nome, r.Horario, r.Tipo); err != nil {
					return err
				}
			}
		}
		if err := db.FinishExecution(ctx, "bootstrap:rotinas:v1"); err != nil {
			return err
		}
	}

	return nil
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

// InsertEventoCompleto saves an event with full recurrence parameters.
func (db *DB) InsertEventoCompleto(ctx context.Context, desc, officialTime, b1, b2, freq string, diaSemana, diaMes *int, horarioTime string, desloc, prep int, duration ...*int) (int64, error) {
	if freq == "" {
		freq = "pontual"
	}
	if desloc < 0 {
		desloc = 25
	}
	if prep < 0 {
		prep = 35
	}
	var durationMin *int
	if len(duration) > 0 {
		durationMin = duration[0]
	}
	ids, err := db.InsertEventSet(ctx, []Evento{{Descricao: desc, HorarioOficial: officialTime, HorarioBuffer1: b1, HorarioBuffer2: b2, Frequencia: freq, DiaSemana: diaSemana, DiaMes: diaMes, HorarioTime: horarioTime, DeslocamentoMin: desloc, PreparoMin: prep, DuracaoMin: durationMin}})
	if err != nil {
		return 0, err
	}
	return ids[0], nil
}

// InsertEvento saves an event with its calculated buffers (pontual backward compatible).
func (db *DB) InsertEvento(ctx context.Context, desc, officialTime, b1, b2 string) (int64, error) {
	return db.InsertEventoCompleto(ctx, desc, officialTime, b1, b2, "pontual", nil, nil, "", 25, 35)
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

// DeleteEvento removes an event by ID.
func (db *DB) DeleteEvento(ctx context.Context, id int64) error {
	res, err := db.ExecContext(ctx, "DELETE FROM eventos WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}

// CountAllEventos returns total number of events in the database.
func (db *DB) CountAllEventos(ctx context.Context) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM eventos").Scan(&count)
	return count, err
}

// ClearAllEventos deletes all events and returns the number of deleted rows.
func (db *DB) ClearAllEventos(ctx context.Context) (int64, error) {
	res, err := db.ExecContext(ctx, "DELETE FROM eventos")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FindEventoByDesc searches an active event by description term.
func (db *DB) FindEventoByDesc(ctx context.Context, term string) (int64, string, error) {
	var id int64
	var desc string
	err := db.QueryRowContext(ctx, "SELECT id, descricao FROM eventos WHERE descricao LIKE ? AND status = 'pendente' ORDER BY id DESC LIMIT 1", "%"+term+"%").Scan(&id, &desc)
	return id, desc, err
}

// DeleteEventosByDesc removes the occurrences of one unambiguous activity.
// The lookup and deletion share a statement, so a partial name never picks
// the most recent of two different activities.
func (db *DB) DeleteEventosByDesc(ctx context.Context, term string) (int64, string, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return 0, "", sql.ErrNoRows
	}
	rows, err := db.QueryContext(ctx, `DELETE FROM eventos WHERE status='pendente' AND descricao=(
	 SELECT MIN(descricao) FROM eventos WHERE status='pendente' AND instr(lower(descricao), lower(?)) > 0
	 HAVING COUNT(DISTINCT descricao)=1) RETURNING descricao`, term)
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	var count int64
	var desc string
	for rows.Next() {
		if err := rows.Scan(&desc); err != nil {
			return 0, "", err
		}
		count++
	}
	return count, desc, rows.Err()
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

// FindGoalByTitle searches an active goal by title term.
func (db *DB) FindGoalByTitle(ctx context.Context, term string) (int64, string, error) {
	var id int64
	var title string
	err := db.QueryRowContext(ctx, "SELECT id, titulo FROM objetivos WHERE titulo LIKE ? AND status = 'ativo' ORDER BY id DESC LIMIT 1", "%"+term+"%").Scan(&id, &title)
	return id, title, err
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

const selectEventoCols = `id, descricao, horario_oficial, COALESCE(horario_buffer_1, ''), COALESCE(horario_buffer_2, ''),
       notificado_buffer_1, notificado_buffer_2, notificado_conclusao, status, criado_em,
       COALESCE(frequencia, 'pontual'), dia_semana, dia_mes, COALESCE(horario_time, ''),
       COALESCE(deslocamento_min, 25), COALESCE(preparo_min, 35),
       ultima_notificacao_b1, ultima_notificacao_b2, ultima_conclusao_data, duracao_min`

func scanEvento(rows *sql.Rows, e *Evento) error {
	err := rows.Scan(
		&e.ID, &e.Descricao, &e.HorarioOficial, &e.HorarioBuffer1, &e.HorarioBuffer2,
		&e.NotificadoBuffer1, &e.NotificadoBuffer2, &e.NotificadoConclusao, &e.Status, &e.CriadoEm,
		&e.Frequencia, &e.DiaSemana, &e.DiaMes, &e.HorarioTime,
		&e.DeslocamentoMin, &e.PreparoMin,
		&e.UltimaNotificacaoB1, &e.UltimaNotificacaoB2, &e.UltimaConclusaoData,
		&e.DuracaoMin,
	)
	if err == nil {
		normalizeLegacyZeroBuffers(e)
	}
	return err
}

// Older inserts replaced explicit zero with 25/35 after buffers were calculated.
// A zero buffer offset cannot be produced by those positive defaults.
func normalizeLegacyZeroBuffers(event *Evento) {
	if event.HorarioTime == "" && len(event.HorarioOficial) >= 16 {
		event.HorarioTime = event.HorarioOficial[11:16]
	}
	clock := event.HorarioTime
	if clock == "" {
		clock = event.HorarioOficial
	}
	equal := func(a, b string) bool {
		if len(a) >= 16 && len(b) >= 16 {
			return strings.ReplaceAll(a[:16], "T", " ") == strings.ReplaceAll(b[:16], "T", " ")
		}
		if len(a) >= 16 {
			a = a[11:16]
		}
		if len(b) >= 16 {
			b = b[11:16]
		}
		return a != "" && a == b
	}
	if event.DeslocamentoMin == 25 && equal(event.HorarioBuffer2, clock) {
		event.DeslocamentoMin = 0
	}
	if event.PreparoMin == 35 && equal(event.HorarioBuffer1, event.HorarioBuffer2) {
		event.PreparoMin = 0
	}
}

// GetActiveRecurringEvents returns all active recurring events (diario, semanal, mensal).
func (db *DB) GetActiveRecurringEvents(ctx context.Context) ([]Evento, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM eventos
		WHERE status = 'pendente' AND frequencia IN ('diario', 'semanal', 'mensal')
		ORDER BY id ASC
	`, selectEventoCols))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Evento
	for rows.Next() {
		var e Evento
		if err := scanEvento(rows, &e); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, nil
}

// MarkRecurringB1Notified records today's date for recurring prep alert.
func (db *DB) MarkRecurringB1Notified(ctx context.Context, id int64, todayStr string) error {
	_, err := db.ExecContext(ctx, "UPDATE eventos SET ultima_notificacao_b1 = ? WHERE id = ?", todayStr, id)
	return err
}

// MarkRecurringB2Notified records today's date for recurring departure alert.
func (db *DB) MarkRecurringB2Notified(ctx context.Context, id int64, todayStr string) error {
	_, err := db.ExecContext(ctx, "UPDATE eventos SET ultima_notificacao_b2 = ? WHERE id = ?", todayStr, id)
	return err
}

// MarkRecurringCompletionNotified records today's date for recurring post-event check.
func (db *DB) MarkRecurringCompletionNotified(ctx context.Context, id int64, todayStr string) error {
	_, err := db.ExecContext(ctx, "UPDATE eventos SET ultima_conclusao_data = ? WHERE id = ?", todayStr, id)
	return err
}

// GetEventsForDay retrieves events scheduled for a specific date (YYYY-MM-DD),
// combining punctual events and active recurring events (daily, weekly, monthly) matching the date.
func (db *DB) GetEventsForDay(ctx context.Context, dateStr string) ([]Evento, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM eventos
		WHERE date(horario_oficial) = date(?) AND (frequencia IS NULL OR frequencia = 'pontual')
		ORDER BY horario_oficial ASC
	`, selectEventoCols), dateStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Evento
	for rows.Next() {
		var e Evento
		if err := scanEvento(rows, &e); err != nil {
			return nil, err
		}
		list = append(list, e)
	}

	// Now check recurring events matching this date
	completed, err := db.CompletedEventIDs(ctx, dateStr)
	if err != nil {
		return nil, err
	}
	recurring, err := db.GetActiveRecurringEvents(ctx)
	if err != nil {
		return nil, err
	}
	if err == nil && len(recurring) > 0 {
		parsedDate, parseErr := time.Parse("2006-01-02", dateStr)
		if parseErr == nil {
			weekday := int(parsedDate.Weekday())
			// Deterministic last day of this month (e.g. 28/29 Feb, 30 Apr, 31 Dec)
			ultimoDiaMes := time.Date(parsedDate.Year(), parsedDate.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()

			for _, rev := range recurring {
				match := false
				switch rev.Frequencia {
				case "diario":
					match = true
				case "semanal":
					if rev.DiaSemana != nil && *rev.DiaSemana == weekday {
						match = true
					}
				case "mensal":
					if rev.DiaMes != nil {
						targetDay := *rev.DiaMes
						if targetDay > ultimoDiaMes {
							targetDay = ultimoDiaMes
						}
						if parsedDate.Day() == targetDay {
							match = true
						}
					}
				}

				if match {
					revCopy := rev
					if completed[rev.ID] {
						revCopy.Status = "concluido"
					}
					if revCopy.HorarioTime != "" {
						revCopy.HorarioOficial = fmt.Sprintf("%s %s:00", dateStr, revCopy.HorarioTime)
					}
					list = append(list, revCopy)
				}
			}
		}
	}

	// Sort unified list by HorarioOficial ASC
	sort.SliceStable(list, func(i, j int) bool {
		return list[i].HorarioOficial < list[j].HorarioOficial
	})

	return list, nil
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

// GetPendingBuffer1Events returns events whose prep time has arrived and not yet notified.
func (db *DB) GetPendingBuffer1Events(ctx context.Context, nowStr string) ([]Evento, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM eventos
		WHERE notificado_buffer_1 = 0
		  AND COALESCE(preparo_min, 35) > 0
		  AND horario_buffer_1 IS NOT NULL
		  AND horario_buffer_1 <= ?
		  AND status = 'pendente'
		  AND (frequencia IS NULL OR frequencia = 'pontual')
	`, selectEventoCols), nowStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Evento
	for rows.Next() {
		var e Evento
		if err := scanEvento(rows, &e); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, nil
}

// GetPendingBuffer2Events returns events whose departure time has arrived and not yet notified.
func (db *DB) GetPendingBuffer2Events(ctx context.Context, nowStr string) ([]Evento, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM eventos
		WHERE notificado_buffer_2 = 0
		  AND COALESCE(deslocamento_min, 25) > 0
		  AND horario_buffer_2 IS NOT NULL
		  AND horario_buffer_2 <= ?
		  AND status = 'pendente'
		  AND (frequencia IS NULL OR frequencia = 'pontual')
	`, selectEventoCols), nowStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Evento
	for rows.Next() {
		var e Evento
		if err := scanEvento(rows, &e); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, nil
}

// GetPendingCompletionEvents returns events that finished >= 15 min ago to ask for confirmation.
func (db *DB) GetPendingCompletionEvents(ctx context.Context, thresholdStr string) ([]Evento, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM eventos
		WHERE notificado_conclusao = 0
		  AND duracao_min IS NOT NULL AND duracao_min > 0
		  AND datetime(horario_oficial, '+' || duracao_min || ' minutes') <= datetime(?)
		  AND status = 'pendente'
		  AND (frequencia IS NULL OR frequencia = 'pontual')
		LIMIT 5
	`, selectEventoCols), thresholdStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Evento
	for rows.Next() {
		var e Evento
		if err := scanEvento(rows, &e); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, nil
}

func (db *DB) MarkBuffer1Notified(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, "UPDATE eventos SET notificado_buffer_1 = 1 WHERE id = ?", id)
	return err
}

func (db *DB) MarkBuffer2Notified(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, "UPDATE eventos SET notificado_buffer_2 = 1 WHERE id = ?", id)
	return err
}

func (db *DB) MarkCompletionNotified(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, "UPDATE eventos SET notificado_conclusao = 1 WHERE id = ?", id)
	return err
}

// GetUpcomingEvents fetches pending and upcoming events for the calendar.
func (db *DB) GetUpcomingEvents(ctx context.Context, limit int) ([]Evento, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM eventos
		WHERE status != 'concluido'
		ORDER BY horario_oficial ASC
		LIMIT ?
	`, selectEventoCols), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Evento
	for rows.Next() {
		var e Evento
		if err := scanEvento(rows, &e); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, nil
}

// GetMonthEventCounts calculates event count for every day of a given month.
func (db *DB) GetMonthEventCounts(ctx context.Context, year int, month time.Month) (map[int]int, error) {
	counts := make(map[int]int)
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()

	for d := 1; d <= lastDay; d++ {
		dateStr := fmt.Sprintf("%04d-%02d-%02d", year, int(month), d)
		evts, err := db.GetEventsForDay(ctx, dateStr)
		if err == nil && len(evts) > 0 {
			counts[d] = len(evts)
		}
	}
	return counts, nil
}

// MarkEventStatus updates an event's status (e.g. 'concluido', 'esquecido').
func (db *DB) MarkEventStatus(ctx context.Context, id int64, status string) error {
	_, err := db.ExecContext(ctx, "UPDATE eventos SET status = ? WHERE id = ?", status, id)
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

func CleanWhitespace(s string) string {
	return strings.TrimSpace(s)
}

func FormatDateTime(t time.Time) string {
	return t.Format("2006-01-02 15:04:05")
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

// GetEventoByID recupera um evento pelo ID.
func (db *DB) GetEventoByID(ctx context.Context, id int64) (*Evento, error) {
	row := db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM eventos
		WHERE id = ?
	`, selectEventoCols), id)

	var e Evento
	if err := row.Scan(
		&e.ID, &e.Descricao, &e.HorarioOficial, &e.HorarioBuffer1, &e.HorarioBuffer2,
		&e.NotificadoBuffer1, &e.NotificadoBuffer2, &e.NotificadoConclusao, &e.Status, &e.CriadoEm,
		&e.Frequencia, &e.DiaSemana, &e.DiaMes, &e.HorarioTime,
		&e.DeslocamentoMin, &e.PreparoMin,
		&e.UltimaNotificacaoB1, &e.UltimaNotificacaoB2, &e.UltimaConclusaoData, &e.DuracaoMin,
	); err != nil {
		return nil, err
	}
	normalizeLegacyZeroBuffers(&e)
	return &e, nil
}

// GetLatestPendingEvento recupera o evento pendente mais recentemente criado.
func (db *DB) GetLatestPendingEvento(ctx context.Context) (*Evento, error) {
	row := db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM eventos
		WHERE status = 'pendente'
		ORDER BY id DESC
		LIMIT 1
	`, selectEventoCols))

	var e Evento
	if err := row.Scan(
		&e.ID, &e.Descricao, &e.HorarioOficial, &e.HorarioBuffer1, &e.HorarioBuffer2,
		&e.NotificadoBuffer1, &e.NotificadoBuffer2, &e.NotificadoConclusao, &e.Status, &e.CriadoEm,
		&e.Frequencia, &e.DiaSemana, &e.DiaMes, &e.HorarioTime,
		&e.DeslocamentoMin, &e.PreparoMin,
		&e.UltimaNotificacaoB1, &e.UltimaNotificacaoB2, &e.UltimaConclusaoData, &e.DuracaoMin,
	); err != nil {
		return nil, err
	}
	normalizeLegacyZeroBuffers(&e)
	return &e, nil
}

// FindSimilarActiveEvento busca um evento pendente cuja descrição seja similar ao termo.
func (db *DB) FindSimilarActiveEvento(ctx context.Context, desc string) (*Evento, error) {
	desc = strings.TrimSpace(desc)
	if desc == "" {
		return nil, nil
	}
	events, err := db.GetUpcomingEvents(ctx, 50)
	if err != nil {
		return nil, err
	}
	lowerDesc := strings.ToLower(desc)
	for _, ev := range events {
		lowerEv := strings.ToLower(ev.Descricao)
		if lowerEv == lowerDesc || strings.Contains(lowerEv, lowerDesc) || strings.Contains(lowerDesc, lowerEv) {
			return &ev, nil
		}
	}
	return nil, nil
}

// InsertConta adds a new bill/subscription to track.
func (db *DB) InsertConta(ctx context.Context, descricao string, diaVencimento int, dataEsp *string, valor float64, recorrente int, categoria string) (int64, error) {
	if categoria == "" {
		categoria = "outros"
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO contas_a_pagar (descricao, dia_vencimento, data_especifica, valor, recorrente, categoria, ativo)
		VALUES (?, ?, ?, ?, ?, ?, 1)
	`, descricao, diaVencimento, dataEsp, valor, recorrente, categoria)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetAllContas returns all registered bills (active or inactive).
func (db *DB) GetAllContas(ctx context.Context) ([]ContaAPagar, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, descricao, dia_vencimento, data_especifica, valor, recorrente, categoria, ultimo_mes_pago, ultimo_aviso_data, ativo, criado_em
		FROM contas_a_pagar
		ORDER BY dia_vencimento ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []ContaAPagar
	for rows.Next() {
		var c ContaAPagar
		if err := rows.Scan(
			&c.ID, &c.Descricao, &c.DiaVencimento, &c.DataEspecifica,
			&c.Valor, &c.Recorrente, &c.Categoria,
			&c.UltimoMesPago, &c.UltimoAvisoData, &c.Ativo, &c.CriadoEm,
		); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// GetActiveContas returns active bills.
func (db *DB) GetActiveContas(ctx context.Context) ([]ContaAPagar, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, descricao, dia_vencimento, data_especifica, valor, recorrente, categoria, ultimo_mes_pago, ultimo_aviso_data, ativo, criado_em
		FROM contas_a_pagar
		WHERE ativo = 1
		ORDER BY dia_vencimento ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []ContaAPagar
	for rows.Next() {
		var c ContaAPagar
		if err := rows.Scan(
			&c.ID, &c.Descricao, &c.DiaVencimento, &c.DataEspecifica,
			&c.Valor, &c.Recorrente, &c.Categoria,
			&c.UltimoMesPago, &c.UltimoAvisoData, &c.Ativo, &c.CriadoEm,
		); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// FindContaByName finds a bill by exact or partial name.
func (db *DB) FindContaByName(ctx context.Context, term string) (*ContaAPagar, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return nil, nil
	}
	contas, err := db.GetActiveContas(ctx)
	if err != nil {
		return nil, err
	}
	lowerTerm := strings.ToLower(term)
	for _, c := range contas {
		lowerDesc := strings.ToLower(c.Descricao)
		if lowerDesc == lowerTerm || strings.Contains(lowerDesc, lowerTerm) || strings.Contains(lowerTerm, lowerDesc) {
			return &c, nil
		}
	}
	return nil, nil
}

// MarkContaPaid records payment for the given month (e.g. "2026-11").
func (db *DB) MarkContaPaid(ctx context.Context, id int64, anoMes string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE contas_a_pagar
		SET ultimo_mes_pago = ?
		WHERE id = ?
	`, anoMes, id)
	return err
}

// MarkContaAlertSent records that an alert for today's date was delivered.
func (db *DB) MarkContaAlertSent(ctx context.Context, id int64, dataHoje string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE contas_a_pagar
		SET ultimo_aviso_data = ?
		WHERE id = ?
	`, dataHoje, id)
	return err
}

// DeleteConta deletes a bill by ID.
func (db *DB) DeleteConta(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, "DELETE FROM contas_a_pagar WHERE id = ?", id)
	return err
}

// DeleteContaByName deletes a bill by name.
func (db *DB) DeleteContaByName(ctx context.Context, term string) (string, error) {
	conta, err := db.FindContaByName(ctx, term)
	if err != nil {
		return "", err
	}
	if conta == nil {
		return "", fmt.Errorf("nenhuma conta encontrada para '%s'", term)
	}
	if err := db.DeleteConta(ctx, conta.ID); err != nil {
		return "", err
	}
	return conta.Descricao, nil
}

// GetPendingBillAlerts calculates next due dates and returns bills that need alert (diffDays <= 3 and diffDays >= 0).
func (db *DB) GetPendingBillAlerts(ctx context.Context, now time.Time) ([]ContaAlert, error) {
	contas, err := db.GetActiveContas(ctx)
	if err != nil {
		return nil, err
	}

	todayStr := now.Format("2006-01-02")
	currMonthStr := now.Format("2006-01")
	todayMidnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	var alerts []ContaAlert
	for _, c := range contas {
		// If already paid for this month, skip
		if c.UltimoMesPago != nil && *c.UltimoMesPago == currMonthStr {
			continue
		}
		// If alert was already sent today, skip
		if c.UltimoAvisoData != nil && *c.UltimoAvisoData == todayStr {
			continue
		}

		// Calculate upcoming due date
		var dueDate time.Time
		if c.DataEspecifica != nil && *c.DataEspecifica != "" {
			parsed, err := time.ParseInLocation("2006-01-02", *c.DataEspecifica, now.Location())
			if err != nil {
				continue
			}
			dueDate = parsed
		} else {
			// Monthly recurring
			year := now.Year()
			month := now.Month()
			day := c.DiaVencimento
			if day <= 0 {
				day = 1
			} else if day > 31 {
				day = 31
			}

			maxDays := daysInMonth(year, month)
			if day > maxDays {
				day = maxDays
			}
			dueDate = time.Date(year, month, day, 0, 0, 0, 0, now.Location())
		}

		diffDays := int(dueDate.Sub(todayMidnight).Hours() / 24)

		// 3 days before up to day 0 (3, 2, 1, 0)
		if diffDays >= 0 && diffDays <= 3 {
			alerts = append(alerts, ContaAlert{
				Conta:         c,
				DiasRestantes: diffDays,
				DataVenc:      dueDate,
			})
		}
	}
	return alerts, nil
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
