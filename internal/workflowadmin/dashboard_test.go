package workflowadmin

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/OpenNSW/core/platform/authn"
)

var dashboardSince = time.Date(2026, 11, 27, 0, 0, 0, 0, time.FixedZone("+0530", 5*3600+1800))

// newRecordingMockDB is newMockDB that also records every statement run, so a test can check
// what the SQL leaves out (the agency's role filter in TNSW, consignments in an agency).
func newRecordingMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, *[]string) {
	t.Helper()
	var ran []string
	matcher := sqlmock.QueryMatcherFunc(func(expected, actual string) error {
		ran = append(ran, actual)
		return sqlmock.QueryMatcherRegexp.Match(expected, actual)
	})
	mockDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	require.NoError(t, err)
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB, DriverName: "postgres"}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	return db, mock, &ran
}

func TestDashboardService_Summary_TNSW(t *testing.T) {
	db, mock, ran := newRecordingMockDB(t)
	svc := NewDashboardService(db, emptyArtifactSet(t), nil, false, nil)

	mock.ExpectQuery(`SELECT flow, count\(\*\) AS n FROM consignments WHERE created_at >= \$1 GROUP BY flow`).
		WithArgs(dashboardSince).
		WillReturnRows(sqlmock.NewRows([]string{"flow", "n"}).AddRow("EXPORT", 30).AddRow("IMPORT", 12))
	mock.ExpectQuery(`FROM cases c JOIN consignments co ON co.id = c.id`).
		WithArgs(dashboardSince).
		WillReturnRows(sqlmock.NewRows([]string{"in_progress", "finished_today"}).AddRow(318, 25))

	got, err := svc.Summary(context.Background(), dashboardSince)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Equal(t, &DashboardSummary{
		Mode:         DashboardModeTNSW,
		CreatedToday: DashboardCreatedToday{Count: 42, ByFlow: map[string]int64{"EXPORT": 30, "IMPORT": 12}},
		InProgress:   DashboardInProgress{Count: 318, FinishedToday: 25},
	}, got)

	for _, q := range *ran {
		assert.NotContains(t, q, "taskflow_task_roles", "TNSW counts every task, not only some roles'")
	}
}

func TestDashboardService_Summary_Agency(t *testing.T) {
	db, mock, ran := newRecordingMockDB(t)
	roles := []string{"nppo_officer", "officer"}
	svc := NewDashboardService(db, emptyArtifactSet(t), nil, true, roles)

	ownFilter := `AND EXISTS \(SELECT 1 FROM taskflow_task_roles r WHERE r.task_id = t.task_id AND r.role IN \(\$\d+,\$\d+\)\)`
	mock.ExpectQuery(`AS awaiting_user FROM taskflow_tasks t WHERE TRUE `+ownFilter).
		WithArgs(dashboardSince, dashboardSince, "nppo_officer", "officer").
		WillReturnRows(sqlmock.NewRows([]string{"created", "completed", "open", "awaiting_user"}).AddRow(14, 9, 40, 25))

	got, err := svc.Summary(context.Background(), dashboardSince)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Equal(t, &DashboardSummary{
		Mode:         DashboardModeAgency,
		CreatedToday: DashboardCreatedToday{Count: 14, ByFlow: map[string]int64{}},
		InProgress:   DashboardInProgress{Count: 40, FinishedToday: 9, AwaitingUser: 25},
	}, got)

	for _, q := range *ran {
		assert.NotContains(t, q, "consignments", "an agency has no consignments")
	}
}

func TestDashboardService_Summary_QueryError(t *testing.T) {
	db, mock, _ := newRecordingMockDB(t)
	svc := NewDashboardService(db, emptyArtifactSet(t), nil, false, nil)
	mock.ExpectQuery(`FROM consignments`).WillReturnError(errors.New("connection reset"))

	_, err := svc.Summary(context.Background(), dashboardSince)
	assert.ErrorContains(t, err, "count consignments created today")
}

func dashboardRequest(p *authn.Principal, query string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard/summary"+query, nil)
	if p != nil {
		r = r.WithContext(authn.ContextWithPrincipal(r.Context(), p))
	}
	return r
}

func TestDashboardHandler_GetSummary(t *testing.T) {
	t.Run("unauthenticated", func(t *testing.T) {
		db, _, _ := newRecordingMockDB(t)
		h := NewDashboardHandler(NewDashboardService(db, emptyArtifactSet(t), nil, false, nil))
		rec := httptest.NewRecorder()
		h.HandleGetDashboardSummary(rec, dashboardRequest(nil, "?since=2026-11-27T00:00:00Z"))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	for name, query := range map[string]string{
		"missing since": "",
		"invalid since": "?since=yesterday",
		"date only":     "?since=2026-11-27",
	} {
		t.Run(name, func(t *testing.T) {
			db, _, ran := newRecordingMockDB(t)
			h := NewDashboardHandler(NewDashboardService(db, emptyArtifactSet(t), nil, false, nil))
			rec := httptest.NewRecorder()
			h.HandleGetDashboardSummary(rec, dashboardRequest(adminUser, query))
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Empty(t, *ran, "a bad request reads nothing")
		})
	}

	t.Run("database error", func(t *testing.T) {
		db, mock, _ := newRecordingMockDB(t)
		mock.ExpectQuery(`FROM consignments`).WillReturnError(errors.New("connection reset"))
		h := NewDashboardHandler(NewDashboardService(db, emptyArtifactSet(t), nil, false, nil))
		rec := httptest.NewRecorder()
		h.HandleGetDashboardSummary(rec, dashboardRequest(adminUser, "?since=2026-11-27T00:00:00Z"))
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NotContains(t, rec.Body.String(), "connection reset", "the cause stays in the logs")
	})

	t.Run("ok", func(t *testing.T) {
		db, mock, _ := newRecordingMockDB(t)
		since := "2026-11-27T00:00:00+05:30"
		sinceArg := matchTime(dashboardSince)
		mock.ExpectQuery(`FROM consignments`).WithArgs(sinceArg).
			WillReturnRows(sqlmock.NewRows([]string{"flow", "n"}).AddRow("EXPORT", 42))
		mock.ExpectQuery(`FROM cases c JOIN consignments co`).WithArgs(sinceArg).
			WillReturnRows(sqlmock.NewRows([]string{"in_progress", "finished_today"}).AddRow(318, 25))
		h := NewDashboardHandler(NewDashboardService(db, emptyArtifactSet(t), nil, false, nil))
		rec := httptest.NewRecorder()
		h.HandleGetDashboardSummary(rec, dashboardRequest(adminUser, "?since="+strings.ReplaceAll(since, "+", "%2B")))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NoError(t, mock.ExpectationsWereMet())

		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "tnsw", body["mode"])
		assert.Equal(t, map[string]any{"count": 42.0, "byFlow": map[string]any{"EXPORT": 42.0}}, body["createdToday"])
		assert.Equal(t, map[string]any{"count": 318.0, "finishedToday": 25.0, "awaitingUser": 0.0}, body["inProgress"])
		assert.Len(t, body, 3, "only mode, createdToday and inProgress")
	})
}

// matchTime matches a time argument by instant, whatever zone it was parsed in.
type matchTime time.Time

func (m matchTime) Match(v driver.Value) bool {
	t, ok := v.(time.Time)
	return ok && t.Equal(time.Time(m))
}
