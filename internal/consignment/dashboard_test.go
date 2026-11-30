package consignment

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OpenNSW/core/platform/admindashboard"
)

var dashboardSince = time.Date(2026, 12, 3, 0, 0, 0, 0, time.FixedZone("+0530", 5*3600+1800))

func newDashboardMockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

func TestDashboardCounter_CountsConsignments(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`SELECT flow, count\(\*\) AS n FROM consignments WHERE created_at >= \$1 GROUP BY flow`).
		WithArgs(dashboardSince).
		WillReturnRows(sqlmock.NewRows([]string{"flow", "n"}).AddRow("EXPORT", 30).AddRow("IMPORT", 12))
	mock.ExpectQuery(`FROM cases c JOIN consignments co ON co.id = c.id`).
		WithArgs(dashboardSince).
		WillReturnRows(sqlmock.NewRows([]string{"in_progress", "finished_today"}).AddRow(318, 25))

	got, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, &admindashboard.Summary{
		Mode:         DashboardModeTNSW,
		CreatedToday: admindashboard.CreatedToday{Count: 42, ByFlow: map[string]int64{"EXPORT": 30, "IMPORT": 12}},
		InProgress:   admindashboard.InProgress{Count: 318, FinishedToday: 25},
	}, got)
}

func TestDashboardCounter_NoConsignmentsToday(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`FROM consignments WHERE created_at`).
		WillReturnRows(sqlmock.NewRows([]string{"flow", "n"}))
	mock.ExpectQuery(`FROM cases c JOIN consignments`).
		WillReturnRows(sqlmock.NewRows([]string{"in_progress", "finished_today"}).AddRow(0, 0))

	got, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	require.NoError(t, err)
	assert.NotNil(t, got.CreatedToday.ByFlow, "byFlow is an empty object, never null")
	assert.Empty(t, got.CreatedToday.ByFlow)
	assert.Zero(t, got.CreatedToday.Count)
}

func TestDashboardCounter_CreatedTodayError(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`FROM consignments`).WillReturnError(errors.New("connection reset"))

	_, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	assert.ErrorContains(t, err, "count consignments created today")
}

func TestDashboardCounter_ByStateError(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`FROM consignments WHERE created_at`).
		WillReturnRows(sqlmock.NewRows([]string{"flow", "n"}).AddRow("IMPORT", 1))
	mock.ExpectQuery(`FROM cases c JOIN consignments`).WillReturnError(errors.New("connection reset"))

	_, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	assert.ErrorContains(t, err, "count consignments by state")
}
