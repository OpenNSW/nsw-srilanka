package consignment

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	nswaudit "github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/taskflow/store"
	tnswaudit "github.com/OpenNSW/nsw-srilanka/internal/audit"
	"github.com/OpenNSW/nsw-srilanka/internal/profile/company"
)

// capturedRouter is a router over svc that captures its audit records and resolves the
// caller's company with companies.
func capturedRouter(t *testing.T, svc *Service, companies company.Service) (*Router, *nswaudit.CaptureSink) {
	t.Helper()
	client, capture := nswaudit.NewWithCapture()
	return mustNewRouter(t, svc, nil, companies, client), capture
}

// onlyRecord returns the one record a request wrote.
func onlyRecord(t *testing.T, capture *nswaudit.CaptureSink) nswaudit.Record {
	t.Helper()
	recs := capture.Records()
	require.Len(t, recs, 1)
	return recs[0]
}

// assertRecord checks a consignment record's event, case and outcome: a success when
// reason is empty, else a failure with status and reason.
func assertRecord(t *testing.T, r nswaudit.Record, action nswaudit.Action, caseID string, status int, reason string) {
	t.Helper()
	assert.Equal(t, tnswaudit.EventConsignment, r.EventType)
	assert.Equal(t, tnswaudit.TargetConsignment, r.TargetType)
	assert.Equal(t, action, r.Action)
	assert.Equal(t, caseID, r.TargetID)
	assert.Equal(t, caseID, r.CaseID)
	if reason == "" {
		assert.Equal(t, nswaudit.StatusSuccess, r.Status)
		assert.NotContains(t, r.Metadata, "error")
		return
	}
	assert.Equal(t, nswaudit.StatusFailure, r.Status)
	assert.Equal(t, status, r.Metadata["status"])
	assert.Equal(t, reason, r.Metadata["error"])
}

// companyLookup sets how the caller's company resolves: found, not found or failing.
type companyLookup int

const (
	companyFound companyLookup = iota
	companyMissing
	companyFails
)

func (l companyLookup) mock(ouHandle, companyID string) *MockCompanyService {
	companies := new(MockCompanyService)
	call := companies.On("GetCompanyByOUHandle", mock.Anything, ouHandle)
	switch l {
	case companyFound:
		call.Return(&company.Record{ID: companyID, OUHandle: ouHandle}, nil)
	case companyMissing:
		call.Return(nil, company.ErrCompanyNotFound)
	case companyFails:
		call.Return(nil, errors.New("directory down"))
	}
	return companies
}

// Every request that reaches the list ends with one record, about no one consignment.
func TestConsignmentRouter_HandleGetConsignments_AuditsEveryExit(t *testing.T) {
	trader := []string{"Trader"}
	for name, tc := range map[string]struct {
		query   string
		roles   []string
		company companyLookup
		sql     func(sqlmock.Sqlmock)
		status  int
		reason  string
	}{
		"bad paging":           {query: "limit=x", roles: trader, status: http.StatusBadRequest, reason: "invalid pagination parameters"},
		"bad filter":           {query: "state=FAILED", roles: trader, status: http.StatusBadRequest, reason: errInvalidState},
		"no role":              {roles: []string{"NSW Admin"}, status: http.StatusForbidden, reason: "role not held"},
		"no company":           {roles: trader, company: companyMissing, status: http.StatusForbidden, reason: "company not found"},
		"company lookup fails": {roles: trader, company: companyFails, status: http.StatusInternalServerError, reason: "failed to resolve user company"},
		"list fails": {roles: trader, status: http.StatusInternalServerError, reason: "failed to retrieve consignments",
			sql: func(m sqlmock.Sqlmock) {
				m.ExpectQuery(`(?i)SELECT .* FROM "consignments"`).WillReturnError(errors.New("db down"))
			}},
		"listed": {roles: trader, status: http.StatusOK,
			sql: func(m sqlmock.Sqlmock) {
				m.ExpectQuery(`(?i)SELECT .* FROM "consignments"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			}},
	} {
		t.Run(name, func(t *testing.T) {
			db, sqlMock := setupTestDB(t)
			if tc.sql != nil {
				tc.sql(sqlMock)
			}
			companies := tc.company.mock("trader-ou", "company-1")
			r, capture := capturedRouter(t, mustNewService(t, db, nil, nil, companies, nil, nil), companies)

			req := httptest.NewRequest(http.MethodGet, "/api/v1/consignments?"+tc.query, nil)
			req = req.WithContext(withAuthContextRoles(req.Context(), "trader1", "trader-ou", tc.roles...))
			w := httptest.NewRecorder()
			r.HandleGetConsignments(w, req)

			require.Equal(t, tc.status, w.Code, w.Body.String())
			assertRecord(t, onlyRecord(t, capture), nswaudit.ActionRead, "", tc.status, tc.reason)
		})
	}
}

// Every request that reaches the detail ends with one record, about the consignment asked for.
func TestConsignmentRouter_HandleGetConsignmentByID_AuditsEveryExit(t *testing.T) {
	const id = "consignment-1"
	for name, tc := range map[string]struct {
		id      string
		company companyLookup
		sql     func(sqlmock.Sqlmock)
		status  int
		reason  string
	}{
		"missing ID":           {status: http.StatusBadRequest, reason: errConsignmentIDRequired},
		"no company":           {id: id, company: companyMissing, status: http.StatusForbidden, reason: "company not found"},
		"company lookup fails": {id: id, company: companyFails, status: http.StatusInternalServerError, reason: "failed to resolve user company"},
		"another company's": {id: id, status: http.StatusNotFound, reason: "consignment access denied",
			sql: func(m sqlmock.Sqlmock) { expectConsignment(m, id, "company-other", "IN_PROGRESS") }},
		"not found": {id: id, status: http.StatusNotFound, reason: "consignment not found",
			sql: func(m sqlmock.Sqlmock) {
				m.ExpectQuery(`(?i)SELECT .* FROM "consignments"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			}},
		"read fails": {id: id, status: http.StatusInternalServerError, reason: "failed to retrieve consignment",
			sql: func(m sqlmock.Sqlmock) {
				m.ExpectQuery(`(?i)SELECT .* FROM "consignments"`).WillReturnError(errors.New("db down"))
			}},
	} {
		t.Run(name, func(t *testing.T) {
			db, sqlMock := setupTestDB(t)
			if tc.sql != nil {
				tc.sql(sqlMock)
			}
			companies := tc.company.mock("trader-ou", "company-1")
			r, capture := capturedRouter(t, mustNewService(t, db, nil, nil, companies, nil, nil), companies)

			req := httptest.NewRequest(http.MethodGet, "/api/v1/consignments/"+tc.id, nil)
			req.SetPathValue("id", tc.id)
			req = req.WithContext(withAuthContextRoles(req.Context(), "trader1", "trader-ou", "Trader"))
			w := httptest.NewRecorder()
			r.HandleGetConsignmentByID(w, req)

			require.Equal(t, tc.status, w.Code, w.Body.String())
			assertRecord(t, onlyRecord(t, capture), nswaudit.ActionRead, tc.id, tc.status, tc.reason)
		})
	}
}

// Every request that reaches the flow start ends with one record, about the consignment.
func TestConsignmentRouter_HandleStartConsignmentFlow_AuditsEveryExit(t *testing.T) {
	const id = "consignment-1"
	tooLarge := `{"templateId":"` + strings.Repeat("a", maxStartFlowRequestBytes) + `"}`
	for name, tc := range map[string]struct {
		id, body  string
		company   companyLookup
		owner     string // the consignment's trader company; empty when it is not read
		startErr  error
		status    int
		reason    string
		templated bool // the record names the requested template
	}{
		"missing ID":           {body: `{"templateId":"aux_flow"}`, status: http.StatusBadRequest, reason: errConsignmentIDRequired},
		"invalid body":         {id: id, body: `{"templateId":"aux_flow","workflowId":"x"}`, status: http.StatusBadRequest, reason: "invalid request body"},
		"body too large":       {id: id, body: tooLarge, status: http.StatusRequestEntityTooLarge, reason: "request body too large"},
		"no company":           {id: id, body: `{"templateId":"aux_flow"}`, company: companyMissing, status: http.StatusForbidden, reason: "company not found", templated: true},
		"company lookup fails": {id: id, body: `{"templateId":"aux_flow"}`, company: companyFails, status: http.StatusInternalServerError, reason: "failed to resolve user company", templated: true},
		"not startable":        {id: id, body: `{"templateId":"trade-export"}`, owner: "co-trader", status: http.StatusBadRequest, reason: "flow not allowed", templated: true},
		"another company's":    {id: id, body: `{"templateId":"aux_flow"}`, owner: "co-other", status: http.StatusNotFound, reason: "consignment access denied", templated: true},
		"start fails":          {id: id, body: `{"templateId":"aux_flow"}`, owner: "co-trader", startErr: errors.New("engine down"), status: http.StatusInternalServerError, reason: "failed to start flow", templated: true},
		"started":              {id: id, body: `{"templateId":"aux_flow"}`, owner: "co-trader", status: http.StatusCreated, templated: true},
	} {
		t.Run(name, func(t *testing.T) {
			svc, sqlMock, flows := newFlowsService(t)
			flows.err = tc.startErr
			if tc.owner != "" {
				expectConsignment(sqlMock, id, tc.owner, "IN_PROGRESS")
			}
			r, capture := capturedRouter(t, svc, tc.company.mock("trader-ou", "co-trader"))

			req := httptest.NewRequest(http.MethodPost, "/api/v1/consignments/"+tc.id+"/flows", strings.NewReader(tc.body))
			req.SetPathValue("id", tc.id)
			req = req.WithContext(withAuthContextRoles(req.Context(), "trader1", "trader-ou", "Trader"))
			w := httptest.NewRecorder()
			r.HandleStartConsignmentFlow(w, req)

			require.Equal(t, tc.status, w.Code, w.Body.String())
			rec := onlyRecord(t, capture)
			assertRecord(t, rec, nswaudit.ActionUpdate, tc.id, tc.status, tc.reason)
			assert.Equal(t, "start-flow", rec.Metadata["view"])
			if tc.templated {
				assert.Contains(t, rec.Metadata, "templateId")
			} else {
				assert.NotContains(t, rec.Metadata, "templateId")
			}
		})
	}
}

// Every request that reaches the admin view ends with one record naming the caller an admin.
func TestConsignmentRouter_HandleAdminGetConsignmentByID_AuditsEveryExit(t *testing.T) {
	const id = "consignment-1"
	for name, tc := range map[string]struct {
		id     string
		sql    func(sqlmock.Sqlmock)
		status int
		reason string
	}{
		"missing ID": {status: http.StatusBadRequest, reason: errConsignmentIDRequired},
		"not found": {id: id, status: http.StatusNotFound, reason: "consignment not found",
			sql: func(m sqlmock.Sqlmock) {
				m.ExpectQuery(`(?i)SELECT .* FROM "consignments"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			}},
		"read fails": {id: id, status: http.StatusInternalServerError, reason: "failed to retrieve consignment",
			sql: func(m sqlmock.Sqlmock) {
				m.ExpectQuery(`(?i)SELECT .* FROM "consignments"`).WillReturnError(errors.New("db down"))
			}},
		"read": {id: id, status: http.StatusOK,
			sql: func(m sqlmock.Sqlmock) { expectConsignment(m, id, "co-trader", "IN_PROGRESS") }},
	} {
		t.Run(name, func(t *testing.T) {
			svc, sqlMock, _ := newFlowsService(t)
			tasks := new(MockTaskStore)
			tasks.On("GetTasks", mock.Anything, store.TaskFilter{CaseID: id}).Return(nil).Maybe()
			svc.taskStore = tasks
			if tc.sql != nil {
				tc.sql(sqlMock)
			}
			r, capture := capturedRouter(t, svc, new(MockCompanyService))

			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/consignments/"+tc.id, nil)
			req.SetPathValue("id", tc.id)
			req = req.WithContext(withAuthContextRoles(req.Context(), "ops1", "ops-ou", "NSW Admin"))
			w := httptest.NewRecorder()
			r.HandleAdminGetConsignmentByID(w, req)

			require.Equal(t, tc.status, w.Code, w.Body.String())
			rec := onlyRecord(t, capture)
			assertRecord(t, rec, nswaudit.ActionRead, tc.id, tc.status, tc.reason)
			assert.Equal(t, nswaudit.ActorAdmin, rec.ActorType)
			assert.Equal(t, "ops1", rec.ActorID)
			assert.Equal(t, "admin", rec.Metadata["view"])
		})
	}
}

// A refused or failed create is recorded about no consignment.
func TestConsignmentRouter_HandleCreateConsignment_AuditsFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		roles  []string
		status int
		reason string
	}{
		"no trader role": {roles: []string{"CHA"}, status: http.StatusForbidden, reason: "trader role not held"},
		"create fails":   {roles: []string{"Trader"}, status: http.StatusInternalServerError, reason: "failed to create and start consignment"},
	} {
		t.Run(name, func(t *testing.T) {
			users := new(MockUserService)
			users.On("GetUser", mock.Anything, "trader1").Return(nil, errors.New("lookup failed")).Maybe()
			r, capture := capturedRouter(t, mustNewService(t, nil, nil, nil, nil, users, nil), nil)

			req := httptest.NewRequest(http.MethodPost, "/api/v1/consignments", nil)
			req = req.WithContext(withAuthContextRoles(req.Context(), "trader1", "", tc.roles...))
			w := httptest.NewRecorder()
			r.HandleCreateConsignment(w, req)

			require.Equal(t, tc.status, w.Code, w.Body.String())
			assertRecord(t, onlyRecord(t, capture), nswaudit.ActionCreate, "", tc.status, tc.reason)
		})
	}
}

// A 401 is left to the security log: no audit record.
func TestConsignmentRouter_UnauthenticatedWritesNoRecord(t *testing.T) {
	r, capture := capturedRouter(t, mustNewService(t, nil, nil, nil, nil, nil, nil), nil)
	for name, handle := range map[string]http.HandlerFunc{
		"create": r.HandleCreateConsignment,
		"list":   r.HandleGetConsignments,
		"detail": r.HandleGetConsignmentByID,
		"start":  r.HandleStartConsignmentFlow,
		"admin":  r.HandleAdminGetConsignmentByID,
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			handle(w, httptest.NewRequest(http.MethodGet, "/", nil))
			assert.Equal(t, http.StatusUnauthorized, w.Code)
		})
	}
	assert.Empty(t, capture.Records())
}
