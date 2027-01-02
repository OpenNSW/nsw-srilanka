package exchangerate

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupPostgresStore(t *testing.T) (*postgresStore, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return newPostgresStore(db), mock
}

// exactly matches statement and nothing else; sqlmock collapses runs of whitespace in both.
func exactly(statement string) string {
	return "^" + regexp.QuoteMeta(statement) + "$"
}

var (
	selectRates = exactly(`SELECT currency_code, rate, effective_from, effective_to, source_url, updated_at FROM customs_exchange_rates ORDER BY currency_code`)
	lockRates   = exactly(`LOCK TABLE customs_exchange_rates IN EXCLUSIVE MODE`)
	deleteRates = exactly(`DELETE FROM customs_exchange_rates`)
	insertTwo   = exactly(`INSERT INTO customs_exchange_rates (currency_code, rate, effective_from, effective_to, source_url, updated_at) VALUES ($1, $2, $3, $4, $5, now()), ($6, $7, $8, $9, $10, now())`)
	rateCols    = []string{"currency_code", "rate", "effective_from", "effective_to", "source_url", "updated_at"}
	errDB       = errors.New("connection reset")

	sourceURL = "https://www.customs.gov.lk/exchange-rates/"
	updatedAt = time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
)

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

// storedRows are the rows of last week's USD and EUR rates, as the database returns them.
func storedRows() *sqlmock.Rows {
	return sqlmock.NewRows(rateCols).
		AddRow("EUR", "321.100000", day("2026-11-30"), day("2026-12-06"), sourceURL, updatedAt).
		AddRow("USD", "298.450000", day("2026-11-30"), day("2026-12-06"), sourceURL, updatedAt)
}

// nextWeek is this week's GBP and USD rates. The dates are in Colombo time, late in the day,
// so a date written as UTC would land on the next day.
func nextWeek() []Rate {
	colombo := time.FixedZone("Asia/Colombo", 5*3600+1800)
	from := time.Date(2026, 12, 7, 23, 0, 0, 0, colombo)
	to := time.Date(2026, 12, 13, 23, 0, 0, 0, colombo)
	return []Rate{
		{CurrencyCode: "GBP", Rate: decimal.RequireFromString("377.9"), EffectiveFrom: from, EffectiveTo: to, SourceURL: sourceURL},
		{CurrencyCode: "USD", Rate: decimal.RequireFromString("299.123456"), EffectiveFrom: from, EffectiveTo: to, SourceURL: sourceURL},
	}
}

func expectInsertNextWeek(mock sqlmock.Sqlmock) *sqlmock.ExpectedExec {
	return mock.ExpectExec(insertTwo).WithArgs(
		"GBP", "377.9", "2026-12-07", "2026-12-13", sourceURL,
		"USD", "299.123456", "2026-12-07", "2026-12-13", sourceURL,
	)
}

// --- List ---

func TestPostgresStore_List(t *testing.T) {
	st, mock := setupPostgresStore(t)
	mock.ExpectQuery(selectRates).WillReturnRows(storedRows())

	rates, err := st.List(context.Background())

	require.NoError(t, err)
	require.Len(t, rates, 2)
	assert.Equal(t, "EUR", rates[0].CurrencyCode)
	assert.Equal(t, "USD", rates[1].CurrencyCode)
	assert.True(t, rates[1].Rate.Equal(decimal.RequireFromString("298.45")), "rate %s", rates[1].Rate)
	assert.Equal(t, day("2026-11-30"), rates[1].EffectiveFrom)
	assert.Equal(t, day("2026-12-06"), rates[1].EffectiveTo)
	assert.Equal(t, sourceURL, rates[1].SourceURL)
	assert.Equal(t, updatedAt, rates[1].UpdatedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStore_List_Empty(t *testing.T) {
	st, mock := setupPostgresStore(t)
	mock.ExpectQuery(selectRates).WillReturnRows(sqlmock.NewRows(rateCols))

	rates, err := st.List(context.Background())

	require.NoError(t, err)
	assert.Empty(t, rates)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStore_List_QueryError(t *testing.T) {
	st, mock := setupPostgresStore(t)
	mock.ExpectQuery(selectRates).WillReturnError(errDB)

	_, err := st.List(context.Background())

	assert.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStore_List_BadRate(t *testing.T) {
	st, mock := setupPostgresStore(t)
	mock.ExpectQuery(selectRates).WillReturnRows(sqlmock.NewRows(rateCols).
		AddRow("USD", "not a number", day("2026-11-30"), day("2026-12-06"), sourceURL, updatedAt))

	_, err := st.List(context.Background())

	assert.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// --- Swap ---

// Swap locks the table, decides on the rates it read under the lock, and replaces them all.
func TestPostgresStore_Swap(t *testing.T) {
	st, mock := setupPostgresStore(t)
	mock.ExpectBegin()
	mock.ExpectExec(lockRates).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(selectRates).WillReturnRows(storedRows())
	mock.ExpectExec(deleteRates).WillReturnResult(sqlmock.NewResult(0, 2))
	expectInsertNextWeek(mock).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	var seen []Rate
	err := st.Swap(context.Background(), func(current []Rate) ([]Rate, error) {
		seen = current
		return nextWeek(), nil
	})

	require.NoError(t, err)
	require.Len(t, seen, 2)
	assert.Equal(t, "EUR", seen[0].CurrencyCode)
	assert.Equal(t, "USD", seen[1].CurrencyCode)
	require.NoError(t, mock.ExpectationsWereMet())
}

// The first rates go into an empty table: decide gets no current rates.
func TestPostgresStore_Swap_FirstLoad(t *testing.T) {
	st, mock := setupPostgresStore(t)
	mock.ExpectBegin()
	mock.ExpectExec(lockRates).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(selectRates).WillReturnRows(sqlmock.NewRows(rateCols))
	mock.ExpectExec(deleteRates).WillReturnResult(sqlmock.NewResult(0, 0))
	expectInsertNextWeek(mock).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	err := st.Swap(context.Background(), func(current []Rate) ([]Rate, error) {
		assert.Empty(t, current)
		return nextWeek(), nil
	})

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// No rates leave the table empty, with no INSERT to send.
func TestPostgresStore_Swap_NoRates(t *testing.T) {
	st, mock := setupPostgresStore(t)
	mock.ExpectBegin()
	mock.ExpectExec(lockRates).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(selectRates).WillReturnRows(storedRows())
	mock.ExpectExec(deleteRates).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	err := st.Swap(context.Background(), func([]Rate) ([]Rate, error) { return nil, nil })

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// When decide refuses the new rates, the transaction rolls back before anything is written,
// and Swap returns decide's error as it is.
func TestPostgresStore_Swap_DecideError(t *testing.T) {
	st, mock := setupPostgresStore(t)
	refused := errors.New("rates refused")
	mock.ExpectBegin()
	mock.ExpectExec(lockRates).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(selectRates).WillReturnRows(storedRows())
	mock.ExpectRollback()

	err := st.Swap(context.Background(), func([]Rate) ([]Rate, error) { return nil, refused })

	assert.Same(t, refused, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// When decide panics, the transaction still rolls back, so it doesn't keep the table locked
// against the next Swap, and the panic reaches the caller.
func TestPostgresStore_Swap_DecidePanics(t *testing.T) {
	st, mock := setupPostgresStore(t)
	mock.ExpectBegin()
	mock.ExpectExec(lockRates).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(selectRates).WillReturnRows(storedRows())
	mock.ExpectRollback()

	assert.PanicsWithValue(t, "decide failed", func() {
		_ = st.Swap(context.Background(), func([]Rate) ([]Rate, error) { panic("decide failed") })
	})
	require.NoError(t, mock.ExpectationsWereMet())
}

// A failure at any step rolls the transaction back, so the old rates stay, and decide is not
// called once the step before it failed.
func TestPostgresStore_Swap_DatabaseErrors(t *testing.T) {
	tests := []struct {
		name         string
		expect       func(sqlmock.Sqlmock)
		decideCalled bool
	}{
		{
			name: "lock",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectExec(lockRates).WillReturnError(errDB)
				mock.ExpectRollback()
			},
		},
		{
			name: "read",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectExec(lockRates).WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectQuery(selectRates).WillReturnError(errDB)
				mock.ExpectRollback()
			},
		},
		{
			name: "delete",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectExec(lockRates).WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectQuery(selectRates).WillReturnRows(storedRows())
				mock.ExpectExec(deleteRates).WillReturnError(errDB)
				mock.ExpectRollback()
			},
			decideCalled: true,
		},
		{
			name: "insert",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectExec(lockRates).WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectQuery(selectRates).WillReturnRows(storedRows())
				mock.ExpectExec(deleteRates).WillReturnResult(sqlmock.NewResult(0, 2))
				expectInsertNextWeek(mock).WillReturnError(errDB)
				mock.ExpectRollback()
			},
			decideCalled: true,
		},
		{
			name: "commit",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectExec(lockRates).WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectQuery(selectRates).WillReturnRows(storedRows())
				mock.ExpectExec(deleteRates).WillReturnResult(sqlmock.NewResult(0, 2))
				expectInsertNextWeek(mock).WillReturnResult(sqlmock.NewResult(0, 2))
				mock.ExpectCommit().WillReturnError(errDB)
				// The failed commit already ended the transaction: the rollback finds nothing to
				// roll back, and its error is ignored.
			},
			decideCalled: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, mock := setupPostgresStore(t)
			mock.ExpectBegin()
			tt.expect(mock)

			called := false
			err := st.Swap(context.Background(), func([]Rate) ([]Rate, error) {
				called = true
				return nextWeek(), nil
			})

			assert.ErrorIs(t, err, errDB)
			assert.Equal(t, tt.decideCalled, called)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestPostgresStore_Swap_BeginError(t *testing.T) {
	st, mock := setupPostgresStore(t)
	mock.ExpectBegin().WillReturnError(errDB)

	err := st.Swap(context.Background(), func([]Rate) ([]Rate, error) {
		t.Fatal("decide must not be called")
		return nil, nil
	})

	assert.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}
