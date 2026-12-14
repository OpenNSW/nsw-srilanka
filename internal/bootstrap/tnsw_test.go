package bootstrap

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/OpenNSW/core/platform/authn"
	"github.com/OpenNSW/nsw-srilanka/internal/scopes"
)

// stubAuth authenticates every request as an M2M client.
func stubAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := &authn.Principal{Kind: authn.KindClient, ClientID: "CDA_TO_NSW"}
		next.ServeHTTP(w, r.WithContext(authn.ContextWithPrincipal(r.Context(), p)))
	})
}

const scopeRefusedHeader = "X-Scope-Refused"

func stubScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !slices.Contains(strings.Fields(r.Header.Get("X-Scopes")), scope) {
				w.Header().Set(scopeRefusedHeader, scope)
				w.WriteHeader(http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Starting a flow takes the flow scope, not the write scope that creating a
// consignment takes.
func TestMountTNSW_StartFlowScope(t *testing.T) {
	refusedFor := func(mux *http.ServeMux, scope string) string {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/consignments/c1/flows", strings.NewReader(`{"templateId":"t"}`))
		req.Header.Set("X-Scopes", scope)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Header().Get(scopeRefusedHeader)
	}

	mux := http.NewServeMux()
	mountTNSW(mux, tnswHandlers{}, stubAuth, stubScope)
	if got := refusedFor(mux, scopes.ConsignmentFlowWrite); got != "" {
		t.Errorf("with %s: refused for %q, want admitted", scopes.ConsignmentFlowWrite, got)
	}
	if got := refusedFor(mux, scopes.ConsignmentWrite); got != scopes.ConsignmentFlowWrite {
		t.Errorf("with only %s: refused for %q, want %q", scopes.ConsignmentWrite, got, scopes.ConsignmentFlowWrite)
	}
}

func TestCanStartConsignmentFlows(t *testing.T) {
	for _, tc := range []struct {
		name      string
		principal *authn.Principal
		want      bool
	}{
		{name: "with flow write scope", principal: &authn.Principal{Kind: authn.KindUser, Scopes: []string{scopes.ConsignmentFlowWrite}}, want: true},
		{name: "with consignment write only", principal: &authn.Principal{Kind: authn.KindUser, Scopes: []string{scopes.ConsignmentWrite}}},
		{name: "unauthenticated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if tc.principal != nil {
				ctx = authn.ContextWithPrincipal(ctx, tc.principal)
			}
			if got := canStartConsignmentFlows(ctx); got != tc.want {
				t.Errorf("canStartConsignmentFlows = %t, want %t", got, tc.want)
			}
		})
	}
}
