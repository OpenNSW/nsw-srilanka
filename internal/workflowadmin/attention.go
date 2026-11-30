package workflowadmin

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/OpenNSW/core/taskflow/store"

	"github.com/OpenNSW/nsw-srilanka/internal/tasks"
)

// Why an item is on the dashboard's needs-attention list.
const (
	// AttentionOnHold is a task parked ON_HOLD, waiting for an admin.
	AttentionOnHold = "ON_HOLD"
	// AttentionAsycudaRejected is an in-progress case whose latest CusDec or dispatch note for a
	// workflow ASYCUDA rejected (TNSW only).
	AttentionAsycudaRejected = "ASYCUDA_REJECTED"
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

// AttentionItem is one row of the needs-attention list.
type AttentionItem struct {
	Reason string `json:"reason"`
	CaseID string `json:"caseId"`
	// TaskID is the parked task; empty for an ASYCUDA rejection.
	TaskID string `json:"taskId,omitempty"`
	// TaskName is the task's title, or the ASYCUDA document that was rejected.
	TaskName string `json:"taskName"`
	// Agency names the agency the task belongs to ("NPQS", "Customs"). Empty in agency mode,
	// where every task is the agency's own.
	Agency string `json:"agency,omitempty"`
	// Since is when the item started waiting: when the task was parked or the document
	// rejected.
	Since string `json:"since"`
}

// rejectedDocsSQL selects, for each in-progress case, the CusDecs and dispatch notes whose
// latest submission for a workflow ASYCUDA rejected (status FAILED). Only the latest per
// (case, workflow) counts, so a resubmission clears the row. A rejection loops the CusDec or
// CDN task workflow back to its applicant step, so the resubmission is recorded under the same
// workflow (the dispatching task's parent). Grouping per case and kind instead would let one
// CDN branch's success hide another branch's rejection, since a case has a CDN workflow per
// split item and per additional CDN. Columns: id (the document's row), case_id, since (when it
// was rejected), kind ('cusdec' or 'cdn').
const rejectedDocsSQL = `SELECT d.id, d.case_id, d.updated_at AS since, d.kind FROM (` +
	`SELECT DISTINCT ON (case_id, workflow_id) id, case_id, status, updated_at, '` + asycudaKindCusdec + `' AS kind` +
	` FROM cusdec_declarations WHERE case_id IS NOT NULL ORDER BY case_id, workflow_id, created_at DESC` +
	`) d JOIN cases c ON c.id = d.case_id WHERE d.status = 'FAILED' AND c.state = 'IN_PROGRESS'` +
	` UNION ALL ` +
	`SELECT d.id, d.case_id, d.updated_at AS since, d.kind FROM (` +
	`SELECT DISTINCT ON (case_id, workflow_id) id, case_id, status, updated_at, '` + asycudaKindCDN + `' AS kind` +
	` FROM dispatch_notes WHERE case_id IS NOT NULL ORDER BY case_id, workflow_id, created_at DESC` +
	`) d JOIN cases c ON c.id = d.case_id WHERE d.status = 'FAILED' AND c.state = 'IN_PROGRESS'`

// attentionSQL is the whole needs-attention list, with its arguments: the tasks ON_HOLD (the
// agency's own in agency mode) and, in TNSW, the ASYCUDA rejections. On-hold tasks rank first.
// For a rejection, task_template_id carries the document's kind. item_id is unique to each row
// (the task's id, or the document's), so the list's order is total and its pages do not overlap.
//
// Only rejections are limited to IN_PROGRESS cases. A rejection is a past document, and once
// its case has finished there is nothing left to resubmit. An ON_HOLD task is a task workflow
// still parked in the engine, waiting for an admin whatever its case's state (its flow may have
// been resolved past it), and this list is where the admin finds it, so it stays listed.
func (s *DashboardService) attentionSQL() (string, []any) {
	own, ownArgs := s.ownTasks()
	q := `SELECT '` + AttentionOnHold + `' AS reason, 0 AS rank, t.case_id, t.task_id, t.task_template_id,` +
		` t.manifest_version, t.updated_at AS since, t.task_id AS item_id FROM taskflow_tasks t WHERE t.state = 'ON_HOLD'` + own
	if !s.agency {
		q += ` UNION ALL SELECT '` + AttentionAsycudaRejected + `', 1, r.case_id, NULL, r.kind, 0, r.since, r.id` +
			` FROM (` + rejectedDocsSQL + `) r`
	}
	return q, ownArgs
}

// countAttention counts the needs-attention list.
func (s *DashboardService) countAttention(ctx context.Context) (int64, error) {
	q, args := s.attentionSQL()
	var n int64
	if err := s.db.WithContext(ctx).Raw(`SELECT count(*) FROM (`+q+`) a`, args...).Scan(&n).Error; err != nil {
		return 0, fmt.Errorf("count needs-attention items: %w", err)
	}
	return n, nil
}

// Attention lists a page of the needs-attention list, on-hold tasks first, then oldest first,
// with the size of the whole list.
func (s *DashboardService) Attention(ctx context.Context, offset, limit int) ([]AttentionItem, int64, error) {
	total, err := s.countAttention(ctx)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 || int64(offset) >= total {
		return []AttentionItem{}, total, nil
	}

	q, args := s.attentionSQL()
	var rows []struct {
		Reason          string
		CaseID          string
		TaskID          sql.NullString
		TaskTemplateID  sql.NullString
		ManifestVersion int
		Since           time.Time
	}
	if err := s.db.WithContext(ctx).Raw(
		`SELECT reason, case_id, task_id, task_template_id, manifest_version, since FROM (`+q+`) a`+
			` ORDER BY rank, since, case_id, item_id OFFSET ? LIMIT ?`,
		append(args, offset, limit)...,
	).Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list needs-attention items: %w", err)
	}

	items := make([]AttentionItem, 0, len(rows))
	for _, r := range rows {
		item := AttentionItem{
			Reason: r.Reason,
			CaseID: r.CaseID,
			TaskID: r.TaskID.String,
			Since:  r.Since.Format(time.RFC3339),
		}
		prefix := customsPrefix
		if r.Reason == AttentionAsycudaRejected {
			item.TaskName = asycudaTaskNames[r.TaskTemplateID.String]
		} else {
			item.TaskName = tasks.Title(ctx, tasks.RenderConfigs(s.artifacts), store.TaskRecord{
				TaskID:          r.TaskID.String,
				TaskTemplateID:  r.TaskTemplateID.String,
				ManifestVersion: r.ManifestVersion,
			})
			prefix, _, _ = strings.Cut(r.TaskTemplateID.String, "-")
		}
		if !s.agency {
			item.Agency = agencyLabel(prefix)
		}
		items = append(items, item)
	}
	return items, total, nil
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
