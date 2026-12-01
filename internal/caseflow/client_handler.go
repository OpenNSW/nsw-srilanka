package caseflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/OpenNSW/core/httputil"
	"github.com/OpenNSW/core/json/jsonpointer"

	"github.com/OpenNSW/core/platform/authn"
)

// ScopeFlowStart gates POST /api/v1/internal/cases/{caseId}/flows. Starting a client flow
// creates the case if it is new, so only a system trusted to do that holds it. It is an M2M
// permission, kept apart from the officer's task:* scopes.
const ScopeFlowStart = "workflow:inject"

const (
	errWorkflowIDReq   = "workflowId is required"
	errFlowIDReq       = "flowId is required"
	errFlowNotFound    = "flow not found"
	errFailedToStart   = "failed to start flow"
	errFlowIDConflicts = "flowId is already started with different details"
)

// ClientStartRequest is the body of POST /api/v1/internal/cases/{caseId}/flows.
type ClientStartRequest struct {
	// WorkflowID is the workflow definition the flow runs, as flows.clients lists it.
	WorkflowID string `json:"workflowId"`
	// FlowID names the flow, so a repeat of the same request is recognised. It is the
	// workflow instance ID in the engine.
	FlowID string `json:"flowId"`
	// Input is what the caller hands the flow: the application it reviews.
	Input json.RawMessage `json:"input"`
	// CallbackToken is the opaque token the caller expects the decision back on. It names
	// the caller's step, so the flow hands it back unchanged.
	CallbackToken string `json:"callbackToken"`
	// Attributes are values about the case, such as its applicant's name. A new flow stores
	// them in cases.attributes, and fills the columns flows.clients.caseColumns maps from
	// them.
	Attributes map[string]any `json:"attributes,omitempty"`
}

// ClientHandler serves the route another system starts a flow on: it creates the case if it
// is new, starts the flow, and records this deployment's own OU as an owner of the case.
// Only the flows flows.clients lists for the calling client can be started.
type ClientHandler struct {
	flows   *Service
	list    ClientFlows
	clients map[string]string // OAuth2 client id -> catalog client name
	// caseIDVar is the variable a client flow gets its case ID under: DefaultCaseIDVar unless
	// WithCaseIDVar names another.
	caseIDVar string
	// maxRequestBytes caps a start request body, whose input carries the caller's case data.
	maxRequestBytes int64
}

// startBodyOptions is a start request's contract beyond DecodeJSON's defaults: a field it
// does not declare, and anything after the JSON value, are ignored.
var startBodyOptions = []httputil.DecodeOption{httputil.AllowUnknownFields(), httputil.AllowTrailingData()}

// The variables every client flow starts with, under the names client flows' workflows map
// them by.
const (
	// VarFlowID holds the flow ID.
	VarFlowID = "taskId"
	// VarWorkflowID holds the workflow the flow runs.
	VarWorkflowID = "taskCode"
	// VarNotification holds the input the caller handed the flow.
	VarNotification = "notification"
	// VarCallbackToken holds the token the caller expects the decision back on, when it sent
	// one.
	VarCallbackToken = "callbackToken"
)

// DefaultCaseIDVar is the variable a client flow gets its case ID under unless WithCaseIDVar
// names another.
const DefaultCaseIDVar = "caseId"

// checkCaseIDVar refuses a case ID variable name that is empty or only spaces, that another
// client flow variable already uses, or that starts with "_": the engine reserves those names
// for the variables it sets itself, such as workflow.VarCaseID.
func checkCaseIDVar(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("caseflow: the case ID variable name is required")
	case name == VarFlowID, name == VarWorkflowID, name == VarNotification, name == VarCallbackToken:
		return fmt.Errorf("caseflow: the case ID variable name %q is taken by another client flow variable", name)
	case strings.HasPrefix(name, "_"):
		return fmt.Errorf("caseflow: the case ID variable name %q starts with _, which the workflow engine reserves", name)
	}
	return nil
}

// ClientHandlerOption configures a ClientHandler.
type ClientHandlerOption func(*ClientHandler)

// WithCaseIDVar names the variable a client flow gets its case ID under: the name the
// deployment's workflows read it by. It must not be one of the other variables a client flow
// starts with, or start with "_".
func WithCaseIDVar(name string) ClientHandlerOption {
	return func(h *ClientHandler) { h.caseIDVar = name }
}

// NewClientHandler creates a ClientHandler. clients is the catalog's Clients map (name ->
// client id). maxRequestBytes caps a start request body. It returns an error when the case ID
// variable an option names is blank, is the name of another variable a client flow starts
// with, or starts with "_".
func NewClientHandler(flows *Service, list ClientFlows, clients map[string]string, maxRequestBytes int64, opts ...ClientHandlerOption) (*ClientHandler, error) {
	h := &ClientHandler{flows: flows, list: list, caseIDVar: DefaultCaseIDVar, maxRequestBytes: maxRequestBytes}
	for _, opt := range opts {
		opt(h)
	}
	if err := checkCaseIDVar(h.caseIDVar); err != nil {
		return nil, err
	}
	h.clients = make(map[string]string, len(clients))
	for name, id := range clients {
		h.clients[id] = name
	}
	return h, nil
}

// HandleStart handles POST /api/v1/internal/cases/{caseId}/flows. Response: Flow.
//
// A flow the caller may not start answers 404, as one that does not exist would, so a
// caller can't learn which flows are listed for others; the reason is logged.
func (h *ClientHandler) HandleStart(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	caseID := r.PathValue("caseId")
	var req ClientStartRequest
	if err := httputil.DecodeJSON(w, r, h.maxRequestBytes, &req, startBodyOptions...); err != nil {
		httputil.WriteDecodeError(w, r, err)
		return
	}
	switch {
	case req.WorkflowID == "":
		httputil.Error(w, r, http.StatusBadRequest, errWorkflowIDReq)
		return
	case req.FlowID == "":
		httputil.Error(w, r, http.StatusBadRequest, errFlowIDReq)
		return
	}

	flow, ok := h.allowed(ctx, req.WorkflowID, caseID)
	if !ok {
		httputil.Error(w, r, http.StatusNotFound, errFlowNotFound)
		return
	}

	vars, err := clientVars(h.caseIDVar, caseID, req)
	if err != nil {
		httputil.Error(w, r, http.StatusBadRequest, httputil.MsgInvalidBody)
		return
	}
	// The deployment's OU owns the case in the roles the flow's task reads (ClientFlows.Owner).
	// It is recorded with the flow, so a flow that is recorded is owned, and a retry of a
	// failed start finds both.
	f, err := h.flows.StartFlow(ctx, StartRequest{
		CaseID: caseID, TemplateID: flow.ID, WorkflowID: req.FlowID, Vars: vars, Owner: h.list.Owner,
		Case: caseInfo(req.Attributes, h.list.CaseColumns),
	})
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidRequest):
			httputil.Error(w, r, http.StatusBadRequest, err.Error())
		case errors.Is(err, ErrConflict):
			httputil.Error(w, r, http.StatusConflict, errFlowIDConflicts)
		default:
			httputil.InternalServerError(w, r, errFailedToStart, err, "caseId", caseID, "flowId", req.FlowID)
		}
		return
	}
	httputil.JSON(w, http.StatusOK, f)
}

// allowed returns the listed flow workflowID names if the calling client may start it. It
// logs why when not.
func (h *ClientHandler) allowed(ctx context.Context, workflowID, caseID string) (ClientFlow, bool) {
	p, ok := authn.FromContext(ctx)
	if !ok || p.Kind != authn.KindClient {
		slog.WarnContext(ctx, "caseflow: client flow refused: caller is not a client", "workflowId", workflowID, "caseId", caseID)
		return ClientFlow{}, false
	}
	client, ok := h.clients[p.ClientID]
	if !ok {
		slog.WarnContext(ctx, "caseflow: client flow refused: client is not in the catalog", "clientId", p.ClientID, "workflowId", workflowID, "caseId", caseID)
		return ClientFlow{}, false
	}
	flow, ok := h.list.Find(workflowID, client)
	if !ok {
		reason := "workflow is not listed for this client"
		if !h.list.Enabled {
			reason = "flows.clients is off"
		}
		slog.WarnContext(ctx, "caseflow: client flow refused: "+reason, "client", client, "workflowId", workflowID, "caseId", caseID)
		return ClientFlow{}, false
	}
	return flow, true
}

// maxCaseNameLength is the most characters cases.name holds (varchar(255)).
const maxCaseNameLength = 255

// caseInfo is the CaseInfo for attrs: the attributes, and the name columns maps from them.
// Nil when attrs is empty. A name that is missing, not a string, blank or longer than
// maxCaseNameLength leaves the case's name as it is: a longer one would fail the write, and
// with it the flow's start.
func caseInfo(attrs map[string]any, columns map[string]string) *CaseInfo {
	if len(attrs) == 0 {
		return nil
	}
	info := &CaseInfo{Attributes: attrs}
	// TODO: the name is one attribute copied as it is. Make it configurable from several,
	// such as the applicant's name and the destination country.
	if pointer, ok := columns[CaseColumnName]; ok {
		if v, ok := jsonpointer.Get(attrs, pointer); ok {
			if name, ok := v.(string); ok {
				if name = strings.TrimSpace(name); utf8.RuneCountInString(name) <= maxCaseNameLength {
					info.Name = name
				}
			}
		}
	}
	return info
}

// clientVars seeds a client flow's variables: the flow ID, the workflow, the case ID under
// caseIDVar, the input, and the callback token when the caller sent one. A workflow that
// calls back by the token then fails on the missing variable at the start, not on an empty
// token.
func clientVars(caseIDVar, caseID string, req ClientStartRequest) (map[string]any, error) {
	var input any
	if len(req.Input) > 0 {
		if err := json.Unmarshal(req.Input, &input); err != nil {
			return nil, err
		}
	}
	vars := map[string]any{
		VarFlowID:       req.FlowID,
		VarWorkflowID:   req.WorkflowID,
		caseIDVar:       caseID,
		VarNotification: input,
	}
	if req.CallbackToken != "" {
		vars[VarCallbackToken] = req.CallbackToken
	}
	return vars, nil
}
