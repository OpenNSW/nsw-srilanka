package consignment

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/OpenNSW/core/platform/admindashboard"
)

// DashboardModeTNSW is the admindashboard.Summary mode of a DashboardCounter.
const DashboardModeTNSW = "tnsw"

// DashboardCounter counts TNSW's consignments for the admin dashboard: those created today,
// split by flow (IMPORT/EXPORT), those IN_PROGRESS, and those FINISHED today. It only reads.
type DashboardCounter struct {
	db *sql.DB
}

var _ admindashboard.Counter = (*DashboardCounter)(nil)

// NewDashboardCounter creates a DashboardCounter on the app's shared *sql.DB.
func NewDashboardCounter(db *sql.DB) *DashboardCounter {
	return &DashboardCounter{db: db}
}

// Summary counts every consignment, with "today" starting at since.
func (c *DashboardCounter) Summary(ctx context.Context, since time.Time) (*admindashboard.Summary, error) {
	out := &admindashboard.Summary{
		Mode:         DashboardModeTNSW,
		CreatedToday: admindashboard.CreatedToday{ByFlow: map[string]int64{}},
	}

	rows, err := c.db.QueryContext(ctx,
		`SELECT flow, count(*) AS n FROM consignments WHERE created_at >= $1 GROUP BY flow`, since)
	if err != nil {
		return nil, fmt.Errorf("count consignments created today: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var flow string
		var n int64
		if err := rows.Scan(&flow, &n); err != nil {
			return nil, fmt.Errorf("count consignments created today: %w", err)
		}
		out.CreatedToday.ByFlow[flow] = n
		out.CreatedToday.Count += n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count consignments created today: %w", err)
	}

	var inProgress, finishedToday int64
	if err := c.db.QueryRowContext(ctx,
		`SELECT count(*) FILTER (WHERE c.state = 'IN_PROGRESS') AS in_progress,`+
			` count(*) FILTER (WHERE c.state = 'FINISHED' AND c.updated_at >= $1) AS finished_today`+
			` FROM cases c JOIN consignments co ON co.id = c.id`, since,
	).Scan(&inProgress, &finishedToday); err != nil {
		return nil, fmt.Errorf("count consignments by state: %w", err)
	}
	out.InProgress = admindashboard.InProgress{Count: inProgress, FinishedToday: finishedToday}
	return out, nil
}
