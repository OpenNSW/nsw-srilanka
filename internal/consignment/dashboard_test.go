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

var dashboardColumns = []string{"flow", "created_today", "in_progress", "finished_today"}

func TestDashboardCounter_CountsConsignments(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`FROM consignments co LEFT JOIN cases c ON c.id = co.id GROUP BY co.flow`).
		WithArgs(dashboardSince).
		WillReturnRows(sqlmock.NewRows(dashboardColumns).
			AddRow("EXPORT", 30, 200, 15).
			AddRow("IMPORT", 12, 118, 10))

	got, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, &admindashboard.Summary{
		Mode:         DashboardModeTNSW,
		CreatedToday: admindashboard.CreatedToday{Count: 42, ByFlow: map[string]int64{"EXPORT": 30, "IMPORT": 12}},
		InProgress:   admindashboard.InProgress{Count: 318, FinishedToday: 25},
	}, got)
}

func TestDashboardCounter_RunsOneQuery(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`count\(\*\) FILTER \(WHERE co.created_at >= \$1\) AS created_today,` +
		` count\(\*\) FILTER \(WHERE c.state = 'IN_PROGRESS'\) AS in_progress,` +
		` count\(\*\) FILTER \(WHERE c.state = 'FINISHED' AND c.updated_at >= \$1\) AS finished_today`).
		WithArgs(dashboardSince).
		WillReturnRows(sqlmock.NewRows(dashboardColumns).AddRow("IMPORT", 1, 1, 0))

	_, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestDashboardCounter_LeavesOutFlowsWithNothingCreatedToday(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`FROM consignments co`).
		WillReturnRows(sqlmock.NewRows(dashboardColumns).
			AddRow("EXPORT", 0, 7, 2).
			AddRow("IMPORT", 3, 4, 0))

	got, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	require.NoError(t, err)
	assert.Equal(t, map[string]int64{"IMPORT": 3}, got.CreatedToday.ByFlow)
	assert.Equal(t, int64(3), got.CreatedToday.Count)
	assert.Equal(t, admindashboard.InProgress{Count: 11, FinishedToday: 2}, got.InProgress)
}

func TestDashboardCounter_NoConsignments(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`FROM consignments co`).
		WillReturnRows(sqlmock.NewRows(dashboardColumns))

	got, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	require.NoError(t, err)
	assert.NotNil(t, got.CreatedToday.ByFlow, "byFlow is an empty object, never null")
	assert.Empty(t, got.CreatedToday.ByFlow)
	assert.Zero(t, got.CreatedToday.Count)
	assert.Zero(t, got.InProgress)
}

func TestDashboardCounter_QueryError(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`FROM consignments co`).WillReturnError(errors.New("connection reset"))

	_, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	assert.ErrorContains(t, err, "count consignments")
}

func TestDashboardCounter_ScanError(t *testing.T) {
	db, mock := newDashboardMockDB(t)
	mock.ExpectQuery(`FROM consignments co`).
		WillReturnRows(sqlmock.NewRows(dashboardColumns).AddRow("IMPORT", "not a number", 0, 0))

	_, err := NewDashboardCounter(db).Summary(context.Background(), dashboardSince)

	assert.ErrorContains(t, err, "count consignments")
}
