package bootstrap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	corestorage "github.com/OpenNSW/core/storage"

	"github.com/OpenNSW/core/platform/authn"
	"github.com/OpenNSW/core/platform/profile/company"
	nswstorage "github.com/OpenNSW/core/platform/storage"
	"github.com/OpenNSW/core/platform/storage/fileaccess"
	"github.com/OpenNSW/nsw-srilanka/internal/scopes"
)

// uploaderStub prepares every upload the same way.
type uploaderStub struct{}

func (uploaderStub) Upload(context.Context, string, int64, string) (*corestorage.FileMetadata, error) {
	return &corestorage.FileMetadata{Key: "k", UploadURL: "http://storage.test/put", Name: "doc", MimeType: "application/pdf", Size: 10}, nil
}

type refsStub struct{}

func (refsStub) Issue(*authn.Principal, string, ...fileaccess.Scope) (string, error) {
	return "ref", nil
}
func (refsStub) Resolve(*authn.Principal, string, fileaccess.Scope) (string, error) { return "", nil }

// stubAuth authenticates every request as an M2M client.
func stubAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := &authn.Principal{Kind: authn.KindClient, ClientID: "CDA_TO_NSW"}
		next.ServeHTTP(w, r.WithContext(authn.ContextWithPrincipal(r.Context(), p)))
	})
}

// scopeRefusedHeader names the scope stubScope refused a request for.
const scopeRefusedHeader = "X-Scope-Refused"

// stubScope admits a request whose X-Scopes header names scope: callers present
// the scopes they hold in that header. It refuses any other with 403, naming
// scope in scopeRefusedHeader.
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

// The internal upload route is open to a caller holding the machine upload
// scope, not to one holding only the scope users upload with, and is not served
// when the deployment has no uploads of its own to prepare.
func TestMountTNSW_InternalUpload(t *testing.T) {
	post := func(mux *http.ServeMux, scope string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/internal/storage", strings.NewReader(`{"filename":"a.pdf","mime_type":"application/pdf","size":10}`))
		req.Header.Set("X-Scopes", scope)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	mux := http.NewServeMux()
	mountTNSW(mux, tnswHandlers{files: nswstorage.NewFileHandler(nil, refsStub{}, nswstorage.WithMachineUploads(uploaderStub{}))}, stubAuth, stubScope)
	if got := post(mux, scopes.StorageInternalWrite); got != http.StatusOK {
		t.Errorf("with %s: status %d, want %d", scopes.StorageInternalWrite, got, http.StatusOK)
	}
	if got := post(mux, scopes.StorageWrite); got != http.StatusForbidden {
		t.Errorf("with only %s: status %d, want %d", scopes.StorageWrite, got, http.StatusForbidden)
	}
	if got := post(mux, ""); got != http.StatusForbidden {
		t.Errorf("with no scope: status %d, want %d", got, http.StatusForbidden)
	}

	// Without uploads of its own, a deployment does not serve the route.
	mux = http.NewServeMux()
	mountTNSW(mux, tnswHandlers{files: nswstorage.NewFileHandler(nil, refsStub{})}, stubAuth, stubScope)
	if got := post(mux, scopes.StorageInternalWrite); got != http.StatusNotFound {
		t.Errorf("with no uploads: status %d, want %d (not served)", got, http.StatusNotFound)
	}
}

// Starting a flow takes the flow scope, not the write scope that creating a
// consignment takes.
func TestMountTNSW_StartFlowScope(t *testing.T) {
	// refusedFor returns the scope the scope check refused the request for, or ""
	// when it admitted it.
	refusedFor := func(mux *http.ServeMux, scope string) string {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/consignments/c1/flows", strings.NewReader(`{"templateId":"t"}`))
		req.Header.Set("X-Scopes", scope)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Header().Get(scopeRefusedHeader)
	}

	mux := http.NewServeMux()
	mountTNSW(mux, tnswHandlers{files: nswstorage.NewFileHandler(nil, refsStub{})}, stubAuth, stubScope)
	if got := refusedFor(mux, scopes.ConsignmentFlowWrite); got != "" {
		t.Errorf("with %s: refused for %q, want admitted", scopes.ConsignmentFlowWrite, got)
	}
	if got := refusedFor(mux, scopes.ConsignmentWrite); got != scopes.ConsignmentFlowWrite {
		t.Errorf("with only %s: refused for %q, want %q", scopes.ConsignmentWrite, got, scopes.ConsignmentFlowWrite)
	}
}

// Creating and updating a company takes the company write scope, not the read scope the
// company lookup takes.
func TestMountTNSW_CompanyWriteScope(t *testing.T) {
	refusedFor := func(mux *http.ServeMux, method, path, scope string) string {
		req := httptest.NewRequest(method, path, strings.NewReader(`{`))
		req.Header.Set("X-Scopes", scope)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Header().Get(scopeRefusedHeader)
	}

	mux := http.NewServeMux()
	mountTNSW(mux, tnswHandlers{files: nswstorage.NewFileHandler(nil, refsStub{}), company: company.NewHandler(nil)}, stubAuth, stubScope)
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/companies"},
		{http.MethodPatch, "/api/v1/companies/c1"},
	} {
		if got := refusedFor(mux, route.method, route.path, scopes.CompanyWrite); got != "" {
			t.Errorf("%s %s with %s: refused for %q, want admitted", route.method, route.path, scopes.CompanyWrite, got)
		}
		if got := refusedFor(mux, route.method, route.path, scopes.CompanyRead); got != scopes.CompanyWrite {
			t.Errorf("%s %s with only %s: refused for %q, want %q", route.method, route.path, scopes.CompanyRead, got, scopes.CompanyWrite)
		}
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
