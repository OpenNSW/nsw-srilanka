package adminattention

import (
	"net/http"

	"github.com/OpenNSW/core/httputil"
	"github.com/OpenNSW/core/pagination"
	"github.com/OpenNSW/core/platform/authn"
)

const (
	errUnauthorized  = "unauthorized"
	errInvalidPaging = "invalid pagination parameters"
)

// pageSize is the needs-attention page size when the caller names none.
const pageSize = 10

// Handler serves the needs-attention list.
type Handler struct {
	svc *Service
}

// NewHandler creates a Handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// HandleGetAttention serves a page of the needs-attention list, for the query parameters
// offset and limit (10 items unless limit says otherwise, at most 100), with the size of the
// whole list in total.
//
// The host mounts it and gates it on its admin read scope. It returns case and task IDs and
// task names, not any case's contents, so it records no audit event.
func (h *Handler) HandleGetAttention(w http.ResponseWriter, r *http.Request) {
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
		size := pageSize
		limitParam = &size
	}
	offset, limit := pagination.ResolvePaginationParams(offsetParam, limitParam)

	items, total, err := h.svc.Attention(ctx, offset, limit)
	if err != nil {
		httputil.InternalServerError(w, r, "failed to list the admin dashboard's needs-attention items", err)
		return
	}
	httputil.JSON(w, http.StatusOK, pagination.NewPageResult(items, total, offset, limit))
}
