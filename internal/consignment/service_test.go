package consignment

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/OpenNSW/core/artifact"
	"github.com/OpenNSW/core/artifact/testutil"
	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/cases"
	"github.com/OpenNSW/core/platform/profile/company"
	"github.com/OpenNSW/core/platform/profile/user"
	"github.com/OpenNSW/core/platform/workflowadmin"
)

// MockCompanyService implements company.Service for testing.
type MockCompanyService struct {
	mock.Mock
}

func (m *MockCompanyService) GetCompanyByID(ctx context.Context, id string) (*company.Record, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*company.Record), args.Error(1)
}

func (m *MockCompanyService) GetCompanyByOUHandle(ctx context.Context, ouHandle string) (*company.Record, error) {
	args := m.Called(ctx, ouHandle)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*company.Record), args.Error(1)
}

func (m *MockCompanyService) ListCompanies(ctx context.Context, filter company.ListFilter) (*company.ListResult, error) {
	args := m.Called(ctx, filter)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*company.ListResult), args.Error(1)
}

func (m *MockCompanyService) UpdateCompany(ctx context.Context, id string, data map[string]any) error {
	return m.Called(ctx, id, data).Error(0)
}

func (m *MockCompanyService) UpdateCompanyFields(ctx context.Context, id string, fields company.CompanyFieldsUpdate) error {
	return m.Called(ctx, id, fields).Error(0)
}

func (m *MockCompanyService) ReplaceCompanyData(ctx context.Context, id string, data json.RawMessage) error {
	return m.Called(ctx, id, data).Error(0)
}

func (m *MockCompanyService) Health(ctx context.Context) error {
	return m.Called(ctx).Error(0)
}

func (m *MockCompanyService) CreateCompany(ctx context.Context, record *company.Record) error {
	return m.Called(ctx, record).Error(0)
}

func (m *MockCompanyService) UpsertCompany(ctx context.Context, record *company.Record) error {
	return m.Called(ctx, record).Error(0)
}

// newExportRegistry is a one-manifest artifact set holding the trade-export workflow.
func newExportRegistry() *artifact.Set {
	set, err := artifact.LoadSet(context.Background(), testutil.MemLoader{
		"workflows/trade-export": []byte(`{"id":"trade-export","name":"Trade Export V1"}`),
		"manifest_v1.json":       []byte(`{"artifacts":[{"id":"trade-export","kind":"workflow","path":"workflows/trade-export"}]}`),
	})
	if err != nil {
		panic(err)
	}
	return set
}

func ptr(s string) *string { return &s }

var (
	created = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	updated = time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC)
)

// exportCase is an export consignment's case, named name.
func exportCase(id, name string) cases.Case {
	return cases.Case{ID: id, Name: ptr(name), Type: ptr(string(FlowExport)), State: "IN_PROGRESS", CreatedAt: created, UpdatedAt: updated}
}

func TestNewService_ValidatesRoles(t *testing.T) {
	tests := []struct {
		name    string
		roles   map[string]string
		wantErr bool
	}{
		{name: "both present", roles: map[string]string{"trader": "Trader", "cha": "CHA"}},
		{name: "missing cha", roles: map[string]string{"trader": "Trader"}, wantErr: true},
		{name: "missing trader", roles: map[string]string{"cha": "CHA"}, wantErr: true},
		{name: "trader present but empty", roles: map[string]string{"trader": "", "cha": "CHA"}, wantErr: true},
		{name: "nil map", roles: nil, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewService(nil, nil, nil, nil, nil, nil, nil, tc.roles, caseflow.UserFlows{})
			if (err != nil) != tc.wantErr {
				t.Fatalf("NewService(...) err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestConsignmentService_RegisterCaseFlows(t *testing.T) {
	svc, err := NewService(nil, nil, nil, nil, nil, nil, nil, testCatalogRoles, caseflow.UserFlows{})
	require.NoError(t, err)
	require.ErrorContains(t, svc.RegisterCaseFlows(nil), "cannot be nil")
	require.NoError(t, svc.RegisterCaseFlows(&caseFlowsSpy{}))
	require.ErrorContains(t, svc.RegisterCaseFlows(&caseFlowsSpy{}), "already registered")
}

// A caller reads consignments as their OU, in each of trader and cha whose token role they
// hold, and in no role for a token role the catalog does not map to either.
func TestOwnerOf(t *testing.T) {
	env := newTestEnv(t)
	for name, tc := range map[string]struct {
		tokenRoles []string
		want       []string
	}{
		"trader":        {[]string{"Trader"}, []string{partyRoleTrader}},
		"cha":           {[]string{"CHA"}, []string{partyRoleCHA}},
		"both":          {[]string{"Trader", "CHA"}, []string{partyRoleCHA, partyRoleTrader}},
		"neither":       {[]string{"FCAU_TO_NSW"}, nil},
		"no token role": {nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := env.svc.ownerOf("acme", tc.tokenRoles)
			assert.Equal(t, "acme", got.OUHandle)
			assert.Equal(t, tc.want, got.Roles)
		})
	}
}

func TestListConsignments(t *testing.T) {
	t.Run("maps each case the caller owns to a summary", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme"})
		env.cases.add(cases.Case{ID: "C2", State: "FINISHED", CreatedAt: created, UpdatedAt: updated}, map[string]string{partyRoleTrader: "acme"})
		env.cases.add(exportCase("C3", "Someone else's"), map[string]string{partyRoleTrader: "other"})

		got, err := env.svc.ListConsignments(context.Background(), "acme", []string{"Trader"}, Filter{})
		require.NoError(t, err)
		assert.Equal(t, int64(2), got.Total)
		assert.ElementsMatch(t, []SummaryDTO{
			{ID: "C1", Name: "Tea", Flow: FlowExport, State: "IN_PROGRESS", CreatedAt: "2026-12-01T09:00:00Z", UpdatedAt: "2026-12-02T10:30:00Z"},
			// A case with no name or type shows them empty.
			{ID: "C2", State: "FINISHED", CreatedAt: "2026-12-01T09:00:00Z", UpdatedAt: "2026-12-02T10:30:00Z"},
		}, got.Items)
		assert.Equal(t, cases.Owner{OUHandle: "acme", Roles: []string{partyRoleTrader}}, env.cases.listOwner)
	})

	t.Run("passes the search, state and flow to core, the flow as the case type", func(t *testing.T) {
		env := newTestEnv(t)
		state, flow, q := Finished, FlowImport, "tea"
		offset, limit := 20, 10
		_, err := env.svc.ListConsignments(context.Background(), "acme", []string{"CHA"},
			Filter{State: &state, Flow: &flow, Query: &q, Offset: &offset, Limit: &limit})
		require.NoError(t, err)
		assert.Equal(t, cases.ListFilter{Query: "tea", State: "FINISHED", Type: "IMPORT"}, env.cases.listFilter)
		assert.Equal(t, cases.Owner{OUHandle: "acme", Roles: []string{partyRoleCHA}}, env.cases.listOwner)
		assert.Equal(t, 20, env.cases.listOffset)
		assert.Equal(t, 10, env.cases.listLimit)
	})

	t.Run("no filter matches every case", func(t *testing.T) {
		env := newTestEnv(t)
		_, err := env.svc.ListConsignments(context.Background(), "acme", []string{"Trader"}, Filter{})
		require.NoError(t, err)
		assert.Equal(t, cases.ListFilter{}, env.cases.listFilter)
	})

	t.Run("a caller owning none gets an empty page, not null", func(t *testing.T) {
		env := newTestEnv(t)
		got, err := env.svc.ListConsignments(context.Background(), "acme", []string{"Trader"}, Filter{})
		require.NoError(t, err)
		assert.NotNil(t, got.Items)
		assert.Empty(t, got.Items)
		assert.Zero(t, got.Total)
	})

	t.Run("read failure", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.err = errors.New("connection refused")
		_, err := env.svc.ListConsignments(context.Background(), "acme", []string{"Trader"}, Filter{})
		assert.ErrorContains(t, err, "connection refused")
	})
}

func TestGetConsignmentByID(t *testing.T) {
	node := cases.WorkflowNode{ID: "task-1", State: "IN_PROGRESS", WorkflowNodeTemplate: cases.WorkflowNodeTemplate{Name: "Declare goods", Type: "FORM"}, DependsOn: []string{}}

	t.Run("the trader reads it with its tasks and flows", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme"})
		env.cases.nodes["C1"] = []cases.WorkflowNode{node}

		got, err := env.svc.GetConsignmentByID(context.Background(), "C1", "acme", []string{"Trader"})
		require.NoError(t, err)
		assert.Equal(t, &DetailDTO{
			ID: "C1", Name: "Tea", Flow: FlowExport, State: "IN_PROGRESS",
			CreatedAt: "2026-12-01T09:00:00Z", UpdatedAt: "2026-12-02T10:30:00Z",
			WorkflowNodes:  []cases.WorkflowNode{node},
			StartableFlows: []FlowOption{auxFlow},
		}, got)
	})

	t.Run("the CHA reads it, offered the CHA's flows", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme", partyRoleCHA: "broker"})

		got, err := env.svc.GetConsignmentByID(context.Background(), "C1", "broker", []string{"CHA"})
		require.NoError(t, err)
		assert.Equal(t, []FlowOption{auxFlow, chaFlow}, got.StartableFlows)
	})

	// #272: holding the company is not enough; the caller must also hold the role's token role.
	t.Run("the trader company without the trader role reads it as not found", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme"})

		_, err := env.svc.GetConsignmentByID(context.Background(), "C1", "acme", []string{"CHA"})
		assert.ErrorIs(t, err, ErrConsignmentNotFound)
	})

	t.Run("another company reads it as not found", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme"})

		_, err := env.svc.GetConsignmentByID(context.Background(), "C1", "other", []string{"Trader"})
		assert.ErrorIs(t, err, ErrConsignmentNotFound)
	})

	t.Run("a caller holding neither role reads it as not found", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme"})

		_, err := env.svc.GetConsignmentByID(context.Background(), "C1", "acme", nil)
		assert.ErrorIs(t, err, ErrConsignmentNotFound)
	})

	t.Run("one that does not exist is not found", func(t *testing.T) {
		env := newTestEnv(t)
		_, err := env.svc.GetConsignmentByID(context.Background(), "missing", "acme", []string{"Trader"})
		assert.ErrorIs(t, err, ErrConsignmentNotFound)
	})

	// A company that is both trader and CHA on a case, read by a caller with both roles, owns
	// it in both, and is offered the flows of both.
	t.Run("both roles on one case", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme", partyRoleCHA: "acme"})

		got, err := env.svc.GetConsignmentByID(context.Background(), "C1", "acme", []string{"Trader", "CHA"})
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{partyRoleTrader, partyRoleCHA}, env.cases.getOwner.Roles)
		assert.Equal(t, []FlowOption{auxFlow, chaFlow}, got.StartableFlows)
	})

	// A caller with both roles whose company is only the trader on a case owns it as its
	// trader only, so is offered only the trader's flows (core lists only that role's tasks).
	t.Run("both roles, trader only on the case", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme", partyRoleCHA: "broker"})

		got, err := env.svc.GetConsignmentByID(context.Background(), "C1", "acme", []string{"Trader", "CHA"})
		require.NoError(t, err)
		assert.Equal(t, []FlowOption{auxFlow}, got.StartableFlows)
	})

	t.Run("read failure", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.err = errors.New("connection refused")
		_, err := env.svc.GetConsignmentByID(context.Background(), "C1", "acme", []string{"Trader"})
		assert.ErrorContains(t, err, "connection refused")
		assert.NotErrorIs(t, err, ErrConsignmentNotFound)
	})
}

// GetConsignmentByIDForAdmin reads any consignment, with no ownership check: the router
// only reaches it for a caller holding ConsignmentAdminRead.
func TestGetConsignmentByIDForAdmin(t *testing.T) {
	t.Run("maps the admin case read", func(t *testing.T) {
		env := newTestEnv(t)
		flows := []caseflow.View{{WorkflowID: "C1:trade-export:u1", TemplateID: "trade-export", TemplateName: "Trade Export V1", Status: "COMPLETED"}}
		env.admin.detail = &workflowadmin.CaseDetail{
			CaseRow: workflowadmin.CaseRow{
				ID: "C1", Name: "Someone else's", Type: "EXPORT", CreatedBy: "trader-1", State: "IN_PROGRESS",
				CreatedAt: "2026-12-01T09:00:00Z", UpdatedAt: "2026-12-02T10:30:00Z",
			},
			WorkflowNodes: []workflowadmin.CaseNode{
				{ID: "t1", CreatedAt: "a", UpdatedAt: "b", WorkflowNodeTemplate: workflowadmin.CaseNodeTemplate{Name: "Declare", Type: "FORM"}, State: "PENDING_USER"},
				{ID: "t2", WorkflowNodeTemplate: workflowadmin.CaseNodeTemplate{Name: "Review", Type: "FORM"}, State: "COMPLETED"},
			},
			Flows: flows,
		}

		got, err := env.svc.GetConsignmentByIDForAdmin(context.Background(), "C1")
		require.NoError(t, err)
		assert.Equal(t, &AdminDetailDTO{
			DetailDTO: DetailDTO{
				ID: "C1", Name: "Someone else's", Flow: FlowExport, State: "IN_PROGRESS",
				CreatedAt: "2026-12-01T09:00:00Z", UpdatedAt: "2026-12-02T10:30:00Z",
				WorkflowNodes: []cases.WorkflowNode{
					// A task awaiting the trader shows as IN_PROGRESS, as on the trader's detail.
					{ID: "t1", CreatedAt: "a", UpdatedAt: "b", WorkflowNodeTemplate: cases.WorkflowNodeTemplate{Name: "Declare", Type: "FORM"}, State: "IN_PROGRESS", DependsOn: []string{}},
					{ID: "t2", WorkflowNodeTemplate: cases.WorkflowNodeTemplate{Name: "Review", Type: "FORM"}, State: "COMPLETED", DependsOn: []string{}},
				},
				// Every flow a trader or CHA could start, for information.
				StartableFlows: []FlowOption{auxFlow, chaFlow},
			},
			TraderID: "trader-1",
			Flows:    flows,
		}, got)
	})

	t.Run("no tasks or flows show as empty lists", func(t *testing.T) {
		env := newTestEnv(t)
		env.admin.detail = &workflowadmin.CaseDetail{CaseRow: workflowadmin.CaseRow{ID: "C1"}}

		got, err := env.svc.GetConsignmentByIDForAdmin(context.Background(), "C1")
		require.NoError(t, err)
		assert.NotNil(t, got.WorkflowNodes)
		assert.Empty(t, got.WorkflowNodes)
		assert.NotNil(t, got.Flows)
		assert.Empty(t, got.Flows)
	})

	t.Run("not found", func(t *testing.T) {
		env := newTestEnv(t)
		_, err := env.svc.GetConsignmentByIDForAdmin(context.Background(), "missing")
		assert.ErrorIs(t, err, ErrConsignmentNotFound)
	})

	t.Run("read failure", func(t *testing.T) {
		env := newTestEnv(t)
		env.admin.err = errors.New("connection refused")
		_, err := env.svc.GetConsignmentByIDForAdmin(context.Background(), "C1")
		assert.ErrorContains(t, err, "connection refused")
		assert.NotErrorIs(t, err, ErrConsignmentNotFound)
	})
}

func TestNodeState(t *testing.T) {
	for state, want := range map[string]string{
		"COMPLETED":         "COMPLETED",
		"FAILED":            "FAILED",
		"QUEUED_EXTERNALLY": "QUEUED_EXTERNALLY",
		"CANCELLED":         "CANCELLED",
		"ON_HOLD":           "ON_HOLD",
		"PENDING_USER":      "IN_PROGRESS",
		"":                  "IN_PROGRESS",
	} {
		assert.Equal(t, want, nodeState(state), state)
	}
}

// traderUser creates consignments in these tests, for its company traderCompany (OU acme).
var (
	traderUser    = &user.Record{ID: "trader-1", OUHandle: "acme"}
	traderCompany = &company.Record{ID: "co-acme", OUHandle: "acme", Name: "Acme Exports", Data: []byte(`{}`)}
)

func TestCreateAndStartConsignment(t *testing.T) {
	t.Run("creates the case and starts the export flow", func(t *testing.T) {
		env := newTestEnv(t)
		sqlMock := env.withDB(t)
		env.users.On("GetUser", mock.Anything, "trader-1").Return(traderUser, nil)
		env.companies.On("GetCompanyByOUHandle", mock.Anything, "acme").Return(traderCompany, nil)
		expectCreateConsignment(sqlMock, "trader-1", "acme", "co-acme")
		// The service makes the case's ID, so the fake core learns of the case when its flow
		// starts, as the real one reads the row the transaction wrote.
		var createdID string
		flows := &recordingFlows{onStart: func(id string) {
			createdID = id
			env.cases.add(exportCase(id, ""), map[string]string{partyRoleTrader: "acme"})
		}}
		env.svc.flows = flows

		got, err := env.svc.CreateAndStartConsignment(context.Background(), "trader-1", "trade-export")
		require.NoError(t, err)
		require.NoError(t, sqlMock.ExpectationsWereMet())

		require.Len(t, flows.reqs, 1)
		req := flows.reqs[0]
		assert.Equal(t, createdID, req.CaseID)
		assert.Equal(t, "trade-export", req.TemplateID)
		assert.Contains(t, req.Vars, "traderCompany")
		// Only the trader company's name goes on the case, which agencies may see.
		assert.Equal(t, map[string]any{"traderCompany": map[string]any{"name": "Acme Exports"}}, req.Case.Attributes)

		// Its creator reads it back as its trader.
		assert.Equal(t, cases.Owner{OUHandle: "acme", Roles: []string{partyRoleTrader}}, env.cases.getOwner)
		assert.Equal(t, createdID, got.ID)
		assert.Equal(t, FlowExport, got.Flow)
		assert.Equal(t, []FlowOption{auxFlow}, got.StartableFlows)
	})

	t.Run("user lookup failure writes nothing", func(t *testing.T) {
		env := newTestEnv(t)
		sqlMock := env.withDB(t)
		env.users.On("GetUser", mock.Anything, "trader-1").Return(nil, errors.New("not found"))

		_, err := env.svc.CreateAndStartConsignment(context.Background(), "trader-1", "trade-export")
		assert.ErrorContains(t, err, "trader user lookup failed")
		require.NoError(t, sqlMock.ExpectationsWereMet())
		assert.Empty(t, env.flows.reqs)
	})

	t.Run("company lookup failure writes nothing", func(t *testing.T) {
		env := newTestEnv(t)
		sqlMock := env.withDB(t)
		env.users.On("GetUser", mock.Anything, "trader-1").Return(traderUser, nil)
		env.companies.On("GetCompanyByOUHandle", mock.Anything, "acme").Return(nil, company.ErrCompanyNotFound)

		_, err := env.svc.CreateAndStartConsignment(context.Background(), "trader-1", "trade-export")
		assert.ErrorContains(t, err, "trader company lookup failed")
		require.NoError(t, sqlMock.ExpectationsWereMet())
	})

	t.Run("an unknown template writes nothing", func(t *testing.T) {
		env := newTestEnv(t)
		sqlMock := env.withDB(t)
		env.users.On("GetUser", mock.Anything, "trader-1").Return(traderUser, nil)
		env.companies.On("GetCompanyByOUHandle", mock.Anything, "acme").Return(traderCompany, nil)

		_, err := env.svc.CreateAndStartConsignment(context.Background(), "trader-1", "no-such-flow")
		assert.ErrorContains(t, err, "no-such-flow")
		require.NoError(t, sqlMock.ExpectationsWereMet())
		assert.Empty(t, env.flows.reqs)
	})

	t.Run("no case flows registered writes nothing", func(t *testing.T) {
		env := newTestEnv(t)
		sqlMock := env.withDB(t)
		env.svc.flows = nil
		env.users.On("GetUser", mock.Anything, "trader-1").Return(traderUser, nil)
		env.companies.On("GetCompanyByOUHandle", mock.Anything, "acme").Return(traderCompany, nil)

		_, err := env.svc.CreateAndStartConsignment(context.Background(), "trader-1", "trade-export")
		assert.ErrorContains(t, err, "no case flows registered")
		require.NoError(t, sqlMock.ExpectationsWereMet())
	})

	t.Run("a failed write starts no flow", func(t *testing.T) {
		env := newTestEnv(t)
		sqlMock := env.withDB(t)
		env.users.On("GetUser", mock.Anything, "trader-1").Return(traderUser, nil)
		env.companies.On("GetCompanyByOUHandle", mock.Anything, "acme").Return(traderCompany, nil)
		sqlMock.ExpectBegin()
		sqlMock.ExpectExec(createCaseQuery).WillReturnError(sql.ErrConnDone)
		sqlMock.ExpectRollback()

		_, err := env.svc.CreateAndStartConsignment(context.Background(), "trader-1", "trade-export")
		assert.ErrorIs(t, err, sql.ErrConnDone)
		require.NoError(t, sqlMock.ExpectationsWereMet())
		assert.Empty(t, env.flows.reqs)
	})

	t.Run("start failure", func(t *testing.T) {
		env := newTestEnv(t)
		sqlMock := env.withDB(t)
		env.users.On("GetUser", mock.Anything, "trader-1").Return(traderUser, nil)
		env.companies.On("GetCompanyByOUHandle", mock.Anything, "acme").Return(traderCompany, nil)
		expectCreateConsignment(sqlMock, "trader-1", "acme", "co-acme")
		env.flows.err = errors.New("engine down")

		_, err := env.svc.CreateAndStartConsignment(context.Background(), "trader-1", "trade-export")
		assert.ErrorContains(t, err, "engine down")
		require.NoError(t, sqlMock.ExpectationsWereMet())
	})
}

// recordingFlows records every flow start and calls onStart with its case ID first.
type recordingFlows struct {
	caseFlowsSpy
	onStart func(caseID string)
}

func (f *recordingFlows) StartFlow(ctx context.Context, req caseflow.StartRequest) (*caseflow.Flow, error) {
	f.onStart(req.CaseID)
	return f.caseFlowsSpy.StartFlow(ctx, req)
}

// createInOneConnection runs createConsignment for c in a transaction on a pool of one
// connection, which the transaction takes, so a write on the pool instead of the
// transaction waits for it and times out.
func createInOneConnection(t *testing.T, c newConsignment, expect func(sqlmock.Sqlmock)) error {
	t.Helper()
	db, sqlMock := setupTestDB(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	expect(sqlMock)
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return createConsignment(ctx, tx, c) })
	require.NoError(t, sqlMock.ExpectationsWereMet())
	return err
}

var exportConsignment = newConsignment{ID: "C1", Flow: FlowExport, TraderID: "trader-1", TraderCompanyID: "co-1", TraderOUHandle: "acme"}

// The case, its trader party and the consignments row are written in that order, in one
// transaction, the case with the consignment's flow as its type and its trader as creator.
func TestCreateConsignmentWritesTheCaseFirst(t *testing.T) {
	err := createInOneConnection(t, exportConsignment, func(m sqlmock.Sqlmock) {
		m.ExpectBegin()
		m.ExpectExec(createCaseQuery).WithArgs("C1", "EXPORT", "trader-1").WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectExec(`INSERT INTO case_parties`).
			WithArgs("C1", partyRoleTrader, "ou", "acme", "trader-1", sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectExec(`INSERT INTO consignments`).WithArgs("C1", FlowExport, "trader-1", "co-1").WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectCommit()
	})
	require.NoError(t, err)
}

// A failed trader party write rolls back the case and writes no consignments row.
func TestCreateConsignmentRollsBackWhenThePartyFails(t *testing.T) {
	err := createInOneConnection(t, exportConsignment, func(m sqlmock.Sqlmock) {
		m.ExpectBegin()
		m.ExpectExec(createCaseQuery).WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectExec(`INSERT INTO case_parties`).WillReturnError(sql.ErrConnDone)
		m.ExpectRollback()
	})
	require.ErrorIs(t, err, sql.ErrConnDone)
}

// A failed consignments insert rolls back the case and its trader party.
func TestCreateConsignmentRollsBackWhenTheConsignmentFails(t *testing.T) {
	err := createInOneConnection(t, exportConsignment, func(m sqlmock.Sqlmock) {
		m.ExpectBegin()
		m.ExpectExec(createCaseQuery).WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectExec(`INSERT INTO case_parties`).WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectExec(`INSERT INTO consignments`).WillReturnError(sql.ErrConnDone)
		m.ExpectRollback()
	})
	require.ErrorIs(t, err, sql.ErrConnDone)
}

// An id that is already a case is refused before anything else is written, so no party
// or consignment lands on that case.
func TestCreateConsignmentRefusesAnExistingCase(t *testing.T) {
	err := createInOneConnection(t, exportConsignment, func(m sqlmock.Sqlmock) {
		m.ExpectBegin()
		m.ExpectExec(createCaseQuery).WillReturnResult(sqlmock.NewResult(0, 0))
		m.ExpectRollback()
	})
	require.ErrorIs(t, err, caseflow.ErrCaseExists)
}
