package workflowadmin

import (
	"net/http"
	"time"

	"github.com/OpenNSW/core/httputil"
	"github.com/OpenNSW/core/pagination"
	"github.com/OpenNSW/core/platform/authn"
)

const (
	errSinceRequired = "since is required, as an RFC 3339 time (the start of the caller's day)"
	errInvalidPaging = "invalid pagination parameters"
)

// attentionPageSize is the needs-attention page size when the caller names none.
const attentionPageSize = 10

// DashboardHandler serves the admin dashboard's routes.
type DashboardHandler struct {
	svc *DashboardService
}

// NewDashboardHandler creates a DashboardHandler.
func NewDashboardHandler(svc *DashboardService) *DashboardHandler {
	return &DashboardHandler{svc: svc}
}

// HandleGetDashboardSummary handles GET /api/v1/admin/dashboard/summary?since=<RFC 3339>:
// the dashboard's KPI tiles. since is the start of "today" in the caller's time zone
// (their local midnight), so the server needs none of its own.
//
// Gated on scopes.ConsignmentAdminRead at the route (see bootstrap/app.go), like the other
// admin reads. It returns counts only, not any case's contents, so unlike the admin
// case view it records no per-consignment audit event.
func (h *DashboardHandler) HandleGetDashboardSummary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, ok := authn.FromContext(ctx); !ok {
		httputil.Error(w, r, http.StatusUnauthorized, errUnauthorized)
		return
	}
	since, err := time.Parse(time.RFC3339, r.URL.Query().Get("since"))
	if err != nil {
		httputil.Error(w, r, http.StatusBadRequest, errSinceRequired)
		return
	}

	summary, err := h.svc.Summary(ctx, since)
	if err != nil {
		httputil.InternalServerError(w, r, "failed to build the admin dashboard", err)
		return
	}
	httputil.JSON(w, http.StatusOK, summary)
}

// HandleGetDashboardAttention handles GET /api/v1/admin/dashboard/attention?offset=&limit=: a
// page of the needs-attention list (10 items unless limit says otherwise, at most 100), with
// the size of the whole list in total.
//
// Gated like HandleGetDashboardSummary. It returns case and task IDs and task names, not any
// case's contents, so it records no per-consignment audit event either.
func (h *DashboardHandler) HandleGetDashboardAttention(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, ok := authn.FromContext(ctx); !ok {
		httputil.Error(w, r, http.StatusUnauthorized, errUnauthorized)
		return
	}
	offsetParam, limitParam, err := pagination.ParsePaginationParams(r)
	if err != nil {
		httputil.Error(w, r, http.StatusBadRequest, errInvalidPaging)
		return
	}
	if limitParam == nil {
		pageSize := attentionPageSize
		limitParam = &pageSize
	}
	offset, limit := pagination.ResolvePaginationParams(offsetParam, limitParam)

	items, total, err := h.svc.Attention(ctx, offset, limit)
	if err != nil {
		httputil.InternalServerError(w, r, "failed to list the admin dashboard's needs-attention items", err)
		return
	}
	httputil.JSON(w, http.StatusOK, pagination.NewPageResult(items, total, offset, limit))
}
