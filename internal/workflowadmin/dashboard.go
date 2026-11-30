package workflowadmin

import (
	"context"
	"fmt"
	"time"

	"github.com/OpenNSW/core/artifact"
	"gorm.io/gorm"
)

// Modes a DashboardSummary reports, so the portal can word it without asking again.
const (
	DashboardModeTNSW   = "tnsw"
	DashboardModeAgency = "agency"
)

// DashboardSummary is the response of GET /api/v1/admin/dashboard/summary: the admin
// dashboard's KPI tiles, all read from the database in one call. Every count is a plain read;
// nothing here is written or cached. The needs-attention list and its count are served
// separately, by GET /api/v1/admin/dashboard/attention.
type DashboardSummary struct {
	Mode         string                `json:"mode"`
	CreatedToday DashboardCreatedToday `json:"createdToday"`
	InProgress   DashboardInProgress   `json:"inProgress"`
}

// DashboardCreatedToday counts what started since the start of the caller's day: consignments
// in TNSW, by flow (IMPORT/EXPORT); an agency's own tasks in agency mode, with ByFlow empty.
type DashboardCreatedToday struct {
	Count  int64            `json:"count"`
	ByFlow map[string]int64 `json:"byFlow"`
}

// DashboardInProgress counts the work still open: consignments IN_PROGRESS in TNSW, the
// agency's own open tasks in agency mode. FinishedToday counts what closed since the start of
// the day: consignments FINISHED, or the agency's tasks COMPLETED. AwaitingUser counts the
// agency's open tasks waiting on its officer (PENDING_USER or PENDING_PAYMENT); it is always
// 0 in TNSW.
type DashboardInProgress struct {
	Count         int64 `json:"count"`
	FinishedToday int64 `json:"finishedToday"`
	AwaitingUser  int64 `json:"awaitingUser"`
}

// DashboardService reads the admin dashboard's figures straight from the database. It only
// reads: no migration, index or write backs it.
//
// In TNSW it reports on every consignment. In agency mode, a deployment's database holds only
// that agency's cases, and tasks are further limited to those readable by one of ownRoles (the
// agency catalog's roles). ASYCUDA, which only TNSW talks to, is left out there. artifacts
// names the tasks on the needs-attention list, and taskWorkflows tells its failed tasks apart
// from those still parked (nil: every on-hold task is listed as on hold).
type DashboardService struct {
	db            *gorm.DB
	artifacts     *artifact.Set
	taskWorkflows TaskWorkflowReader
	agency        bool
	ownRoles      []string
}

// NewDashboardService creates a DashboardService. ownRoles is used only when agency is true,
// and must not be empty then, or no task would count as the agency's own.
func NewDashboardService(
	db *gorm.DB, artifacts *artifact.Set, taskWorkflows TaskWorkflowReader, agency bool, ownRoles []string,
) *DashboardService {
	return &DashboardService{db: db, artifacts: artifacts, taskWorkflows: taskWorkflows, agency: agency, ownRoles: ownRoles}
}

// Summary builds the dashboard as of now, with "today" starting at since (the caller's local
// midnight, so the server needs no time zone of its own).
func (s *DashboardService) Summary(ctx context.Context, since time.Time) (*DashboardSummary, error) {
	out := &DashboardSummary{Mode: DashboardModeTNSW, CreatedToday: DashboardCreatedToday{ByFlow: map[string]int64{}}}
	if s.agency {
		out.Mode = DashboardModeAgency
		if err := s.agencyTaskCounts(ctx, since, out); err != nil {
			return nil, err
		}
	} else if err := s.consignmentCounts(ctx, since, out); err != nil {
		return nil, err
	}
	return out, nil
}

// ownTasks is the condition limiting taskflow_tasks t to the agency's own tasks, with its
// arguments; empty in TNSW.
func (s *DashboardService) ownTasks() (string, []any) {
	if !s.agency {
		return "", nil
	}
	return ` AND EXISTS (SELECT 1 FROM taskflow_task_roles r WHERE r.task_id = t.task_id AND r.role IN ?)`, []any{s.ownRoles}
}

// openTask is the condition for a task still open. state is nullable, and a task without one
// has not finished.
const openTask = `COALESCE(t.state, '') NOT IN ('COMPLETED', 'CANCELLED')`

// consignmentCounts fills TNSW's created-today and in-progress tiles.
func (s *DashboardService) consignmentCounts(ctx context.Context, since time.Time, out *DashboardSummary) error {
	var byFlow []struct {
		Flow string
		N    int64
	}
	if err := s.db.WithContext(ctx).Raw(
		`SELECT flow, count(*) AS n FROM consignments WHERE created_at >= ? GROUP BY flow`, since,
	).Scan(&byFlow).Error; err != nil {
		return fmt.Errorf("count consignments created today: %w", err)
	}
	for _, f := range byFlow {
		out.CreatedToday.ByFlow[f.Flow] = f.N
		out.CreatedToday.Count += f.N
	}

	var states struct {
		InProgress    int64
		FinishedToday int64
	}
	if err := s.db.WithContext(ctx).Raw(
		`SELECT count(*) FILTER (WHERE c.state = 'IN_PROGRESS') AS in_progress,`+
			` count(*) FILTER (WHERE c.state = 'FINISHED' AND c.updated_at >= ?) AS finished_today`+
			` FROM cases c JOIN consignments co ON co.id = c.id`, since,
	).Scan(&states).Error; err != nil {
		return fmt.Errorf("count consignments by state: %w", err)
	}
	out.InProgress = DashboardInProgress{Count: states.InProgress, FinishedToday: states.FinishedToday}
	return nil
}

// agencyTaskCounts fills an agency's created-today and open-tasks tiles from its own tasks.
func (s *DashboardService) agencyTaskCounts(ctx context.Context, since time.Time, out *DashboardSummary) error {
	own, ownArgs := s.ownTasks()
	var c struct {
		Created      int64
		Completed    int64
		Open         int64
		AwaitingUser int64
	}
	args := append([]any{since, since}, ownArgs...)
	if err := s.db.WithContext(ctx).Raw(
		`SELECT count(*) FILTER (WHERE t.created_at >= ?) AS created,`+
			` count(*) FILTER (WHERE t.state = 'COMPLETED' AND t.updated_at >= ?) AS completed,`+
			` count(*) FILTER (WHERE `+openTask+`) AS open,`+
			` count(*) FILTER (WHERE t.state IN ('PENDING_USER', 'PENDING_PAYMENT')) AS awaiting_user`+
			` FROM taskflow_tasks t WHERE TRUE`+own, args...,
	).Scan(&c).Error; err != nil {
		return fmt.Errorf("count agency tasks: %w", err)
	}
	out.CreatedToday.Count = c.Created
	out.InProgress = DashboardInProgress{Count: c.Open, FinishedToday: c.Completed, AwaitingUser: c.AwaitingUser}
	return nil
}
