package adminattention

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OpenNSW/core/artifact"
	"github.com/OpenNSW/core/artifact/testutil"
	workflow "github.com/OpenNSW/core/workflow"
)

// newRecordingMockDB returns a mock database that matches queries by regular expression, as
// sqlmock does by default, and records every query it is sent, so a test can check what the
// SQL leaves out.
func newRecordingMockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock, *[]string) {
	t.Helper()
	var (
		mu  sync.Mutex
		ran []string
	)
	matcher := sqlmock.QueryMatcherFunc(func(expected, actual string) error {
		mu.Lock()
		ran = append(ran, actual)
		mu.Unlock()
		return sqlmock.QueryMatcherRegexp.Match(expected, actual)
	})
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, mock, &ran
}

// emptyArtifactSet is an empty, but present, manifest: render config lookups fall back to the
// task template id, which is all these tests need.
func emptyArtifactSet(t *testing.T) *artifact.Set {
	t.Helper()
	set, err := artifact.LoadSet(context.Background(), testutil.MemLoader{
		"manifest_v1.json": []byte(`{"artifacts":[]}`),
	})
	require.NoError(t, err)
	return set
}

var attentionColumns = []string{"reason", "case_id", "task_id", "task_template_id", "manifest_version", "since", "item_id", "workflow_id", "total"}

func attentionCount(n int64) *sqlmock.Rows { return sqlmock.NewRows([]string{"count"}).AddRow(n) }

func heldAt(h int) time.Time { return time.Date(2026, 11, 25, h, 0, 0, 0, time.UTC) }

const (
	attentionCountQuery = `SELECT count\(\*\) FROM \(SELECT 'ON_HOLD' AS reason`
	attentionListQuery  = `SELECT reason, case_id, task_id, task_template_id, manifest_version, since, item_id, workflow_id,` +
		` count\(\*\) OVER \(\) AS total FROM \(SELECT 'ON_HOLD' AS reason`
	attentionOrder = `ORDER BY since DESC, case_id, item_id OFFSET \$\d+ LIMIT \$\d+`
)

func TestService_Attention_TNSW(t *testing.T) {
	db, mock, ran := newRecordingMockDB(t)
	svc := NewService(db, emptyArtifactSet(t), nil, false, nil)

	// The rejections are the latest document per (case, workflow), and only on cases in
	// progress, for CusDecs and dispatch notes alike.
	rejected := `UNION ALL SELECT 'ASYCUDA_REJECTED', r.case_id, NULL, r.kind, 0, r.since, r.id, NULL FROM \(` +
		`SELECT d.id, d.case_id, d.updated_at AS since, d.kind FROM \(SELECT DISTINCT ON \(case_id, workflow_id\) .* ` +
		`FROM cusdec_declarations .* ORDER BY case_id, workflow_id, created_at DESC, id DESC\) d ` +
		`JOIN cases c ON c.id = d.case_id WHERE d.status = 'FAILED' AND c.state = 'IN_PROGRESS' UNION ALL .*` +
		`FROM dispatch_notes .* ORDER BY case_id, workflow_id, created_at DESC, id DESC\) d ` +
		`JOIN cases c ON c.id = d.case_id WHERE d.status = 'FAILED' AND c.state = 'IN_PROGRESS'\) r`
	mock.ExpectQuery(attentionListQuery+`.*`+rejected+`\) a `+attentionOrder).
		WithArgs(0, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns).
			AddRow(ReasonOnHold, "case-1", "task-1", "npqs-phyto-review", 2, heldAt(1), "task-1", "task-wf-1", 5).
			AddRow(ReasonOnHold, "case-2", "task-2", "customs-cusdec-prep", 1, heldAt(2), "task-2", "task-wf-2", 5).
			AddRow(ReasonAsycudaRejected, "case-3", nil, asycudaKindCusdec, 0, heldAt(0), "cusdec-3", nil, 5).
			AddRow(ReasonAsycudaRejected, "case-4", nil, asycudaKindCDN, 0, heldAt(3), "cdn-4a", nil, 5).
			// A second rejected dispatch note on the same case (another CDN workflow) is its own row.
			AddRow(ReasonAsycudaRejected, "case-4", nil, asycudaKindCDN, 0, heldAt(3), "cdn-4b", nil, 5))

	items, total, err := svc.Attention(context.Background(), 0, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Equal(t, int64(5), total)
	assert.Equal(t, []Item{
		// No render config in the empty manifest, so a task is named by its template id.
		{Reason: ReasonOnHold, CaseID: "case-1", ItemID: "task-1", TaskID: "task-1", TaskName: "npqs-phyto-review", Agency: "NPQS", Since: "2026-11-25T01:00:00Z"},
		{Reason: ReasonOnHold, CaseID: "case-2", ItemID: "task-2", TaskID: "task-2", TaskName: "customs-cusdec-prep", Agency: "Customs", Since: "2026-11-25T02:00:00Z"},
		{Reason: ReasonAsycudaRejected, CaseID: "case-3", ItemID: "cusdec-3", TaskName: "CusDec submission", Agency: "Customs", Since: "2026-11-25T00:00:00Z"},
		{Reason: ReasonAsycudaRejected, CaseID: "case-4", ItemID: "cdn-4a", TaskName: "Cargo dispatch note", Agency: "Customs", Since: "2026-11-25T03:00:00Z"},
		{Reason: ReasonAsycudaRejected, CaseID: "case-4", ItemID: "cdn-4b", TaskName: "Cargo dispatch note", Agency: "Customs", Since: "2026-11-25T03:00:00Z"},
	}, items)

	for _, q := range *ran {
		assert.NotContains(t, q, "taskflow_task_roles", "TNSW lists every task on hold")
	}
}

// A task template id with no agency prefix names no agency, rather than passing the whole id
// off as one.
func TestService_Attention_TNSW_UnprefixedTemplateID(t *testing.T) {
	db, mock, _ := newRecordingMockDB(t)
	svc := NewService(db, emptyArtifactSet(t), nil, false, nil)
	mock.ExpectQuery(attentionListQuery).
		WithArgs(0, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns).
			AddRow(ReasonOnHold, "case-1", "task-1", "review", 1, heldAt(1), "task-1", nil, 1))

	items, _, err := svc.Attention(context.Background(), 0, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, items, 1)
	assert.Equal(t, "review", items[0].TaskName)
	assert.Empty(t, items[0].Agency, "an unprefixed template id is not an agency")
}

func TestService_Attention_Agency(t *testing.T) {
	db, mock, ran := newRecordingMockDB(t)
	svc := NewService(db, emptyArtifactSet(t), nil, true, []string{"nppo_officer", "officer"})

	ownFilter := `WHERE t.state = 'ON_HOLD' AND EXISTS \(SELECT 1 FROM taskflow_task_roles r WHERE r.task_id = t.task_id AND r.role IN \(\$1,\$2\)\)\) a`
	mock.ExpectQuery(attentionListQuery+`.*`+ownFilter+` `+regexp.QuoteMeta(`ORDER BY since DESC, case_id, item_id OFFSET $3 LIMIT $4`)).
		WithArgs("nppo_officer", "officer", 0, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns).
			AddRow(ReasonOnHold, "case-9", "task-9", "npqs-inspection-booking", 3, heldAt(4), "task-9", "task-wf-9", 1))

	items, total, err := svc.Attention(context.Background(), 0, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Equal(t, int64(1), total)
	assert.Equal(t, []Item{
		// Every task is the agency's own, so none names an agency.
		{Reason: ReasonOnHold, CaseID: "case-9", ItemID: "task-9", TaskID: "task-9", TaskName: "npqs-inspection-booking", Since: "2026-11-25T04:00:00Z"},
	}, items)

	for _, q := range *ran {
		assert.NotContains(t, q, "cusdec_declarations", "an agency doesn't talk to ASYCUDA")
		assert.NotContains(t, q, "dispatch_notes", "an agency doesn't talk to ASYCUDA")
	}
}

// An agency with no roles owns no task, so its list is empty, and no query runs with an empty
// IN list.
func TestService_Attention_AgencyWithoutRoles(t *testing.T) {
	for name, roles := range map[string][]string{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			db, mock, ran := newRecordingMockDB(t)
			svc := NewService(db, emptyArtifactSet(t), nil, true, roles)

			items, total, err := svc.Attention(context.Background(), 0, 10)
			require.NoError(t, err)
			require.NoError(t, mock.ExpectationsWereMet())
			assert.Equal(t, int64(0), total)
			assert.Equal(t, []Item{}, items)
			assert.Empty(t, *ran)
		})
	}
}

// The page query carries the total, so a page with items needs no second query.
func TestService_Attention_TotalFromThePageQuery(t *testing.T) {
	db, mock, ran := newRecordingMockDB(t)
	svc := NewService(db, emptyArtifactSet(t), nil, false, nil)
	mock.ExpectQuery(attentionListQuery).
		WithArgs(10, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns).
			AddRow(ReasonOnHold, "case-1", "task-1", "npqs-apply", 1, heldAt(1), "task-1", nil, 11))

	items, total, err := svc.Attention(context.Background(), 10, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Equal(t, int64(11), total)
	assert.Len(t, items, 1)
	assert.Len(t, *ran, 1, "the total comes with the page")
}

// An empty first page means an empty list, so nothing more is read.
func TestService_Attention_EmptyList(t *testing.T) {
	db, mock, ran := newRecordingMockDB(t)
	svc := NewService(db, emptyArtifactSet(t), nil, false, nil)
	mock.ExpectQuery(attentionListQuery).
		WithArgs(0, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns))

	items, total, err := svc.Attention(context.Background(), 0, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Equal(t, int64(0), total)
	assert.Equal(t, []Item{}, items)
	assert.Len(t, *ran, 1)
}

// A page past the end has no row to carry the total, so the list is counted, letting the
// client go back to a page that has items.
func TestService_Attention_PastTheEnd(t *testing.T) {
	db, mock, _ := newRecordingMockDB(t)
	svc := NewService(db, emptyArtifactSet(t), nil, false, nil)
	mock.ExpectQuery(attentionListQuery).
		WithArgs(10, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns))
	mock.ExpectQuery(attentionCountQuery).WillReturnRows(attentionCount(3))

	items, total, err := svc.Attention(context.Background(), 10, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Equal(t, int64(3), total)
	assert.Equal(t, []Item{}, items)
}

func TestService_Attention_CountError(t *testing.T) {
	db, mock, _ := newRecordingMockDB(t)
	svc := NewService(db, emptyArtifactSet(t), nil, false, nil)
	mock.ExpectQuery(attentionListQuery).WillReturnRows(sqlmock.NewRows(attentionColumns))
	mock.ExpectQuery(attentionCountQuery).WillReturnError(errors.New("connection reset"))

	_, _, err := svc.Attention(context.Background(), 10, 10)
	assert.ErrorContains(t, err, "count needs-attention items")
}

func TestService_Attention_QueryError(t *testing.T) {
	db, mock, _ := newRecordingMockDB(t)
	svc := NewService(db, emptyArtifactSet(t), nil, false, nil)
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

func TestService_Attention_FailedTaskWorkflows(t *testing.T) {
	db, mock, _ := newRecordingMockDB(t)
	engine := &fakeTaskWorkflows{
		statuses: map[string]workflow.ExecutionStatus{
			"task-wf-aborted": workflow.StatusFailed,
			"task-wf-parked":  workflow.StatusRunning,
		},
		errs:    map[string]error{"task-wf-unreadable": errors.New("deadline exceeded")},
		missing: map[string]bool{"task-wf-missing": true},
	}
	svc := NewService(db, emptyArtifactSet(t), engine, false, nil)
	mock.ExpectQuery(attentionListQuery).
		WithArgs(0, 10).
		WillReturnRows(sqlmock.NewRows(attentionColumns).
			AddRow(ReasonOnHold, "case-1", "task-1", "npqs-apply", 1, heldAt(1), "task-1", "task-wf-aborted", 6).
			AddRow(ReasonOnHold, "case-2", "task-2", "npqs-apply", 1, heldAt(2), "task-2", "task-wf-parked", 6).
			AddRow(ReasonOnHold, "case-3", "task-3", "npqs-apply", 1, heldAt(3), "task-3", "task-wf-unreadable", 6).
			AddRow(ReasonOnHold, "case-4", "task-4", "npqs-apply", 1, heldAt(4), "task-4", nil, 6).
			AddRow(ReasonOnHold, "case-6", "task-6", "npqs-apply", 1, heldAt(5), "task-6", "task-wf-missing", 6).
			AddRow(ReasonAsycudaRejected, "case-5", nil, asycudaKindCusdec, 0, heldAt(0), "cusdec-5", nil, 6))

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
		ReasonTaskFailed,      // the engine reports it FAILED
		ReasonOnHold,          // still parked
		ReasonOnHold,          // unreadable: left as the database says
		ReasonOnHold,          // no task workflow to read
		ReasonOnHold,          // the engine returned no instance: left as the database says
		ReasonAsycudaRejected, // not a task workflow
	}, reasons)
	assert.ElementsMatch(t, []string{"task-wf-aborted", "task-wf-parked", "task-wf-unreadable", "task-wf-missing"}, engine.read)
}

// blockingTaskWorkflows holds every read until its context is done, and reports each read it
// starts on started.
type blockingTaskWorkflows struct {
	started chan string
}

func (b *blockingTaskWorkflows) GetStatus(ctx context.Context, workflowID string) (*workflow.WorkflowInstance, error) {
	b.started <- workflowID
	<-ctx.Done()
	return nil, ctx.Err()
}

// A cancelled request stops waiting for a free slot: it starts no more engine reads, returns
// once the reads already started end, and leaves every item as the database says.
func TestService_FailedTaskWorkflows_StopsWhenCancelled(t *testing.T) {
	const items = 3 * statusReads
	workflowIDs := make(map[int]string, items)
	for i := range items {
		workflowIDs[i] = fmt.Sprintf("task-wf-%d", i)
	}
	engine := &blockingTaskWorkflows{started: make(chan string, items)}
	svc := NewService(nil, nil, engine, false, nil)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan map[int]struct{})
	go func() { done <- svc.failedTaskWorkflows(ctx, workflowIDs) }()

	// Every slot is taken by a read that won't end, so the loop is waiting for a slot.
	for range statusReads {
		<-engine.started
	}
	cancel()

	select {
	case failed := <-done:
		assert.Empty(t, failed, "an unread or cancelled item is not failed")
	case <-time.After(2 * time.Second):
		t.Fatal("failedTaskWorkflows kept waiting for a slot after the request was cancelled")
	}
	assert.Less(t, statusReads+len(engine.started), items, "no read starts for most items once cancelled")
}

func TestTemplatePrefix(t *testing.T) {
	for templateID, want := range map[string]string{
		"npqs-phyto-review": "npqs",
		"customs-cusdec":    "customs",
		"review":            "",
		"":                  "",
		"-review":           "",
	} {
		assert.Equal(t, want, templatePrefix(templateID), templateID)
	}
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
