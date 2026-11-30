package bootstrap

// Agency mode wiring. Build calls into this file when config.yaml sets mode: agency,
// in place of TNSW's consignment stack. See internal/agency and docs/agency.md.

import (
	"database/sql"
	"fmt"
	"net/http"

	"github.com/OpenNSW/core/artifact"
	"github.com/OpenNSW/core/platform/catalog"
	"github.com/OpenNSW/nsw-srilanka/internal/agency"
	"github.com/OpenNSW/nsw-srilanka/internal/caseflow"
	"github.com/OpenNSW/nsw-srilanka/internal/scopes"
)

// clientFlowCaseIDVar is the variable a client flow gets its case ID under. Released
// artifact workflows read the case ID by this name.
const clientFlowCaseIDVar = "consignmentId"

// mountAgency registers the agency's own routes: the route the systems flows.clients
// lists start flows on, gated by a scope only they hold, and the officer case views. Its
// admin view of a case is not here — see workflowAdmin.HandleGetCase in Build, mounted
// unconditionally for both modes, since an agency case needs no mode-specific admin code.
func mountAgency(
	mux *http.ServeMux,
	db *sql.DB,
	artifacts *artifact.Set,
	flows *caseflow.Service,
	clientFlows caseflow.ClientFlows,
	tasks agency.TaskLister,
	cat *catalog.Catalog,
	maxRequestBytes int64,
	withAuth func(http.Handler) http.Handler,
	withScope func(string) func(http.Handler) http.Handler,
) error {
	start, err := caseflow.NewClientHandler(flows, clientFlows, cat.Clients, maxRequestBytes, caseflow.WithCaseIDVar(clientFlowCaseIDVar))
	if err != nil {
		return fmt.Errorf("failed to build the client flow handler: %w", err)
	}
	mux.Handle("POST /api/v1/internal/cases/{caseId}/flows", withAuth(withScope(caseflow.ScopeFlowStart)(http.HandlerFunc(start.HandleStart))))

	// ConsignmentRead is the read scope the portal's token already carries; the
	// handler additionally requires the token role of any catalog role.
	cases := agency.NewCaseHandler(agency.NewCaseRepository(db), tasks, artifacts, cat.Roles)
	mux.Handle("GET /api/v1/cases", withAuth(withScope(scopes.ConsignmentRead)(http.HandlerFunc(cases.HandleListCases))))
	mux.Handle("GET /api/v1/cases/{id}", withAuth(withScope(scopes.ConsignmentRead)(http.HandlerFunc(cases.HandleGetCase))))
	return nil
}
