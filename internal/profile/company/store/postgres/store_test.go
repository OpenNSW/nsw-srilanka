package postgres_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/OpenNSW/nsw-srilanka/internal/profile/company"
	"github.com/OpenNSW/nsw-srilanka/internal/profile/company/store/postgres"
)

var (
	now   = time.Now()
	errDB = errors.New("connection reset")
)

func setup(t *testing.T) (*postgres.Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatalf("failed to open sqlmock: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return postgres.New(db), mock
}

// exactly matches statement and nothing else; sqlmock collapses runs of whitespace in both.
func exactly(statement string) string {
	return "^" + regexp.QuoteMeta(statement) + "$"
}

var (
	selectByID       = exactly(`SELECT id, name, ou_handle, roles, data, created_at, updated_at FROM company_records WHERE id = $1`)
	selectByOUHandle = exactly(`SELECT id, name, ou_handle, roles, data, created_at, updated_at FROM company_records WHERE ou_handle = $1`)
	mergeData        = exactly(`UPDATE company_records SET data = data || $1::jsonb, updated_at = now() WHERE id = $2`)
	replaceData      = exactly(`UPDATE company_records SET data = $1::jsonb, updated_at = now() WHERE id = $2`)
	insertSQL        = exactly(`INSERT INTO company_records (id, name, ou_handle, roles, data, created_at, updated_at) VALUES ($1, $2, $3, $4, $5::jsonb, now(), now()) RETURNING created_at, updated_at`)
	upsertSQL        = exactly(`INSERT INTO company_records (id, name, ou_handle, roles, data, created_at, updated_at) VALUES ($1, $2, $3, $4, $5::jsonb, now(), now()) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, ou_handle = EXCLUDED.ou_handle, roles = EXCLUDED.roles, data = EXCLUDED.data, updated_at = EXCLUDED.updated_at RETURNING created_at, updated_at`)
)

// listSQL is the list query with where between the table and the order, and its page
// placeholders numbered from first.
func listSQL(where string, first int) string {
	return exactly(fmt.Sprintf(`SELECT id, name, roles FROM company_records%s ORDER BY name ASC OFFSET $%d LIMIT $%d`, where, first, first+1))
}

func countSQL(where string) string {
	return exactly(`SELECT count(*) FROM company_records` + where)
}

var (
	companyColumns = []string{"id", "name", "ou_handle", "roles", "data", "created_at", "updated_at"}
	summaryColumns = []string{"id", "name", "roles"}
)

func timesRow(created, updated time.Time) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"created_at", "updated_at"}).AddRow(created, updated)
}

func uniqueViolationErr() error {
	return &pgconn.PgError{Code: "23505", ConstraintName: "company_records_ou_handle_key"}
}

func otherPgErr() error {
	return &pgconn.PgError{Code: "23502"}
}

func expectMet(t *testing.T, mock sqlmock.Sqlmock) {
	t.Helper()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// --- Get and GetByOUHandle ---

func TestStore_Get(t *testing.T) {
	tests := []struct {
		name  string
		query string
		get   func(*postgres.Store, string) (*company.Record, error)
	}{
		{name: "by ID", query: selectByID, get: func(s *postgres.Store, v string) (*company.Record, error) {
			return s.Get(context.Background(), v)
		}},
		{name: "by OU handle", query: selectByOUHandle, get: func(s *postgres.Store, v string) (*company.Record, error) {
			return s.GetByOUHandle(context.Background(), v)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name+" found", func(t *testing.T) {
			store, mock := setup(t)
			created := now.Add(-time.Hour)
			mock.ExpectQuery(tt.query).WithArgs("key").WillReturnRows(sqlmock.NewRows(companyColumns).
				AddRow("adam", "ADAM PVT LTD", "adam-ou", "{cha,forwarder}", []byte(`{"k":"v"}`), created, now))

			record, err := tt.get(store, "key")
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if record.ID != "adam" || record.Name != "ADAM PVT LTD" || record.OUHandle != "adam-ou" ||
				!slices.Equal(record.Roles, company.Roles{"cha", "forwarder"}) || string(record.Data) != `{"k":"v"}` ||
				!record.CreatedAt.Equal(created) || !record.UpdatedAt.Equal(now) {
				t.Fatalf("unexpected record: %#v", record)
			}
			expectMet(t, mock)
		})
		t.Run(tt.name+" not found", func(t *testing.T) {
			store, mock := setup(t)
			mock.ExpectQuery(tt.query).WithArgs("key").WillReturnRows(sqlmock.NewRows(companyColumns))
			if _, err := tt.get(store, "key"); !errors.Is(err, company.ErrCompanyNotFound) {
				t.Fatalf("expected ErrCompanyNotFound, got %v", err)
			}
			expectMet(t, mock)
		})
		t.Run(tt.name+" database error", func(t *testing.T) {
			store, mock := setup(t)
			mock.ExpectQuery(tt.query).WithArgs("key").WillReturnError(errDB)
			if _, err := tt.get(store, "key"); !errors.Is(err, errDB) || !strings.Contains(err.Error(), "database query failed") {
				t.Fatalf("expected a wrapped database error, got %v", err)
			}
			expectMet(t, mock)
		})
	}
}

func TestStore_Get_NullTimestampsAndRolesReadAsZero(t *testing.T) {
	store, mock := setup(t)
	mock.ExpectQuery(selectByID).WithArgs("adam").WillReturnRows(sqlmock.NewRows(companyColumns).
		AddRow("adam", "ADAM PVT LTD", "adam", nil, []byte(`{}`), nil, nil))

	record, err := store.Get(context.Background(), "adam")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if record.Roles == nil || len(record.Roles) != 0 || !record.CreatedAt.IsZero() || !record.UpdatedAt.IsZero() {
		t.Fatalf("expected empty roles and zero times, got %#v", record)
	}
	expectMet(t, mock)
}

func TestStore_Get_ScanError(t *testing.T) {
	store, mock := setup(t)
	mock.ExpectQuery(selectByID).WithArgs("adam").WillReturnRows(sqlmock.NewRows(companyColumns).
		AddRow("adam", "ADAM PVT LTD", "adam", "{}", []byte(`{}`), "not a time", now))

	_, err := store.Get(context.Background(), "adam")
	if err == nil || errors.Is(err, company.ErrCompanyNotFound) || !strings.Contains(err.Error(), "database query failed") {
		t.Fatalf("expected a wrapped scan error, got %v", err)
	}
	expectMet(t, mock)
}

// --- List ---

func TestStore_List_Filters(t *testing.T) {
	tests := []struct {
		name  string
		query company.ListQuery
		where string
		args  []any
	}{
		{name: "none", where: "", args: nil},
		{name: "role", query: company.ListQuery{Role: "cha"}, where: ` WHERE roles @> ARRAY[$1]::text[]`, args: []any{"cha"}},
		{name: "name", query: company.ListQuery{Name: "adam"}, where: ` WHERE name ILIKE $1`, args: []any{"%adam%"}},
		{
			name: "role and name", query: company.ListQuery{Role: "cha", Name: "adam"},
			where: ` WHERE roles @> ARRAY[$1]::text[] AND name ILIKE $2`, args: []any{"cha", "%adam%"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, mock := setup(t)
			tt.query.Limit = 50
			mock.ExpectQuery(listSQL(tt.where, len(tt.args)+1)).
				WithArgs(values(append(slices.Clone(tt.args), 0, 50))...).
				WillReturnRows(sqlmock.NewRows(summaryColumns).
					AddRow("adam", "ADAM PVT LTD", "{cha}").
					AddRow("bob", "BOB PVT LTD", "{cha,forwarder}"))

			items, total, err := store.List(context.Background(), tt.query)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if total != 2 || len(items) != 2 || items[0].ID != "adam" || items[0].Name != "ADAM PVT LTD" ||
				!slices.Equal(items[1].Roles, company.Roles{"cha", "forwarder"}) {
				t.Fatalf("unexpected page: %d %+v", total, items)
			}
			expectMet(t, mock)
		})
	}
}

// values converts args for sqlmock's WithArgs.
func values(args []any) []driver.Value {
	out := make([]driver.Value, len(args))
	for i, a := range args {
		out[i] = a
	}
	return out
}

func TestStore_List_FullPageCounts(t *testing.T) {
	store, mock := setup(t)
	mock.ExpectQuery(listSQL(` WHERE roles @> ARRAY[$1]::text[] AND name ILIKE $2`, 3)).
		WithArgs("cha", "%pvt%", 0, 2).
		WillReturnRows(sqlmock.NewRows(summaryColumns).
			AddRow("adam", "ADAM PVT LTD", "{cha}").
			AddRow("bob", "BOB PVT LTD", "{cha}"))
	mock.ExpectQuery(countSQL(` WHERE roles @> ARRAY[$1]::text[] AND name ILIKE $2`)).
		WithArgs("cha", "%pvt%").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))

	items, total, err := store.List(context.Background(), company.ListQuery{Role: "cha", Name: "pvt", Limit: 2})
	if err != nil || total != 5 || len(items) != 2 {
		t.Fatalf("expected 2 items of 5, got %d of %d, %v", len(items), total, err)
	}
	expectMet(t, mock)
}

func TestStore_List_LaterPageCounts(t *testing.T) {
	store, mock := setup(t)
	mock.ExpectQuery(listSQL("", 1)).WithArgs(10, 50).WillReturnRows(sqlmock.NewRows(summaryColumns))
	mock.ExpectQuery(countSQL("")).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

	items, total, err := store.List(context.Background(), company.ListQuery{Offset: 10, Limit: 50})
	if err != nil || total != 3 || items == nil || len(items) != 0 {
		t.Fatalf("expected an empty, non-nil page of 3, got %v of %d, %v", items, total, err)
	}
	expectMet(t, mock)
}

func TestStore_List_Errors(t *testing.T) {
	tests := []struct {
		name   string
		offset int
		expect func(sqlmock.Sqlmock)
		want   string
	}{
		{name: "query", expect: func(m sqlmock.Sqlmock) {
			m.ExpectQuery(listSQL("", 1)).WithArgs(0, 50).WillReturnError(errDB)
		}, want: "database query failed"},
		{name: "scan", expect: func(m sqlmock.Sqlmock) {
			m.ExpectQuery(listSQL("", 1)).WithArgs(0, 50).
				WillReturnRows(sqlmock.NewRows(summaryColumns).AddRow("co-1", "ACME", "not an array"))
		}, want: "company: reading roles"},
		{name: "rows", expect: func(m sqlmock.Sqlmock) {
			m.ExpectQuery(listSQL("", 1)).WithArgs(0, 50).
				WillReturnRows(sqlmock.NewRows(summaryColumns).AddRow("co-1", "ACME", "{}").RowError(0, errDB))
		}, want: "connection reset"},
		{name: "count", offset: 10, expect: func(m sqlmock.Sqlmock) {
			m.ExpectQuery(listSQL("", 1)).WithArgs(10, 50).WillReturnRows(sqlmock.NewRows(summaryColumns))
			m.ExpectQuery(countSQL("")).WillReturnError(errDB)
		}, want: "database query failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, mock := setup(t)
			tt.expect(mock)
			_, _, err := store.List(context.Background(), company.ListQuery{Offset: tt.offset, Limit: 50})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected an error containing %q, got %v", tt.want, err)
			}
			expectMet(t, mock)
		})
	}
}

// --- MergeData, ReplaceData and UpdateFields ---

func TestStore_Updates(t *testing.T) {
	name, handle := "NEW NAME", "new-ou"
	roles := []string{"cha", "has space"}
	tests := []struct {
		name  string
		query string
		args  []any
		run   func(*postgres.Store) error
	}{
		{name: "merge data", query: mergeData, args: []any{`{"k":"v"}`, "co-1"}, run: func(s *postgres.Store) error {
			return s.MergeData(context.Background(), "co-1", []byte(`{"k":"v"}`))
		}},
		{name: "replace data", query: replaceData, args: []any{`{"k":"v"}`, "co-1"}, run: func(s *postgres.Store) error {
			return s.ReplaceData(context.Background(), "co-1", []byte(`{"k":"v"}`))
		}},
		{
			name:  "update every field",
			query: exactly(`UPDATE company_records SET name = $1, ou_handle = $2, roles = $3, updated_at = now() WHERE id = $4`),
			args:  []any{name, handle, `{cha,"has space"}`, "co-1"},
			run: func(s *postgres.Store) error {
				return s.UpdateFields(context.Background(), "co-1", company.CompanyFieldsUpdate{Name: &name, OUHandle: &handle, Roles: &roles})
			},
		},
		{
			name:  "clear roles",
			query: exactly(`UPDATE company_records SET roles = $1, updated_at = now() WHERE id = $2`),
			args:  []any{`{}`, "co-1"},
			run: func(s *postgres.Store) error {
				none := []string{}
				return s.UpdateFields(context.Background(), "co-1", company.CompanyFieldsUpdate{Roles: &none})
			},
		},
	}
	for _, tt := range tests {
		run := func(result func(*sqlmock.ExpectedExec), check func(*testing.T, error)) func(*testing.T) {
			return func(t *testing.T) {
				store, mock := setup(t)
				result(mock.ExpectExec(tt.query).WithArgs(values(tt.args)...))
				check(t, tt.run(store))
				expectMet(t, mock)
			}
		}
		t.Run(tt.name, run(func(e *sqlmock.ExpectedExec) { e.WillReturnResult(sqlmock.NewResult(0, 1)) }, func(t *testing.T, err error) {
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
		}))
		t.Run(tt.name+" not found", run(func(e *sqlmock.ExpectedExec) { e.WillReturnResult(sqlmock.NewResult(0, 0)) }, func(t *testing.T, err error) {
			if !errors.Is(err, company.ErrCompanyNotFound) {
				t.Fatalf("expected ErrCompanyNotFound, got %v", err)
			}
		}))
		t.Run(tt.name+" exec error", run(func(e *sqlmock.ExpectedExec) { e.WillReturnError(otherPgErr()) }, func(t *testing.T, err error) {
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || errors.Is(err, company.ErrOUHandleConflict) {
				t.Fatalf("expected the wrapped database error, got %v", err)
			}
		}))
		t.Run(tt.name+" rows affected error", run(func(e *sqlmock.ExpectedExec) { e.WillReturnResult(sqlmock.NewErrorResult(errDB)) }, func(t *testing.T, err error) {
			if !errors.Is(err, errDB) {
				t.Fatalf("expected the wrapped database error, got %v", err)
			}
		}))
	}
}

func TestStore_UpdateFields_OUHandleConflict(t *testing.T) {
	store, mock := setup(t)
	handle := "taken"
	mock.ExpectExec(exactly(`UPDATE company_records SET ou_handle = $1, updated_at = now() WHERE id = $2`)).
		WithArgs("taken", "co-1").WillReturnError(uniqueViolationErr())

	err := store.UpdateFields(context.Background(), "co-1", company.CompanyFieldsUpdate{OUHandle: &handle})
	if !errors.Is(err, company.ErrOUHandleConflict) {
		t.Fatalf("expected ErrOUHandleConflict, got %v", err)
	}
	expectMet(t, mock)
}

func TestStore_UpdateFields_NoFieldsRunsNothing(t *testing.T) {
	store, mock := setup(t)
	if err := store.UpdateFields(context.Background(), "co-1", company.CompanyFieldsUpdate{}); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectMet(t, mock)
}

// --- Insert and Upsert ---

func newRecord() *company.Record {
	return &company.Record{ID: "co-1", Name: "ACME", OUHandle: "acme", Roles: company.Roles{"cha"}, Data: []byte(`{"k":"v"}`)}
}

func TestStore_Writes(t *testing.T) {
	tests := []struct {
		name  string
		query string
		write func(*postgres.Store, *company.Record) error
	}{
		{name: "insert", query: insertSQL, write: func(s *postgres.Store, r *company.Record) error {
			return s.Insert(context.Background(), r)
		}},
		{name: "upsert", query: upsertSQL, write: func(s *postgres.Store, r *company.Record) error {
			return s.Upsert(context.Background(), r)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, mock := setup(t)
			created := now.Add(-time.Hour)
			mock.ExpectQuery(tt.query).WithArgs("co-1", "ACME", "acme", "{cha}", `{"k":"v"}`).
				WillReturnRows(timesRow(created, now))

			record := newRecord()
			if err := tt.write(store, record); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if !record.CreatedAt.Equal(created) || !record.UpdatedAt.Equal(now) {
				t.Fatalf("expected timestamps from the row, got %v %v", record.CreatedAt, record.UpdatedAt)
			}
			expectMet(t, mock)
		})
		t.Run(tt.name+" nil roles write an empty array", func(t *testing.T) {
			store, mock := setup(t)
			mock.ExpectQuery(tt.query).WithArgs("co-1", "ACME", "acme", "{}", `{"k":"v"}`).WillReturnRows(timesRow(now, now))

			record := newRecord()
			record.Roles = nil
			if err := tt.write(store, record); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			expectMet(t, mock)
		})
		t.Run(tt.name+" database error", func(t *testing.T) {
			store, mock := setup(t)
			mock.ExpectQuery(tt.query).WithArgs("co-1", "ACME", "acme", "{cha}", `{"k":"v"}`).WillReturnError(errDB)

			if err := tt.write(store, newRecord()); !errors.Is(err, errDB) {
				t.Fatalf("expected the wrapped database error, got %v", err)
			}
			expectMet(t, mock)
		})
	}
}

func TestStore_Upsert_OUHandleConflict(t *testing.T) {
	store, mock := setup(t)
	mock.ExpectQuery(upsertSQL).WithArgs("co-1", "ACME", "acme", "{cha}", `{"k":"v"}`).WillReturnError(uniqueViolationErr())

	if err := store.Upsert(context.Background(), newRecord()); !errors.Is(err, company.ErrOUHandleConflict) {
		t.Fatalf("expected ErrOUHandleConflict, got %v", err)
	}
	expectMet(t, mock)
}

func TestStore_Insert_UniqueViolationIsWrapped(t *testing.T) {
	store, mock := setup(t)
	mock.ExpectQuery(insertSQL).WithArgs("co-1", "ACME", "acme", "{cha}", `{"k":"v"}`).WillReturnError(uniqueViolationErr())

	err := store.Insert(context.Background(), newRecord())
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || errors.Is(err, company.ErrOUHandleConflict) || !strings.Contains(err.Error(), "database insert failed") {
		t.Fatalf("expected the wrapped unique violation, got %v", err)
	}
	expectMet(t, mock)
}

// --- Ping ---

func TestStore_Ping(t *testing.T) {
	store, mock := setup(t)
	mock.ExpectPing()
	if err := store.Ping(context.Background()); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	mock.ExpectPing().WillReturnError(errDB)
	if err := store.Ping(context.Background()); !errors.Is(err, errDB) {
		t.Fatalf("expected the database error, got %v", err)
	}
	expectMet(t, mock)
}
