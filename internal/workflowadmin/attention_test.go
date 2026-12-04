package workflowadmin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OpenNSW/core/platform/authn"
	workflow "github.com/OpenNSW/core/workflow"
)

var attentionColumns = []string{"reason", "case_id", "task_id", "task_template_id", "manifest_version", "since", "item_id", "workflow_id"}

func attentionCount(n int64) *sqlmock.Rows { return sqlmock.NewRows([]string{"count"}).AddRow(n) }

func heldAt(h int) time.Time { return time.Date(2026, 11, 25, h, 0, 0, 0, time.UTC) }

const (
	attentionCountQuery = `SELECT count\(\*\) FROM \(SELECT 'ON_HOLD' AS reason`
	attentionListQuery  = `SELECT reason, case_id, task_id, task_template_id, manifest_version, since, item_id, workflow_id FROM \(SELECT 'ON_HOLD' AS reason`
	attentionOrder      = `ORDER BY since DESC, case_id, item_id OFFSET \$\d+ LIMIT \$\d+`
)

func TestDashboardService_Attention_TNSW(t *testing.T) {
	db, mock, ran := newRecordingMockDB(t)
	svc := NewDashboardService(db, emptyArtifactSet(t), nil, false, nil)

	// The rejections are the latest document per (case, workflow), and only on cases in
	// progress, for CusDecs and dispatch notes alike.
	rejected := `UNION ALL SELECT 'ASYCUDA_REJECTED', r.case_id, NULL, r.kind, 0, r.since, r.id, NULL FROM \(` +
		`SELECT d.id, d.case_id, d.updated_at AS since, d.kind FROM \(SELECT DISTINCT ON \(case_id, workflow_id\) .* ` +
		`FROM cusdec_declarations .* ORDER BY case_id, workflow_id, created_at DESC\) d ` +
		`JOIN cases c ON c.id = d.case_id WHERE d.status = 'FAILED' AND c.state = 'IN_PROGRESS' UNION ALL .*` +
		`FROM dispatch_notes .* ORDER BY case_id, workflow_id, created_at DESC\) d ` +
		`JOIN cases c ON c.id = d.case_id WHERE d.status = 'FAILED' AND c.state = 'IN_PROGRESS'\) r`
	mock.ExpectQuery(attentionCountQuery + `.*` + rejected + `\) a$`).
		WillReturnRows(attentionCount(5))
	mock.ExpectQuery(attentionListQuery+`.*`+rejected+`\) a `+attentionOrder).
		WithArgs(0, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns).
			AddRow(AttentionOnHold, "case-1", "task-1", "npqs-phyto-review", 2, heldAt(1), "task-1", "task-wf-1").
			AddRow(AttentionOnHold, "case-2", "task-2", "customs-cusdec-prep", 1, heldAt(2), "task-2", "task-wf-2").
			AddRow(AttentionAsycudaRejected, "case-3", nil, asycudaKindCusdec, 0, heldAt(0), "cusdec-3", nil).
			AddRow(AttentionAsycudaRejected, "case-4", nil, asycudaKindCDN, 0, heldAt(3), "cdn-4a", nil).
			// A second rejected dispatch note on the same case (another CDN workflow) is its own row.
			AddRow(AttentionAsycudaRejected, "case-4", nil, asycudaKindCDN, 0, heldAt(3), "cdn-4b", nil))

	items, total, err := svc.Attention(context.Background(), 0, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Equal(t, int64(5), total)
	assert.Equal(t, []AttentionItem{
		// No render config in the empty manifest, so a task is named by its template id.
		{Reason: AttentionOnHold, CaseID: "case-1", ItemID: "task-1", TaskID: "task-1", TaskName: "npqs-phyto-review", Agency: "NPQS", Since: "2026-11-25T01:00:00Z"},
		{Reason: AttentionOnHold, CaseID: "case-2", ItemID: "task-2", TaskID: "task-2", TaskName: "customs-cusdec-prep", Agency: "Customs", Since: "2026-11-25T02:00:00Z"},
		{Reason: AttentionAsycudaRejected, CaseID: "case-3", ItemID: "cusdec-3", TaskName: "CusDec submission", Agency: "Customs", Since: "2026-11-25T00:00:00Z"},
		{Reason: AttentionAsycudaRejected, CaseID: "case-4", ItemID: "cdn-4a", TaskName: "Cargo dispatch note", Agency: "Customs", Since: "2026-11-25T03:00:00Z"},
		{Reason: AttentionAsycudaRejected, CaseID: "case-4", ItemID: "cdn-4b", TaskName: "Cargo dispatch note", Agency: "Customs", Since: "2026-11-25T03:00:00Z"},
	}, items)

	for _, q := range *ran {
		assert.NotContains(t, q, "taskflow_task_roles", "TNSW lists every task on hold")
	}
}

func TestDashboardService_Attention_Agency(t *testing.T) {
	db, mock, ran := newRecordingMockDB(t)
	svc := NewDashboardService(db, emptyArtifactSet(t), nil, true, []string{"nppo_officer", "officer"})

	ownFilter := `WHERE t.state = 'ON_HOLD' AND EXISTS \(SELECT 1 FROM taskflow_task_roles r WHERE r.task_id = t.task_id AND r.role IN \(\$1,\$2\)\)\) a`
	mock.ExpectQuery(attentionCountQuery+`.*`+ownFilter+`$`).
		WithArgs("nppo_officer", "officer").
		WillReturnRows(attentionCount(1))
	mock.ExpectQuery(attentionListQuery+`.*`+ownFilter+` `+attentionOrder).
		WithArgs("nppo_officer", "officer", 0, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns).
			AddRow(AttentionOnHold, "case-9", "task-9", "npqs-inspection-booking", 3, heldAt(4), "task-9", "task-wf-9"))

	items, total, err := svc.Attention(context.Background(), 0, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Equal(t, int64(1), total)
	assert.Equal(t, []AttentionItem{
		// Every task is the agency's own, so none names an agency.
		{Reason: AttentionOnHold, CaseID: "case-9", ItemID: "task-9", TaskID: "task-9", TaskName: "npqs-inspection-booking", Since: "2026-11-25T04:00:00Z"},
	}, items)

	for _, q := range *ran {
		assert.NotContains(t, q, "cusdec_declarations", "an agency doesn't talk to ASYCUDA")
		assert.NotContains(t, q, "dispatch_notes", "an agency doesn't talk to ASYCUDA")
	}
}

// A page past the end of the list, or an empty list, reads no page.
func TestDashboardService_Attention_PastTheEnd(t *testing.T) {
	for name, tc := range map[string]struct {
		total  int64
		offset int
	}{
		"empty list":   {total: 0, offset: 0},
		"past the end": {total: 3, offset: 10},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, _ := newRecordingMockDB(t)
			svc := NewDashboardService(db, emptyArtifactSet(t), nil, false, nil)
			mock.ExpectQuery(attentionCountQuery).WillReturnRows(attentionCount(tc.total))

			items, total, err := svc.Attention(context.Background(), tc.offset, 10)
			require.NoError(t, err)
			require.NoError(t, mock.ExpectationsWereMet())
			assert.Equal(t, tc.total, total)
			assert.Equal(t, []AttentionItem{}, items)
		})
	}
}

func TestDashboardService_Attention_QueryError(t *testing.T) {
	db, mock, _ := newRecordingMockDB(t)
	svc := NewDashboardService(db, emptyArtifactSet(t), nil, false, nil)
	mock.ExpectQuery(attentionCountQuery).WillReturnRows(attentionCount(2))
	mock.ExpectQuery(attentionListQuery).WillReturnError(errors.New("connection reset"))

	_, _, err := svc.Attention(context.Background(), 0, 10)
	assert.ErrorContains(t, err, "list needs-attention items")
}

// fakeTaskWorkflows answers GetStatus from statuses, with err for a workflow in errs, or with
// no instance and no error for a workflow in missing, and records which workflows were read.
type fakeTaskWorkflows struct {
	mu       sync.Mutex
	statuses map[string]workflow.ExecutionStatus
	errs     map[string]error
	missing  map[string]bool
	read     []string
}

func (f *fakeTaskWorkflows) GetStatus(_ context.Context, workflowID string) (*workflow.WorkflowInstance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.read = append(f.read, workflowID)
	if err := f.errs[workflowID]; err != nil {
		return nil, err
	}
	if f.missing[workflowID] {
		return nil, nil
	}
	return &workflow.WorkflowInstance{Status: f.statuses[workflowID]}, nil
}

func TestDashboardService_Attention_FailedTaskWorkflows(t *testing.T) {
	db, mock, _ := newRecordingMockDB(t)
	engine := &fakeTaskWorkflows{
		statuses: map[string]workflow.ExecutionStatus{
			"task-wf-aborted": workflow.StatusFailed,
			"task-wf-parked":  workflow.StatusRunning,
		},
		errs:    map[string]error{"task-wf-unreadable": errors.New("deadline exceeded")},
		missing: map[string]bool{"task-wf-missing": true},
	}
	svc := NewDashboardService(db, emptyArtifactSet(t), engine, false, nil)
	mock.ExpectQuery(attentionCountQuery).WillReturnRows(attentionCount(6))
	mock.ExpectQuery(attentionListQuery).
		WithArgs(0, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns).
			AddRow(AttentionOnHold, "case-1", "task-1", "npqs-apply", 1, heldAt(1), "task-1", "task-wf-aborted").
			AddRow(AttentionOnHold, "case-2", "task-2", "npqs-apply", 1, heldAt(2), "task-2", "task-wf-parked").
			AddRow(AttentionOnHold, "case-3", "task-3", "npqs-apply", 1, heldAt(3), "task-3", "task-wf-unreadable").
			AddRow(AttentionOnHold, "case-4", "task-4", "npqs-apply", 1, heldAt(4), "task-4", nil).
			AddRow(AttentionOnHold, "case-6", "task-6", "npqs-apply", 1, heldAt(5), "task-6", "task-wf-missing").
			AddRow(AttentionAsycudaRejected, "case-5", nil, asycudaKindCusdec, 0, heldAt(0), "cusdec-5", nil))

	items, total, err := svc.Attention(context.Background(), 0, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	// The total stays the database's: failing changes an item's reason, not whether it's listed.
	assert.Equal(t, int64(6), total)
	reasons := make([]string, len(items))
	for i, item := range items {
		reasons[i] = item.Reason
	}
	assert.Equal(t, []string{
		AttentionTaskFailed,      // the engine reports it FAILED
		AttentionOnHold,          // still parked
		AttentionOnHold,          // unreadable: left as the database says
		AttentionOnHold,          // no task workflow to read
		AttentionOnHold,          // the engine returned no instance: left as the database says
		AttentionAsycudaRejected, // not a task workflow
	}, reasons)
	assert.ElementsMatch(t, []string{"task-wf-aborted", "task-wf-parked", "task-wf-unreadable", "task-wf-missing"}, engine.read)
}

func TestAgencyLabel(t *testing.T) {
	for prefix, want := range map[string]string{
		"npqs":    "NPQS",
		"cda":     "CDA",
		"customs": "Customs",
		"trade":   "Trade",
		"":        "",
	} {
		assert.Equal(t, want, agencyLabel(prefix), prefix)
	}
}

func attentionRequest(p *authn.Principal, query string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard/attention"+query, nil)
	if p != nil {
		r = r.WithContext(authn.ContextWithPrincipal(r.Context(), p))
	}
	return r
}

func TestDashboardHandler_GetAttention(t *testing.T) {
	t.Run("unauthenticated", func(t *testing.T) {
		db, _, ran := newRecordingMockDB(t)
		h := NewDashboardHandler(NewDashboardService(db, emptyArtifactSet(t), nil, false, nil))
		rec := httptest.NewRecorder()
		h.HandleGetDashboardAttention(rec, attentionRequest(nil, ""))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Empty(t, *ran)
	})

	for name, query := range map[string]string{
		"offset not a number": "?offset=x",
		"negative offset":     "?offset=-1",
		"limit not a number":  "?limit=x",
		"zero limit":          "?limit=0",
	} {
		t.Run(name, func(t *testing.T) {
			db, _, ran := newRecordingMockDB(t)
			h := NewDashboardHandler(NewDashboardService(db, emptyArtifactSet(t), nil, false, nil))
			rec := httptest.NewRecorder()
			h.HandleGetDashboardAttention(rec, attentionRequest(adminUser, query))
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Empty(t, *ran, "a bad request reads nothing")
		})
	}

	for name, tc := range map[string]struct {
		query         string
		offset, limit int
	}{
		"default page of 10": {query: "", offset: 0, limit: 10},
		"offset and limit":   {query: "?offset=10&limit=5", offset: 10, limit: 5},
		"limit capped":       {query: "?limit=500", offset: 0, limit: 100},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, _ := newRecordingMockDB(t)
			mock.ExpectQuery(attentionCountQuery).WillReturnRows(attentionCount(30))
			mock.ExpectQuery(attentionListQuery).WithArgs(tc.offset, tc.limit).
				WillReturnRows(sqlmock.NewRows(attentionColumns).
					AddRow(AttentionOnHold, "case-1", "task-1", "sltb-blendsheet", 1, heldAt(5), "task-1", nil))

			h := NewDashboardHandler(NewDashboardService(db, emptyArtifactSet(t), nil, false, nil))
			rec := httptest.NewRecorder()
			h.HandleGetDashboardAttention(rec, attentionRequest(adminUser, tc.query))
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.NoError(t, mock.ExpectationsWereMet())

			var body map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, 30.0, body["total"])
			assert.Equal(t, float64(tc.offset), body["offset"])
			assert.Equal(t, float64(tc.limit), body["limit"])
			assert.Equal(t, []any{map[string]any{
				"reason":   "ON_HOLD",
				"caseId":   "case-1",
				"itemId":   "task-1",
				"taskId":   "task-1",
				"taskName": "sltb-blendsheet",
				"agency":   "SLTB",
				"since":    "2026-11-25T05:00:00Z",
			}}, body["items"])
		})
	}

	t.Run("database error", func(t *testing.T) {
		db, mock, _ := newRecordingMockDB(t)
		mock.ExpectQuery(attentionCountQuery).WillReturnError(errors.New("connection reset"))
		h := NewDashboardHandler(NewDashboardService(db, emptyArtifactSet(t), nil, false, nil))
		rec := httptest.NewRecorder()
		h.HandleGetDashboardAttention(rec, attentionRequest(adminUser, ""))
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NotContains(t, rec.Body.String(), "connection reset", "the cause stays in the logs")
	})

	t.Run("empty list", func(t *testing.T) {
		db, mock, _ := newRecordingMockDB(t)
		mock.ExpectQuery(attentionCountQuery).WillReturnRows(attentionCount(0))
		h := NewDashboardHandler(NewDashboardService(db, emptyArtifactSet(t), nil, false, nil))
		rec := httptest.NewRecorder()
		h.HandleGetDashboardAttention(rec, attentionRequest(adminUser, ""))
		require.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{"items":[],"total":0,"offset":0,"limit":10}`, rec.Body.String())
	})
}
