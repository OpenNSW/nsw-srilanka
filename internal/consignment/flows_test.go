package consignment

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	nswaudit "github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/profile/company"
	"github.com/OpenNSW/core/platform/workflowadmin"
)

var (
	auxFlow = FlowOption{TemplateID: "aux_flow", Label: "Auxiliary flow"}
	chaFlow = FlowOption{TemplateID: "cha_flow", Label: "CHA flow"}
)

// userFlows are the flows newTestEnv offers: aux_flow to a trader or CHA, and cha_flow to
// a CHA only.
var userFlows = caseflow.UserFlows{Enabled: true, Workflows: []caseflow.UserFlow{
	{ID: "aux_flow", Label: "Auxiliary flow", Roles: []string{"trader", "cha"}},
	{ID: "cha_flow", Label: "CHA flow", Roles: []string{"cha"}},
}}

// newFlowsEnv is newTestEnv with consignment C1, traded by acme with broker as its CHA,
// whose trader company the company service knows.
func newFlowsEnv(t *testing.T) *testEnv {
	t.Helper()
	env := newTestEnv(t)
	env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme", partyRoleCHA: "broker"})
	env.companies.On("GetCompanyByOUHandle", mock.Anything, "acme").Return(traderCompany, nil).Maybe()
	return env
}

func TestStartConsignmentFlow(t *testing.T) {
	t.Run("the trader starts a startable flow", func(t *testing.T) {
		env := newFlowsEnv(t)

		got, err := env.svc.StartConsignmentFlow(context.Background(), "C1", "aux_flow", "acme", []string{"Trader"})
		require.NoError(t, err)
		assert.Equal(t, "aux_flow", got.TemplateID)

		require.Len(t, env.flows.reqs, 1)
		req := env.flows.reqs[0]
		assert.Equal(t, "C1", req.CaseID)
		assert.Equal(t, "aux_flow", req.TemplateID)
		assert.Empty(t, req.WorkflowID)
		// Every variable is set by the server, from the consignment: the consignment ID and
		// the trader company, as the export flow gets.
		assert.Equal(t, "C1", req.Vars["consignmentId"])
		assert.Equal(t, "co-acme", req.Vars["traderCompany"].(map[string]any)["id"])
		assert.Len(t, req.Vars, 2)
	})

	// The CHA does not own the consignment as its trader, so the trader company comes from
	// the case's trader party.
	t.Run("the CHA starts a flow with the trader's company", func(t *testing.T) {
		env := newFlowsEnv(t)

		_, err := env.svc.StartConsignmentFlow(context.Background(), "C1", "cha_flow", "broker", []string{"CHA"})
		require.NoError(t, err)
		require.Len(t, env.flows.reqs, 1)
		assert.Equal(t, "co-acme", env.flows.reqs[0].Vars["traderCompany"].(map[string]any)["id"])
		env.companies.AssertCalled(t, "GetCompanyByOUHandle", mock.Anything, "acme")
	})

	t.Run("a finished consignment takes new flows", func(t *testing.T) {
		env := newFlowsEnv(t)
		c := env.cases.cases["C1"]
		c.State = "FINISHED"
		env.cases.cases["C1"] = c

		_, err := env.svc.StartConsignmentFlow(context.Background(), "C1", "aux_flow", "acme", []string{"Trader"})
		require.NoError(t, err)
		assert.Len(t, env.flows.reqs, 1)
	})

	for name, tc := range map[string]struct {
		templateID, ouHandle string
		tokenRoles           []string
		disabled             bool
		want                 error
	}{
		"a flow that is not listed":           {"trade-export", "acme", []string{"Trader"}, false, ErrFlowNotAllowed},
		"a flow listed for another role":      {"cha_flow", "acme", []string{"Trader"}, false, ErrFlowNotAllowed},
		"any flow while the list is off":      {"aux_flow", "acme", []string{"Trader"}, true, ErrFlowNotAllowed},
		"another company":                     {"aux_flow", "other", []string{"Trader"}, false, ErrConsignmentNotFound},
		"the trader company without the role": {"aux_flow", "acme", []string{"CHA"}, false, ErrConsignmentNotFound},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			env := newFlowsEnv(t)
			env.svc.userFlows.Enabled = !tc.disabled

			_, err := env.svc.StartConsignmentFlow(context.Background(), "C1", tc.templateID, tc.ouHandle, tc.tokenRoles)
			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, env.flows.reqs)
		})
	}

	t.Run("a consignment with no trader company starts nothing", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleCHA: "broker"})

		_, err := env.svc.StartConsignmentFlow(context.Background(), "C1", "cha_flow", "broker", []string{"CHA"})
		assert.ErrorContains(t, err, "has no trader company")
		assert.Empty(t, env.flows.reqs)
	})

	t.Run("trader company lookup failure starts nothing", func(t *testing.T) {
		env := newTestEnv(t)
		env.cases.add(exportCase("C1", "Tea"), map[string]string{partyRoleTrader: "acme"})
		env.companies.On("GetCompanyByOUHandle", mock.Anything, "acme").Return(nil, company.ErrCompanyNotFound)

		_, err := env.svc.StartConsignmentFlow(context.Background(), "C1", "aux_flow", "acme", []string{"Trader"})
		assert.ErrorIs(t, err, company.ErrCompanyNotFound)
		assert.Empty(t, env.flows.reqs)
	})

	t.Run("start failure", func(t *testing.T) {
		env := newFlowsEnv(t)
		env.flows.err = errors.New("engine down")

		_, err := env.svc.StartConsignmentFlow(context.Background(), "C1", "aux_flow", "acme", []string{"Trader"})
		assert.ErrorContains(t, err, "engine down")
	})

	t.Run("no case flows registered", func(t *testing.T) {
		env := newFlowsEnv(t)
		env.svc.flows = nil

		_, err := env.svc.StartConsignmentFlow(context.Background(), "C1", "aux_flow", "acme", []string{"Trader"})
		assert.ErrorContains(t, err, "no case flows registered")
	})
}

func TestHandleStartConsignmentFlow(t *testing.T) {
	call := func(t *testing.T, env *testEnv, body, ouHandle string) *httptest.ResponseRecorder {
		t.Helper()
		r := mustNewRouter(t, env.svc, nswaudit.New())
		req := httptest.NewRequest(http.MethodPost, "/api/v1/consignments/C1/flows", strings.NewReader(body))
		req.SetPathValue("id", "C1")
		req = req.WithContext(withAuthContextRoles(req.Context(), "trader-1", ouHandle, "Trader"))
		w := httptest.NewRecorder()
		r.HandleStartConsignmentFlow(w, req)
		return w
	}

	t.Run("created", func(t *testing.T) {
		env := newFlowsEnv(t)
		w := call(t, env, `{"templateId":"aux_flow"}`, "acme")
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		var got FlowDTO
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "aux_flow", got.TemplateID)
		assert.Equal(t, string(caseflow.StatusStarted), got.Status)
	})

	t.Run("not startable", func(t *testing.T) {
		env := newFlowsEnv(t)
		w := call(t, env, `{"templateId":"trade-export"}`, "acme")
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("denied reads as not found", func(t *testing.T) {
		env := newFlowsEnv(t)
		w := call(t, env, `{"templateId":"aux_flow"}`, "someone-else")
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Empty(t, env.flows.reqs)
	})

	t.Run("start failure", func(t *testing.T) {
		env := newFlowsEnv(t)
		env.flows.err = errors.New("engine down")
		w := call(t, env, `{"templateId":"aux_flow"}`, "acme")
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("variables for the flow are refused", func(t *testing.T) {
		env := newFlowsEnv(t)
		w := call(t, env, `{"templateId":"aux_flow","inputs":{"payment":{"status":"PAID"}}}`, "acme")
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, env.flows.reqs)
	})

	// errorOf is the error message in w's body.
	errorOf := func(t *testing.T, w *httptest.ResponseRecorder) string {
		t.Helper()
		var resp struct {
			Error string `json:"error"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		return resp.Error
	}

	// The 400 is the bare message: it does not name the field.
	t.Run("unknown field", func(t *testing.T) {
		env := newFlowsEnv(t)
		w := call(t, env, `{"templateId":"aux_flow","workflowId":"x"}`, "acme")
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "invalid request body", errorOf(t, w))
		assert.Empty(t, env.flows.reqs)
	})

	t.Run("trailing data", func(t *testing.T) {
		env := newFlowsEnv(t)
		w := call(t, env, `{"templateId":"aux_flow"} {}`, "acme")
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "invalid request body", errorOf(t, w))
		assert.Empty(t, env.flows.reqs)
	})

	t.Run("body too large", func(t *testing.T) {
		env := newFlowsEnv(t)
		body := `{"templateId":"` + strings.Repeat("a", maxStartFlowRequestBytes) + `"}`
		w := call(t, env, body, "acme")
		assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
		assert.Equal(t, "request body too large", errorOf(t, w))
		assert.Empty(t, env.flows.reqs)
	})
}

// The detail offers each reader the flows listed for a role they own the consignment in,
// and none while the list is off.
func TestDetailListsStartableFlows(t *testing.T) {
	for name, tc := range map[string]struct {
		enabled bool
		want    []FlowOption
	}{
		"the trader's flows":  {true, []FlowOption{auxFlow}},
		"none while it's off": {false, []FlowOption{}},
	} {
		t.Run(name, func(t *testing.T) {
			env := newFlowsEnv(t)
			env.svc.userFlows.Enabled = tc.enabled

			got, err := env.svc.GetConsignmentByID(context.Background(), "C1", "acme", []string{"Trader"})
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.StartableFlows)
		})
	}
}

// TestConsignmentDetailListsFlowsTheCallerMayStart checks the trader's permission to start
// flows, and the admin view's informational list of trader and CHA flows.
func TestConsignmentDetailListsFlowsTheCallerMayStart(t *testing.T) {
	for _, tc := range []struct {
		name     string
		admin    bool
		canStart bool
		want     []FlowOption
	}{
		{name: "trader who may start flows", canStart: true, want: []FlowOption{auxFlow}},
		{name: "trader who may not start flows", want: []FlowOption{}},
		{name: "admin lists trader and CHA flows", admin: true, want: []FlowOption{auxFlow, chaFlow}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newFlowsEnv(t)
			env.admin.detail = &workflowadmin.CaseDetail{CaseRow: workflowadmin.CaseRow{ID: "C1"}}
			router := mustNewRouter(t, env.svc, nil)
			router.canStartFlows = func(context.Context) bool { return tc.canStart }
			path, handler := "/api/v1/consignments/C1", router.HandleGetConsignmentByID
			if tc.admin {
				path, handler = "/api/v1/admin/consignments/C1", router.HandleAdminGetConsignmentByID
			}
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.SetPathValue("id", "C1")
			req = req.WithContext(withAuthContextRoles(req.Context(), "trader-1", "acme", "Trader"))
			w := httptest.NewRecorder()
			handler(w, req)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var got DetailDTO
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			assert.Equal(t, tc.want, got.StartableFlows)
		})
	}
}
