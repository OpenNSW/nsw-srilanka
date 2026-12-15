package consignment

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// expectNameCase expects case C1 to be found and named name, or keep its name when name is
// empty; found is whether C1 exists.
func expectNameCase(mock sqlmock.Sqlmock, name string, found bool) {
	var rows int64
	if found {
		rows = 1
	}
	mock.ExpectExec(`UPDATE cases SET name = COALESCE\(NULLIF\(\$1, ''\), name\), updated_at = now\(\) WHERE id = \$2`).
		WithArgs(name, "C1").
		WillReturnResult(sqlmock.NewResult(0, rows))
}

// expectCHAParty expects cha-1-ou to be recorded as case C1's "cha" party, replacing an
// earlier one.
func expectCHAParty(mock sqlmock.Sqlmock) {
	mock.ExpectExec(`INSERT INTO case_parties .* ON CONFLICT \(case_id, role\) DO UPDATE`).
		WithArgs("C1", "cha", "ou", "cha-1-ou", nil, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
}

// expectLegacyCHA expects cha-1 to be written to C1's consignments row, which updates
// rows rows.
func expectLegacyCHA(mock sqlmock.Sqlmock, rows int64) {
	mock.ExpectExec(`UPDATE consignments SET cha_company_id = \$1, updated_at = now\(\) WHERE id = \$2`).
		WithArgs("cha-1", "C1").
		WillReturnResult(sqlmock.NewResult(0, rows))
}

func TestAssignCHANamesTheConsignment(t *testing.T) {
	db, mock := setupTestDB(t)
	mock.ExpectBegin()
	expectNameCase(mock, "Tea to Rotterdam", true)
	expectCHAParty(mock)
	expectLegacyCHA(mock, 1)
	mock.ExpectCommit()

	require.NoError(t, NewCHAWriter(db).AssignCHA(context.Background(), "C1", "cha-1", "cha-1-ou", "Tea to Rotterdam"))
	require.NoError(t, mock.ExpectationsWereMet())
}

// An empty name leaves the consignment's name alone.
func TestAssignCHAWithoutAName(t *testing.T) {
	db, mock := setupTestDB(t)
	mock.ExpectBegin()
	expectNameCase(mock, "", true)
	expectCHAParty(mock)
	expectLegacyCHA(mock, 1)
	mock.ExpectCommit()

	require.NoError(t, NewCHAWriter(db).AssignCHA(context.Background(), "C1", "cha-1", "cha-1-ou", ""))
	require.NoError(t, mock.ExpectationsWereMet())
}

// A consignment that does not exist is refused before any party is written.
func TestAssignCHAUnknownConsignment(t *testing.T) {
	db, mock := setupTestDB(t)
	mock.ExpectBegin()
	expectNameCase(mock, "Tea", false)
	mock.ExpectRollback()

	err := NewCHAWriter(db).AssignCHA(context.Background(), "C1", "cha-1", "cha-1-ou", "Tea")
	require.ErrorIs(t, err, ErrConsignmentNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

// A failed update of the case is returned, and nothing else is written.
func TestAssignCHAFailsWhenTheCaseCannotBeUpdated(t *testing.T) {
	db, mock := setupTestDB(t)
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE cases`).WillReturnError(sql.ErrConnDone)
	mock.ExpectRollback()

	err := NewCHAWriter(db).AssignCHA(context.Background(), "C1", "cha-1", "cha-1-ou", "")
	require.ErrorIs(t, err, sql.ErrConnDone)
	assert.NotErrorIs(t, err, ErrConsignmentNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

// A failed party write rolls back the case's update with it. The pool holds one
// connection, which the transaction takes, so a party write on the pool instead of the
// transaction waits for it and times out.
func TestAssignCHARollsBackWhenThePartyFails(t *testing.T) {
	db, mock := setupTestDB(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	mock.ExpectBegin()
	expectNameCase(mock, "", true)
	mock.ExpectExec(`INSERT INTO case_parties`).WillReturnError(sql.ErrConnDone)
	mock.ExpectRollback()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.ErrorIs(t, NewCHAWriter(db).AssignCHA(ctx, "C1", "cha-1", "cha-1-ou", ""), sql.ErrConnDone)
	require.NoError(t, mock.ExpectationsWereMet())
}

// A failed write of the consignments row's CHA rolls back the case and its party.
func TestAssignCHARollsBackWhenTheLegacyWriteFails(t *testing.T) {
	db, mock := setupTestDB(t)
	mock.ExpectBegin()
	expectNameCase(mock, "", true)
	expectCHAParty(mock)
	mock.ExpectExec(`UPDATE consignments SET cha_company_id`).WillReturnError(sql.ErrConnDone)
	mock.ExpectRollback()

	require.ErrorIs(t, NewCHAWriter(db).AssignCHA(context.Background(), "C1", "cha-1", "cha-1-ou", ""), sql.ErrConnDone)
	require.NoError(t, mock.ExpectationsWereMet())
}

// A consignment with no consignments row, as one created after the table is retired,
// still gets its CHA: the row's update needs no row.
func TestAssignCHAWithoutAConsignmentsRow(t *testing.T) {
	db, mock := setupTestDB(t)
	mock.ExpectBegin()
	expectNameCase(mock, "", true)
	expectCHAParty(mock)
	expectLegacyCHA(mock, 0)
	mock.ExpectCommit()

	require.NoError(t, NewCHAWriter(db).AssignCHA(context.Background(), "C1", "cha-1", "cha-1-ou", ""))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestNewCHAWriterRefusesANilDB(t *testing.T) {
	assert.PanicsWithValue(t, "db is nil", func() { NewCHAWriter(nil) })
}
