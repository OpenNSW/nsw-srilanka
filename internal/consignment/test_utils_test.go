package consignment

import (
	"context"
	"slices"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/caseparty"
	"github.com/OpenNSW/core/platform/cases"
	"github.com/OpenNSW/core/platform/profile/user"
	"github.com/OpenNSW/core/platform/workflowadmin"
)

// testCatalogRoles satisfies validateRoles; tests unrelated to that check use it so
// NewService and NewRouter always succeed.
var testCatalogRoles = map[string]string{"trader": "Trader", "cha": "CHA"}

type MockUserService struct {
	mock.Mock
}

func (m *MockUserService) GetUser(ctx context.Context, id string) (*user.Record, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*user.Record), args.Error(1)
}

func (m *MockUserService) GetOrCreateUser(ctx context.Context, idpUserID, email, phone, ouID, ouHandle string) (string, error) {
	args := m.Called(ctx, idpUserID, email, phone, ouID, ouHandle)
	return args.String(0), args.Error(1)
}

func (m *MockUserService) UpdateUserData(ctx context.Context, id string, data []byte) error {
	return m.Called(ctx, id, data).Error(0)
}

func (m *MockUserService) Health(ctx context.Context) error {
	return m.Called(ctx).Error(0)
}

// fakeCases is the case store as core's cases.Service and caseparty.Repository read it:
// each case, the OU holding each role on it, and its tasks. It answers as core does: an
// owner owns a case in each of its roles its OU holds there, and a case it owns in none is
// cases.ErrCaseNotFound, as one that does not exist.
type fakeCases struct {
	cases   map[string]cases.Case
	parties map[string]map[string]string // case ID -> role -> OU handle
	nodes   map[string][]cases.WorkflowNode
	err     error // returned by every read when set

	// What List was last called with.
	listOwner  cases.Owner
	listFilter cases.ListFilter
	listOffset int
	listLimit  int
	// What Get was last called with.
	getOwner cases.Owner
}

func newFakeCases() *fakeCases {
	return &fakeCases{
		cases:   map[string]cases.Case{},
		parties: map[string]map[string]string{},
		nodes:   map[string][]cases.WorkflowNode{},
	}
}

// add records c with its parties (role -> OU handle).
func (f *fakeCases) add(c cases.Case, parties map[string]string) {
	f.cases[c.ID] = c
	f.parties[c.ID] = parties
}

func (f *fakeCases) List(_ context.Context, owner cases.Owner, filter cases.ListFilter, offset, limit int) ([]cases.Case, int64, error) {
	f.listOwner, f.listFilter, f.listOffset, f.listLimit = owner, filter, offset, limit
	if f.err != nil {
		return nil, 0, f.err
	}
	var rows []cases.Case
	for id, c := range f.cases {
		if len(f.ownedRoles(owner, id)) > 0 {
			rows = append(rows, c)
		}
	}
	slices.SortFunc(rows, func(a, b cases.Case) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return rows, int64(len(rows)), nil
}

func (f *fakeCases) Get(_ context.Context, owner cases.Owner, id string) (*cases.Detail, error) {
	f.getOwner = owner
	if f.err != nil {
		return nil, f.err
	}
	c, ok := f.cases[id]
	owned := f.ownedRoles(owner, id)
	if !ok || len(owned) == 0 {
		return nil, cases.ErrCaseNotFound
	}
	nodes := f.nodes[id]
	if nodes == nil {
		nodes = []cases.WorkflowNode{}
	}
	return &cases.Detail{Case: c, OwnedRoles: owned, Nodes: nodes}, nil
}

func (f *fakeCases) HolderOf(_ context.Context, caseID, role string) (*caseparty.Ref, error) {
	if f.err != nil {
		return nil, f.err
	}
	ou, ok := f.parties[caseID][role]
	if !ok {
		return nil, nil
	}
	return &caseparty.Ref{Type: caseparty.TypeOU, ID: ou}, nil
}

// ownedRoles are the roles of owner its OU holds on case id.
func (f *fakeCases) ownedRoles(owner cases.Owner, id string) []string {
	var owned []string
	for _, role := range owner.Roles {
		if ou, ok := f.parties[id][role]; ok && owner.OUHandle != "" && ou == owner.OUHandle {
			owned = append(owned, role)
		}
	}
	return owned
}

// fakeAdminCases is workflowadmin's case read: detail, or err when set, for any id.
type fakeAdminCases struct {
	detail *workflowadmin.CaseDetail
	err    error
}

func (f *fakeAdminCases) GetCaseDetail(_ context.Context, id string) (*workflowadmin.CaseDetail, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.detail == nil || f.detail.ID != id {
		return nil, workflowadmin.ErrCaseNotFound
	}
	return f.detail, nil
}

// caseFlowsSpy records every flow start and returns err when set.
type caseFlowsSpy struct {
	reqs []caseflow.StartRequest
	err  error
}

func (f *caseFlowsSpy) StartFlow(_ context.Context, req caseflow.StartRequest) (*caseflow.Flow, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return nil, f.err
	}
	return &caseflow.Flow{WorkflowID: req.WorkflowID, CaseID: req.CaseID, TemplateID: req.TemplateID, Status: caseflow.StatusStarted}, nil
}

// testEnv is a Service on fakes, with the fakes for a test to set up and inspect.
type testEnv struct {
	svc       *Service
	cases     *fakeCases
	admin     *fakeAdminCases
	flows     *caseFlowsSpy
	companies *MockCompanyService
	users     *MockUserService
}

// newTestEnv builds a Service with testCatalogRoles and userFlows on fakes, its case flows
// registered. Its db is nil: a test that creates a consignment gives it one (withDB).
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	env := &testEnv{
		cases:     newFakeCases(),
		admin:     &fakeAdminCases{},
		flows:     &caseFlowsSpy{},
		companies: new(MockCompanyService),
		users:     new(MockUserService),
	}
	svc, err := NewService(nil, newExportRegistry(), env.cases, env.cases, env.admin, env.companies, env.users, testCatalogRoles, userFlows)
	require.NoError(t, err)
	require.NoError(t, svc.RegisterCaseFlows(env.flows))
	env.svc = svc
	return env
}

// withDB gives the env's service a mocked database and returns its mock.
func (env *testEnv) withDB(t *testing.T) sqlmock.Sqlmock {
	t.Helper()
	db, sqlMock := setupTestDB(t)
	env.svc.db = db
	return sqlMock
}

// setupTestDB opens a GORM database on a mocked connection pool, and returns its mock.
func setupTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	mockDB, sqlMock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = mockDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB, DriverName: "postgres"}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	return db, sqlMock
}

// createCaseQuery matches caseflow.CreateCase's insert: the case with its type and creator.
const createCaseQuery = `INSERT INTO cases \(id, type, created_by, created_at, updated_at\)`

// expectCreateConsignment expects createConsignment's transaction for an export
// consignment of traderID at traderOU: its case, its trader party and its consignments row.
func expectCreateConsignment(sqlMock sqlmock.Sqlmock, traderID, traderOU, traderCompanyID string) {
	sqlMock.ExpectBegin()
	sqlMock.ExpectExec(createCaseQuery).WithArgs(sqlmock.AnyArg(), string(FlowExport), traderID).WillReturnResult(sqlmock.NewResult(0, 1))
	sqlMock.ExpectExec(`INSERT INTO case_parties .* ON CONFLICT \(case_id, role\) DO UPDATE`).
		WithArgs(sqlmock.AnyArg(), partyRoleTrader, caseparty.TypeOU, traderOU, traderID, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	sqlMock.ExpectExec(`INSERT INTO consignments \(id, flow, trader_id, trader_company_id, created_at, updated_at\)`).
		WithArgs(sqlmock.AnyArg(), FlowExport, traderID, traderCompanyID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	sqlMock.ExpectCommit()
}
