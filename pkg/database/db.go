package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
}

// Open initializes the database.
// If tursoURL is non-empty, it connects to Turso (libSQL) in the cloud.
// Otherwise, it opens the local SQLite file in WAL mode.
func Open(dbPath, tursoURL, tursoToken string) (*DB, error) {
	if strings.TrimSpace(tursoURL) != "" {
		db, err := sql.Open("libsql", tursoDSN(tursoURL, tursoToken))
		if err != nil {
			return nil, fmt.Errorf("failed to open turso database: %w", err)
		}
		db.SetMaxOpenConns(10)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(time.Hour)

		wrapper := &DB{db}
		// Bounded: a hung Turso must fail fast, not consume the whole function time.
		migrateCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := wrapper.migrate(migrateCtx, true); err != nil {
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

func tursoDSN(rawURL, token string) string {
	dsn := strings.TrimSpace(rawURL)
	if token = strings.TrimSpace(token); token != "" && !strings.Contains(dsn, "authToken=") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn += sep + "authToken=" + token
	}
	return dsn
}

const schema = `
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

const routineBootstrapKey = "bootstrap:rotinas:v1"
const defaultRoutinesSQL = `INSERT INTO rotinas_proativas (nome, horario, tipo, ativo) VALUES
	('briefing_matinal', '08:00', 'briefing', 1),
	('checkin_tarde', '14:00', 'checkin', 1),
	('review_noturno', '21:30', 'review', 1)`

func (db *DB) migrate(ctx context.Context, isRemote bool) error {
	if !isRemote {
		_, _ = db.ExecContext(ctx, "PRAGMA journal_mode = WAL;")
	}

	if _, err := db.ExecContext(ctx, schema+expensesSchema); err != nil {
		return err
	}

	if _, err := db.ExecContext(ctx, lastDocumentTable); err != nil {
		return err
	}

	// Safe column additions for existing tables
	for _, statement := range goalCheckinColumns {
		_, _ = db.ExecContext(ctx, statement)
	}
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
	seed, err := db.ClaimExecution(ctx, routineBootstrapKey)
	if err != nil {
		return err
	}
	if seed {
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM rotinas_proativas").Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			if _, err := db.ExecContext(ctx, defaultRoutinesSQL); err != nil {
				return err
			}
		}
		if err := db.FinishExecution(ctx, routineBootstrapKey); err != nil {
			return err
		}
	}

	return nil
}

func CleanWhitespace(s string) string {
	return strings.TrimSpace(s)
}

func FormatDateTime(t time.Time) string {
	return t.Format("2006-01-02 15:04:05")
}
