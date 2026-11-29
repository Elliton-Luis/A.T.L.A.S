package database

import "context"

const expensesSchema = `
CREATE TABLE IF NOT EXISTS despesas (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    data TEXT NOT NULL,
    descricao TEXT NOT NULL CHECK(length(trim(descricao)) BETWEEN 1 AND 200),
    categoria TEXT NOT NULL,
    centavos INTEGER NOT NULL CHECK(typeof(centavos) = 'integer' AND centavos BETWEEN 1 AND 1000000000000)
);
CREATE INDEX IF NOT EXISTS idx_despesas_data ON despesas(data);
`

func (db *DB) InsertExpense(ctx context.Context, date, description, category string, cents int64) error {
	_, err := db.ExecContext(ctx, `INSERT INTO despesas(data, descricao, categoria, centavos) VALUES (?, ?, ?, ?)`, date, description, category, cents)
	return err
}

func (db *DB) ExpenseTotal(ctx context.Context, date string) (int64, error) {
	var total int64
	err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(centavos), 0) FROM despesas WHERE data = ?`, date).Scan(&total)
	return total, err
}
