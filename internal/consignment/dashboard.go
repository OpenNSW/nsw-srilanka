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

// Summary counts every consignment, with "today" starting at since. It runs one query so
// every count comes from the same snapshot.
func (c *DashboardCounter) Summary(ctx context.Context, since time.Time) (*admindashboard.Summary, error) {
	out := &admindashboard.Summary{
		Mode:         DashboardModeTNSW,
		CreatedToday: admindashboard.CreatedToday{ByFlow: map[string]int64{}},
	}

	rows, err := c.db.QueryContext(ctx,
		`SELECT co.flow,`+
			` count(*) FILTER (WHERE co.created_at >= $1) AS created_today,`+
			` count(*) FILTER (WHERE c.state = 'IN_PROGRESS') AS in_progress,`+
			` count(*) FILTER (WHERE c.state = 'FINISHED' AND c.updated_at >= $1) AS finished_today`+
			` FROM consignments co LEFT JOIN cases c ON c.id = co.id`+
			` GROUP BY co.flow`, since)
	if err != nil {
		return nil, fmt.Errorf("count consignments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var flow string
		var createdToday, inProgress, finishedToday int64
		if err := rows.Scan(&flow, &createdToday, &inProgress, &finishedToday); err != nil {
			return nil, fmt.Errorf("count consignments: %w", err)
		}
		if createdToday > 0 {
			out.CreatedToday.ByFlow[flow] = createdToday
			out.CreatedToday.Count += createdToday
		}
		out.InProgress.Count += inProgress
		out.InProgress.FinishedToday += finishedToday
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count consignments: %w", err)
	}
	return out, nil
}
