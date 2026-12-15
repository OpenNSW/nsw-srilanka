package consignment

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	nswaudit "github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/platform/authn"
	"github.com/OpenNSW/core/platform/cases"
	"github.com/OpenNSW/core/platform/workflowadmin"
)

// mustNewRouter builds a Router with testCatalogRoles whose callers may start flows,
// failing the test immediately if construction errors.
func mustNewRouter(t *testing.T, cs *Service, auditor nswaudit.Auditor) *Router {
	t.Helper()
	r, err := NewRouter(cs, auditor, testCatalogRoles, func(context.Context) bool { return true })
	require.NoError(t, err)
	return r
}

// withAuthContextRoles is a user principal at ouHandle holding the JWT roles roles.
func withAuthContextRoles(ctx context.Context, userID, ouHandle string, roles ...string) context.Context {
	return authn.ContextWithPrincipal(ctx, &authn.Principal{
		Kind:     authn.KindUser,
		UserID:   userID,
		Email:    userID + "@example.com",
		OUHandle: ouHandle,
		Roles:    roles,
	})
}

// get calls handler for GET path, with id as its {id} path value when not empty, as ctx's
// caller (none when ctx is nil).
func get(handler http.HandlerFunc, path, id string, ctx func(context.Context) context.Context) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if id != "" {
		req.SetPathValue("id", id)
	}
	if ctx != nil {
		req = req.WithContext(ctx(req.Context()))
	}
	w := httptest.NewRecorder()
	handler(w, req)
	return w
}

// as is a caller for get: userID at ouHandle holding roles.
func as(userID, ouHandle string, roles ...string) func(context.Context) context.Context {
	return func(ctx context.Context) context.Context {
		return withAuthContextRoles(ctx, userID, ouHandle, roles...)
	}
}

func TestNewRouter_ValidatesRoles(t *testing.T) {
	tests := []struct {
		name    string
		roles   map[string]string
		wantErr bool
	}{
		{name: "both present", roles: map[string]string{"trader": "Trader", "cha": "CHA"}},
		{name: "extra roles ignored", roles: map[string]string{"trader": "Trader", "cha": "CHA", "fcau": "FCAU_TO_NSW"}},
		{name: "missing cha", roles: map[string]string{"trader": "Trader"}, wantErr: true},
		{name: "missing trader", roles: map[string]string{"cha": "CHA"}, wantErr: true},
		{name: "cha present but empty", roles: map[string]string{"trader": "Trader", "cha": ""}, wantErr: true},
		{name: "missing both", roles: map[string]string{}, wantErr: true},
		{name: "nil map", roles: nil, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewRouter(nil, nil, tc.roles, func(context.Context) bool { return true })
			if (err != nil) != tc.wantErr {
				t.Fatalf("NewRouter(...) err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestNewRouter_RequiresFlowStartCheck(t *testing.T) {
	_, err := NewRouter(nil, nil, testCatalogRoles, nil)
	require.ErrorContains(t, err, "canStartFlows is required")
}

func TestHandleGetConsignmentByID(t *testing.T) {
	t.Run("the trader reads it, and the read is audited", func(t *testing.T) {
		env := newFlowsEnv(t)
		client, capture := nswaudit.NewWithCapture()
		r := mustNewRouter(t, env.svc, client)

		w := get(r.HandleGetConsignmentByID, "/api/v1/consignments/C1", "C1", as("trader-1", "acme", "Trader"))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var got map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "C1", got["id"])
		assert.Equal(t, "EXPORT", got["flow"])
		// The dropped fields are not sent.
		for _, field := range []string{"traderId", "traderCompanyId", "chaCompanyId"} {
			assert.NotContains(t, got, field)
		}

		recs := capture.Records()
		require.Len(t, recs, 1)
		assert.Equal(t, nswaudit.ActionRead, recs[0].Action)
		assert.Equal(t, nswaudit.StatusSuccess, recs[0].Status)
		assert.Equal(t, "C1", recs[0].TargetID)
		assert.Equal(t, "acme", recs[0].Metadata["callerOuHandle"])
	})

	t.Run("the CHA reads it", func(t *testing.T) {
		env := newFlowsEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignmentByID, "/api/v1/consignments/C1", "C1", as("cha-1", "broker", "CHA"))
		assert.Equal(t, http.StatusOK, w.Code)
	})

	// A caller who does not own it is answered 404 (not 403), as for one that does not
	// exist, so the response cannot be used to probe which IDs exist; the denial is audited.
	for name, caller := range map[string]func(context.Context) context.Context{
		"another company":                     as("outsider-1", "outsider", "Trader"),
		"the trader company without the role": as("trader-1", "acme", "CHA"),
		"a caller with no OU":                 as("trader-1", "", "Trader"),
		"a caller holding neither role":       as("officer-1", "acme", "NSW Admin"),
	} {
		t.Run(name+" reads it as not found", func(t *testing.T) {
			env := newFlowsEnv(t)
			client, capture := nswaudit.NewWithCapture()
			r := mustNewRouter(t, env.svc, client)

			w := get(r.HandleGetConsignmentByID, "/api/v1/consignments/C1", "C1", caller)
			assert.Equal(t, http.StatusNotFound, w.Code)
			recs := capture.Records()
			require.Len(t, recs, 1)
			assert.Equal(t, nswaudit.ActionRead, recs[0].Action)
			assert.Equal(t, nswaudit.TargetConsignment, recs[0].TargetType)
			assert.Equal(t, nswaudit.StatusFailure, recs[0].Status)
			assert.Equal(t, "C1", recs[0].TargetID)
		})
	}

	t.Run("one that does not exist is not found", func(t *testing.T) {
		env := newFlowsEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignmentByID, "/api/v1/consignments/missing", "missing", as("trader-1", "acme", "Trader"))
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("missing id", func(t *testing.T) {
		env := newFlowsEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignmentByID, "/api/v1/consignments/", "", as("trader-1", "acme", "Trader"))
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("unauthenticated", func(t *testing.T) {
		env := newFlowsEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignmentByID, "/api/v1/consignments/C1", "C1", nil)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("read failure", func(t *testing.T) {
		env := newFlowsEnv(t)
		env.cases.err = errors.New("connection refused")
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignmentByID, "/api/v1/consignments/C1", "C1", as("trader-1", "acme", "Trader"))
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleGetConsignments(t *testing.T) {
	t.Run("lists the caller's consignments without the dropped fields", func(t *testing.T) {
		env := newFlowsEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignments, "/api/v1/consignments", "", as("trader-1", "acme", "Trader"))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var got struct {
			Items []map[string]any `json:"items"`
			Total int64            `json:"total"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		require.Len(t, got.Items, 1)
		assert.Equal(t, int64(1), got.Total)
		assert.Equal(t, "C1", got.Items[0]["id"])
		for _, field := range []string{"traderId", "traderCompanyId", "chaCompanyId", "callerRoles"} {
			assert.NotContains(t, got.Items[0], field)
		}
	})

	t.Run("passes the query filters", func(t *testing.T) {
		env := newFlowsEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignments, "/api/v1/consignments?state=IN_PROGRESS&flow=IMPORT&q=%20abc123%20", "", as("trader-1", "acme", "Trader"))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, cases.ListFilter{Query: "abc123", State: "IN_PROGRESS", Type: "IMPORT"}, env.cases.listFilter)
	})

	// The caller's token roles decide the roles they list in.
	for name, tc := range map[string]struct {
		roles []string
		want  []string
	}{
		"trader": {[]string{"Trader"}, []string{partyRoleTrader}},
		"cha":    {[]string{"CHA"}, []string{partyRoleCHA}},
		"both":   {[]string{"Trader", "CHA"}, []string{partyRoleCHA, partyRoleTrader}},
	} {
		t.Run("lists as "+name, func(t *testing.T) {
			env := newFlowsEnv(t)
			r := mustNewRouter(t, env.svc, nil)

			w := get(r.HandleGetConsignments, "/api/v1/consignments", "", as("user-1", "acme", tc.roles...))
			require.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, cases.Owner{OUHandle: "acme", Roles: tc.want}, env.cases.listOwner)
		})
	}

	// A caller with no OU owns no consignment: core lists none for them.
	t.Run("a caller with no OU gets an empty page", func(t *testing.T) {
		env := newFlowsEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignments, "/api/v1/consignments", "", as("trader-1", "", "Trader"))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[]`, string(mustField(t, w.Body.Bytes(), "items")))
	})

	t.Run("a caller holding neither role is forbidden and audited", func(t *testing.T) {
		env := newFlowsEnv(t)
		client, capture := nswaudit.NewWithCapture()
		r := mustNewRouter(t, env.svc, client)

		w := get(r.HandleGetConsignments, "/api/v1/consignments", "", as("officer-1", "officer-ou", "NSW Admin"))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Equal(t, cases.Owner{}, env.cases.listOwner, "no list was read")
		recs := capture.Records()
		require.Len(t, recs, 1)
		assert.Equal(t, nswaudit.ActionRead, recs[0].Action)
		assert.Equal(t, nswaudit.StatusFailure, recs[0].Status)
		assert.Equal(t, "role not held", recs[0].Metadata["error"])
	})

	for _, query := range []string{"state=INITIALIZED", "state=FAILED", "flow=TRANSIT", "limit=abc"} {
		t.Run("rejects "+query, func(t *testing.T) {
			env := newFlowsEnv(t)
			r := mustNewRouter(t, env.svc, nil)

			w := get(r.HandleGetConsignments, "/api/v1/consignments?"+query, "", as("trader-1", "acme", "Trader"))
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Equal(t, cases.Owner{}, env.cases.listOwner, "no list was read")
		})
	}

	t.Run("unauthenticated", func(t *testing.T) {
		env := newFlowsEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignments, "/api/v1/consignments", "", nil)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("read failure", func(t *testing.T) {
		env := newFlowsEnv(t)
		env.cases.err = errors.New("db error")
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleGetConsignments, "/api/v1/consignments", "", as("trader-1", "acme", "Trader"))
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// mustField is the raw JSON of body's top-level field.
func mustField(t *testing.T, body []byte, field string) json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &fields))
	return fields[field]
}

func TestHandleCreateConsignment(t *testing.T) {
	post := func(r *Router, caller func(context.Context) context.Context) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/consignments", nil)
		if caller != nil {
			req = req.WithContext(caller(req.Context()))
		}
		w := httptest.NewRecorder()
		r.HandleCreateConsignment(w, req)
		return w
	}

	t.Run("created, and the create is audited", func(t *testing.T) {
		env := newTestEnv(t)
		sqlMock := env.withDB(t)
		env.users.On("GetUser", mock.Anything, "trader-1").Return(traderUser, nil)
		env.companies.On("GetCompanyByOUHandle", mock.Anything, "acme").Return(traderCompany, nil)
		expectCreateConsignment(sqlMock, "trader-1", "acme", "co-acme")
		var createdID string
		env.svc.flows = &recordingFlows{onStart: func(id string) {
			createdID = id
			env.cases.add(exportCase(id, ""), map[string]string{partyRoleTrader: "acme"})
		}}
		client, capture := nswaudit.NewWithCapture()
		r := mustNewRouter(t, env.svc, client)
		r.canStartFlows = func(context.Context) bool { return false }

		w := post(r, as("trader-1", "acme", "Trader"))
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		var detail DetailDTO
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &detail))
		assert.Equal(t, createdID, detail.ID)
		// A caller who may not start flows is offered none.
		assert.Equal(t, []FlowOption{}, detail.StartableFlows)

		recs := capture.Records()
		require.Len(t, recs, 1)
		assert.Equal(t, nswaudit.EventConsignment, recs[0].EventType)
		assert.Equal(t, nswaudit.ActionCreate, recs[0].Action)
		assert.Equal(t, nswaudit.TargetConsignment, recs[0].TargetType)
		assert.Equal(t, createdID, recs[0].TargetID)
		assert.Equal(t, map[string]any{"flow": FlowExport}, recs[0].Metadata)
	})

	// A caller without the trader role (here a CHA) cannot create a consignment.
	t.Run("the trader role is required", func(t *testing.T) {
		env := newTestEnv(t)
		client, capture := nswaudit.NewWithCapture()
		r := mustNewRouter(t, env.svc, client)

		w := post(r, as("cha-1", "broker", "CHA"))
		assert.Equal(t, http.StatusForbidden, w.Code)
		env.users.AssertNotCalled(t, "GetUser", mock.Anything, mock.Anything)
		recs := capture.Records()
		require.Len(t, recs, 1)
		assert.Equal(t, nswaudit.ActionCreate, recs[0].Action)
		assert.Equal(t, nswaudit.StatusFailure, recs[0].Status)
		assert.Equal(t, "trader role not held", recs[0].Metadata["error"])
	})

	t.Run("service failure", func(t *testing.T) {
		env := newTestEnv(t)
		env.users.On("GetUser", mock.Anything, "trader-1").Return(nil, errors.New("lookup failed"))
		r := mustNewRouter(t, env.svc, nil)

		w := post(r, as("trader-1", "acme", "Trader"))
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("unauthenticated", func(t *testing.T) {
		env := newTestEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := post(r, nil)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})
}

func TestHandleAdminGetConsignmentByID(t *testing.T) {
	t.Run("any consignment, with its trader, audited as an admin read", func(t *testing.T) {
		env := newTestEnv(t)
		env.admin.detail = &workflowadmin.CaseDetail{CaseRow: workflowadmin.CaseRow{ID: "C1", Type: "EXPORT", CreatedBy: "trader-1"}}
		client, capture := nswaudit.NewWithCapture()
		r := mustNewRouter(t, env.svc, client)

		w := get(r.HandleAdminGetConsignmentByID, "/api/v1/admin/consignments/C1", "C1", as("admin-1", "nsw", "NSW Admin"))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var got map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "trader-1", got["traderId"])
		assert.Equal(t, "EXPORT", got["flow"])
		assert.NotContains(t, got, "traderCompanyId")
		assert.NotContains(t, got, "chaCompanyId")

		recs := capture.Records()
		require.Len(t, recs, 1)
		assert.Equal(t, nswaudit.ActionRead, recs[0].Action)
		assert.Equal(t, "admin", recs[0].Metadata["view"])
	})

	t.Run("not found", func(t *testing.T) {
		env := newTestEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleAdminGetConsignmentByID, "/api/v1/admin/consignments/missing", "missing", as("admin-1", "nsw", "NSW Admin"))
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("read failure", func(t *testing.T) {
		env := newTestEnv(t)
		env.admin.err = errors.New("connection refused")
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleAdminGetConsignmentByID, "/api/v1/admin/consignments/C1", "C1", as("admin-1", "nsw", "NSW Admin"))
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("missing id", func(t *testing.T) {
		env := newTestEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleAdminGetConsignmentByID, "/api/v1/admin/consignments/", "", as("admin-1", "nsw", "NSW Admin"))
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("unauthenticated", func(t *testing.T) {
		env := newTestEnv(t)
		r := mustNewRouter(t, env.svc, nil)

		w := get(r.HandleAdminGetConsignmentByID, "/api/v1/admin/consignments/C1", "C1", nil)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})
}
