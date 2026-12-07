package user

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
)

var now = time.Now()

func setupTestDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("failed to open sqlmock: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db, mock
}

func setupPingTestDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatalf("failed to open sqlmock: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db, mock
}

// exactly matches statement and nothing else; sqlmock collapses runs of whitespace in both.
func exactly(statement string) string {
	return "^" + regexp.QuoteMeta(statement) + "$"
}

var (
	selectUser  = exactly(`SELECT id, idp_user_id, email, phone_number, ou_id, ou_handle, data, created_at, updated_at FROM user_records WHERE id = $1`)
	selectIDP   = exactly(`SELECT id FROM user_records WHERE idp_user_id = $1`)
	insertUser  = exactly(`INSERT INTO user_records (id, idp_user_id, email, phone_number, ou_id, ou_handle, data, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, '{}'::jsonb, now(), now()) ON CONFLICT (idp_user_id) DO NOTHING`)
	updateData  = exactly(`UPDATE user_records SET data = $1, updated_at = now() WHERE id = $2`)
	userColumns = []string{"id", "idp_user_id", "email", "phone_number", "ou_id", "ou_handle", "data", "created_at", "updated_at"}
)

func idRows(ids ...string) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"id"})
	for _, id := range ids {
		rows.AddRow(id)
	}
	return rows
}

// newUserID matches an argument that is a UUID, the ID GetOrCreateUser gives a new user.
type newUserID struct{}

func (newUserID) Match(v driver.Value) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	_, err := uuid.Parse(s)
	return err == nil
}

func expectMet(t *testing.T, mock sqlmock.Sqlmock) {
	t.Helper()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// --- GetUser ---

func TestService_GetUser_InvalidID(t *testing.T) {
	svc := NewService(nil)
	if _, err := svc.GetUser(context.Background(), ""); !errors.Is(err, ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID, got %v", err)
	}
}

func TestService_GetUser_NotFound(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectUser).
		WithArgs("missing-id").
		WillReturnRows(sqlmock.NewRows(userColumns))

	if _, err := svc.GetUser(context.Background(), "missing-id"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_GetUser_Success(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	userID := "user-123"
	idpUserID := "idp-123"
	created := now.Add(-time.Hour)
	rows := sqlmock.NewRows(userColumns).
		AddRow(userID, idpUserID, "user@example.com", "+61400111222", "OU-001", "ou-001", []byte(`{"k":"v"}`), created, now)

	mock.ExpectQuery(selectUser).
		WithArgs(userID).
		WillReturnRows(rows)

	record, err := svc.GetUser(context.Background(), userID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if record == nil || record.ID != userID || record.IDPUserID != idpUserID || record.Email != "user@example.com" ||
		record.PhoneNumber != "+61400111222" || record.OUID != "OU-001" || record.OUHandle != "ou-001" ||
		string(record.Data) != `{"k":"v"}` || !record.CreatedAt.Equal(created) || !record.UpdatedAt.Equal(now) {
		t.Fatalf("unexpected record: %#v", record)
	}
	expectMet(t, mock)
}

func TestService_GetUser_NullColumnsReadAsZero(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectUser).
		WithArgs("user-123").
		WillReturnRows(sqlmock.NewRows(userColumns).
			AddRow("user-123", "idp-123", "user@example.com", nil, "OU-001", "ou-001", []byte(`{}`), nil, nil))

	record, err := svc.GetUser(context.Background(), "user-123")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if record.PhoneNumber != "" || !record.CreatedAt.IsZero() || !record.UpdatedAt.IsZero() {
		t.Fatalf("expected zero values for NULL columns, got %#v", record)
	}
	expectMet(t, mock)
}

func TestService_GetUser_ScanError(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectUser).
		WithArgs("user-123").
		WillReturnRows(sqlmock.NewRows(userColumns).
			AddRow("user-123", "idp-123", "user@example.com", "", "OU-001", "ou-001", []byte(`{}`), "not a time", now))

	_, err := svc.GetUser(context.Background(), "user-123")
	if err == nil || errors.Is(err, ErrUserNotFound) || !strings.Contains(err.Error(), "database query failed") {
		t.Fatalf("expected wrapped scan error, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_GetUser_DBError(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectUser).
		WithArgs("user-123").
		WillReturnError(errors.New("connection reset"))

	_, err := svc.GetUser(context.Background(), "user-123")
	if err == nil || !strings.Contains(err.Error(), "database query failed") {
		t.Fatalf("expected wrapped DB error, got %v", err)
	}
	expectMet(t, mock)
}

// --- GetOrCreateUser ---

func TestService_GetOrCreateUser_InvalidID(t *testing.T) {
	svc := NewService(nil)
	if _, err := svc.GetOrCreateUser(context.Background(), "", "user@example.com", "+61400111222", "OU-001", "ou-001"); !errors.Is(err, ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID, got %v", err)
	}
}

func TestService_GetOrCreateUser_AlreadyExists(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnRows(idRows("user-123"))

	userID, err := svc.GetOrCreateUser(context.Background(), "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if userID != "user-123" {
		t.Fatalf("expected existing user id, got %v", userID)
	}
	expectMet(t, mock)
}

func TestService_GetOrCreateUser_ExistsCheckDBError(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnError(errors.New("query failed"))

	_, err := svc.GetOrCreateUser(context.Background(), "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001")
	if err == nil || !strings.Contains(err.Error(), "database query failed") {
		t.Fatalf("expected wrapped DB error, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_GetOrCreateUser_Success(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	idpUserID := "idp-123"
	email := "user@example.com"
	phone := "+61400111222"
	ouID := "OU-001"
	ouHandle := "ou-001"

	mock.ExpectQuery(selectIDP).
		WithArgs(idpUserID).
		WillReturnRows(idRows())

	mock.ExpectExec(insertUser).
		WithArgs(newUserID{}, idpUserID, email, phone, ouID, ouHandle).
		WillReturnResult(sqlmock.NewResult(0, 1))

	userID, err := svc.GetOrCreateUser(context.Background(), idpUserID, email, phone, ouID, ouHandle)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if _, err := uuid.Parse(userID); err != nil {
		t.Fatalf("expected a UUID user id, got %q", userID)
	}
	expectMet(t, mock)
}

func TestService_GetOrCreateUser_NewIDIsUUID(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnRows(idRows())
	// An empty phone is written as "", not NULL.
	mock.ExpectExec(insertUser).
		WithArgs(newUserID{}, "idp-123", "user@example.com", "", "OU-001", "ou-001").
		WillReturnResult(sqlmock.NewResult(0, 1))

	if _, err := svc.GetOrCreateUser(context.Background(), "idp-123", "user@example.com", "", "OU-001", "ou-001"); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_GetOrCreateUser_DBError(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnRows(idRows())

	mock.ExpectExec(insertUser).
		WithArgs(newUserID{}, "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001").
		WillReturnError(errors.New("insert failed"))

	_, err := svc.GetOrCreateUser(context.Background(), "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001")
	if err == nil || !strings.Contains(err.Error(), "database insert failed") {
		t.Fatalf("expected wrapped insert error, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_GetOrCreateUser_RowsAffectedError(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnRows(idRows())

	mock.ExpectExec(insertUser).
		WithArgs(newUserID{}, "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001").
		WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))

	_, err := svc.GetOrCreateUser(context.Background(), "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001")
	if err == nil || !strings.Contains(err.Error(), "database insert failed") {
		t.Fatalf("expected wrapped error, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_GetOrCreateUser_DuplicateInsertReturnsExisting(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnRows(idRows())

	// INSERT: 0 rows affected (another writer inserted the same idp_user_id first)
	mock.ExpectExec(insertUser).
		WithArgs(newUserID{}, "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001").
		WillReturnResult(sqlmock.NewResult(0, 0))

	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnRows(idRows("user-123"))

	userID, err := svc.GetOrCreateUser(context.Background(), "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if userID != "user-123" {
		t.Fatalf("expected existing user id, got %v", userID)
	}
	expectMet(t, mock)
}

func TestService_GetOrCreateUser_InsertSkippedAndLookupFails(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	// Initial lookup: not found
	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnRows(idRows())

	// INSERT: 0 rows affected (race with another writer)
	mock.ExpectExec(insertUser).
		WithArgs(newUserID{}, "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001").
		WillReturnResult(sqlmock.NewResult(0, 0))

	// Follow-up lookup: also not found (pathological case)
	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnRows(idRows())

	_, err := svc.GetOrCreateUser(context.Background(), "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001")
	if err == nil || !strings.Contains(err.Error(), "insert skipped") {
		t.Fatalf("expected insert-skipped sentinel error, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_GetOrCreateUser_InsertSkippedAndLookupDBError(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	// Initial lookup: not found
	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnRows(idRows())

	// INSERT: 0 rows affected (race with another writer)
	mock.ExpectExec(insertUser).
		WithArgs(newUserID{}, "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001").
		WillReturnResult(sqlmock.NewResult(0, 0))

	// Follow-up lookup: real DB error (covers the lookupErr != nil branch)
	mock.ExpectQuery(selectIDP).
		WithArgs("idp-123").
		WillReturnError(errors.New("connection reset"))

	_, err := svc.GetOrCreateUser(context.Background(), "idp-123", "user@example.com", "+61400111222", "OU-001", "ou-001")
	if err == nil || !strings.Contains(err.Error(), "database query failed") {
		t.Fatalf("expected wrapped DB error, got %v", err)
	}
	expectMet(t, mock)
}

// --- UpdateUserData ---

func TestService_UpdateUserData_InvalidID(t *testing.T) {
	svc := NewService(nil)
	if err := svc.UpdateUserData(context.Background(), "", []byte(`{"k":"v"}`)); !errors.Is(err, ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID, got %v", err)
	}
}

func TestService_UpdateUserData_NotFound(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectExec(updateData).
		WithArgs([]byte(`{"k":"v"}`), "missing-id").
		WillReturnResult(sqlmock.NewResult(0, 0))

	if err := svc.UpdateUserData(context.Background(), "missing-id", []byte(`{"k":"v"}`)); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_UpdateUserData_DBError(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectExec(updateData).
		WithArgs([]byte(`{"k":"v"}`), "user-123").
		WillReturnError(errors.New("update failed"))

	if err := svc.UpdateUserData(context.Background(), "user-123", []byte(`{"k":"v"}`)); err == nil || !strings.Contains(err.Error(), "database update failed") {
		t.Fatalf("expected wrapped error, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_UpdateUserData_RowsAffectedError(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectExec(updateData).
		WithArgs([]byte(`{"k":"v"}`), "user-123").
		WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))

	err := svc.UpdateUserData(context.Background(), "user-123", []byte(`{"k":"v"}`))
	if err == nil || errors.Is(err, ErrUserNotFound) || !strings.Contains(err.Error(), "database update failed") {
		t.Fatalf("expected wrapped error, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_UpdateUserData_Success(t *testing.T) {
	db, mock := setupTestDB(t)
	svc := NewService(db)

	mock.ExpectExec(updateData).
		WithArgs([]byte(`{"k":"v"}`), "user-123").
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := svc.UpdateUserData(context.Background(), "user-123", []byte(`{"k":"v"}`)); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectMet(t, mock)
}

// --- Health ---

func TestService_Health_Success(t *testing.T) {
	db, mock := setupPingTestDB(t)
	svc := NewService(db)

	mock.ExpectPing()

	if err := svc.Health(context.Background()); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectMet(t, mock)
}

func TestService_Health_DBError(t *testing.T) {
	db, mock := setupPingTestDB(t)
	svc := NewService(db)

	mock.ExpectPing().WillReturnError(errors.New("health failed"))

	if err := svc.Health(context.Background()); err == nil || !strings.Contains(err.Error(), "user service health check failed") {
		t.Fatalf("expected wrapped error, got %v", err)
	}
	expectMet(t, mock)
}
