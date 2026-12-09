package consignment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/OpenNSW/core/httputil"
	"github.com/OpenNSW/core/pagination"
	nswaudit "github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/platform/authn"
	"github.com/OpenNSW/core/platform/catalog"
	tnswaudit "github.com/OpenNSW/nsw-srilanka/internal/audit"
	"github.com/OpenNSW/nsw-srilanka/internal/profile/cha"
	"github.com/OpenNSW/nsw-srilanka/internal/profile/company"
)

const (
	errUnauthorized          = "unauthorized"
	errConsignmentIDRequired = "consignment ID is required"
	errInvalidState          = "query param state must be IN_PROGRESS or FINISHED"
	errInvalidFlow           = "query param flow must be IMPORT or EXPORT"
	errForbiddenRole         = "caller holds neither the trader nor the cha role"
	errTraderRoleRequired    = "creating a consignment requires the trader role"
	errCompanyNotFound       = "company not found"
	errConsignmentNotFound   = "consignment not found"
	errFlowNotAllowed        = "templateId is not a flow that can be started on this consignment"
)

// Refusals a handler's steps return. Each one's text is the reason its audit record gives.
var (
	errTraderRoleNotHeld     = errors.New("trader role not held")
	errRoleNotHeld           = errors.New("role not held")
	errCallerCompanyNotFound = errors.New("company not found")
)

// badRequest refuses a malformed request. Its text is both the response and the audit
// record's reason.
type badRequest string

func (b badRequest) Error() string { return string(b) }

// failure is the error of a step and what the step was doing. A 500's log line and audit
// record name what; only the log line carries the error and attrs.
type failure struct {
	what  string
	err   error
	attrs []any
}

func (f failure) Error() string {
	if f.err == nil {
		return f.what
	}
	return f.what + ": " + f.err.Error()
}

func (f failure) Unwrap() error { return f.err }

// maxStartFlowRequestBytes caps a StartFlowRequest body, which only names a template.
const maxStartFlowRequestBytes = 1 << 10

// CanStartFlows reports whether the caller holds the grant required by the start route.
type CanStartFlows func(context.Context) bool

type Router struct {
	canStartFlows CanStartFlows
	cs            *Service
	cha           cha.Service
	company       company.Service
	audit         nswaudit.Auditor
	roles         map[string]string // logical name ("trader"/"cha") -> IdP token role
}

// NewRouter builds the router. roles is the global catalog's Roles map; it must
// define "trader" and "cha" — the handlers resolve the caller's token roles
// through it.
func NewRouter(cs *Service, chaService cha.Service, companyService company.Service, auditor nswaudit.Auditor, roles map[string]string, canStartFlows CanStartFlows) (*Router, error) {
	if err := validateRoles(roles); err != nil {
		return nil, err
	}
	if canStartFlows == nil {
		return nil, errors.New("consignment: canStartFlows is required")
	}
	return &Router{cs: cs, cha: chaService, company: companyService, audit: auditor, roles: roles, canStartFlows: canStartFlows}, nil
}

// validateRoles reports an error if roles (the global catalog's Roles map) omits
// "trader" or "cha", or maps either to an empty string — this package scopes
// queries by exactly those two names, so a missing one would silently deny every
// request in that role. Package-private; internal/consignment's
// Service.NewService also calls this (same package, no import needed).
func validateRoles(roles map[string]string) error {
	if err := catalog.RequireRoles(roles, "trader", "cha"); err != nil {
		return fmt.Errorf("consignment: %w", err)
	}
	return nil
}

// TODO: Move default workflow template ID to configuration.
// defaultExportWorkflowTemplateID is the top-level workflow started by default when
// creating a consignment.
const defaultExportWorkflowTemplateID = "trade-export"

// HandleCreateConsignment handles POST /api/v1/consignments
// Creates an export consignment and starts its workflow directly — no CHA company or HS code
// is collected up front; the workflow's own tasks collect those later. Response: DetailDTO.
func (c *Router) HandleCreateConsignment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, ok := authn.FromContext(ctx)
	if !ok || p.Kind != authn.KindUser {
		httputil.Error(w, r, http.StatusUnauthorized, errUnauthorized)
		return
	}
	consignment, err := c.createConsignment(ctx, p)
	if err != nil {
		c.fail(w, r, consignmentEvent(nswaudit.ActionCreate, ""), err)
		return
	}

	e := consignmentEvent(nswaudit.ActionCreate, consignment.ID)
	e.Metadata = map[string]any{
		"flow":            consignment.Flow,
		"traderCompanyId": consignment.TraderCompanyID,
		"chaCompanyId":    consignment.ChaCompanyID,
	}
	c.auditEvent(ctx, e)
	c.filterStartableFlows(ctx, consignment)
	httputil.JSON(w, http.StatusCreated, consignment)
}

// createConsignment creates an export consignment for the calling trader and starts its
// workflow.
func (c *Router) createConsignment(ctx context.Context, p *authn.Principal) (*DetailDTO, error) {
	if !slices.Contains(p.Roles, c.roles["trader"]) {
		return nil, errTraderRoleNotHeld
	}
	consignment, err := c.cs.CreateAndStartConsignment(ctx, p.UserID, defaultExportWorkflowTemplateID)
	if err != nil {
		return nil, failure{what: "failed to create and start consignment", err: err}
	}
	if consignment == nil {
		return nil, failure{what: "consignment is nil after successful creation"}
	}
	return consignment, nil
}

// buildConsignmentFilter parses pagination and the optional query filters (state, flow, q)
// from the request. Invalid pagination, or an unknown state or flow, is a badRequest.
func buildConsignmentFilter(r *http.Request) (Filter, error) {
	offset, limit, err := pagination.ParsePaginationParams(r)
	if err != nil {
		slog.WarnContext(r.Context(), "invalid pagination parameters", "error", err)
		return Filter{}, badRequest("invalid pagination parameters")
	}
	filter := Filter{Offset: offset, Limit: limit}
	if stateStr := r.URL.Query().Get("state"); stateStr != "" {
		state := State(stateStr)
		if !state.Valid() {
			return Filter{}, badRequest(errInvalidState)
		}
		filter.State = &state
	}
	if flowStr := r.URL.Query().Get("flow"); flowStr != "" {
		flow := Flow(flowStr)
		if !flow.Valid() {
			return Filter{}, badRequest(errInvalidFlow)
		}
		filter.Flow = &flow
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		filter.Query = &q
	}
	return filter, nil
}

// HandleGetConsignments handles GET /api/v1/consignments. See listConsignments.
func (c *Router) HandleGetConsignments(w http.ResponseWriter, r *http.Request) {
	p, ok := authn.FromContext(r.Context())
	if !ok || p.Kind != authn.KindUser {
		httputil.Error(w, r, http.StatusUnauthorized, errUnauthorized)
		return
	}
	e := consignmentEvent(nswaudit.ActionRead, "")
	consignments, err := c.listConsignments(r, p)
	if err != nil {
		c.fail(w, r, e, err)
		return
	}
	c.auditEvent(r.Context(), e)
	httputil.JSON(w, http.StatusOK, consignments)
}

// listConsignments returns the page of consignments the request's filter selects. The
// scope comes from the caller's token roles: the trader role lists the consignments of the
// caller's company as trader, the cha role those it is the CHA on, and holding both lists
// both. A caller holding neither is refused.
func (c *Router) listConsignments(r *http.Request, p *authn.Principal) (*ListResult, error) {
	filter, err := buildConsignmentFilter(r)
	if err != nil {
		return nil, err
	}

	// Resolved through the global catalog, not hardcoded, so it stays in step with the
	// same "trader"/"cha" -> token-role mapping the task-authz layer
	// (core/platform/taskauthz) uses.
	asTrader := slices.Contains(p.Roles, c.roles["trader"])
	asCHA := slices.Contains(p.Roles, c.roles["cha"])
	if !asTrader && !asCHA {
		return nil, errRoleNotHeld
	}

	userCompany, err := c.callerCompany(r.Context(), p)
	if err != nil {
		return nil, err
	}
	if asTrader {
		filter.TraderCompanyID = &userCompany.ID
	}
	if asCHA {
		filter.CHACompanyID = &userCompany.ID
	}
	consignments, err := c.cs.ListConsignments(r.Context(), filter)
	if err != nil {
		return nil, failure{what: "failed to retrieve consignments", err: err}
	}
	return consignments, nil
}

// HandleGetConsignmentByID handles GET /api/v1/consignments/{id}.
func (c *Router) HandleGetConsignmentByID(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, ok := authn.FromContext(ctx)
	if !ok || p.Kind != authn.KindUser {
		httputil.Error(w, r, http.StatusUnauthorized, errUnauthorized)
		return
	}
	consignmentID := r.PathValue("id")
	e := consignmentEvent(nswaudit.ActionRead, consignmentID)
	if consignmentID == "" {
		c.fail(w, r, e, badRequest(errConsignmentIDRequired))
		return
	}

	userCompany, err := c.callerCompany(ctx, p)
	if err != nil {
		c.fail(w, r, e, err)
		return
	}
	e.Metadata = map[string]any{"callerCompanyId": userCompany.ID}

	// Fetch the consignment scoped to the caller's company and JWT role. GetConsignmentByID
	// enforces role-tied ownership on the single row read and returns ErrAccessDenied for a
	// cross-company or wrong-role caller before doing any workflow-engine or task-store work.
	consignment, err := c.cs.GetConsignmentByID(ctx, consignmentID, userCompany.ID, p.Roles)
	if err != nil {
		c.fail(w, r, e, failure{what: "failed to retrieve consignment", err: err})
		return
	}

	c.filterStartableFlows(ctx, consignment)
	c.auditEvent(ctx, e)
	httputil.JSON(w, http.StatusOK, consignment)
}

// HandleStartConsignmentFlow handles POST /api/v1/consignments/{id}/flows. A trader or CHA starts
// one of the consignment's startable flows (DetailDTO.StartableFlows) — e.g. a port or agency fee
// payment — under the same company-and-role check as HandleGetConsignmentByID. Body:
// StartFlowRequest, which names the flow and nothing else: any other field, such as variables
// for the flow, is rejected. Response: 201 with the started flow's FlowDTO.
func (c *Router) HandleStartConsignmentFlow(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, ok := authn.FromContext(ctx)
	if !ok || p.Kind != authn.KindUser {
		httputil.Error(w, r, http.StatusUnauthorized, errUnauthorized)
		return
	}
	consignmentID := r.PathValue("id")
	e := consignmentEvent(nswaudit.ActionUpdate, consignmentID)
	e.Metadata = map[string]any{"view": "start-flow"}
	if consignmentID == "" {
		c.fail(w, r, e, badRequest(errConsignmentIDRequired))
		return
	}

	var req StartFlowRequest
	if err := httputil.DecodeJSON(w, r, maxStartFlowRequestBytes, &req); err != nil {
		// Unlike WriteDecodeError's, this 400 does not name an unknown field.
		if !errors.Is(err, httputil.ErrBodyTooLarge) {
			err = badRequest(httputil.MsgInvalidBody)
		}
		c.fail(w, r, e, err)
		return
	}
	e.Metadata["templateId"] = req.TemplateID

	userCompany, err := c.callerCompany(ctx, p)
	if err != nil {
		c.fail(w, r, e, err)
		return
	}
	e.Metadata["callerCompanyId"] = userCompany.ID

	flow, err := c.cs.StartConsignmentFlow(ctx, consignmentID, req.TemplateID, userCompany.ID, p.Roles)
	if err != nil {
		c.fail(w, r, e, failure{what: "failed to start flow", err: err})
		return
	}
	e.Metadata["workflowId"] = flow.WorkflowID
	c.auditEvent(ctx, e)
	httputil.JSON(w, http.StatusCreated, flow)
}

// HandleAdminGetConsignmentByID handles GET /api/v1/admin/consignments/{id}. Ops/admin callers
// holding ConsignmentAdminRead (enforced at the route, see bootstrap/tnsw.go) may fetch the full
// consignment detail for any consignment, with no trader/CHA ownership check — unlike
// HandleGetConsignmentByID above, which is scoped to the caller's own trader/CHA-owned
// consignments. The audit record names the caller as an admin.
func (c *Router) HandleAdminGetConsignmentByID(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, ok := authn.FromContext(ctx)
	if !ok || p.Kind != authn.KindUser {
		httputil.Error(w, r, http.StatusUnauthorized, errUnauthorized)
		return
	}
	consignmentID := r.PathValue("id")
	e := consignmentEvent(nswaudit.ActionRead, consignmentID)
	e.ActorType = nswaudit.ActorAdmin
	e.Metadata = map[string]any{"view": "admin"}
	if consignmentID == "" {
		c.fail(w, r, e, badRequest(errConsignmentIDRequired))
		return
	}

	consignment, err := c.cs.GetConsignmentByIDForAdmin(ctx, consignmentID)
	if err != nil {
		c.fail(w, r, e, failure{what: "failed to retrieve consignment", err: err})
		return
	}

	c.auditEvent(ctx, e)
	httputil.JSON(w, http.StatusOK, consignment)
}

// callerCompany returns the caller's company. It fails closed: a missing company profile or
// an unusable OU handle refuses the caller rather than granting access.
func (c *Router) callerCompany(ctx context.Context, p *authn.Principal) (*company.Record, error) {
	userCompany, err := c.company.GetCompanyByOUHandle(ctx, p.OUHandle)
	switch {
	case errors.Is(err, company.ErrCompanyNotFound), errors.Is(err, company.ErrInvalidCompanyID):
		return nil, errCallerCompanyNotFound
	case err != nil:
		return nil, failure{what: "failed to resolve user company", err: err, attrs: []any{"ouHandle", p.OUHandle}}
	}
	return userCompany, nil
}

// filterStartableFlows clears the list when the caller lacks the permission
// required by the flow start route.
func (c *Router) filterStartableFlows(ctx context.Context, detail *DetailDTO) {
	if !c.canStartFlows(ctx) {
		detail.StartableFlows = []FlowOption{}
	}
}

// consignmentEvent is the audit event of a request about the consignment id, which is
// also its case. id is empty for a request about no one consignment.
func consignmentEvent(action nswaudit.Action, id string) nswaudit.Event {
	return nswaudit.Event{
		EventType:  tnswaudit.EventConsignment,
		Action:     action,
		TargetType: tnswaudit.TargetConsignment,
		TargetID:   id,
		CaseID:     id,
	}
}

// fail answers err, the error of a step of the request e records, and records e as that
// failure, with the status and a short reason, never the error itself. A refusal answers
// with its text; a 500 with httputil's generic text, logging what failed and why.
func (c *Router) fail(w http.ResponseWriter, r *http.Request, e nswaudit.Event, err error) {
	status, message, reason := refusal(err)
	if e.Metadata == nil {
		e.Metadata = make(map[string]any, 2)
	}
	e.Failure = true
	e.Metadata["status"] = status
	e.Metadata["error"] = reason
	c.auditEvent(r.Context(), e)
	if status != http.StatusInternalServerError {
		httputil.Error(w, r, status, message)
		return
	}
	var f failure
	if !errors.As(err, &f) {
		f = failure{what: reason, err: err}
	}
	httputil.InternalServerError(w, r, f.what, f.err, f.attrs...)
}

// refusal returns the status, the response text and the audit reason for err.
func refusal(err error) (int, string, string) {
	var bad badRequest
	var f failure
	switch {
	case errors.As(err, &bad):
		return http.StatusBadRequest, string(bad), string(bad)
	case errors.Is(err, httputil.ErrBodyTooLarge):
		return http.StatusRequestEntityTooLarge, httputil.MsgBodyTooLarge, httputil.MsgBodyTooLarge
	case errors.Is(err, errTraderRoleNotHeld):
		return http.StatusForbidden, errTraderRoleRequired, errTraderRoleNotHeld.Error()
	case errors.Is(err, errRoleNotHeld):
		return http.StatusForbidden, errForbiddenRole, errRoleNotHeld.Error()
	case errors.Is(err, errCallerCompanyNotFound):
		return http.StatusForbidden, errCompanyNotFound, errCallerCompanyNotFound.Error()
	case errors.Is(err, ErrAccessDenied):
		// Not found, not forbidden: a denied read, whether cross-company or with the wrong
		// role, must not tell which consignment IDs exist.
		return http.StatusNotFound, errConsignmentNotFound, "consignment access denied"
	case errors.Is(err, ErrConsignmentNotFound):
		return http.StatusNotFound, errConsignmentNotFound, errConsignmentNotFound
	case errors.Is(err, ErrFlowNotAllowed):
		return http.StatusBadRequest, errFlowNotAllowed, "flow not allowed"
	case errors.As(err, &f):
		return http.StatusInternalServerError, "", f.what
	default:
		return http.StatusInternalServerError, "", "internal error"
	}
}

func (c *Router) auditEvent(ctx context.Context, e nswaudit.Event) {
	if c.audit != nil {
		c.audit.Audit(ctx, e)
	}
}
