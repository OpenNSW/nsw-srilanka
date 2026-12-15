package consignment

import (
	"github.com/OpenNSW/core/pagination"

	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/cases"
)

// ── Domain types ──────────────────────────────────────────────────────────────

// Flow represents the flow type of consignment.
// Keep values in sync with workflow/model.ConsignmentFlow — the workflow
// package keeps its own copy to avoid importing this package.
type Flow string

const (
	FlowImport Flow = "IMPORT"
	FlowExport Flow = "EXPORT"
)

// Valid reports whether f is one of the defined flows.
func (f Flow) Valid() bool {
	return f == FlowImport || f == FlowExport
}

// State represents the lifecycle state of a consignment.
type State string

const (
	InProgress State = "IN_PROGRESS"
	Finished   State = "FINISHED"
)

// Valid reports whether s is one of the defined states.
func (s State) Valid() bool {
	return s == InProgress || s == Finished
}

// ── Response DTOs ─────────────────────────────────────────────────────────────

// SummaryDTO represents the consignment data returned in list responses.
type SummaryDTO struct {
	ID        string `json:"id"`             // Consignment ID
	Name      string `json:"name,omitempty"` // Consignment Name
	Flow      Flow   `json:"flow"`           // e.g., IMPORT, EXPORT
	State     State  `json:"state"`          // State of the consignment
	CreatedAt string `json:"createdAt"`      // Timestamp of consignment creation
	UpdatedAt string `json:"updatedAt"`      // Timestamp of last consignment update
}

// ListResult is the pagination envelope returned by the list consignments endpoint.
type ListResult = pagination.Page[SummaryDTO]

// DetailDTO represents the full consignment data returned in detailed responses.
type DetailDTO struct {
	ID            string               `json:"id"`             // Consignment ID
	Name          string               `json:"name,omitempty"` // Consignment Name
	Flow          Flow                 `json:"flow"`           // e.g., IMPORT, EXPORT
	State         State                `json:"state"`          // State of the consignment
	CreatedAt     string               `json:"createdAt"`      // Timestamp of consignment creation
	UpdatedAt     string               `json:"updatedAt"`      // Timestamp of last consignment update
	WorkflowNodes []cases.WorkflowNode `json:"workflowNodes"`  // The tasks the reader may see
	// StartableFlows are the flows the caller may start on the consignment
	// (POST /api/v1/consignments/{id}/flows).
	StartableFlows []FlowOption `json:"startableFlows"`
}

// StartFlowRequest is the request body for POST /api/v1/consignments/{id}/flows.
type StartFlowRequest struct {
	// TemplateID names one of the consignment's startable flows (DetailDTO.StartableFlows).
	// It is the whole request: the flow's variables are set by the server, never by the
	// caller.
	TemplateID string `json:"templateId"`
}

// AdminDetailDTO is the ops/admin view of a consignment: its detail, the trader user who
// created it, and its flows, so an admin can open each flow's engine status by workflow ID.
type AdminDetailDTO struct {
	DetailDTO
	TraderID string    `json:"traderId"` // Trader user who created the consignment
	Flows    []FlowDTO `json:"flows"`
}

// FlowDTO is one flow (top-level workflow) of a consignment, see core/platform/caseflow.
type FlowDTO = caseflow.View

// ── Query ─────────────────────────────────────────────────────────────────────

// Filter narrows a consignment list and pages it.
type Filter struct {
	Flow   *Flow   `json:"flow,omitempty"`
	State  *State  `json:"state,omitempty"`
	Query  *string `json:"q,omitempty"`
	Offset *int    `json:"offset,omitempty"`
	Limit  *int    `json:"limit,omitempty"`
}

// FlowOption is one flow a caller may start on a consignment, as the portal shows it.
type FlowOption struct {
	// TemplateID is the workflow definition the flow runs.
	TemplateID string `json:"templateId"`
	// Label is what the portal's button for the flow says.
	Label string `json:"label"`
}

// flowOptions presents flows as the portal shows them, in order. None is an empty list, not
// null.
func flowOptions(flows []caseflow.UserFlow) []FlowOption {
	options := make([]FlowOption, 0, len(flows))
	for _, f := range flows {
		options = append(options, FlowOption{TemplateID: f.ID, Label: f.Label})
	}
	return options
}
