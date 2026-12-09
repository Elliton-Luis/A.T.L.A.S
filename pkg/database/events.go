package database

// Agenda events: create, find, delete and the notification buffers.

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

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
			for _, rev := range recurring {
				if rev.OccursOn(parsedDate) {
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
