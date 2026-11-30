package bootstrap

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/OpenNSW/core/platform/catalog"
	"github.com/OpenNSW/nsw-srilanka/internal/caseflow"
)

// Released artifact workflows read a client flow's case ID as consignmentId, so the name
// the agency wiring passes caseflow must stay this one.
func TestClientFlowCaseIDVar(t *testing.T) {
	if clientFlowCaseIDVar != "consignmentId" {
		t.Errorf("clientFlowCaseIDVar = %q, want consignmentId", clientFlowCaseIDVar)
	}
}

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
