package bootstrap

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/OpenNSW/core/payment"
	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/caseparty"
	"github.com/OpenNSW/core/platform/payloadschema"
	"github.com/OpenNSW/core/platform/server"
	"github.com/OpenNSW/core/platform/workflowadmin"
	"github.com/OpenNSW/core/taskflow/plugins"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/OpenNSW/nsw-srilanka/cmd/server/config"
	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda"
	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda/cdn"
	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda/cusdec"
	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda/parkedtask"
	"github.com/OpenNSW/nsw-srilanka/external-integration/payment/govpay"
	slpawebhook "github.com/OpenNSW/nsw-srilanka/external-integration/slpa/webhook"
	"github.com/OpenNSW/nsw-srilanka/internal/consignment"
	"github.com/OpenNSW/nsw-srilanka/internal/scopes"
	taskplugins "github.com/OpenNSW/nsw-srilanka/internal/tasks/plugins"
	taskrenderer "github.com/OpenNSW/nsw-srilanka/internal/tasks/renderer"
	"github.com/OpenNSW/nsw-srilanka/internal/trade"
	"github.com/OpenNSW/nsw-srilanka/internal/version"
)

// App is the initialized HTTP server and its ordered shutdown hook.
type App = server.App

// ConfigureLogging installs the trace-aware slog handler as the process default.
func ConfigureLogging(cfg *config.Config) {
	server.ConfigureLogging(cfg.Server.LogLevel)
}

// clientFlowVarNames are the variable names released agency workflow artifacts
// read client flow parameters under.
var clientFlowVarNames = caseflow.VarNames{
	FlowID:        "taskId",
	WorkflowID:    "taskCode",
	CaseID:        "consignmentId",
	Input:         "notification",
	CallbackToken: "callbackToken",
}

func sriLankaScopes() server.Scopes {
	sc := server.DefaultScopes()
	sc.AdminRead = scopes.ConsignmentAdminRead
	sc.AdminWrite = scopes.ConsignmentAdminWrite
	sc.CaseRead = scopes.ConsignmentRead
	sc.StorageInternalWrite = scopes.StorageInternalWrite
	return sc
}

// Build wires the shared OpenNSW platform server with Sri Lanka's plugins,
// render projectors, consignment domain, and trade integration webhooks.
func Build(ctx context.Context, cfg *config.Config) (*App, error) {
	opts := []server.Option{
		server.WithServiceInfo("tnsw-api", version.Get()),
		server.WithScopes(sriLankaScopes()),
		server.WithPaymentGateways(map[string]payment.Factory{
			govpay.MethodID: govpay.NewGovPayGateway,
		}),
		server.WithSharedCaseAttributes(consignment.SharedCaseAttributes),
		server.WithTaskPlugins(registerSriLankaPlugins),
		server.WithUIProjectors(
			taskrenderer.NewSLPAConsolidationProjector(),
			taskrenderer.NewSLPASundryProjector(),
		),
		server.WithSearchValidators(sriLankaSearchValidators),
	}

	if cfg.Mode == config.ModeAgency {
		opts = append(opts,
			server.WithCaseRoutes(),
			server.WithClientFlowRoutes(clientFlowVarNames),
		)
	} else {
		var tnsw tnswStack
		opts = append(opts,
			server.WithCompanyRoutes(),
			server.WithPaymentRoutes(),
			server.WithCaseFlowSetup(tnsw.initConsignments(cfg)),
			server.WithRoutes(tnsw.mountRoutes(cfg)),
		)
	}

	serverCfg := cfg.Config
	serverCfg.Payment.ReferenceIssuer = cfg.EffectivePaymentReferenceIssuer()
	return server.Build(ctx, &serverCfg, opts...)
}

func sriLankaSearchValidators(deps server.PluginDeps) payloadschema.SearchValidators {
	return payloadschema.SearchValidators{
		"cha": trade.NewCHASearchValidator(deps.Company),
	}
}

func openGormOnPool(sqlDB *sql.DB) (*gorm.DB, error) {
	return gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               logger.Default.LogMode(logger.Error),
		NowFunc:              func() time.Time { return time.Now().UTC() },
		TranslateError:       true,
	})
}

func registerSriLankaPlugins(deps server.PluginDeps, reg *plugins.Registry) error {
	db, err := openGormOnPool(deps.SQLDB)
	if err != nil {
		return fmt.Errorf("open gorm for plugins: %w", err)
	}
	declarations := cusdec.NewDeclarationRepository(db)
	dispatchNotes := cdn.NewDispatchNoteRepository(db)
	if err := taskplugins.Register(reg, deps.Remote, deps.Storage, taskplugins.CustomsSubmissions{
		Declarations:  declarations,
		DispatchNotes: dispatchNotes,
		Cases:         declarations,
		Notes:         dispatchNotes,
	}); err != nil {
		return fmt.Errorf("failed to register task plugins: %w", err)
	}

	entries := []struct {
		taskType string
		plugin   plugins.TaskPlugin
	}{
		{"HSCODE_SPLIT_BUILDER", plugins.NewComputePlugin(trade.HscodeSplitBuilderFunc)},
		{taskplugins.TaskTypeCDNSplitBuilder, plugins.NewComputePlugin(taskplugins.CDNSplitBuilderFunc)},
		{taskplugins.TaskTypeSLPAContainerSplitBuilder, plugins.NewComputePlugin(taskplugins.SLPAContainerSplitBuilderFunc)},
		{taskplugins.TaskTypeSLPAConsolidationResolve, plugins.NewComputePlugin(taskplugins.SLPAConsolidationResolveFunc)},
		{taskplugins.TaskTypeCDNResultsCollector, plugins.NewComputePlugin(taskplugins.CDNResultsCollectorFunc)},
		{"CHA_PERSIST_WRITER", trade.NewCHAPersistPlugin(consignment.NewCHAWriter(db), deps.Company)},
		{taskplugins.TaskTypeSLPACaseContainers, taskplugins.NewSLPACaseContainersPlugin(deps.TaskStore)},
	}
	for _, e := range entries {
		if err := reg.Register(e.taskType, e.plugin); err != nil {
			return fmt.Errorf("failed to register %s plugin: %w", e.taskType, err)
		}
	}
	return nil
}

type tnswStack struct {
	db                *gorm.DB
	consignmentRouter *consignment.Router
}

func (s *tnswStack) initConsignments(cfg *config.Config) func(server.ServiceDeps) error {
	return func(deps server.ServiceDeps) error {
		db, err := openGormOnPool(deps.SQLDB)
		if err != nil {
			return fmt.Errorf("open gorm for consignments: %w", err)
		}
		s.db = db

		consignmentService, err := consignment.NewService(
			db,
			deps.Artifacts,
			deps.Cases,
			caseparty.NewRepository(deps.SQLDB),
			workflowadmin.NewCaseService(deps.SQLDB, deps.TaskStore, deps.Flows, deps.Artifacts),
			deps.Company,
			deps.UserProfile,
			deps.Catalog.Roles,
			cfg.Flows.Users,
		)
		if err != nil {
			return fmt.Errorf("failed to build consignment service: %w", err)
		}
		consignmentRouter, err := consignment.NewRouter(consignmentService, deps.Auditor, deps.Catalog.Roles, canStartConsignmentFlows)
		if err != nil {
			return fmt.Errorf("failed to build consignment router: %w", err)
		}
		if err := consignmentService.RegisterCaseFlows(deps.Flows); err != nil {
			return fmt.Errorf("failed to register case flows with consignment service: %w", err)
		}
		s.consignmentRouter = consignmentRouter
		return nil
	}
}

func (s *tnswStack) mountRoutes(cfg *config.Config) func(server.RouteDeps) error {
	return func(deps server.RouteDeps) error {
		cdnRepo := cdn.NewDispatchNoteRepository(s.db)
		cdnWebhookService := cdn.NewCDNWebhookService(cdnRepo, parkedtask.NewStore(s.db), deps.SystemTasks, caseFlowStarter{deps.Flows})

		cusdecRepo := cusdec.NewDeclarationRepository(s.db)
		cusdecWebhookService := cusdec.NewWebhookService(cusdecRepo, parkedtask.NewStore(s.db), deps.SystemTasks, caseFlowStarter{deps.Flows})

		slceHandler := asycuda.NewHandler(cusdecWebhookService, cdnWebhookService).
			WithAuditor(deps.Auditor, cusdecRepo, cdnRepo).
			WithCallbackRetries()

		slpaHandler, err := slpawebhook.NewHandler(
			slpawebhook.NewOrderEvents(s.db, deps.SystemTasks),
			slpawebhook.NewInvoiceEvents(s.db, deps.SystemTasks),
			cfg.Integrations.SLPAWebhook(),
		)
		if err != nil {
			return fmt.Errorf("failed to build the SLPA webhook handler: %w", err)
		}

		mountTNSW(deps.Mux, tnswHandlers{
			consignment: s.consignmentRouter,
			slce:        slceHandler,
			slpa:        slpaHandler,
		}, deps.Auth.RequireAuth, deps.Auth.RequireScope)
		return nil
	}
}

type caseFlowStarter struct{ flows *caseflow.Service }

func (c caseFlowStarter) StartFlow(ctx context.Context, caseID, templateID, workflowID string, vars map[string]any) error {
	_, err := c.flows.StartFlow(ctx, caseflow.StartRequest{CaseID: caseID, TemplateID: templateID, WorkflowID: workflowID, Vars: vars})
	return err
}
