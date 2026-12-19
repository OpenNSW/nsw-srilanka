// Package adminattention serves the admin dashboard's needs-attention list: the tasks parked
// ON_HOLD waiting for an admin, those whose task workflow has failed, and, in TNSW, the cases
// whose latest CusDec or dispatch note ASYCUDA rejected.
package adminattention

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/OpenNSW/core/artifact"
	nswtasks "github.com/OpenNSW/core/platform/tasks"
	"github.com/OpenNSW/core/taskflow/store"
	workflow "github.com/OpenNSW/core/workflow"
)

// Why an item is on the needs-attention list.
const (
	// ReasonOnHold is a task parked ON_HOLD, waiting for an admin.
	ReasonOnHold = "ON_HOLD"
	// ReasonAsycudaRejected is an in-progress case whose latest CusDec or dispatch note for a
	// workflow ASYCUDA rejected (TNSW only).
	ReasonAsycudaRejected = "ASYCUDA_REJECTED"
	// ReasonTaskFailed is a task ON_HOLD whose task workflow the engine reports FAILED: an admin
	// aborted the park, or the workflow otherwise ended in failure. Nothing moves the task row on
	// when that happens, so it stays ON_HOLD, though it can't be resumed.
	ReasonTaskFailed = "TASK_FAILED"
)

// TaskWorkflowReader reads a task workflow's state from the engine. The task workflow manager
// (workflow.Manager) is one.
type TaskWorkflowReader interface {
	GetStatus(ctx context.Context, workflowID string) (*workflow.WorkflowInstance, error)
}

// How many task workflows Attention reads from the engine at once, and how long it waits for
// each. A read that fails or times out leaves its item ON_HOLD.
const (
	statusReads   = 4
	statusTimeout = 3 * time.Second
)

// The kinds of ASYCUDA document a rejection is for, and the names the list gives them.
const (
	asycudaKindCusdec = "cusdec"
	asycudaKindCDN    = "cdn"
)

var asycudaTaskNames = map[string]string{
	asycudaKindCusdec: "CusDec submission",
	asycudaKindCDN:    "Cargo dispatch note",
}

// customsPrefix is the agency an ASYCUDA rejection is shown under.
const customsPrefix = "customs"

// agencyLabels names the agencies a TNSW task template's id starts with. A prefix not listed
// is shown title-cased ("customs" → "Customs").
var agencyLabels = map[string]string{
	"cda":  "CDA",
	"efc":  "EFC",
	"fcau": "FCAU",
	"npqs": "NPQS",
	"slpa": "SLPA",
	"sltb": "SLTB",
}

// Item is one row of the needs-attention list.
type Item struct {
	Reason string `json:"reason"`
	CaseID string `json:"caseId"`
	// ItemID is unique to the row among items of its reason: the task's id, or the rejected
	// document's. A case can have several rejected dispatch notes, one per CDN workflow.
	ItemID string `json:"itemId"`
	// TaskID is the parked task; empty for an ASYCUDA rejection.
	TaskID string `json:"taskId,omitempty"`
	// TaskName is the task's title, or the ASYCUDA document that was rejected.
	TaskName string `json:"taskName"`
	// Agency names the agency the task belongs to ("NPQS", "Customs"). Empty in agency mode,
	// where every task is the agency's own, and for a task template id with no agency prefix.
	Agency string `json:"agency,omitempty"`
	// Since is when the item started waiting: when the task was parked or the document
	// rejected.
	Since string `json:"since"`
}

// rejectedDocsSQL selects, for each in-progress case, the CusDecs and dispatch notes whose
// latest submission for a workflow ASYCUDA rejected (status FAILED). Only the latest per
// (case, workflow) counts, so a resubmission clears the row; between two submissions created
// at the same instant, the higher id is the latest, so the pick is the same on every read. A
// rejection loops the CusDec or
// CDN task workflow back to its applicant step, so the resubmission is recorded under the same
// workflow (the dispatching task's parent). Grouping per case and kind instead would let one
// CDN branch's success hide another branch's rejection, since a case has a CDN workflow per
// split item and per additional CDN. Columns: id (the document's row), case_id, since (when it
// was rejected), kind ('cusdec' or 'cdn').
const rejectedDocsSQL = `SELECT d.id, d.case_id, d.updated_at AS since, d.kind FROM (` +
	`SELECT DISTINCT ON (case_id, workflow_id) id, case_id, status, updated_at, '` + asycudaKindCusdec + `' AS kind` +
	` FROM cusdec_declarations WHERE case_id IS NOT NULL ORDER BY case_id, workflow_id, created_at DESC, id DESC` +
	`) d JOIN cases c ON c.id = d.case_id WHERE d.status = 'FAILED' AND c.state = 'IN_PROGRESS'` +
	` UNION ALL ` +
	`SELECT d.id, d.case_id, d.updated_at AS since, d.kind FROM (` +
	`SELECT DISTINCT ON (case_id, workflow_id) id, case_id, status, updated_at, '` + asycudaKindCDN + `' AS kind` +
	` FROM dispatch_notes WHERE case_id IS NOT NULL ORDER BY case_id, workflow_id, created_at DESC, id DESC` +
	`) d JOIN cases c ON c.id = d.case_id WHERE d.status = 'FAILED' AND c.state = 'IN_PROGRESS'`

// Service reads the needs-attention list from the database, and the state of its on-hold
// tasks' workflows from the engine. It only reads.
//
// In TNSW it lists every task on hold and the ASYCUDA rejections. In agency mode, a
// deployment's database holds only that agency's cases, and tasks are further limited to those
// readable by one of ownRoles (the agency catalog's roles); ASYCUDA, which only TNSW talks to,
// is left out.
type Service struct {
	db            *sql.DB
	artifacts     *artifact.Set
	taskWorkflows TaskWorkflowReader
	agency        bool
	ownRoles      []string
}

// NewService creates a Service on the app's shared *sql.DB. artifacts names the listed tasks.
// taskWorkflows tells failed tasks apart from those still parked; with nil, every on-hold task
// is listed as on hold. ownRoles is used only when agency is true; with none, the list is empty.
func NewService(
	db *sql.DB, artifacts *artifact.Set, taskWorkflows TaskWorkflowReader, agency bool, ownRoles []string,
) *Service {
	return &Service{db: db, artifacts: artifacts, taskWorkflows: taskWorkflows, agency: agency, ownRoles: ownRoles}
}

// listSQL is the whole needs-attention list, with its arguments: the tasks ON_HOLD (the
// agency's own in agency mode) and, in TNSW, the ASYCUDA rejections. Its role placeholders are
// numbered from $1.
// For a rejection, task_template_id carries the document's kind. item_id is unique to each row
// (the task's id, or the document's), so the list's order is total and its pages do not overlap.
//
// Only rejections are limited to IN_PROGRESS cases. A rejection is a past document, and once
// its case has finished there is nothing left to resubmit. An ON_HOLD task waits for an admin
// whatever its case's state (its flow may have been resolved past it), and this list is where
// the admin finds it, so it stays listed. workflow_id is an on-hold task's task workflow, which
// Attention reads to tell a failed one apart (see ReasonTaskFailed).
func (s *Service) listSQL() (string, []any) {
	q := `SELECT '` + ReasonOnHold + `' AS reason, t.case_id, t.task_id, t.task_template_id,` +
		` t.manifest_version, t.updated_at AS since, t.task_id AS item_id, t.task_workflow_id AS workflow_id` +
		` FROM taskflow_tasks t WHERE t.state = 'ON_HOLD'`
	if s.agency {
		args := make([]any, len(s.ownRoles))
		placeholders := make([]string, len(s.ownRoles))
		for i, role := range s.ownRoles {
			args[i] = role
			placeholders[i] = fmt.Sprintf("$%d", i+1)
		}
		q += ` AND EXISTS (SELECT 1 FROM taskflow_task_roles r WHERE r.task_id = t.task_id AND r.role IN (` +
			strings.Join(placeholders, ",") + `))`
		return q, args
	}
	q += ` UNION ALL SELECT '` + ReasonAsycudaRejected + `', r.case_id, NULL, r.kind, 0, r.since, r.id, NULL` +
		` FROM (` + rejectedDocsSQL + `) r`
	return q, nil
}

// row is one row of listSQL.
type row struct {
	Reason          string
	CaseID          string
	TaskID          sql.NullString
	TaskTemplateID  sql.NullString
	ManifestVersion int
	Since           time.Time
	ItemID          string
	WorkflowID      sql.NullString
}

// Attention lists a page of the needs-attention list, newest first (by since, when the item
// started needing attention) so new consignments are on top, with the size of the whole list.
// The page query computes the total too, so both come from the same snapshot. Only a page past
// the end, which has no row to carry it, counts the list in a second query.
// An on-hold task whose task workflow has failed is reported as ReasonTaskFailed; only the
// page's tasks are read from the engine, so the total and the paging come from the database alone.
func (s *Service) Attention(ctx context.Context, offset, limit int) ([]Item, int64, error) {
	if s.agency && len(s.ownRoles) == 0 {
		return []Item{}, 0, nil
	}
	q, args := s.listSQL()

	rows, total, err := s.page(ctx, q, args, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	if len(rows) == 0 {
		if offset > 0 {
			if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM (`+q+`) a`, args...).Scan(&total); err != nil {
				return nil, 0, fmt.Errorf("count needs-attention items: %w", err)
			}
		}
		return []Item{}, total, nil
	}

	items := make([]Item, 0, len(rows))
	heldWorkflows := make(map[int]string)
	for i, r := range rows {
		if r.Reason == ReasonOnHold && r.WorkflowID.String != "" {
			heldWorkflows[i] = r.WorkflowID.String
		}
		item := Item{
			Reason: r.Reason,
			CaseID: r.CaseID,
			ItemID: r.ItemID,
			TaskID: r.TaskID.String,
			Since:  r.Since.Format(time.RFC3339),
		}
		prefix := customsPrefix
		if r.Reason == ReasonAsycudaRejected {
			item.TaskName = asycudaTaskNames[r.TaskTemplateID.String]
		} else {
			item.TaskName = nswtasks.Title(ctx, nswtasks.RenderConfigs(s.artifacts), store.TaskRecord{
				TaskID:          r.TaskID.String,
				TaskTemplateID:  r.TaskTemplateID.String,
				ManifestVersion: r.ManifestVersion,
			})
			prefix = templatePrefix(r.TaskTemplateID.String)
		}
		if !s.agency {
			item.Agency = agencyLabel(prefix)
		}
		items = append(items, item)
	}
	for i := range s.failedTaskWorkflows(ctx, heldWorkflows) {
		items[i].Reason = ReasonTaskFailed
	}
	return items, total, nil
}

// page reads one page of the list q, whose arguments are args, and the size of the whole list.
// The size is 0 when the page is empty.
func (s *Service) page(ctx context.Context, q string, args []any, offset, limit int) ([]row, int64, error) {
	// #nosec G202 -- listSQL's text holds only constants and numbered placeholders; every value is bound.
	query := `SELECT reason, case_id, task_id, task_template_id, manifest_version, since, item_id, workflow_id,` +
		` count(*) OVER () AS total FROM (` + q + `) a` +
		fmt.Sprintf(` ORDER BY since DESC, case_id, item_id OFFSET $%d LIMIT $%d`, len(args)+1, len(args)+2)
	rs, err := s.db.QueryContext(ctx, query, append(args, offset, limit)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list needs-attention items: %w", err)
	}
	defer func() { _ = rs.Close() }()

	var rows []row
	var total int64
	for rs.Next() {
		var r row
		if err := rs.Scan(&r.Reason, &r.CaseID, &r.TaskID, &r.TaskTemplateID, &r.ManifestVersion, &r.Since, &r.ItemID, &r.WorkflowID, &total); err != nil {
			return nil, 0, fmt.Errorf("list needs-attention items: %w", err)
		}
		rows = append(rows, r)
	}
	if err := rs.Err(); err != nil {
		return nil, 0, fmt.Errorf("list needs-attention items: %w", err)
	}
	return rows, total, nil
}

// failedTaskWorkflows reads the task workflows of the page's on-hold items (keyed by their index)
// from the engine and returns the indexes of those that have failed. It is best effort: without a
// reader, or when a read fails, an item is left as it is. Once ctx is done it starts no more
// reads, and the items it has not read are left as they are.
func (s *Service) failedTaskWorkflows(ctx context.Context, workflowIDs map[int]string) map[int]struct{} {
	failed := make(map[int]struct{})
	if s.taskWorkflows == nil || len(workflowIDs) == 0 {
		return failed
	}

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		slots = make(chan struct{}, statusReads)
	)
reads:
	for i, workflowID := range workflowIDs {
		if ctx.Err() != nil {
			break
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			break reads
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			readCtx, cancel := context.WithTimeout(ctx, statusTimeout)
			defer cancel()
			instance, err := s.taskWorkflows.GetStatus(readCtx, workflowID)
			if err != nil {
				slog.WarnContext(ctx, "adminattention: task workflow status unavailable", "workflowId", workflowID, "error", err)
				return
			}
			if instance == nil {
				slog.WarnContext(ctx, "adminattention: task workflow status missing", "workflowId", workflowID)
				return
			}
			if instance.Status == workflow.StatusFailed {
				mu.Lock()
				failed[i] = struct{}{}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return failed
}

// templatePrefix is the agency prefix of a TNSW task template id: the part before its first
// "-" ("npqs" for "npqs-phyto-review"). An id with no "-" has no prefix.
func templatePrefix(templateID string) string {
	prefix, _, found := strings.Cut(templateID, "-")
	if !found {
		return ""
	}
	return prefix
}

// agencyLabel names the agency a TNSW task template id's prefix stands for; empty for none.
func agencyLabel(prefix string) string {
	if prefix == "" {
		return ""
	}
	if label, ok := agencyLabels[prefix]; ok {
		return label
	}
	return strings.ToUpper(prefix[:1]) + prefix[1:]
}
