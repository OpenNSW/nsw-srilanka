package consignment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/OpenNSW/core/artifact"
	"github.com/OpenNSW/core/artifact/adapter/workflowdef"
	"github.com/OpenNSW/core/taskflow/store"

	"github.com/OpenNSW/core/pagination"
	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/caseparty"
	"github.com/OpenNSW/core/platform/cases"
	"github.com/OpenNSW/core/platform/profile/company"
	"github.com/OpenNSW/core/platform/profile/user"
	"github.com/OpenNSW/core/platform/workflowadmin"
)

// CaseReader reads the cases an owner owns, with the tasks on them the owner may read.
// *cases.Service satisfies it.
type CaseReader interface {
	List(ctx context.Context, owner cases.Owner, filter cases.ListFilter, offset, limit int) ([]cases.Case, int64, error)
	Get(ctx context.Context, owner cases.Owner, id string) (*cases.Detail, error)
}

// PartyReader reads who holds a role on a case. *caseparty.Repository satisfies it.
type PartyReader interface {
	HolderOf(ctx context.Context, caseID, role string) (*caseparty.Ref, error)
}

// AdminCaseReader reads any case for an admin, with no ownership check.
// *workflowadmin.CaseService satisfies it.
type AdminCaseReader interface {
	GetCaseDetail(ctx context.Context, id string) (*workflowadmin.CaseDetail, error)
}

// CaseFlows starts a case's flows. *caseflow.Service satisfies it.
type CaseFlows interface {
	StartFlow(ctx context.Context, req caseflow.StartRequest) (*caseflow.Flow, error)
}

// Service handles consignment-related operations. A consignment is a case (see
// core/platform/cases) whose type is its flow, owned by its trader company's OU in the
// "trader" role and, once one is chosen, its CHA company's OU in the "cha" role. Its flows
// are started through flows, which also keeps the case's state in step with them.
type Service struct {
	db             *gorm.DB
	artifacts      *artifact.Set
	flows          CaseFlows
	cases          CaseReader
	parties        PartyReader
	adminCases     AdminCaseReader
	companyService company.Service
	userService    user.Service
	roles          map[string]string // logical name ("trader"/"cha") -> IdP token role
	// userFlows are the flows a trader or CHA may start on a consignment (flows.users).
	userFlows caseflow.UserFlows
}

// NewService creates a new instance of Service. db is the app's database, which creating
// a consignment writes its case on. roles is the global catalog's Roles map; it
// must define "trader" and "cha" (validated via validateRoles, the same function NewRouter
// uses), whose token roles decide the roles a caller reads consignments in. userFlows are
// the flows a trader or CHA may start on a consignment (flows.users).
func NewService(
	db *gorm.DB,
	artifacts *artifact.Set,
	caseReader CaseReader,
	parties PartyReader,
	adminCases AdminCaseReader,
	companyService company.Service,
	userService user.Service,
	roles map[string]string,
	userFlows caseflow.UserFlows,
) (*Service, error) {
	if err := validateRoles(roles); err != nil {
		return nil, err
	}
	return &Service{
		db:             db,
		artifacts:      artifacts,
		cases:          caseReader,
		parties:        parties,
		adminCases:     adminCases,
		companyService: companyService,
		userService:    userService,
		roles:          roles,
		userFlows:      userFlows,
	}, nil
}

// RegisterCaseFlows registers what starts the consignment's flows.
func (s *Service) RegisterCaseFlows(flows CaseFlows) error {
	if s.flows != nil {
		return fmt.Errorf("case flows already registered for ConsignmentService")
	}
	if flows == nil {
		return fmt.Errorf("case flows cannot be nil")
	}
	s.flows = flows
	return nil
}

// Roles the consignment's companies hold on its case (case_parties).
const (
	partyRoleTrader = "trader"
	partyRoleCHA    = "cha"
)

// ownerOf is who a caller reads consignments as: their OU, in each of "trader" and "cha"
// whose token role they hold. A caller holding neither owns no consignment.
func (s *Service) ownerOf(ouHandle string, tokenRoles []string) cases.Owner {
	owner := cases.Owner{OUHandle: ouHandle}
	for _, role := range []string{partyRoleCHA, partyRoleTrader} {
		if slices.Contains(tokenRoles, s.roles[role]) {
			owner.Roles = append(owner.Roles, role)
		}
	}
	return owner
}

// CreateAndStartConsignment creates an export consignment, with its case, and starts its
// export flow.
func (s *Service) CreateAndStartConsignment(ctx context.Context, traderID string, templateID string) (*DetailDTO, error) {
	traderUser, err := s.userService.GetUser(ctx, traderID)
	if err != nil {
		return nil, fmt.Errorf("trader user lookup failed: %w", err)
	}

	traderCompany, err := s.companyService.GetCompanyByOUHandle(ctx, traderUser.OUHandle)
	if err != nil {
		return nil, fmt.Errorf("trader company lookup failed: %w", err)
	}

	traderCompanyVars, err := companyRecordToMap(traderCompany)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal trader company: %w", err)
	}
	initialVars := map[string]any{"traderCompany": traderCompanyVars}

	// Checked before anything is written, so an unknown template creates no consignment.
	// caseflow starts the flow on the same current version.
	if _, err := workflowdef.Load(ctx, s.artifacts.CurrentRegistry(), templateID); err != nil {
		return nil, fmt.Errorf("failed to get workflow template %q: %w", templateID, err)
	}
	if s.flows == nil {
		return nil, fmt.Errorf("no case flows registered for ConsignmentService")
	}

	c := newConsignment{
		ID:              uuid.NewString(),
		Flow:            FlowExport,
		TraderID:        traderID,
		TraderCompanyID: traderCompany.ID,
		TraderOUHandle:  traderCompany.OUHandle,
	}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return createConsignment(ctx, tx, c)
	}); err != nil {
		return nil, err
	}

	// The start runs after the commit, so the flow is recorded against a case that exists.
	if _, err := s.flows.StartFlow(ctx, caseflow.StartRequest{
		CaseID:     c.ID,
		TemplateID: templateID,
		Vars:       initialVars,
		Case:       &caseflow.CaseInfo{Attributes: caseAttributes(traderCompany)},
	}); err != nil {
		return nil, fmt.Errorf("failed to start the export flow: %w", err)
	}

	// Its creator reads it as its trader.
	d, err := s.cases.Get(ctx, cases.Owner{OUHandle: c.TraderOUHandle, Roles: []string{partyRoleTrader}}, c.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to reload consignment: %w", err)
	}
	return s.detail(d), nil
}

// newConsignment is a consignment for createConsignment to write.
type newConsignment struct {
	ID              string
	Flow            Flow
	TraderID        string // the trader user, who creates it
	TraderCompanyID string
	TraderOUHandle  string // the trader company's OU
}

// createConsignment creates c's case, with its flow as the case's type and its trader user
// as the case's creator, records its trader company's OU as the case's "trader" party, and
// inserts its consignments row, all on tx so they commit together or not at all.
func createConsignment(ctx context.Context, tx *gorm.DB, c newConsignment) error {
	// tx.Statement.ConnPool is the transaction's *sql.Tx.
	conn := tx.Statement.ConnPool
	if err := caseflow.CreateCase(ctx, conn, caseflow.NewCase{ID: c.ID, Type: string(c.Flow), CreatedBy: c.TraderID}); err != nil {
		return fmt.Errorf("failed to create the consignment's case: %w", err)
	}
	if err := caseparty.Assign(ctx, conn, caseparty.Party{
		CaseID:     c.ID,
		Role:       partyRoleTrader,
		Type:       caseparty.TypeOU,
		ID:         c.TraderOUHandle,
		AssignedBy: &c.TraderID,
	}); err != nil {
		return fmt.Errorf("failed to record the consignment's trader: %w", err)
	}
	// TODO(#1427): remove with the consignments table. A deployment rolled back to a
	// release that lists consignments from this table still lists this one.
	if _, err := conn.ExecContext(ctx, insertLegacyConsignment, c.ID, c.Flow, c.TraderID, c.TraderCompanyID); err != nil {
		return fmt.Errorf("failed to create consignment: %w", err)
	}
	return nil
}

// insertLegacyConsignment writes a consignment's consignments row.
const insertLegacyConsignment = `
	INSERT INTO consignments (id, flow, trader_id, trader_company_id, created_at, updated_at)
	VALUES ($1, $2, $3, $4, now(), now())
`

// GetConsignmentByID returns the consignment if the caller's OU (ouHandle) owns it in a
// role whose token role the caller holds (tokenRoles): as its trader with the trader role,
// or as its CHA with the cha role. Holding the company alone is not enough (#272): a
// Trader-only user whose company is the CHA on some consignment cannot read it through that
// slot. A consignment the caller does not own is ErrConsignmentNotFound, as one that does
// not exist, so a denied read cannot be used to probe which IDs exist.
func (s *Service) GetConsignmentByID(ctx context.Context, consignmentID, ouHandle string, tokenRoles []string) (*DetailDTO, error) {
	d, err := s.get(ctx, consignmentID, ouHandle, tokenRoles)
	if err != nil {
		return nil, err
	}
	return s.detail(d), nil
}

// get reads the consignment the caller owns, with the roles they own it in and its tasks for
// those roles.
func (s *Service) get(ctx context.Context, consignmentID, ouHandle string, tokenRoles []string) (*cases.Detail, error) {
	d, err := s.cases.Get(ctx, s.ownerOf(ouHandle, tokenRoles), consignmentID)
	if errors.Is(err, cases.ErrCaseNotFound) {
		return nil, ErrConsignmentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve consignment with ID %s: %w", consignmentID, err)
	}
	return d, nil
}

// detail builds the detail of d, which its reader owns in d.OwnedRoles: its tasks for those
// roles, and the flows listed for them.
func (s *Service) detail(d *cases.Detail) *DetailDTO {
	return &DetailDTO{
		ID:             d.ID,
		Name:           deref(d.Name),
		Flow:           Flow(deref(d.Type)),
		State:          State(d.State),
		CreatedAt:      d.CreatedAt.Format(time.RFC3339),
		UpdatedAt:      d.UpdatedAt.Format(time.RFC3339),
		WorkflowNodes:  d.Nodes,
		StartableFlows: flowOptions(s.userFlows.Startable(d.OwnedRoles)),
	}
}

// StartConsignmentFlow starts one of the configured flows (flows.users) on a consignment for
// a trader or CHA caller, under the same access check as GetConsignmentByID, and only a flow
// listed for a role the caller owns the consignment in. The caller only picks the flow: its
// variables are set here, from the consignment (consignmentId and its trader company, as the
// export flow gets), never from the request, so a caller cannot pre-set state the flow
// trusts. Anything the caller supplies is collected by the flow's own tasks. A consignment
// that has FINISHED still takes new flows; starting one sets it back to IN_PROGRESS.
func (s *Service) StartConsignmentFlow(
	ctx context.Context, consignmentID, templateID, ouHandle string, tokenRoles []string,
) (*FlowDTO, error) {
	if s.flows == nil {
		return nil, fmt.Errorf("no case flows registered for ConsignmentService")
	}
	d, err := s.get(ctx, consignmentID, ouHandle, tokenRoles)
	if err != nil {
		return nil, err
	}
	if _, ok := s.userFlows.Find(templateID, d.OwnedRoles); !ok {
		return nil, fmt.Errorf("%w: %q", ErrFlowNotAllowed, templateID)
	}

	// A CHA caller does not own the consignment as its trader, so the trader company comes
	// from the case's trader party.
	trader, err := s.parties.HolderOf(ctx, consignmentID, partyRoleTrader)
	if err != nil {
		return nil, fmt.Errorf("trader lookup failed: %w", err)
	}
	if trader == nil || trader.Type != caseparty.TypeOU {
		return nil, fmt.Errorf("consignment %s has no trader company", consignmentID)
	}
	traderCompany, err := s.companyService.GetCompanyByOUHandle(ctx, trader.ID)
	if err != nil {
		return nil, fmt.Errorf("trader company lookup failed: %w", err)
	}
	traderCompanyVars, err := companyRecordToMap(traderCompany)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal trader company: %w", err)
	}
	vars := map[string]any{"consignmentId": consignmentID, "traderCompany": traderCompanyVars}
	f, err := s.flows.StartFlow(ctx, caseflow.StartRequest{CaseID: consignmentID, TemplateID: templateID, Vars: vars})
	if err != nil {
		return nil, fmt.Errorf("failed to start flow %q on consignment %s: %w", templateID, consignmentID, err)
	}
	dto := caseflow.ViewOf(ctx, s.artifacts, *f)
	return &dto, nil
}

// GetConsignmentByIDForAdmin returns a consignment's detail with every task on it, the
// trader user who created it, and its flows, but performs no trader/CHA ownership check —
// callers must already be gated to ConsignmentAdminRead by the router (see
// HandleAdminGetConsignmentByID).
func (s *Service) GetConsignmentByIDForAdmin(ctx context.Context, consignmentID string) (*AdminDetailDTO, error) {
	d, err := s.adminCases.GetCaseDetail(ctx, consignmentID)
	if errors.Is(err, workflowadmin.ErrCaseNotFound) {
		return nil, ErrConsignmentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve consignment with ID %s: %w", consignmentID, err)
	}
	nodes := make([]cases.WorkflowNode, 0, len(d.WorkflowNodes))
	for _, n := range d.WorkflowNodes {
		nodes = append(nodes, cases.WorkflowNode{
			ID:        n.ID,
			CreatedAt: n.CreatedAt,
			UpdatedAt: n.UpdatedAt,
			WorkflowNodeTemplate: cases.WorkflowNodeTemplate{
				Name: n.WorkflowNodeTemplate.Name,
				Type: n.WorkflowNodeTemplate.Type,
			},
			State:     nodeState(n.State),
			DependsOn: []string{},
		})
	}
	flows := d.Flows
	if flows == nil {
		flows = []FlowDTO{}
	}
	return &AdminDetailDTO{
		DetailDTO: DetailDTO{
			ID:            d.ID,
			Name:          d.Name,
			Flow:          Flow(d.Type),
			State:         State(d.State),
			CreatedAt:     d.CreatedAt,
			UpdatedAt:     d.UpdatedAt,
			WorkflowNodes: nodes,
			// The admin view starts no flows, but lists every one a trader or CHA could.
			StartableFlows: flowOptions(s.userFlows.Startable([]string{partyRoleTrader, partyRoleCHA})),
		},
		TraderID: d.CreatedBy,
		Flows:    flows,
	}, nil
}

// nodeState is the state a consignment's task shows in, as the trader and CHA detail shows
// it (see cases.WorkflowNode): a task in none of the states listed is IN_PROGRESS, as the
// trader (or CHA) still has work on it.
func nodeState(state string) string {
	switch state {
	case "COMPLETED", "FAILED", "QUEUED_EXTERNALLY", store.StateCancelled, store.StateOnHold:
		return state
	}
	return "IN_PROGRESS"
}

// ListConsignments returns a page of the consignments the caller's OU (ouHandle) owns in a
// role whose token role the caller holds (tokenRoles): as trader with the trader role, as
// CHA with the cha role, or either when they hold both. Colleagues at the same company see
// each other's consignments, since their OU is the same.
func (s *Service) ListConsignments(ctx context.Context, ouHandle string, tokenRoles []string, filter Filter) (*ListResult, error) {
	offset, limit := pagination.ResolvePaginationParams(filter.Offset, filter.Limit)
	var caseFilter cases.ListFilter
	if filter.Query != nil {
		caseFilter.Query = *filter.Query
	}
	if filter.State != nil {
		caseFilter.State = string(*filter.State)
	}
	if filter.Flow != nil {
		caseFilter.Type = string(*filter.Flow)
	}
	rows, total, err := s.cases.List(ctx, s.ownerOf(ouHandle, tokenRoles), caseFilter, offset, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve consignments: %w", err)
	}
	items := make([]SummaryDTO, 0, len(rows))
	for _, c := range rows {
		items = append(items, SummaryDTO{
			ID:        c.ID,
			Name:      deref(c.Name),
			Flow:      Flow(deref(c.Type)),
			State:     State(c.State),
			CreatedAt: c.CreatedAt.Format(time.RFC3339),
			UpdatedAt: c.UpdatedAt.Format(time.RFC3339),
		})
	}
	result := pagination.NewPageResult(items, total, offset, limit)
	return &result, nil
}

// deref is *p, or "" for nil.
func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// SharedCaseAttributes are the keys of a case's attributes that EXTERNAL_REVIEW sends to
// the agencies it starts flows on (see caseflow.SharedAttributes). A key not listed here
// never leaves TNSW, whatever writes it to cases.attributes.
var SharedCaseAttributes = []string{"traderCompany"}

// caseAttributes are the attributes of the consignment's case (cases.attributes). Their
// keys are in SharedCaseAttributes, so only values every agency may see go in: the trader
// company's name, but not its id or data, nor the consignment's own name.
func caseAttributes(trader *company.Record) map[string]any {
	return map[string]any{"traderCompany": map[string]any{"name": trader.Name}}
}

// companyRecordToMap converts a company.Record to a map[string]any via its JSON tags.
func companyRecordToMap(record *company.Record) (map[string]any, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any)
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
