package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/OpenNSW/core/artifact"
	"github.com/OpenNSW/core/artifact/adapter/generictemplate"
	"github.com/OpenNSW/core/artifact/adapter/htmltemplate"
	"github.com/OpenNSW/core/artifact/adapter/steptemplate"
	"github.com/OpenNSW/core/artifact/loaders"
	"github.com/OpenNSW/core/authz"
	"github.com/OpenNSW/core/cors"
	"github.com/OpenNSW/core/notification"
	"github.com/OpenNSW/core/payment"
	"github.com/OpenNSW/core/platform/admindashboard"
	nswaudit "github.com/OpenNSW/core/platform/audit"
	nswauthn "github.com/OpenNSW/core/platform/authn"
	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/caseparty"
	"github.com/OpenNSW/core/platform/cases"
	"github.com/OpenNSW/core/platform/catalog"
	platformmetrics "github.com/OpenNSW/core/platform/metrics"
	"github.com/OpenNSW/core/platform/payloadschema"
	nswpayment "github.com/OpenNSW/core/platform/payment"
	"github.com/OpenNSW/core/platform/profile"
	"github.com/OpenNSW/core/platform/profile/company"
	"github.com/OpenNSW/core/platform/profile/user"
	platformrenderer "github.com/OpenNSW/core/platform/renderer"
	nswstorage "github.com/OpenNSW/core/platform/storage"
	"github.com/OpenNSW/core/platform/storage/fileaccess"
	"github.com/OpenNSW/core/platform/storage/filetoken"
	"github.com/OpenNSW/core/platform/systemlog"
	"github.com/OpenNSW/core/platform/taskauthz"
	"github.com/OpenNSW/core/platform/tasks"
	"github.com/OpenNSW/core/platform/tasks/authzgate"
	taskauthzext "github.com/OpenNSW/core/platform/tasks/extensions/authz"
	"github.com/OpenNSW/core/platform/tasks/extensions/notify"
	"github.com/OpenNSW/core/platform/tasks/systemcaller"
	"github.com/OpenNSW/core/platform/tasktypes"
	"github.com/OpenNSW/core/platform/workflowadmin"
	"github.com/OpenNSW/core/refid"
	"github.com/OpenNSW/core/remote"
	sharedaudit "github.com/OpenNSW/core/shared/audit"
	"github.com/OpenNSW/core/staticdata"
	"github.com/OpenNSW/core/taskflow/extensions"
	"github.com/OpenNSW/core/taskflow/orchestrator"
	"github.com/OpenNSW/core/taskflow/plugins"
	"github.com/OpenNSW/core/taskflow/renderer/zoneview"
	"github.com/OpenNSW/core/taskflow/store"
	gormstore "github.com/OpenNSW/core/taskflow/store/gorm"
	"github.com/OpenNSW/core/telemetry"
	"github.com/OpenNSW/core/temporal"
	"github.com/OpenNSW/core/uiprojector"
	workflow "github.com/OpenNSW/core/workflow"
	"github.com/OpenNSW/nsw-srilanka/cmd/server/config"
	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda"
	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda/cdn"
	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda/cusdec"
	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda/parkedtask"
	"github.com/OpenNSW/nsw-srilanka/external-integration/payment/govpay"
	slpawebhook "github.com/OpenNSW/nsw-srilanka/external-integration/slpa/webhook"
	"github.com/OpenNSW/nsw-srilanka/internal/adminattention"
	"github.com/OpenNSW/nsw-srilanka/internal/consignment"
	"github.com/OpenNSW/nsw-srilanka/internal/database"
	"github.com/OpenNSW/nsw-srilanka/internal/scopes"
	taskplugins "github.com/OpenNSW/nsw-srilanka/internal/tasks/plugins"
	taskrenderer "github.com/OpenNSW/nsw-srilanka/internal/tasks/renderer"
	"github.com/OpenNSW/nsw-srilanka/internal/trade"
	"github.com/OpenNSW/nsw-srilanka/internal/version"

	"go.temporal.io/sdk/client"
	"gorm.io/gorm"
)

// App contains an initialized HTTP server and cleanup hooks.
type App struct {
	Server *http.Server
	close  func() error
}

// Close releases resources initialized during bootstrap.
func (a *App) Close() error {
	if a == nil || a.close == nil {
		return nil
	}
	return a.close()
}

// healthResponse is the JSON shape returned by the health endpoint in all cases.
// UnhealthyComponents is omitted on success and populated with the names of all
// failing subsystems on failure.
type healthResponse struct {
	Status              string   `json:"status"`
	Service             string   `json:"service"`
	Version             string   `json:"version"`
	UnhealthyComponents []string `json:"unhealthy_components,omitempty"`
}

// writeJSON sets the Content-Type header, writes the status code, and encodes v as JSON.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Build initializes dependencies and returns a fully wired application server.
// The initialization flow is structured in distinct stages to ensure readability.
func Build(ctx context.Context, cfg *config.Config) (app *App, err error) { //nolint:gocyclo
	// Start export before any dependency initialization so even a failed database
	// connection is observable. Build owns failure logging and flushing; main
	// must not exit until this defer has completed.
	configureLogging(cfg, os.Stdout)
	var tel *telemetry.Provider
	defer func() {
		if err == nil {
			return
		}
		slog.Error("failed to bootstrap application", "error", err)
		if tel != nil {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			shutdownErr := tel.Shutdown(shutdownCtx)
			configureLogging(cfg, os.Stdout)
			if shutdownErr != nil {
				slog.Error("failed to shut down telemetry", "error", shutdownErr)
			}
		}
	}()
	tel, err = telemetry.Start(ctx, cfg.Otel)
	if err != nil {
		return nil, fmt.Errorf("failed to start telemetry: %w", err)
	}
	exportLogs := tel.SlogHandler()
	configureLogging(cfg, os.Stdout, exportLogs)
	if err := tel.StartRuntimeMetrics(); err != nil {
		return nil, fmt.Errorf("failed to start runtime metrics: %w", err)
	}

	slog.Info("configuration loaded successfully",
		"db_host", cfg.Database.Postgres.Host,
		"db_port", cfg.Database.Postgres.Port,
		"db_name", cfg.Database.Postgres.Name,
		"db_sslmode", cfg.Database.Postgres.SSLMode,
	)

	slog.Info("CORS configuration",
		"allowed_origins", cfg.CORS.AllowedOrigins,
		"allowed_methods", cfg.CORS.AllowedMethods,
		"allowed_headers", cfg.CORS.AllowedHeaders,
		"allow_credentials", cfg.CORS.AllowCredentials,
		"max_age", cfg.CORS.MaxAge,
	)

	slog.Info("server configuration",
		"port", cfg.Server.Port,
	)

	// -------------------------------------------------------------------
	// Stage 1: Relational Database & Connection Health Check
	// -------------------------------------------------------------------
	db, err := database.Open(ctx, cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	if err := database.HealthCheck(ctx, db); err != nil {
		_ = database.Close(db)
		return nil, fmt.Errorf("database health check failed: %w", err)
	}
	// The pool under db, for the stores that read and write with database/sql.
	sqlDB, err := db.DB()
	if err != nil {
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to get sql.DB: %w", err)
	}
	unregisterDBStats, err := tel.RegisterDBStats(sqlDB, "main")
	if err != nil {
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to register db pool metrics: %w", err)
	}
	defer func() {
		if err != nil {
			_ = unregisterDBStats()
		}
	}()

	var auditLogger *slog.Logger
	if h := auditExportHandler(cfg, exportLogs); h != nil {
		auditLogger = slog.New(h)
	}
	logAuditExportStatus(cfg, exportLogs != nil)

	// -------------------------------------------------------------------
	// Stage 2: Domain Core Repositories & Base Services
	// -------------------------------------------------------------------
	// The global catalog resolves the logical names used across configuration
	// (task-authz rule principals today) to this deployment's token roles and
	// client ids. Validated with the config and injected from here.
	globalCatalog := &cfg.Catalog

	paymentRepo := payment.NewRepository(db)
	paymentRegistry, err := payment.NewRegistry(cfg.Payment.Config, map[string]payment.Factory{
		govpay.MethodID: govpay.NewGovPayGateway,
	})
	if err != nil {
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to load payment registry: %w", err)
	}
	// Built before the payment service, which takes its references from it, and
	// passed to the task stack for REFID_GENERATOR.
	refIDs, err := initRefIDs(cfg.RefID, db)
	if err != nil {
		_ = database.Close(db)
		return nil, err
	}
	paymentService := payment.NewService(paymentRepo, paymentRegistry, nswpayment.NewRefGenerator(refIDs, cfg.Payment.EffectiveReferenceIssuer()))
	// Built before payment and storage are handed to the task stack. Workers
	// can emit events as soon as those services exist, so the auditor has to
	// be attached here rather than after the task manager starts. Telemetry
	// above already supplied the OTLP (or nil) logger.
	auditor := nswaudit.New()
	auditor.RegisterSink(nswaudit.NewLogSink(auditLogger))
	coreAuditor := nswaudit.NewCoreAdapter(auditor)
	var unwiredAudit []string
	if !attachAuditor(paymentService, coreAuditor) {
		unwiredAudit = append(unwiredAudit, "payment")
	}

	artifacts, err := initArtifacts(ctx, cfg)
	if err != nil {
		_ = database.Close(db)
		return nil, err
	}
	// A listed flow that is not a workflow could never start, and a client flow whose task
	// reads a role the catalog lacks would be owned in a role no one holds, so either stops
	// the server here.
	if err := cfg.Flows.CheckWorkflows(ctx, artifacts, globalCatalog); err != nil {
		_ = database.Close(db)
		return nil, err
	}
	stopWarm := warmArtifacts(ctx, artifacts, warmStopTimeout)
	defer func() {
		if err != nil {
			stopWarm()
		}
	}()

	companyService := company.NewService(sqlDB)
	userProfileService := user.NewService(sqlDB)

	// Outbound HTTP caller configurations. Set before storage, which in
	// proxy mode reaches the service that owns the files through it.
	remoteManager, err := newRemoteManager(tel)
	if err != nil {
		_ = database.Close(db)
		return nil, err
	}
	if err := remoteManager.SetServices(cfg.Services...); err != nil {
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to configure remote services: %w", err)
	}

	// Storage is built here rather than alongside its HTTP handler further
	// down: task plugins that attach uploaded files to an outbound call read
	// through this service, so it has to exist before the task stack (Stage 4).
	// storage.type picks a backend of this deployment's own or a proxy onto
	// the service that owns the files.
	internalUploadTypes, err := internalUploadTypesByClient(cfg.Storage, globalCatalog)
	if err != nil {
		_ = database.Close(db)
		return nil, err
	}
	storageStack, err := nswstorage.New(ctx, cfg.Storage, remoteManager, nswstorage.WithInternalUploadTypes(internalUploadTypes))
	if err != nil {
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to initialize storage: %w", err)
	}
	if !attachAuditor(storageStack.Service, coreAuditor) {
		unwiredAudit = append(unwiredAudit, "storage")
	}
	// The file tokens callers hold in place of stored file values.
	fileAccess, err := newFileAccess(cfg.Storage)
	if err != nil {
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to initialize file tokens: %w", err)
	}

	// -------------------------------------------------------------------
	// Stage 3: Temporal Orchestration Engine Client
	// -------------------------------------------------------------------
	temporalClient, err := temporal.NewClient(
		cfg.Temporal,
		temporal.WithMetricsHandler(platformmetrics.NewTemporalMetricsHandler(tel.MeterProvider())),
	)
	if err != nil {
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to create temporal client: %w", err)
	}

	// -------------------------------------------------------------------
	// Stage 4: Task V2 Sub-System Setup
	// -------------------------------------------------------------------
	// parentRunner is forward-declared so the taskv2 completion callback can
	// close over it. It is assigned below after WireParentRunner returns; the
	// closure is only invoked when a task workflow finishes, by which point
	// the assignment has already happened.
	var parentRunner workflow.TemporalManager
	// The run ID is "" (Temporal: the workflow's current run) because a parent
	// workflow only ever has one run; the step ID alone names the Activity in it.
	// CompleteActivation's error is returned as it is: the orchestrator treats
	// workflow.ErrActivationNotPending as "an earlier attempt already woke the parent".
	onTaskCompleted := func(parentWorkflowID, parentStepID string, finalVariables map[string]any) error {
		return parentRunner.CompleteActivation(context.Background(), parentWorkflowID, "", parentStepID, finalVariables)
	}

	// OGAs are sent file tokens issued to the machine client each calls back
	// as. An agency doesn't own its files: what it stores are TNSW's tokens,
	// which it sends back to TNSW as they are.
	var fileTokens tasktypes.FileTokens
	if !cfg.Storage.IsProxy() {
		fileTokens = tasktypes.FileTokens{
			ClientFor: func(serviceID string) (string, bool) {
				clientID, ok := globalCatalog.Clients[serviceID]
				return clientID, ok
			},
			// An OGA opens a file it is sent; it never submits one back.
			IssueForClient: func(clientID, value string) (string, error) {
				return fileAccess.IssueForClient(clientID, value, fileaccess.ScopeRead)
			},
			RenderConfigOf: tasks.RenderConfigs(artifacts),
		}
	}
	taskObserver, err := platformmetrics.NewWorkflowObserver(tel.MeterProvider(), "task")
	if err != nil {
		temporalClient.Close()
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to build task workflow metrics observer: %w", err)
	}
	parentObserver, err := platformmetrics.NewWorkflowObserver(tel.MeterProvider(), "workflow")
	if err != nil {
		temporalClient.Close()
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to build parent workflow metrics observer: %w", err)
	}
	// One caseflow repository serves both the flows started on cases and the case
	// attributes EXTERNAL_REVIEW sends, of which only the keys consignment lists.
	flowRepo := caseflow.NewRepository(sqlDB)
	sharedAttrs := caseflow.SharedAttributes{Repo: flowRepo, Keys: consignment.SharedCaseAttributes}
	task, stopTask, err := initTask(db, temporalClient, remoteManager, paymentService, refIDs, companyService, storageStack.Service, fileTokens, sharedAttrs, artifacts, globalCatalog, cfg, onTaskCompleted, taskObserver)
	if err != nil {
		temporalClient.Close()
		_ = database.Close(db)
		return nil, err
	}
	tm := task.Manager
	// The payment service and the webhook handlers below complete steps on their
	// own authority, so they reach the task manager as the system principal. The
	// payment service also names no command, so its completer names the step's.
	systemTasks := systemcaller.New(tm)
	paymentService.SetTaskCompleter(nswpayment.NewTaskCompleter(systemTasks))

	// -------------------------------------------------------------------
	// Stage 5: Consignment Service & Workflow Parent Runner
	// -------------------------------------------------------------------
	// Every parent workflow is a flow on a case: caseflow starts it and, as the
	// completion callback, keeps the case's state in step with its flows. In TNSW the
	// consignments start them; in an agency, the systems flows.clients lists (see
	// agency.go). An agency builds none of the consignment stack, whose constructors
	// require the trader and CHA roles an agency catalog does not map.
	agencyMode := cfg.Mode == config.ModeAgency
	flowService := caseflow.NewService(flowRepo, artifacts)
	var (
		consignmentService *consignment.Service
		consignmentRouter  *consignment.Router
	)
	if !agencyMode {
		consignmentService, err = consignment.NewService(
			db,
			artifacts,
			cases.NewService(cases.NewCaseRepository(sqlDB), task.Store, artifacts),
			caseparty.NewRepository(sqlDB),
			workflowadmin.NewCaseService(sqlDB, task.Store, flowService, artifacts),
			companyService,
			userProfileService,
			globalCatalog.Roles,
			cfg.Flows.Users,
		)
		if err != nil {
			_ = stopTask()
			temporalClient.Close()
			_ = database.Close(db)
			return nil, fmt.Errorf("failed to build consignment service: %w", err)
		}
		consignmentRouter, err = consignment.NewRouter(consignmentService, auditor, globalCatalog.Roles, canStartConsignmentFlows)
		if err != nil {
			_ = stopTask()
			temporalClient.Close()
			_ = database.Close(db)
			return nil, fmt.Errorf("failed to build consignment router: %w", err)
		}
		// A consignment is a case, its flows started through caseflow.
		if err := consignmentService.RegisterCaseFlows(flowService); err != nil {
			_ = stopTask()
			temporalClient.Close()
			_ = database.Close(db)
			return nil, fmt.Errorf("failed to register case flows with consignment service: %w", err)
		}
	}

	pr, stopParentRunner, err := wireParentRunner(temporalClient, cfg.Temporal.Namespace, tm, flowService, parentObserver)
	if err != nil {
		_ = stopTask()
		temporalClient.Close()
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to wire parent runner: %w", err)
	}
	pr.RegisterDefinitionHandler(workflowDefinitionLoader(artifacts))
	parentRunner = pr

	if err := flowService.RegisterWorkflowManager(parentRunner); err != nil {
		_ = stopParentRunner()
		_ = stopTask()
		temporalClient.Close()
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to register workflow manager with flow service: %w", err)
	}
	// The admin views and overrides of the workflows both managers run, and of any case,
	// in TNSW and in an agency alike.
	workflowAdmin := workflowadmin.NewHandler(
		workflowadmin.NewService(parentRunner, task.Runner, tm, task.Store),
		workflowadmin.NewCaseService(sqlDB, task.Store, flowService, artifacts),
		auditor,
		cfg.Server.MaxRequestBytes,
	)
	// The admin dashboard's figures and needs-attention list: an agency counts and lists the
	// tasks one of its catalog roles may read; TNSW counts its consignments and lists every task.
	var ownRoles []string
	var dashboardCounter admindashboard.Counter = consignment.NewDashboardCounter(sqlDB)
	if agencyMode {
		ownRoles = slices.Sorted(maps.Keys(globalCatalog.Roles))
		dashboardCounter = admindashboard.NewTaskCounter(sqlDB, ownRoles)
	}
	dashboard := admindashboard.NewHandler(dashboardCounter)
	attention := adminattention.NewHandler(adminattention.NewService(sqlDB, artifacts, task.Runner, agencyMode, ownRoles))

	// -------------------------------------------------------------------
	// Stage 6: Identity Provider (IDP) Authentication Manager
	// -------------------------------------------------------------------
	authnManager, err := nswauthn.NewManager(&authUserProfileAdapter{svc: userProfileService}, cfg.Authn)
	if err != nil {
		_ = stopParentRunner()
		_ = stopTask()
		temporalClient.Close()
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to create authn manager: %w", err)
	}

	if err := authnManager.Health(); err != nil {
		_ = stopParentRunner()
		_ = stopTask()
		temporalClient.Close()
		_ = authnManager.Close()
		_ = database.Close(db)
		return nil, fmt.Errorf("authn system health check failed: %w", err)
	}

	// -------------------------------------------------------------------
	// Stage 7: HTTP Route & Middleware Registration
	// -------------------------------------------------------------------

	// TNSW's trade integrations: customs, port and payment callbacks, and the
	// trader portal's company lookups. An agency serves none of them, so it builds
	// none of them either — the SLPA handler, for one, refuses to start without its
	// secret.
	var (
		slceHandler    *asycuda.Handler
		slpaHandler    *slpawebhook.Handler
		paymentHandler *payment.HTTPHandler
		companyHandler *company.Handler
	)
	if !agencyMode {
		// ASYCUDA webhook stack.
		cdnRepo := cdn.NewDispatchNoteRepository(db)
		cdnWebhookService := cdn.NewCDNWebhookService(cdnRepo, parkedtask.NewStore(db), systemTasks, caseFlowStarter{flowService})

		cusdecRepo := cusdec.NewDeclarationRepository(db)
		cusdecWebhookService := cusdec.NewWebhookService(cusdecRepo, parkedtask.NewStore(db), systemTasks, caseFlowStarter{flowService})

		slceHandler = asycuda.NewHandler(cusdecWebhookService, cdnWebhookService).
			WithAuditor(auditor, cusdecRepo, cdnRepo).
			WithCallbackRetries()

		// SLPA webhook stack. SLPA signs its calls with a shared secret rather than
		// presenting an IdP token, so this handler owns its own authentication and
		// the route below carries no bearer middleware.
		// Refused at boot rather than started without the route. SLPA reports every
		// decision on this endpoint, so a deployment that cannot mount it accepts
		// service orders it can never hear the answer to: the callback 404s, their
		// retries stop, and the consignment waits on an approval that has already
		// happened. The outbound half of this integration fails the same way when
		// its own secret is missing (see the services registry), and a missing
		// secret is a deployment fault worth stopping for either way.
		slpaHandler, err = slpawebhook.NewHandler(
			slpawebhook.NewOrderEvents(db, systemTasks),
			slpawebhook.NewInvoiceEvents(db, systemTasks),
			cfg.Integrations.SLPAWebhook(),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to build the SLPA webhook handler: %w", err)
		}

		companyHandler = company.NewHandler(companyService)
		paymentHandler = payment.NewHTTPHandler(paymentService)
	}

	staticDataHandler := staticdata.NewHandler(artifacts)
	profileHandler := profile.NewHandler(userProfileService, companyService)
	// The storage service behind this handler is built in Stage 2 — task
	// plugins that attach uploaded files to an outbound call read through the
	// service, so it has to exist before the task stack (Stage 4).
	fileHandler := newFileHandler(storageStack, fileAccess, auditor)
	// The catalog is Layer 2 of task authorization on the read path: HandleGetTask
	// decides access from the role-tied ownership of the task's consignment.
	taskFiles := taskFileBinding(cfg.Storage, fileAccess, artifacts)
	canAct := stepCanAct(artifacts, taskauthzext.NewExtension(taskCatalog(globalCatalog)))
	logRequestLimit(cfg.Server)
	taskHandler := tasks.NewHTTPHandler(tm, task.Store, task.Assembler, taskCatalog(globalCatalog), taskFiles, canAct, userDisplayNames{svc: userProfileService}, auditor, cfg.Server.MaxRequestBytes)
	// A task's template decides who may read it and whether it can be claimed.
	taskHandler.TaskTemplateOf = tasks.TaskTemplates(artifacts)
	taskHandler.RenderConfigOf = tasks.RenderConfigs(artifacts)
	// Layer 1 of task authorization, shared by the read and write routes: attach
	// the caller's identity and a lazy ownership resolver for the PRE_RESUME authz
	// extension and the read evaluator to consume. A user owns a task in every role
	// their OU holds on the task's case (case_parties): in TNSW the OUs of the
	// consignment's trader and CHA companies; in an agency, the agency's own OU.
	taskAuthzGate, err := authzgate.NewMiddleware(caseparty.NewRepository(sqlDB))
	if err != nil {
		_ = stopParentRunner()
		_ = stopTask()
		temporalClient.Close()
		_ = authnManager.Close()
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to build task authz gate: %w", err)
	}

	// withAuth wraps an individual handler with the authentication middleware.
	withAuth := authnManager.RequireAuthMiddleware()

	// authzr gates routes by the OAuth2 scopes carried on the token.
	// The extractor bridges the authn layer (internal/authn) into the generic
	// authz.Principal interface, which nswauthn.ScopePrincipal satisfies
	// structurally — so authz imports nothing from the authn layer, and
	// core/authn stays confined to internal/authn.
	authzr, err := authz.New(func(ctx context.Context) (authz.Principal, bool) {
		p, ok := nswauthn.ScopePrincipalFromContext(ctx)
		if !ok {
			return nil, false
		}
		return p, true
	})
	if err != nil {
		_ = stopParentRunner()
		_ = stopTask()
		temporalClient.Close()
		_ = authnManager.Close()
		_ = database.Close(db)
		return nil, fmt.Errorf("failed to create authz: %w", err)
	}
	// withScope returns a middleware requiring the given scope; compose after withAuth
	// so the authn context is already injected when the scope check runs.
	withScope := func(scope string) func(http.Handler) http.Handler {
		return authzr.RequireScope(scope)
	}

	mux := http.NewServeMux()

	// Health check is public and returns JSON in all cases.
	// On failure, the component field identifies which subsystem is unhealthy
	// without exposing internal error details.
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		var unhealthy []string

		if err := database.HealthCheck(r.Context(), db); err != nil {
			unhealthy = append(unhealthy, "database")
		}
		if err := authnManager.Health(); err != nil {
			unhealthy = append(unhealthy, "authn")
		}

		if len(unhealthy) > 0 {
			writeJSON(w, http.StatusServiceUnavailable, healthResponse{
				Status:              "error",
				Service:             "tnsw-api",
				Version:             version.Get(),
				UnhealthyComponents: unhealthy,
			})
			return
		}

		writeJSON(w, http.StatusOK, healthResponse{
			Status:  "ok",
			Service: "tnsw-api",
			Version: version.Get(),
		})
	})

	// API routes. Each handler is wrapped with authn (JWT validation) then a
	// scope gate. Order matters: withAuth injects the AuthContext; withScope
	// reads it. Public routes (local-dev storage) are below.
	mux.Handle("GET /api/v1/tasks/{id}", withAuth(withScope(scopes.TaskRead)(taskAuthzGate.Handler(http.HandlerFunc(taskHandler.HandleGetTask)))))
	mux.Handle("POST /api/v1/tasks/{id}/steps/{stepId}", withAuth(withScope(scopes.TaskWrite)(taskAuthzGate.Handler(http.HandlerFunc(taskHandler.HandleCompleteTaskStep)))))
	mux.Handle("PUT /api/v1/tasks/{id}/steps/{stepId}/draft", withAuth(withScope(scopes.TaskWrite)(taskAuthzGate.Handler(http.HandlerFunc(taskHandler.HandleSaveDraft)))))
	mux.Handle("POST /api/v1/callbacks/{token}", withAuth(withScope(scopes.TaskWrite)(taskAuthzGate.Handler(http.HandlerFunc(taskHandler.HandleCompleteTaskStepByToken)))))
	mux.Handle("POST /api/v1/tasks/{id}/claim", withAuth(withScope(scopes.TaskWrite)(taskAuthzGate.Handler(http.HandlerFunc(taskHandler.HandleClaimTask)))))
	mux.Handle("POST /api/v1/tasks/{id}/release", withAuth(withScope(scopes.TaskWrite)(taskAuthzGate.Handler(http.HandlerFunc(taskHandler.HandleReleaseTask)))))

	// Admin routes, gated on the admin scopes rather than the case's ownership: a small admin
	// group that can read any case or workflow's engine state, and resolve or force-park a
	// node. {id} under /workflows/ is a flow or a child workflow of one; under /task/, a TASK
	// node's own task workflow, a separate ID space on the task workflow manager (see
	// EngineNodeDTO.TaskWorkflowID). Resolving and force-parking can change workflow data or
	// force a path the interpreter never chose, so they sit behind ConsignmentAdminWrite,
	// stricter than the read.
	mux.Handle("GET /api/v1/admin/dashboard/summary", withAuth(withScope(scopes.ConsignmentAdminRead)(http.HandlerFunc(dashboard.HandleGetSummary))))
	mux.Handle("GET /api/v1/admin/dashboard/attention", withAuth(withScope(scopes.ConsignmentAdminRead)(http.HandlerFunc(attention.HandleGetAttention))))
	mux.Handle("GET /api/v1/admin/cases/{id}", withAuth(withScope(scopes.ConsignmentAdminRead)(http.HandlerFunc(workflowAdmin.HandleGetCase))))
	mux.Handle("GET /api/v1/admin/workflows/{id}/engine-status", withAuth(withScope(scopes.ConsignmentAdminRead)(http.HandlerFunc(workflowAdmin.HandleGetWorkflowEngineStatus))))
	mux.Handle("GET /api/v1/admin/task/{id}/engine-status", withAuth(withScope(scopes.ConsignmentAdminRead)(http.HandlerFunc(workflowAdmin.HandleGetTaskWorkflowEngineStatus))))
	mux.Handle("POST /api/v1/admin/workflows/{id}/steps/{stepId}/resolve", withAuth(withScope(scopes.ConsignmentAdminWrite)(http.HandlerFunc(workflowAdmin.HandleResolveAdminIntervention))))
	mux.Handle("POST /api/v1/admin/task/{id}/steps/{stepId}/resolve", withAuth(withScope(scopes.ConsignmentAdminWrite)(http.HandlerFunc(workflowAdmin.HandleResolveTaskWorkflowAdminIntervention))))
	mux.Handle("POST /api/v1/admin/workflows/{id}/steps/{stepId}/force-park", withAuth(withScope(scopes.ConsignmentAdminWrite)(http.HandlerFunc(workflowAdmin.HandleForceParkTaskNode))))
	mux.Handle("POST /api/v1/admin/task/{id}/steps/{stepId}/force-park", withAuth(withScope(scopes.ConsignmentAdminWrite)(http.HandlerFunc(workflowAdmin.HandleForceParkTaskWorkflowStep))))

	mux.Handle("GET /api/v1/static-data/{id}", withAuth(withScope(scopes.TaskRead)(http.HandlerFunc(staticDataHandler.HandleGet))))

	mux.Handle("GET /api/v1/users/me", withAuth(withScope(scopes.ProfileRead)(http.HandlerFunc(profileHandler.HandleGetProfile))))

	// Storage
	mux.Handle(nswstorage.UploadRoute, withAuth(withScope(scopes.StorageWrite)(http.HandlerFunc(fileHandler.Upload))))
	mux.Handle(nswstorage.DownloadRoute, withAuth(withScope(scopes.StorageRead)(http.HandlerFunc(fileHandler.Download))))

	// Mode-specific routes: TNSW's consignment, company, payment and webhook
	// routes, or the agency's inject and case routes. The shared routes above serve both.
	if agencyMode {
		if err := mountAgency(mux, sqlDB, artifacts, flowService, cfg.Flows.Clients, task.Store, globalCatalog, cfg.Server.MaxRequestBytes, withAuth, withScope); err != nil {
			_ = stopParentRunner()
			_ = stopTask()
			temporalClient.Close()
			_ = authnManager.Close()
			_ = database.Close(db)
			return nil, err
		}
	} else {
		mountTNSW(mux, tnswHandlers{
			consignment: consignmentRouter,
			company:     companyHandler,
			payment:     paymentHandler,
			slce:        slceHandler,
			slpa:        slpaHandler,
			files:       fileHandler,
		}, withAuth, withScope)
	}

	// When using local storage, these endpoints serve as mocks for S3, at
	// nswstorage.RoutePrefix/{key}/content.
	if localContent := storageStack.LocalContent; localContent != nil {
		localContent.RegisterRoutes(mux)
	}

	// -------------------------------------------------------------------
	// Stage 8: Server Instantiation & Close Hook
	// -------------------------------------------------------------------
	// System log reads slog.Default (process stream, and OTLP when export
	// is on from the early configureLogging). It sits inside tel.Handler so
	// the line carries the OTel span's trace id, and outside CORS so a
	// preflight is logged too. telemetry.Routes and CaptureRoute sit next to
	// the mux so both HTTP metrics and systemlog see r.Pattern even though
	// middleware between tel.Handler and the mux copies the request.
	// Authentication attaches the principal on a child request; the log reads
	// it back from authn.RequestCaller. 401/403 also emit a sparse
	// category=security line.
	for _, name := range unwiredAudit {
		slog.Warn(name + " audit is not wired: service has no WithAuditor")
	}
	handler := wrapHTTPHandler(tel, &cfg.CORS, mux)
	server := newHTTPServer(cfg.Server, handler)

	closeFn := func() error {
		var closeErrs []error

		stopWarm()
		if err := stopParentRunner(); err != nil {
			closeErrs = append(closeErrs, fmt.Errorf("failed to stop parent runner: %w", err))
		}
		if err := stopTask(); err != nil {
			closeErrs = append(closeErrs, fmt.Errorf("failed to stop taskv2: %w", err))
		}
		temporalClient.Close()
		if err := authnManager.Close(); err != nil {
			closeErrs = append(closeErrs, fmt.Errorf("failed to close authn manager: %w", err))
		}
		if err := unregisterDBStats(); err != nil {
			closeErrs = append(closeErrs, fmt.Errorf("failed to unregister db pool metrics: %w", err))
		}
		if err := database.Close(db); err != nil {
			closeErrs = append(closeErrs, fmt.Errorf("failed to close database: %w", err))
		}

		// Last, so logs emitted while the rest of the process shuts down are
		// still exported.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := tel.Shutdown(shutdownCtx); err != nil {
			closeErrs = append(closeErrs, fmt.Errorf("failed to shut down telemetry: %w", err))
		}
		cancel()

		return errors.Join(closeErrs...)
	}

	return &App{
		Server: server,
		close:  closeFn,
	}, nil
}

// logRequestLimit warns when server.maxRequestBytes is above
// config.RecommendedMaxRequestBytes: the API reads JSON request bodies up to it, and a
// task submission is held in memory at several times its size.
func logRequestLimit(cfg config.ServerConfig) {
	if cfg.RequestLimitAboveRecommended() {
		slog.Warn("server.maxRequestBytes is above the recommended limit; each task submission can take several times that much memory",
			"maxRequestBytes", cfg.MaxRequestBytes, "recommended", config.RecommendedMaxRequestBytes)
	}
}

func wrapHTTPHandler(tel *telemetry.Provider, corsCfg *cors.Config, mux *http.ServeMux) http.Handler {
	return tel.Handler(
		"tnsw-api",
		systemlog.Middleware(slog.Default())(cors.CORS(corsCfg)(telemetry.Routes(systemlog.CaptureRoute(mux)))),
		telemetry.WithSkipTracesFunc(isHealthProbe),
	)
}

func newRemoteManager(tel *telemetry.Provider) (*remote.Manager, error) {
	mp := tel.MeterProvider()
	var baseWrap func(http.RoundTripper) http.RoundTripper
	if tel != nil {
		baseWrap = tel.Transport
	}
	transportWrap, err := platformmetrics.NewRemoteTransportWrapper(mp, baseWrap)
	if err != nil {
		return nil, fmt.Errorf("failed to build remote transport metrics wrapper: %w", err)
	}
	authErrObs, err := platformmetrics.NewRemoteAuthErrorObserver(mp)
	if err != nil {
		return nil, fmt.Errorf("failed to build remote auth error observer: %w", err)
	}
	return remote.NewManager(
		remote.WithManagerTransportWrapper(transportWrap),
		remote.WithManagerAuthErrorObserver(authErrObs),
	), nil
}

func isHealthProbe(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.Path == "/health"
}

func newHTTPServer(cfg config.ServerConfig, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}
}

// parentWorkflowQueue is the Temporal task queue the macro/parent workflow
// runner polls.
const parentWorkflowQueue = "INTERPRETER_TASK_QUEUE"

// parentTaskActivator is the narrow surface wireParentRunner needs from the
// core orchestrator: when the parent graph reaches a Task node, StartTask
// spawns the corresponding task workflow. *orchestrator.TaskManager satisfies
// this directly.
type parentTaskActivator interface {
	StartTask(ctx context.Context, payload workflow.TaskPayload) (map[string]any, error)
}

// parentUpstreamService is the narrow surface wireParentRunner needs to notify
// a downstream domain when a parent workflow completes: *caseflow.Service.
type parentUpstreamService interface {
	CompletionHandler(workflowID string, finalContext map[string]any) error
}

// newAdminParkLogger builds the AdminParkHandler registered on a Temporal worker. It is the
// only place that currently reacts to a node parking for admin intervention — core's engine
// itself only records the event on the workflow's own in-memory AuditTrail, which nothing
// surfaces proactively. slog.Error here is deliberate: this should be loud and land wherever
// this service's error-level logs are already aggregated/alerted on, since today there is no
// other way to learn a node parked short of already suspecting a specific workflow ID and
// querying its engine status.
//
// scope identifies which runner registered this handler ("top-level workflow" or "task
// workflow"), since that can't be inferred from the payload itself.
func newAdminParkLogger(scope string) func(workflow.AdminParkPayload) error {
	return func(payload workflow.AdminParkPayload) error {
		// TODO: also persist this park event to a DB (keyed on workflow_id/node_id, cleared on
		// resolution) so currently-parked nodes can be queried on demand instead of only being
		// discoverable via these logs.
		slog.Error(scope+" parked for admin intervention",
			"workflow_id", payload.WorkflowID,
			"run_id", payload.RunID,
			"case_id", payload.CaseID,
			"node_id", payload.NodeID,
			"node_type", payload.NodeType,
			"task_template_id", payload.TaskTemplateID,
			"manifest_version", payload.ManifestVersion,
			"cause", payload.Cause,
		)
		return nil
	}
}

// wireParentRunner wires the core/workflow port of workflow.WireParentRunner.
// core ships no wrapper for this, so the wiring is inlined here, the only
// place that needs it.
//
// It starts the Temporal worker that runs macro/parent workflows on
// parentWorkflowQueue. When a parent workflow reaches a Task node, the
// activator's StartTask is invoked to spawn the corresponding task workflow.
// On parent-workflow completion, upstream.CompletionHandler is invoked so
// the workflow's case can advance its state.
func wireParentRunner(c client.Client, namespace string, activator parentTaskActivator, upstream parentUpstreamService, observer workflow.LifecycleObserver) (workflow.TemporalManager, func() error, error) {
	if activator == nil {
		return nil, nil, fmt.Errorf("parent task activator cannot be nil")
	}

	onActivation := func(ctx context.Context, payload workflow.TaskPayload) (map[string]any, error) {
		return activator.StartTask(ctx, payload)
	}

	onCompletion := func(_ context.Context, completion workflow.WorkflowCompletion) error {
		log.Printf("\n[Parent Workflow] Completed. Final state: %v\n", completion.FinalVariables)
		if upstream != nil {
			if err := upstream.CompletionHandler(completion.WorkflowID, completion.FinalVariables); err != nil {
				return fmt.Errorf("upstream completion handler: %w", err)
			}
		}
		return nil
	}

	runner := workflow.NewTemporalManager(c, namespace, parentWorkflowQueue, onActivation, onCompletion, workflow.WithLifecycleObserver(observer))
	runner.RegisterAdminParkHandler(newAdminParkLogger("top-level workflow"))
	if err := runner.StartWorker(); err != nil {
		return nil, nil, fmt.Errorf("failed to start parent workflow worker: %w", err)
	}

	stop := func() error {
		runner.StopWorker()
		return nil
	}

	return runner, stop, nil
}

// taskStack bundles the core-orchestrator objects bootstrap needs to expose
// handlers and to wire the parent workflow runner. It is the local counterpart
// of the old taskv2.WireResult, now built directly against core/taskflow and
// core/workflow rather than through a country-agnostic wiring wrapper (core
// exposes orchestrator.NewTaskManager directly — see the integration guide).
type taskStack struct {
	Manager   *orchestrator.TaskManager
	Runner    workflow.TemporalManager
	Store     *gormstore.TaskStore
	Assembler *zoneview.ZoneViewAssembler
}

// taskCatalog narrows the global catalog to the slice task authorization needs.
// Both Layer-2 evaluators take the same value, so the mapping lives here rather
// than at each call site.
func taskCatalog(c *catalog.Catalog) taskauthz.Catalog {
	return taskauthz.Catalog{Roles: c.Roles, Clients: c.Clients}
}

// userDisplayNames names a user by the email on their user record, the only name
// the record holds. A user without a record has no name ("").
type userDisplayNames struct{ svc user.Service }

func (n userDisplayNames) GetDisplayName(ctx context.Context, userID string) (string, error) {
	rec, err := n.svc.GetUser(ctx, userID)
	if err != nil {
		if errors.Is(err, user.ErrUserNotFound) {
			return "", nil
		}
		return "", err
	}
	return rec.Email, nil
}

// caseFlowStarter opens flows on a case for the SLC Edge webhooks, which name
// the flow themselves (a §6.5.4 or §7.6 amendment opens one per amendment).
type caseFlowStarter struct{ flows *caseflow.Service }

func (c caseFlowStarter) StartFlow(ctx context.Context, caseID, templateID, workflowID string, vars map[string]any) error {
	_, err := c.flows.StartFlow(ctx, caseflow.StartRequest{CaseID: caseID, TemplateID: templateID, WorkflowID: workflowID, Vars: vars})
	return err
}

// newFileAccess builds the file tokens this deployment issues from its storage
// settings.
func newFileAccess(cfg nswstorage.Config) (*fileaccess.Access, error) {
	keys, err := filetoken.ParseKeyset(cfg.TokenKeyset)
	if err != nil {
		return nil, fmt.Errorf("storage.tokenKeyset: %w", err)
	}
	codec, err := filetoken.NewCodec(keys, nil)
	if err != nil {
		return nil, err
	}
	return fileaccess.New(codec, cfg.TokenTTL())
}

// stepNamespace looks up the output namespace of a task's active step template,
// in the manifest version the task runs on.
func stepNamespace(artifacts *artifact.Set) tasks.NamespaceOf {
	return func(ctx context.Context, record store.TaskRecord) (string, error) {
		reg, err := artifacts.Registry(ctx, record.ManifestVersion)
		if err != nil {
			return "", err
		}
		template, err := steptemplate.Load(ctx, reg, record.ActiveTaskTemplateID)
		if err != nil {
			return "", err
		}
		return template.OutputNamespace, nil
	}
}

// contextStepNamespace returns the output namespace of a step template in the manifest
// version the task manager puts on ctx (artifact.WithManifestVersion), for the
// extensions that run while a step resumes.
func contextStepNamespace(artifacts *artifact.Set) payloadschema.NamespaceOf {
	return func(ctx context.Context, stepTemplateID string) (string, error) {
		version, ok := artifact.ManifestVersionFrom(ctx)
		if !ok {
			return "", fmt.Errorf("step template %q: no artifact manifest version on the context", stepTemplateID)
		}
		reg, err := artifacts.Registry(ctx, version)
		if err != nil {
			return "", err
		}
		template, err := steptemplate.Load(ctx, reg, stepTemplateID)
		if err != nil {
			return "", err
		}
		return template.OutputNamespace, nil
	}
}

// searchValidators returns the validators of the search services the trader portal
// offers form values from (portals/apps/trader-app/src/services/searchService.ts).
// A form naming any other service fails every submission on its step.
func searchValidators(artifacts *artifact.Set, companies company.Service) payloadschema.SearchValidators {
	return payloadschema.SearchValidators{
		"static-data": registryStaticData{artifacts: artifacts},
		"cha":         trade.NewCHASearchValidator(companies),
	}
}

// taskManagerOptions makes the task manager refuse to complete or draft a step whose
// template declares no authz extension, so a step that forgets its rule is closed to
// everyone rather than open to anyone.
func taskManagerOptions() []orchestrator.Option {
	return []orchestrator.Option{orchestrator.WithRequiredPreResumeExtensions(taskauthzext.ExtAuthz)}
}

// registerNotify installs the notification extension, sending through the
// providers the notification section sets. With none set the extension still
// runs, so steps that declare it complete, but it sends nothing.
func registerNotify(reg *extensions.Registry, cfg config.NotificationConfig, loader registryTemplateProvider) error {
	notifProviders, err := cfg.Build()
	if err != nil {
		return fmt.Errorf("notification providers: %w", err)
	}
	if len(notifProviders) == 0 {
		slog.Warn("notifications disabled: notification.providers sets no provider")
		err = notify.Register(reg, nil, loader)
	} else {
		var notifManager *notification.Manager
		if notifManager, err = notification.NewManager(notifProviders...); err != nil {
			return fmt.Errorf("notification manager: %w", err)
		}
		err = notify.Register(reg, notifManager, loader)
	}
	if err != nil {
		return fmt.Errorf("register notification extension: %w", err)
	}
	return nil
}

// stepCanAct decides whether a caller may act on a task's active step, by the
// authz rules on its step template, in the manifest version the task runs on.
// A task with no active step template has nothing to act on.
func stepCanAct(artifacts *artifact.Set, ext *taskauthzext.Extension) tasks.CanAct {
	return func(ctx context.Context, record store.TaskRecord, in taskauthz.Input) (bool, error) {
		if record.ActiveTaskTemplateID == "" {
			return false, nil
		}
		reg, err := artifacts.Registry(ctx, record.ManifestVersion)
		if err != nil {
			return false, fmt.Errorf("step template %q: %w", record.ActiveTaskTemplateID, err)
		}
		template, err := steptemplate.Load(ctx, reg, record.ActiveTaskTemplateID)
		if err != nil {
			return false, fmt.Errorf("step template %q: %w", record.ActiveTaskTemplateID, err)
		}
		return ext.MayActOnStep(ctx, &record, in, template)
	}
}

// registryTemplateProvider adapts the artifact manifests to uiprojector's
// TemplateProvider contract and the notify extension's loader. Generic templates
// (JSONForms schemas, markdown bodies, etc.) are resolved through generictemplate.Load
// in the manifest version of the task being rendered or completed, which the task
// manager puts on ctx (artifact.WithManifestVersion). A call without one is a wiring
// fault: falling back to the current version would change a form under an open task.
type registryTemplateProvider struct {
	artifacts *artifact.Set
}

func (p registryTemplateProvider) GetTemplate(ctx context.Context, id string) ([]byte, error) {
	version, ok := artifact.ManifestVersionFrom(ctx)
	if !ok {
		return nil, fmt.Errorf("template %q: no artifact manifest version on the context", id)
	}
	reg, err := p.artifacts.Registry(ctx, version)
	if err != nil {
		return nil, fmt.Errorf("template %q: %w", id, err)
	}
	raw, err := generictemplate.Load(ctx, reg, id)
	if err != nil {
		return nil, fmt.Errorf("template %q not found in manifest version %d: %w", id, version, err)
	}
	return []byte(raw), nil
}

// registryHTMLTemplates adapts the artifact manifests to the HTML document
// generator's HTMLTemplateSource. Like registryTemplateProvider, it resolves each
// html_template in the manifest version the task manager puts on ctx.
type registryHTMLTemplates struct {
	artifacts *artifact.Set
}

func (p registryHTMLTemplates) HTMLTemplate(ctx context.Context, id string) ([]byte, error) {
	version, ok := artifact.ManifestVersionFrom(ctx)
	if !ok {
		return nil, fmt.Errorf("html template %q: no artifact manifest version on the context", id)
	}
	reg, err := p.artifacts.Registry(ctx, version)
	if err != nil {
		return nil, fmt.Errorf("html template %q: %w", id, err)
	}
	return htmltemplate.Load(ctx, reg, id)
}

// registryStaticData adapts static_data artifacts to the HTML document
// generator's StaticData and to the payload schema check's SearchValidator of
// static-data search fields. Each call reads the artifact through the registry,
// so an edited artifact is seen on the next render, as everywhere else.
type registryStaticData struct {
	artifacts *artifact.Set
}

// Offers reports whether q's value is the const of a row of the static_data
// artifact q's params.id names, as q's manifest version lists it.
func (s registryStaticData) Offers(ctx context.Context, q payloadschema.SearchQuery) (bool, error) {
	id, _ := q.Params["id"].(string)
	if id == "" {
		return false, errors.New(`static data: x-search params name no "id"`)
	}
	_, found, err := s.Title(ctx, q.ManifestVersion, id, q.Value)
	return found, err
}

// Title returns the title of the row whose const is value in static_data
// artifact id, as manifest version manifestVersion lists it.
func (s registryStaticData) Title(ctx context.Context, manifestVersion int, id, value string) (string, bool, error) {
	raw, err := staticdata.LoadAt(ctx, s.artifacts, id, manifestVersion)
	if err != nil {
		return "", false, fmt.Errorf("static data %q in manifest version %d: %w", id, manifestVersion, err)
	}
	row, found, err := staticdata.Find(raw, value)
	if err != nil {
		return "", false, fmt.Errorf("static data %q in manifest version %d: %w: %w", id, manifestVersion, artifact.ErrInvalid, err)
	}
	return row.Title, found, nil
}

// initTask consolidates the task-orchestration engine registrations, remote
// configs, and wiring against core/taskflow + core/workflow. It builds and
// starts the orchestration stack on MICRO_WORKFLOW_QUEUE; the returned
// TemporalManager runs the per-task (micro) sub-workflows, while the
// parent/macro workflow runner is owned by the workflow package and wired
// separately (see Stage 5 below).
// registerTaskTypes installs the generic task types this deployment uses from
// tasktypes and core's taskflow/plugins. registerFlowPlugins installs the ones
// that need a store or source only the application has, and taskplugins the
// Sri Lankan ones.
func registerTaskTypes(reg *plugins.Registry, mgr *remote.Manager, paymentService payment.Service, fileTokens tasktypes.FileTokens, cases tasktypes.CaseAttributes) error {
	entries := []struct {
		taskType string
		plugin   plugins.TaskPlugin
	}{
		{tasktypes.TaskTypeUserInput, plugins.NewUserInputPlugin()},
		{tasktypes.TaskTypeValueWriter, tasktypes.NewValueWriterPlugin()},
		{tasktypes.TaskTypeExternalReview, tasktypes.NewExternalReviewPlugin(mgr, fileTokens, cases)},
		{tasktypes.TaskTypePayment, tasktypes.NewPaymentPlugin(paymentService)},
		{tasktypes.TaskTypeAuthAPICall, tasktypes.NewAPICallPlugin(mgr)},
	}

	for _, e := range entries {
		if err := reg.Register(e.taskType, e.plugin); err != nil {
			return fmt.Errorf("failed to register %s plugin: %w", e.taskType, err)
		}
	}
	return nil
}

// registerFlowPlugins installs the plugins this deployment adds on top of the
// task-plugin set: the synchronous transforms that shape a fan-out, the CHA
// writer, the reference ID generator, the HTML document generator, the lookup
// that lists a consignment's SLPA containers from its tasks, and the archiver
// that stores a copy of a document another service links to.
//
// A table rather than a run of near-identical registrations, as
// registerTaskTypes and taskplugins.Register do for the same reason — seven
// of them inline was most of initTask's branching, and adding an eighth meant
// editing a function that has nothing else to do with plugins.
func registerFlowPlugins(reg *plugins.Registry, db *gorm.DB, companyService company.Service, refIDs refid.Registry, htmlTemplates tasktypes.HTMLTemplateSource, files tasktypes.DocumentSaver, staticData tasktypes.StaticData, caseTasks taskplugins.CaseTasks, fetcher tasktypes.RemoteFetcher) error {
	entries := []struct {
		taskType string
		plugin   plugins.TaskPlugin
	}{
		{"HSCODE_SPLIT_BUILDER", plugins.NewComputePlugin(trade.HscodeSplitBuilderFunc)},
		{taskplugins.TaskTypeCDNSplitBuilder, plugins.NewComputePlugin(taskplugins.CDNSplitBuilderFunc)},
		{taskplugins.TaskTypeSLPAContainerSplitBuilder, plugins.NewComputePlugin(taskplugins.SLPAContainerSplitBuilderFunc)},
		{taskplugins.TaskTypeSLPAConsolidationResolve, plugins.NewComputePlugin(taskplugins.SLPAConsolidationResolveFunc)},
		{taskplugins.TaskTypeCDNResultsCollector, plugins.NewComputePlugin(taskplugins.CDNResultsCollectorFunc)},
		{"CHA_PERSIST_WRITER", trade.NewCHAPersistPlugin(consignment.NewCHAWriter(db), companyService)},
		{tasktypes.TaskTypeRefIDGenerator, tasktypes.NewRefIDGeneratorPlugin(refIDs)},
		{tasktypes.TaskTypeHTMLDocumentGenerator, tasktypes.NewHTMLDocumentGeneratorPlugin(htmlTemplates, files, staticData)},
		{taskplugins.TaskTypeSLPACaseContainers, taskplugins.NewSLPACaseContainersPlugin(caseTasks)},
		{tasktypes.TaskTypeRemoteFileArchiver, tasktypes.NewRemoteFileArchiverPlugin(fetcher, files)},
	}

	for _, e := range entries {
		if err := reg.Register(e.taskType, e.plugin); err != nil {
			return fmt.Errorf("failed to register %s plugin: %w", e.taskType, err)
		}
	}
	return nil
}

// attachAuditor calls WithAuditor when the service has it. Released payment
// and storage do not. The call sits next to construction, before the task
// stack starts workers that would race a later assignment. The caller logs a
// miss after logging is configured, so the warning reaches stdout and OTLP.
func attachAuditor(svc any, auditor sharedaudit.Auditor) bool {
	setter, ok := svc.(interface {
		WithAuditor(a sharedaudit.Auditor)
	})
	if !ok {
		return false
	}
	setter.WithAuditor(auditor)
	return true
}

func initTask(
	db *gorm.DB,
	temporalClient client.Client,
	remoteManager *remote.Manager,
	paymentService payment.Service,
	refIDs refid.Registry,
	companyService company.Service,
	storageService nswstorage.Service,
	fileTokens tasktypes.FileTokens,
	caseAttrs tasktypes.CaseAttributes,
	artifacts *artifact.Set,
	globalCatalog *catalog.Catalog,
	cfg *config.Config,
	onTaskCompleted orchestrator.TaskCompletedCallback,
	observer workflow.LifecycleObserver,
) (*taskStack, func() error, error) {
	// Instantiate flow plugins registry
	pluginsRegistry := plugins.NewRegistry()
	declarations := cusdec.NewDeclarationRepository(db)
	dispatchNotes := cdn.NewDispatchNoteRepository(db)
	if err := registerTaskTypes(pluginsRegistry, remoteManager, paymentService, fileTokens, caseAttrs); err != nil {
		return nil, nil, err
	}
	if err := taskplugins.Register(pluginsRegistry, remoteManager, storageService, taskplugins.CustomsSubmissions{
		Declarations:  declarations,
		DispatchNotes: dispatchNotes,
		Cases:         declarations,
		Notes:         dispatchNotes,
	}); err != nil {
		return nil, nil, fmt.Errorf("failed to register task plugins: %w", err)
	}
	taskStore := gormstore.New(db)

	if err := registerFlowPlugins(pluginsRegistry, db, companyService, refIDs, registryHTMLTemplates{artifacts: artifacts}, storageService, registryStaticData{artifacts: artifacts}, taskStore, remoteManager); err != nil {
		return nil, nil, err
	}

	// Construct UI projectors and the renderer/zoneview assembler
	projectors := append(uiprojector.DefaultProjectors(), platformrenderer.NewPaymentProjector(), taskrenderer.NewSLPAConsolidationProjector(), taskrenderer.NewSLPASundryProjector())
	uiAssembler, err := uiprojector.NewAssembler(registryTemplateProvider{artifacts: artifacts}, projectors)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to build ui assembler: %w", err)
	}
	taskRenderer := zoneview.NewTaskRenderer(uiAssembler)
	zoneAssembler := zoneview.NewZoneViewAssembler(taskRenderer, artifacts)

	var tm *orchestrator.TaskManager

	// Handlers for events on the per-task (micro) sub-workflows running on
	// MICRO_WORKFLOW_QUEUE. Nodes inside a task workflow activate subtasks
	// via tm.StartTaskStep, which dispatches to the matching plugin.
	microActivationHandler := func(ctx context.Context, payload workflow.TaskPayload) (map[string]any, error) {
		log.Printf("\n[Micro Workflow] Step activated: node=%s template=%s\n", payload.NodeID, payload.TaskTemplateID)
		if tm == nil {
			return nil, fmt.Errorf("task manager is not initialized (misconfiguration)")
		}
		return tm.StartTaskStep(ctx, payload)
	}

	microCompletionHandler := func(ctx context.Context, completion workflow.WorkflowCompletion) error {
		log.Printf("\n[Micro Workflow] Completed. Final state: %v\n", completion.FinalVariables)
		if tm == nil {
			return fmt.Errorf("task manager is not initialized (misconfiguration)")
		}
		return tm.HandleTaskCompletion(ctx, completion)
	}

	workflowRunner := workflow.NewTemporalManager(temporalClient, cfg.Temporal.Namespace, "MICRO_WORKFLOW_QUEUE", microActivationHandler, microCompletionHandler, workflow.WithLifecycleObserver(observer))
	logTaskPark := newAdminParkLogger("task workflow")
	workflowRunner.RegisterAdminParkHandler(func(payload workflow.AdminParkPayload) error {
		_ = logTaskPark(payload)
		if tm == nil {
			return fmt.Errorf("task manager is not initialized (misconfiguration)")
		}
		return tm.HoldTask(context.Background(), payload)
	})

	extensionsRegistry := extensions.NewRegistry()
	if err := registerNotify(extensionsRegistry, cfg.Notification, registryTemplateProvider{artifacts: artifacts}); err != nil {
		return nil, nil, err
	}
	if err := taskauthzext.Register(extensionsRegistry, taskCatalog(globalCatalog)); err != nil {
		return nil, nil, fmt.Errorf("register authz extension: %w", err)
	}
	if err := payloadschema.Register(extensionsRegistry, registryTemplateProvider{artifacts: artifacts}.GetTemplate, contextStepNamespace(artifacts), searchValidators(artifacts, companyService)); err != nil {
		return nil, nil, fmt.Errorf("register payload schema extension: %w", err)
	}
	tm = orchestrator.NewTaskManager(taskStore, artifacts, pluginsRegistry, extensionsRegistry, workflowRunner, onTaskCompleted, taskRenderer, taskManagerOptions()...)

	if err := workflowRunner.StartWorker(); err != nil {
		return nil, nil, fmt.Errorf("failed to start micro workflow worker: %w", err)
	}

	stop := func() error {
		workflowRunner.StopWorker()
		return nil
	}

	return &taskStack{
		Manager:   tm,
		Runner:    workflowRunner,
		Store:     taskStore,
		Assembler: zoneAssembler,
	}, stop, nil
}

// initArtifacts creates the artifact loader and loads every published manifest
// (manifest_v1.json, manifest_v2.json, …, or manifest.json as version 1 where there are
// none). New flows start on the highest version, or on artifacts.manifestVersion when it
// pins one.
func initArtifacts(ctx context.Context, cfg *config.Config) (*artifact.Set, error) {
	artifactLoader, err := loaders.New(ctx, cfg.ArtifactLoader)
	if err != nil {
		return nil, fmt.Errorf("failed to create artifact loader: %w", err)
	}

	opts := []artifact.SetOption{artifact.WithPinnedVersion(cfg.Artifacts.ManifestVersion)}
	if cfg.Artifacts.FileCacheBytes != 0 {
		opts = append(opts, artifact.WithFileCacheBytes(cfg.Artifacts.FileCacheBytes))
	}
	artifacts, err := artifact.LoadSet(ctx, artifactLoader, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to load artifact manifests: %w", err)
	}

	return artifacts, nil
}

// warmStopTimeout bounds how long shutdown waits for the artifact warm-up to stop. Nothing
// shut down after it depends on the warm-up, which only fills the in-memory file cache.
const warmStopTimeout = 5 * time.Second

// warmArtifacts fetches the current manifest version's artifact files into the file cache in
// the background, so startup doesn't wait on them. A lookup that comes first fetches its file
// on demand, so a slow, failed or cut-short warm-up only costs latency and is logged, not
// returned. The returned stop cancels the warm-up and waits up to stopTimeout for it to finish,
// since a loader read that ignores cancellation (the local loader's file read) could otherwise
// hold up shutdown. Calls to stop after the first return at once.
func warmArtifacts(ctx context.Context, artifacts *artifact.Set, stopTimeout time.Duration) (stop func()) {
	warmCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	version := artifacts.Current()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := artifacts.Warm(warmCtx, version); err != nil {
			slog.Warn("failed to warm the artifact file cache", "version", version, "error", err)
		}
	}()
	return sync.OnceFunc(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(stopTimeout):
			slog.Warn("artifact file cache warm-up did not stop in time; continuing without it", "version", version, "timeout", stopTimeout)
		}
	})
}
