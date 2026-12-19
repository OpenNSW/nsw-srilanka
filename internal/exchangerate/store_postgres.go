package exchangerate

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// postgresStore is the PostgreSQL store on the customs_exchange_rates table. The deployment's
// migrations create that table; this store only reads and writes it.
type postgresStore struct {
	db *sql.DB
}

var _ store = (*postgresStore)(nil)

// newPostgresStore returns the store on db.
func newPostgresStore(db *sql.DB) *postgresStore {
	return &postgresStore{db: db}
}

// rateColumns are the columns a Rate is read from, in the order scanRates scans them.
const rateColumns = `currency_code, rate, effective_from, effective_to, source_url, updated_at`

// queryer is what List and Swap read the rates through: the database, or Swap's transaction.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// List returns the current rates, by currency code.
func (s *postgresStore) List(ctx context.Context) ([]Rate, error) {
	return listRates(ctx, s.db)
}

// Swap replaces every rate at once, in one transaction: see store.Swap. It locks the table in
// EXCLUSIVE mode, which lets others read the current rates until it commits but makes another
// Swap wait, so the second one decides on the rates the first stored.
func (s *postgresStore) Swap(ctx context.Context, decide func(current []Rate) ([]Rate, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("database transaction failed: %w", err)
	}
	defer func() {
		// Rollback ends the transaction on every path that didn't commit, a panic in decide
		// included. After Commit it returns sql.ErrTxDone, and after a failure the error that
		// ended the swap is the one to report, so its own error is ignored.
		_ = tx.Rollback()
	}()

	if _, err = tx.ExecContext(ctx, `LOCK TABLE customs_exchange_rates IN EXCLUSIVE MODE`); err != nil {
		return fmt.Errorf("database lock failed: %w", err)
	}
	current, err := listRates(ctx, tx)
	if err != nil {
		return err
	}
	next, err := decide(current)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM customs_exchange_rates`); err != nil {
		return fmt.Errorf("database delete failed: %w", err)
	}
	if len(next) > 0 {
		query, args := insertRates(next)
		if _, err = tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("database insert failed: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("database commit failed: %w", err)
	}
	return nil
}

func listRates(ctx context.Context, q queryer) ([]Rate, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+rateColumns+` FROM customs_exchange_rates ORDER BY currency_code`)
	if err != nil {
		return nil, fmt.Errorf("database query failed: %w", err)
	}
	// rows.Err below reports any error reading the rows; Close's own error adds nothing.
	defer func() { _ = rows.Close() }()

	var rates []Rate
	for rows.Next() {
		var r Rate
		if err := rows.Scan(&r.CurrencyCode, &r.Rate, &r.EffectiveFrom, &r.EffectiveTo, &r.SourceURL, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("database query failed: %w", err)
		}
		rates = append(rates, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("database query failed: %w", err)
	}
	return rates, nil
}

// insertRates builds one INSERT of every rate. The dates go as YYYY-MM-DD, so a rate's time
// zone never moves its day, and updated_at is the database's time, the same for every row.
func insertRates(rates []Rate) (string, []any) {
	const perRow = 5
	var b strings.Builder
	b.WriteString(`INSERT INTO customs_exchange_rates (currency_code, rate, effective_from, effective_to, source_url, updated_at) VALUES `)
	args := make([]any, 0, len(rates)*perRow)
	for i, r := range rates {
		if i > 0 {
			b.WriteString(", ")
		}
		n := i * perRow
		fmt.Fprintf(&b, "($%d, $%d, $%d, $%d, $%d, now())", n+1, n+2, n+3, n+4, n+5)
		args = append(args, r.CurrencyCode, r.Rate, r.EffectiveFrom.Format(time.DateOnly), r.EffectiveTo.Format(time.DateOnly), r.SourceURL)
	}
	return b.String(), args
}
