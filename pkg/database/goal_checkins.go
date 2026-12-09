package database

// Goals with check-ins: a daily habit ("ler a liturgia todo dia") is asked
// about every few hours until the user confirms it for the day; a goal with a
// deadline is asked about on its deadline day until confirmed.
import (
	"context"
	"database/sql"
	"strings"
)

const (
	GoalDaily  = "diaria" // repeats every day
	GoalSingle = ""       // done once (optionally with a deadline)
)

// goalCheckinColumns extend objetivos; added idempotently on startup.
var goalCheckinColumns = []string{
	"ALTER TABLE objetivos ADD COLUMN frequencia TEXT NOT NULL DEFAULT '';",
	"ALTER TABLE objetivos ADD COLUMN intervalo_horas INTEGER NOT NULL DEFAULT 3;",
	"ALTER TABLE objetivos ADD COLUMN cumprida_em TEXT NOT NULL DEFAULT '';",
	"ALTER TABLE objetivos ADD COLUMN ultima_cobranca TEXT NOT NULL DEFAULT '';",
}

// GoalCheckin is an active goal that may be asked about.
type GoalCheckin struct {
	ID             int64
	Titulo         string
	Frequencia     string
	Prazo          *string
	IntervaloHoras int
	CumpridaEm     string // YYYY-MM-DD of the last confirmation
	UltimaCobranca string // YYYY-MM-DD HH:MM:SS of the last question
	ProgressoPct   int
}

// InsertGoal creates a goal; frequency is GoalDaily or GoalSingle.
func (db *DB) InsertGoal(ctx context.Context, title, frequency string, deadline *string, intervalHours int) (int64, error) {
	if intervalHours < 1 {
		intervalHours = 3
	}
	res, err := db.ExecContext(ctx, `INSERT INTO objetivos (titulo, prazo, frequencia, intervalo_horas) VALUES (?, ?, ?, ?)`,
		title, deadline, frequency, intervalHours)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const goalCheckinSelect = `SELECT id, titulo, frequencia, prazo, intervalo_horas, cumprida_em, ultima_cobranca, progresso_pct FROM objetivos`

func scanGoalCheckins(rows *sql.Rows) ([]GoalCheckin, error) {
	defer rows.Close()
	var list []GoalCheckin
	for rows.Next() {
		var g GoalCheckin
		if err := rows.Scan(&g.ID, &g.Titulo, &g.Frequencia, &g.Prazo, &g.IntervaloHoras, &g.CumpridaEm, &g.UltimaCobranca, &g.ProgressoPct); err != nil {
			return nil, err
		}
		list = append(list, g)
	}
	return list, rows.Err()
}

// GoalsWithCheckins returns active daily goals and goals with a deadline.
func (db *DB) GoalsWithCheckins(ctx context.Context) ([]GoalCheckin, error) {
	rows, err := db.QueryContext(ctx, goalCheckinSelect+` WHERE status = 'ativo' AND (frequencia = ? OR prazo IS NOT NULL) ORDER BY id`, GoalDaily)
	if err != nil {
		return nil, err
	}
	return scanGoalCheckins(rows)
}

// ActiveGoals lists every active goal, daily habits first.
func (db *DB) ActiveGoals(ctx context.Context) ([]GoalCheckin, error) {
	rows, err := db.QueryContext(ctx, goalCheckinSelect+` WHERE status = 'ativo' ORDER BY frequencia DESC, prazo ASC NULLS LAST, id`)
	if err != nil {
		return nil, err
	}
	return scanGoalCheckins(rows)
}

// GetGoalCheckin returns one goal, or nil.
func (db *DB) GetGoalCheckin(ctx context.Context, id int64) (*GoalCheckin, error) {
	rows, err := db.QueryContext(ctx, goalCheckinSelect+` WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	list, err := scanGoalCheckins(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// FindActiveGoal finds an active goal whose title contains every word of
// the term ("liturgia" finds "ler a liturgia").
func (db *DB) FindActiveGoal(ctx context.Context, term string) (*GoalCheckin, error) {
	rows, err := db.QueryContext(ctx, goalCheckinSelect+` WHERE status = 'ativo' ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	list, err := scanGoalCheckins(rows)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(strings.ToLower(term))
	for i := range list {
		title := strings.ToLower(list[i].Titulo)
		match := len(words) > 0
		for _, word := range words {
			if !strings.Contains(title, word) {
				match = false
				break
			}
		}
		if match {
			return &list[i], nil
		}
	}
	return nil, nil
}

// MarkGoalAsked records when the goal was last asked about.
func (db *DB) MarkGoalAsked(ctx context.Context, id int64, at string) error {
	_, err := db.ExecContext(ctx, "UPDATE objetivos SET ultima_cobranca = ? WHERE id = ?", at, id)
	return err
}

// ConfirmGoal stops the questions: for today on a daily goal, for good on a
// single goal (which becomes concluded).
func (db *DB) ConfirmGoal(ctx context.Context, id int64, day string) error {
	_, err := db.ExecContext(ctx, `UPDATE objetivos SET cumprida_em = ?,
		progresso_pct = CASE WHEN frequencia = ? THEN progresso_pct ELSE 100 END,
		status = CASE WHEN frequencia = ? THEN status ELSE 'concluido' END
		WHERE id = ?`, day, GoalDaily, GoalDaily, id)
	return err
}
