package bootstrap

// TNSW mode routes mounted on top of the shared core/platform/server routes.
// The mode has no default: Validate in cmd/server/config/mode.go refuses a
// config.yaml without it.

import (
	"context"
	"net/http"

	"github.com/OpenNSW/core/authz"
	"github.com/OpenNSW/core/platform/authn"

	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda"
	slpawebhook "github.com/OpenNSW/nsw-srilanka/external-integration/slpa/webhook"
	"github.com/OpenNSW/nsw-srilanka/internal/consignment"
	"github.com/OpenNSW/nsw-srilanka/internal/scopes"
)

type tnswHandlers struct {
	consignment *consignment.Router
	slce        *asycuda.Handler
	slpa        *slpawebhook.Handler
}

// mountTNSW registers TNSW's own routes: consignments and their admin view,
// and the customs and port webhooks.
func mountTNSW(
	mux *http.ServeMux,
	h tnswHandlers,
	withAuth func(http.Handler) http.Handler,
	withScope func(string) func(http.Handler) http.Handler,
) {
	mux.Handle("POST /api/v1/consignments", withAuth(withScope(scopes.ConsignmentWrite)(http.HandlerFunc(h.consignment.HandleCreateConsignment))))
	mux.Handle("GET /api/v1/consignments/{id}", withAuth(withScope(scopes.ConsignmentRead)(http.HandlerFunc(h.consignment.HandleGetConsignmentByID))))
	mux.Handle("POST /api/v1/consignments/{id}/flows", withAuth(withScope(scopes.ConsignmentFlowWrite)(http.HandlerFunc(h.consignment.HandleStartConsignmentFlow))))
	mux.Handle("GET /api/v1/consignments", withAuth(withScope(scopes.ConsignmentRead)(http.HandlerFunc(h.consignment.HandleGetConsignments))))
	mux.Handle("GET /api/v1/admin/consignments/{id}", withAuth(withScope(scopes.ConsignmentAdminRead)(http.HandlerFunc(h.consignment.HandleAdminGetConsignmentByID))))

	// SLCE Webhook Endpoint (single central route handling all ASYCUDA/SLCE events).
	mux.Handle("POST /webhooks/slce", withAuth(withScope(scopes.SLCEWebhooksWrite)(http.HandlerFunc(h.slce.HandleWebhook))))

	// SLPA Webhook Endpoint. Authenticated by the HMAC signature on the request
	// itself — see slpa.VerifySignature — so no token middleware here.
	mux.Handle("POST /webhooks/slpa", http.HandlerFunc(h.slpa.HandleWebhook))
}

// canStartConsignmentFlows checks the scope required by the flow start route.
func canStartConsignmentFlows(ctx context.Context) bool {
	p, ok := authn.ScopePrincipalFromContext(ctx)
	return ok && authz.HasScope(p, scopes.ConsignmentFlowWrite)
}
