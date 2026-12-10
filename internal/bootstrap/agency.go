package bootstrap

// Agency mode wiring. Build calls into this file when config.yaml sets mode: agency,
// in place of TNSW's consignment stack. See core/platform/cases and docs/agency.md.

import (
	"database/sql"
	"fmt"
	"net/http"

	"github.com/OpenNSW/core/artifact"
	"github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/cases"
	"github.com/OpenNSW/core/platform/catalog"
	"github.com/OpenNSW/core/taskflow/plugins"
	"github.com/OpenNSW/nsw-srilanka/internal/exchangerate"
	"github.com/OpenNSW/nsw-srilanka/internal/scopes"
	taskplugins "github.com/OpenNSW/nsw-srilanka/internal/tasks/plugins"
)

// clientFlowVarNames are the names a client flow's variables start under: the names
// released artifact workflows read them by.
var clientFlowVarNames = caseflow.VarNames{
	// The flowId a TNSW EXTERNAL_REVIEW step sends: "<taskId>-<workflowId>", not the bare
	// TNSW task ID, despite the name.
	FlowID:        "taskId",
	WorkflowID:    "taskCode",
	CaseID:        "consignmentId",
	Input:         "notification",
	CallbackToken: "callbackToken",
}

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
	tasks cases.TaskLister,
	cat *catalog.Catalog,
	maxRequestBytes int64,
	withAuth func(http.Handler) http.Handler,
	withScope func(string) func(http.Handler) http.Handler,
) error {
	start, err := caseflow.NewClientHandler(flows, clientFlows, cat.Clients, maxRequestBytes, caseflow.WithVarNames(clientFlowVarNames))
	if err != nil {
		return fmt.Errorf("failed to build the client flow handler: %w", err)
	}
	mux.Handle("POST /api/v1/internal/cases/{caseId}/flows", withAuth(withScope(scopes.WorkflowInject)(http.HandlerFunc(start.HandleStart))))

	// ConsignmentRead is the read scope the portal's token already carries; the
	// handler additionally requires the token role of any catalog role.
	caseViews := cases.NewCaseHandler(cases.NewService(cases.NewCaseRepository(db), tasks, artifacts), cat.Roles)
	mux.Handle("GET /api/v1/cases", withAuth(withScope(scopes.ConsignmentRead)(http.HandlerFunc(caseViews.HandleListCases))))
	mux.Handle("GET /api/v1/cases/{id}", withAuth(withScope(scopes.ConsignmentRead)(http.HandlerFunc(caseViews.HandleGetCase))))
	return nil
}

// mountExchangeRates registers the admin routes that list the Customs exchange rates and replace
// them with a week's new ones, when cfg enables them; SLTB's does. Both sit behind
// ConsignmentAdminWrite, the scope the agency's admins already hold: replacing the rates changes
// every CusDec drafted after it, and only those admins use the list.
func mountExchangeRates(
	mux *http.ServeMux,
	db *sql.DB,
	cfg exchangerate.Config,
	auditor audit.Auditor,
	maxRequestBytes int64,
	withAuth func(http.Handler) http.Handler,
	withScope func(string) func(http.Handler) http.Handler,
) {
	if !cfg.Enabled {
		return
	}
	rates := exchangerate.NewHandler(exchangerate.NewService(db, cfg.MaxChangePercent), auditor, maxRequestBytes)
	mux.Handle(exchangerate.ListRoute, withAuth(withScope(scopes.ConsignmentAdminWrite)(http.HandlerFunc(rates.HandleList))))
	mux.Handle(exchangerate.UpdateRoute, withAuth(withScope(scopes.ConsignmentAdminWrite)(http.HandlerFunc(rates.HandleUpdate))))
}

// registerExchangeRatePlugin registers the task type that adds the Customs exchange rates to a
// CusDec draft, when cfg enables the rates; SLTB's does. Elsewhere there are no rates to read, so
// a template naming the type parks, as one naming any unregistered type does.
func registerExchangeRatePlugin(reg *plugins.Registry, db *sql.DB, cfg exchangerate.Config) error {
	if !cfg.Enabled {
		return nil
	}
	plugin := taskplugins.NewCusdecExchangeRatesPlugin(exchangerate.NewService(db, cfg.MaxChangePercent))
	if err := reg.Register(taskplugins.TaskTypeCusdecExchangeRates, plugin); err != nil {
		return fmt.Errorf("failed to register %s plugin: %w", taskplugins.TaskTypeCusdecExchangeRates, err)
	}
	return nil
}
