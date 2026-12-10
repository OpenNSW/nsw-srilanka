package bootstrap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/OpenNSW/core/artifact"
	"github.com/OpenNSW/core/artifact/testutil"
	"github.com/OpenNSW/core/platform/authn"
	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/catalog"
	"github.com/OpenNSW/core/taskflow/plugins"
	workflow "github.com/OpenNSW/core/workflow"
	"github.com/OpenNSW/nsw-srilanka/internal/exchangerate"
	"github.com/OpenNSW/nsw-srilanka/internal/scopes"
	taskplugins "github.com/OpenNSW/nsw-srilanka/internal/tasks/plugins"
)

// A client flow started on the agency's route gets its variables under the names released
// artifact workflows read them by.
func TestMountAgencyClientFlowVarNames(t *testing.T) {
	set, err := artifact.LoadSet(context.Background(), testutil.MemLoader{
		"notice.json":        []byte(`{"id":"notice","nodes":[{"id":"review","type":"TASK","task_template_id":"notice-review"}],"edges":[]}`),
		"notice-review.json": []byte(`{"id":"notice-review","read":{"roles":["officer"]}}`),
		"manifest_v1.json": []byte(`{"artifacts":[
			{"id":"notice","kind":"workflow","path":"notice.json"},
			{"id":"notice-review","kind":"task_template","path":"notice-review.json"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	wm := &startCapture{}
	flows := caseflow.NewService(newFlowRepo(), set)
	if err := flows.RegisterWorkflowManager(wm); err != nil {
		t.Fatal(err)
	}
	list := caseflow.ClientFlows{Enabled: true, OUHandle: "office", Workflows: []caseflow.ClientFlow{{ID: "notice", Clients: []string{"intake"}}}}
	cat := &catalog.Catalog{Clients: map[string]string{"intake": "INTAKE_CLIENT"}}
	mux := http.NewServeMux()
	pass := func(h http.Handler) http.Handler { return h }
	scoped := func(string) func(http.Handler) http.Handler { return pass }
	if err := mountAgency(mux, nil, set, flows, list, nil, cat, 1<<20, pass, scoped); err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(http.MethodPost, "/api/v1/internal/cases/C1/flows", strings.NewReader(`{"workflowId":"notice","flowId":"flow-1","input":{"hs":"0801"},"callbackToken":"tok-1"}`))
	r = r.WithContext(authn.ContextWithPrincipal(r.Context(), &authn.Principal{Kind: authn.KindClient, ClientID: "INTAKE_CLIENT"}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if len(wm.vars) != 1 {
		t.Fatalf("starts = %d, want 1", len(wm.vars))
	}
	want := map[string]any{
		"taskId":        "flow-1",
		"taskCode":      "notice",
		"consignmentId": "C1",
		"notification":  map[string]any{"hs": "0801"},
		"callbackToken": "tok-1",
	}
	// The engine's own variables, whose names start with "_", are set beside these.
	got := map[string]any{}
	for name, v := range wm.vars[0] {
		if !strings.HasPrefix(name, "_") {
			got[name] = v
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("vars = %v, want %v", got, want)
	}
}

// startCapture records the variables of each workflow start.
type startCapture struct {
	workflow.Manager
	vars []map[string]any
}

func (m *startCapture) StartWorkflow(_ context.Context, _ string, _ workflow.WorkflowDefinition, vars map[string]any) error {
	m.vars = append(m.vars, vars)
	return nil
}

// flowRepo is an in-memory caseflow.Repository.
type flowRepo struct{ flows map[string]*caseflow.Flow }

func newFlowRepo() *flowRepo { return &flowRepo{flows: map[string]*caseflow.Flow{}} }

func (r *flowRepo) EnsureCase(context.Context, string) error { return nil }

func (r *flowRepo) Record(_ context.Context, f caseflow.Flow, _ *caseflow.Owner, _ *caseflow.CaseInfo) error {
	if _, ok := r.flows[f.WorkflowID]; !ok {
		f.Status = caseflow.StatusStarting
		r.flows[f.WorkflowID] = &f
	}
	return nil
}

func (r *flowRepo) CaseAttributes(context.Context, string) (map[string]any, error) { return nil, nil }

func (r *flowRepo) MarkStarted(_ context.Context, workflowID string) error {
	if f, ok := r.flows[workflowID]; ok {
		f.Status = caseflow.StatusStarted
	}
	return nil
}

func (r *flowRepo) Get(_ context.Context, workflowID string) (*caseflow.Flow, error) {
	f, ok := r.flows[workflowID]
	if !ok {
		return nil, caseflow.ErrFlowNotFound
	}
	c := *f
	return &c, nil
}

func (r *flowRepo) ListByCase(context.Context, string) ([]caseflow.Flow, error) { return nil, nil }

func (r *flowRepo) MarkCompleted(context.Context, string) (bool, error) { return false, nil }

// mountAgency builds the client flow handler and registers the agency's routes.
func TestMountAgency(t *testing.T) {
	mux := http.NewServeMux()
	pass := func(h http.Handler) http.Handler { return h }
	scoped := func(string) func(http.Handler) http.Handler { return pass }
	if err := mountAgency(mux, nil, nil, nil, caseflow.ClientFlows{}, nil, &catalog.Catalog{}, 1<<20, pass, scoped); err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/internal/cases/C1/flows"},
		{http.MethodGet, "/api/v1/cases"},
		{http.MethodGet, "/api/v1/cases/C1"},
	} {
		if _, pattern := mux.Handler(httptest.NewRequest(route.method, route.path, nil)); pattern == "" {
			t.Errorf("%s %s is not registered", route.method, route.path)
		}
	}
}

// The exchange rate routes are mounted only when the agency enables them, and both refuse a
// caller without ConsignmentAdminWrite.
func TestMountExchangeRates(t *testing.T) {
	routes := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/admin/exchange-rates"},
		{http.MethodPut, "/api/v1/admin/exchange-rates"},
	}

	t.Run("off", func(t *testing.T) {
		mux := http.NewServeMux()
		mountExchangeRates(mux, nil, exchangerate.Config{}, nil, 1<<20, stubAuth, stubScope)
		for _, route := range routes {
			if _, pattern := mux.Handler(httptest.NewRequest(route.method, route.path, nil)); pattern != "" {
				t.Errorf("%s %s is registered as %q with exchange rates off", route.method, route.path, pattern)
			}
		}
	})

	t.Run("on", func(t *testing.T) {
		mux := http.NewServeMux()
		mountExchangeRates(mux, nil, exchangerate.Config{Enabled: true}, nil, 1<<20, stubAuth, stubScope)
		for _, route := range routes {
			r := httptest.NewRequest(route.method, route.path, strings.NewReader("{}"))
			r.Header.Set("X-Scopes", scopes.ConsignmentRead+" "+scopes.ConsignmentAdminRead)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, r)
			if rec.Code != http.StatusForbidden || rec.Header().Get(scopeRefusedHeader) != scopes.ConsignmentAdminWrite {
				t.Errorf("%s %s: status %d, refused scope %q; want 403 for %q",
					route.method, route.path, rec.Code, rec.Header().Get(scopeRefusedHeader), scopes.ConsignmentAdminWrite)
			}
		}
	})
}

// The task type that adds the exchange rates to a CusDec draft is registered only where the
// agency enables the rates, since only there are any to read.
func TestRegisterExchangeRatePlugin(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		reg := plugins.NewRegistry()
		if err := registerExchangeRatePlugin(reg, nil, exchangerate.Config{Enabled: enabled}); err != nil {
			t.Fatalf("enabled=%v: %v", enabled, err)
		}
		if _, ok := reg.Get(taskplugins.TaskTypeCusdecExchangeRates); ok != enabled {
			t.Errorf("enabled=%v: %s registered = %v", enabled, taskplugins.TaskTypeCusdecExchangeRates, ok)
		}
	}
}
