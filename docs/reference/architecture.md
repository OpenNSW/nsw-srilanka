# Architecture

One Go backend runs artifact-defined workflows for TNSW and its agencies. This page explains what TNSW does, which processes it runs, how its code is laid out, and how requests, workflows, tasks, files, payments, logs and metrics move through it. The one thing to know: the Go server is a thin composition of OpenNSW core modules, and almost all business behaviour lives in the workflow, task and form artifacts it loads at run time from one-trade-artifacts.

## What TNSW does and for whom

TNSW, the Trade National Single Window, is where an exporter, or the customs house agent (CHA) acting for them, files what an export consignment needs. A trader signs in to the trader portal and creates a consignment. Every consignment is an export: `POST /api/v1/consignments` creates an `EXPORT` consignment and starts the `trade-export` workflow. The trader picks a CHA company, and the CHA selects the goods' HS codes, which decide the agency, Customs and SLPA workflows the consignment runs. The trader or the CHA then fills in the applications those workflows ask for, uploads documents and pays fees.

Government agencies review the applications. TNSW's artifacts send reviews to five agencies, CDA, EFC, FCAU, NPQS and SLTB, each running its own instance of the same backend in agency mode: TNSW starts a review flow there, an officer works it in the agency's officer portal, and the decision comes back to TNSW. Their outputs include FCAU health certificates, NPQS phytosanitary certificates, CDA export coconut certificates, SLTB blend sheet approvals and the EFC's approval of the boat note. TNSW itself exchanges data with Sri Lanka Customs, SLPA, GovPay+ and the IPPC ePhyto hub. Admins open a consignment or case by ID at `/admin`, read its workflow engine state and resolve steps that parked for an admin.

- **Repositories:** OpenNSW/nsw-srilanka (backend, trader portal, Helm chart, ThunderID bootstrap, migrations, integrations) and OpenNSW/one-trade-artifacts (workflows, task and step templates, forms, static data)
- **Upstream, maintained by LSF:** OpenNSW/core (Go modules), OpenNSW/ui-packages (portal sign-in, form renderers, shared components and theming), OpenNSW/tools (the schema migrator)
- **Stack:** Go 1.27, React 19 with TypeScript, PostgreSQL, Temporal, ThunderID 1.1.2

Sources: [`README.md`](../../README.md), [`internal/consignment/router.go`](../../internal/consignment/router.go), [`internal/consignment/service.go`](../../internal/consignment/service.go), [`tnsw/trade/trade_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/trade_workflow.json).

## System context

The figure shows the processes of the TNSW deployment and of one agency instance, the infrastructure they use and the external systems TNSW talks to. Each arrow points from caller to callee; a double arrow means both sides call each other.

```mermaid
flowchart TB
  accTitle: Portals, APIs and ThunderID in TNSW and one agency
  accDescr: Both portals sign in at ThunderID and call their own API; the agency API and the TNSW API call each other and use ThunderID keys.

  subgraph agency["Agency instance"]
    OP["Officer portal<br/>officers"]
    AAPI["Agency API<br/>mode: agency"]
  end

  subgraph tnsw["TNSW deployment"]
    TP["Trader portal<br/>traders, CHAs, admins"]
    TAPI["TNSW API<br/>HTTP server and<br/>both Temporal workers<br/>mode: tnsw"]
  end

  subgraph infra["Infrastructure"]
    TID["ThunderID"]
  end

  OP -- "sign in" --> TID
  TP -- "sign in" --> TID
  OP -- "API calls" --> AAPI
  TP -- "API calls" --> TAPI
  AAPI -- "JWKS" --> TID
  TAPI -- "JWKS" --> TID
  TAPI -- "start flows" --> AAPI
  AAPI -- "callbacks, files" ---> TAPI
```

```mermaid
flowchart LR
  accTitle: Infrastructure and external systems of TNSW and one agency
  accDescr: The agency API and the TNSW API use the shared kinds of infrastructure; both APIs and both portals reach object storage, the agency and the browsers on URLs TNSW presigns; only the TNSW API talks to the external systems.

  subgraph agency["Agency instance"]
    OP["Officer portal<br/>officers"]
    AAPI["Agency API<br/>mode: agency"]
  end

  subgraph tnsw["TNSW deployment"]
    TP["Trader portal<br/>traders, CHAs, admins"]
    TAPI["TNSW API<br/>HTTP server and<br/>both Temporal workers<br/>mode: tnsw"]
    MIG["Migration job"]
  end

  subgraph infra["Infrastructure"]
    TMP["Temporal"]
    ART["Artifact store"]
    OTLP["OTLP collector"]
    PG["PostgreSQL"]
    OBJ["Object storage"]
  end

  subgraph ext["External systems"]
    SLCE["SLC Edge"]
    SLPA["SLPA CMS"]
    GOV["GovPay+"]
    IPPC["IPPC hub"]
    MAIL["Email / SMS"]
  end

  AAPI --> TMP
  AAPI --> ART
  AAPI --> OTLP
  AAPI --> PG
  AAPI --> OBJ
  TAPI --> TMP
  TAPI --> ART
  TAPI --> OTLP
  TAPI --> PG
  TAPI --> OBJ
  MIG -. "migrate up" .-> PG
  OP -. "presigned URLs" .-> OBJ
  TP -. "presigned URLs" .-> OBJ
  TAPI <-- "REST, webhooks" --> SLCE
  TAPI <-- "REST, HMAC webhooks" --> SLPA
  GOV -- "presentment, update" --> TAPI
  TAPI -- "SOAP over mTLS" --> IPPC
  TAPI -- "optional" --> MAIL
```

_The TNSW deployment and one agency instance, in two parts: sign-in and the calls between the two instances, then the infrastructure and external systems each one uses. Arrows point from caller to callee; a double arrow means both sides call. An agency runs the same images with `mode: agency`, its own database, Temporal namespace and artifact bundle, and keeps no files. TNSW presigns upload and download URLs, and the agency's pods and both portals' browsers use them on object storage directly; the dashed browser edges are those URLs. The migration job is a Helm hook that runs before each install or upgrade._

### Actors

- **Trader** (`Trader` role): creates consignments and picks the CHA company.
- **CHA** (`CHA` role, in a company holding the `cha` company role): selects the HS codes on consignments its company was picked for.
- Both the trader and the CHA can file the CusDec and the agency applications, upload documents and pay fees.
- **Agency officer** (a role the agency's catalog maps): reviews and decides in the agency's officer portal.
- **Admin** (`NSW Admin`, or an agency admin such as `CDA Admin`): reads engine state and resolves parked steps.

### Agency-mode agencies

The repository holds agency-mode configuration for five agencies, and TNSW's example config has a `services` entry for each.

| Code | Agency                            | What its officers review                                                                                                              | Configuration                                                  |
| ---- | --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------- |
| CDA  | Coconut Development Authority     | Export coconut certificate, king coconut (KCFN) recommendation letter and kernel products ASYCUDA approval applications; fee receipts | [`configs/agency/cda`](../../configs/agency/cda/config.yaml)   |
| EFC  | Export Facilitation Center        | The boat note (`efc_boat_note_approval`)                                                                                              | [`configs/agency/efc`](../../configs/agency/efc/config.yaml)   |
| FCAU | Food Control Administration Unit  | Health certificate applications, warehouse inspection, sampling, visual assessment, lab tests, fee receipts                           | [`configs/agency/fcau`](../../configs/agency/fcau/config.yaml) |
| NPQS | National Plant Quarantine Service | Phytosanitary certificate applications, sampling, inspections, treatments, certificate issue, ePhyto transmission, fee receipts       | [`configs/agency/npqs`](../../configs/agency/npqs/config.yaml) |
| SLTB | Sri Lanka Tea Board               | Tea blend sheets, levy and lab fee receipts, sample drop-off and draw, tasting, lab tests, final decision                             | [`configs/agency/sltb`](../../configs/agency/sltb/config.yaml) |

Each folder holds the agency's server config (`config.yaml`, and `config.docker.yaml` for Compose), `portal-config.js`, `branding.json`, a README and an env file for local runs; values marked ASSUMED in `config.yaml` are placeholders. Its workflows live in its own folder of one-trade-artifacts. Which agencies the operator's deployment runs is set in the operator's deployment configuration, not in these repositories.

### External systems

Only TNSW talks to these systems; the agency configs list one outbound service, `tnsw`. Payloads, retries and test sandboxes are in [Integrations](integrations.md).

| System                                            | Direction     | How TNSW talks to it                                                                                                                                                                                                                          | Code                                                                                 |
| ------------------------------------------------- | ------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| Sri Lanka Customs: ASYCUDA World through SLC Edge | Both ways     | TNSW calls the `customs-asycuda` service (REST, OAuth2 client credentials) for CusDecs and Cargo Dispatch Notes. SLC Edge posts events to `POST /webhooks/slce` as the `SLCE_TO_NSW` client (`slce-webhooks:write`).                          | [`external-integration/customs/asycuda`](../../external-integration/customs/asycuda) |
| SLPA Cargo Management System (CMS)                | Both ways     | TNSW calls the `slpa` service (REST, OAuth2 client credentials) for the ECDN, orders, invoices, consolidation and gate passes. The CMS posts order and invoice events to `POST /webhooks/slpa`, signed with HMAC-SHA256 in `X-NSW-Signature`. | [`external-integration/slpa`](../../external-integration/slpa)                       |
| GovPay+                                           | Into TNSW     | GovPay+ calls `POST /api/v1/payments/govpay/validate` (presentment) and `.../webhook` (payment update) as the `GOVPAY_TO_NSW` client, with payloads encrypted to TNSW's RSA key. TNSW never calls GovPay+.                                    | [`external-integration/payment/govpay`](../../external-integration/payment/govpay)   |
| IPPC ePhyto hub                                   | Out of TNSW   | SOAP over mutual TLS through the `ippc-hub` service: submit an ePhyto (`ValidateAndDeliverEnvelope`), poll its tracking (`GetEnvelopeTrackingInfo`) or withdraw it.                                                                           | [`external-integration/ephyto`](../../external-integration/ephyto)                   |
| Email                                             | Out, optional | PingMailer's API (`notification.providers.email`) or an SMTP server (`notification.providers.smtp`), not both.                                                                                                                                | [`cmd/server/config/notification.go`](../../cmd/server/config/notification.go)       |
| SMS                                               | Out, optional | GovSMS (`notification.providers.sms`).                                                                                                                                                                                                        | [`cmd/server/config/notification.go`](../../cmd/server/config/notification.go)       |

### Infrastructure

| Service        | Role                                                                                                                                                          | Per deployment                                                                                  |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| PostgreSQL     | Consignments, cases with their flows and parties, tasks, user and company records, payments, reference-ID counters, Customs submissions. See [Data](data.md). | One database each: `nsw_db` in TNSW's examples, `cda_db` and so on.                             |
| Temporal       | Holds every workflow's state; the API process hosts the workers.                                                                                              | One namespace each: `default` in TNSW's examples, `cda` and so on.                              |
| ThunderID      | OIDC sign-in, client-credentials tokens, the JWKS the APIs verify with. See [ThunderID](thunderid.md).                                                        | One IdP for all; each agency has its own OU and API resource server.                            |
| Object storage | Uploaded and generated files: S3 or a local directory (`storage.type`).                                                                                       | Owned by TNSW; agencies use `storage.type: proxy` and the URLs TNSW presigns.                   |
| Artifact store | Manifests and artifact files: a GitHub repository, an S3-compatible bucket or a local directory (`artifactLoader.type`).                                      | TNSW reads the `tnsw` bundle; each agency its own.                                              |
| OTLP collector | Metrics, traces, logs and audit records over OTLP/HTTP; the local Compose stack can run OpenObserve (profile `otel`).                                         | Optional (`otel.endpoint`, or an endpoint per signal); `otel.serviceName` names the deployment. |

## Runtime units

Three images make up a deployment. An agency instance runs the same images with its own configuration, as a second release of the `lk-tnsw` chart. The chart and rollout order are in [Deploy and operate](deploy-operate.md).

| Unit                          | Built from                                                                                                                       | Runs as                                                             | What it does                                                                                                                                                                                                                                       |
| ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| TNSW API                      | `ghcr.io/opennsw/tnsw-api`: root Dockerfile, `runtime` target, `/app/server`                                                     | Helm `backend` Deployment, port 8080, non-root                      | Serves the HTTP API, runs both Temporal workers, calls the external systems.                                                                                                                                                                       |
| Trader portal                 | `ghcr.io/opennsw/tnsw-web`: `portals/apps/trader-app/Dockerfile` on `nginx/nginx-unprivileged`                                   | Helm `frontend` Deployment, port 8080                               | Serves the React SPA as static files, with `config.js` mounted from a ConfigMap (`frontend.config`), and `branding.json` too when `frontend.branding` is set. nginx proxies nothing: the browser calls the API, ThunderID and storage URLs itself. |
| Migration job                 | `ghcr.io/opennsw/tnsw-migrate`: root Dockerfile, `migrate` target; the OpenNSW/tools migrator v0.1.0 with `migrations/` baked in | Helm pre-install and pre-upgrade hook Job, when `migration.enabled` | Runs `migrate up`, recording versions in `__migrations`, one transaction per migration.                                                                                                                                                            |
| otc CLI                       | `cmd/otc`, at `/usr/local/bin/otc` in the tnsw-api image                                                                         | By hand; Compose's `seed-companies` runs `otc company apply`        | Manages company records, reading only the config's `db` section.                                                                                                                                                                                   |
| Agency API and officer portal | The same two images, with `mode: agency` and `APP_MODE: 'agency'`                                                                | The agency release's `backend` and `frontend`                       | Serve the agency's routes and cases, on its own database and Temporal namespace.                                                                                                                                                                   |

Sources: [`Dockerfile`](../../Dockerfile), [`portals/apps/trader-app/Dockerfile`](../../portals/apps/trader-app/Dockerfile), [`deployments/helm/lk-tnsw/README.md`](../../deployments/helm/lk-tnsw/README.md), [`compose.yml`](../../compose.yml), [`cmd/otc/main.go`](../../cmd/otc/main.go).

### Inside the API process

- **HTTP server**: `net/http` on `server.port`, with the four timeouts under `server`.
- **Parent-workflow worker**: polls the Temporal task queue `INTERPRETER_TASK_QUEUE` in `temporal.namespace` and runs flows and their child workflows.
- **Task-workflow worker**: polls `MICRO_WORKFLOW_QUEUE` and runs each task's workflow and its steps' plugins.
- **Background goroutines**: the artifact cache warm-up at startup; in TNSW mode, retries of SLC Edge callbacks that arrived early (in memory, from 5 s doubling to 10 min, for 24 h); `POST_RESUME` step extensions such as notifications; the OTLP exporters.

Nothing runs on a schedule: the code has no cron job or scheduler, and the artifacts use no `TIMER` nodes. Every replica runs both workers and so shares the two task queues; the SLC Edge retries and the artifact cache belong to one replica and die with it.

> [!NOTE]
> `GET /health` pings the database and checks that the authentication manager is initialised. It does not check Temporal or reach the IdP. It answers 200 with `status`, `service` and `version`, or 503 listing `unhealthy_components`.

### Startup and shutdown

`main` loads and validates `config.yaml` from `CONFIG_PATH` (default `configs/config.yaml`): a required setting left out, an unknown `mode`, or an insecure-TLS flag without `APP_ENV=development` stops it there. `bootstrap.Build` then runs these steps, stopping the process on the first failure, and `main` starts listening:

1. Configure logging and start telemetry (OTLP export of each signal that has an endpoint, and Go runtime metrics), so later failures are exported.
2. Connect to PostgreSQL, ping it and register its connection-pool metrics; build the payment and reference-ID registries and the audit client.
3. Load every published artifact manifest, check that each workflow under `flows` exists, and warm the file cache in the background.
4. Build the profile services, the outbound services registry (`services`), storage and file tokens.
5. Dial Temporal with a handler for its SDK metrics, register the task types and extensions, and start the task-workflow worker; build caseflow (and, in TNSW mode, the consignment service) and start the parent-workflow worker.
6. Build the authentication manager and register the mode's routes inside the middleware chain.

On SIGINT or SIGTERM the server stops accepting requests and waits up to 30 s for those in flight, then stops the workers, closes its clients and the database, and flushes telemetry for up to 5 s. Sources: [`cmd/server/main.go`](../../cmd/server/main.go), [`internal/bootstrap/app.go`](../../internal/bootstrap/app.go).

## TNSW mode and agency mode

The top-level `mode` key of `config.yaml` decides what the process is: `tnsw` or `agency`. It has no default, and a missing or unknown value stops startup, so an agency cannot start as TNSW by omission. The modes are exclusive. Both run the same task engine, workers, renderers, plugins and storage service; they differ at the edges.

| Aspect               | `mode: tnsw`                                                                                                                                                                                      | `mode: agency`                                                                                                                          |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| How flows start      | `POST /api/v1/consignments` starts `trade-export`; `POST /api/v1/consignments/{id}/flows` starts a flow `flows.users` lists; SLC Edge webhooks start the Customs amendment and cancellation flows | `POST /api/v1/internal/cases/{caseId}/flows` (`workflow:inject`) starts a workflow `flows.clients` lists for the calling client         |
| Who owns a case      | The trader company's OU in role `trader`, and the chosen CHA company's OU in role `cha`                                                                                                           | The agency's own OU (`flows.clients.ouHandle`) in each role its flow's task names in `read.roles`                                       |
| Own routes           | Consignments and their admin view, companies, payment callbacks, `/webhooks/slce`, `/webhooks/slpa`, and the internal upload route when storage is not a proxy                                    | Client flow start, `GET /api/v1/cases`, `GET /api/v1/cases/{id}`                                                                        |
| Required config      | `catalog.roles` maps `trader` and `cha`; `integrations.slpaWebhookSecret` is set                                                                                                                  | `flows.clients` is enabled, lists workflows and names `ouHandle`; each listed workflow has one task whose `read.roles` the catalog maps |
| Task claims          | Off: TNSW's task templates leave out `claimable`, so the claim routes answer 404                                                                                                                  | On for each task template that sets `claimable`, as most agency templates do                                                            |
| Storage              | Owns the files (`s3` or `local`)                                                                                                                                                                  | `proxy` onto TNSW through the `tnsw` service                                                                                            |
| Artifacts and portal | `tnsw/` of one-trade-artifacts; `APP_MODE: 'tnsw'` lists consignments, with search and a state filter                                                                                             | The agency's own folder; `APP_MODE: 'agency'` lists cases on the same list screen, with search and a state filter                       |

Both modes serve `GET /health`, the task routes and `POST /api/v1/callbacks/{token}`, the admin case and workflow routes, `GET /api/v1/static-data/{id}`, `GET /api/v1/users/me` and the storage upload and download routes. Every route is listed in [API](api.md). Sources: [`cmd/server/config/mode.go`](../../cmd/server/config/mode.go), [`cmd/server/config/config.go`](../../cmd/server/config/config.go), [`internal/bootstrap/tnsw.go`](../../internal/bootstrap/tnsw.go), [`internal/bootstrap/agency.go`](../../internal/bootstrap/agency.go), [`docs/agency.md`](../../docs/agency.md).

## Code map

The Go module is `github.com/OpenNSW/nsw-srilanka`. Generic behaviour comes from OpenNSW core; this repository holds the composition root, the trade domain and the Sri Lankan integrations.

| Path                                                                                                                                                                                                                                                           | What it holds                                                                                                                                                                                                                                                                                                                                                               |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [`cmd/server`](../../cmd/server)                                                                                                                                                                                                                               | The server's `main`: loads the config, calls `bootstrap.Build`, serves HTTP, shuts down on a signal.                                                                                                                                                                                                                                                                        |
| [`cmd/server/config`](../../cmd/server/config)                                                                                                                                                                                                                 | `Config`, one field per top-level section of `config.yaml`, and its validation; the `Mode` type; the notification providers. The server's own code reads only `CONFIG_PATH` and `APP_ENV` from the environment, plus the variables the file's placeholders name; libraries read their own standard variables too, such as the `OTEL_*` settings that `otel` has no key for. |
| [`cmd/otc`](../../cmd/otc)                                                                                                                                                                                                                                     | The `otc` CLI for company records: `add`, `list`, `view`, `edit`, `apply -f`.                                                                                                                                                                                                                                                                                               |
| [`internal/bootstrap`](../../internal/bootstrap)                                                                                                                                                                                                               | The composition root. `app.go` starts telemetry and builds every service, the task stack, both workers, the routes and the middleware; `tnsw.go` and `agency.go` mount each mode's routes; `logging.go`, `refid.go`, `storage.go`, `user_profile_adapter.go` and `workflow_definitions.go` hold the rest of the wiring.                                                     |
| [`internal/consignment`](../../internal/consignment)                                                                                                                                                                                                           | Consignments: creation, list and detail, read through core/platform/cases as the caller's OU in the roles their token holds, starting `flows.users` flows, the admin view, the case attributes sent to agencies, and `CHAWriter` (`cha.go`), which records the chosen CHA.                                                                                                  |
| [`core/platform/profile`](https://github.com/OpenNSW/core/tree/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/profile), [`core/platform/profile/user`](https://github.com/OpenNSW/core/tree/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/profile/user) | `GET /api/v1/users/me` (the caller's user record and company summary); user records (`user_records`), created the first time a user's token reaches the API.                                                                                                                                                                                                                |
| [`core/platform/profile/company`](https://github.com/OpenNSW/core/tree/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/profile/company)                                                                                                                      | Company records (`company_records`): name, OU handle, roles such as `cha`, free-form data; `GET /api/v1/companies` with a `role` filter. v1.3.1 keeps a `has_cha` flag instead of roles and filters with `has_cha=true`.                                                                                                                                                    |
| [`internal/profile/cha`](../../internal/profile/cha)                                                                                                                                                                                                           | The name of the `cha` company role, which `CHA_PERSIST_WRITER` and the `cha` search validator check, and CHA records (`customs_house_agents`), which the server never reads.                                                                                                                                                                                                |
| [`internal/trade`](../../internal/trade)                                                                                                                                                                                                                       | `HSCODE_SPLIT_BUILDER` (turns HS codes into the workflows to start), `CHA_PERSIST_WRITER` (checks that the chosen company holds the `cha` company role, then records it as the case's `cha` party through `consignment.CHAWriter`) and the validator of `cha` search fields (`cha_search.go`).                                                                              |
| [`internal/exchangerate`](../../internal/exchangerate)                                                                                                                                                                                                         | The weekly exchange rates Customs publishes, one row per currency in `customs_exchange_rates` (migration `000004`): a store, and a service that validates a week's rates and decides whether they replace the stored ones, holding back a rate move over 10% by default, a missing currency or an older week unless forced. Nothing calls them, so the table stays empty.   |
| [`internal/tasks/plugins`](../../internal/tasks/plugins)                                                                                                                                                                                                       | The Sri Lankan task types for Customs, SLPA and the IPPC hub, mostly the generic `AUTH_API_CALL` plugin wired with an integration's interpreter, and the per-container split and collect steps (`CDN_SPLIT_BUILDER`, `CDN_RESULTS_COLLECTOR` and the SLPA container steps).                                                                                                 |
| [`internal/tasks/renderer`](../../internal/tasks/renderer)                                                                                                                                                                                                     | The `SLPA_CONSOLIDATION` and `SLPA_SUNDRY` UI projectors.                                                                                                                                                                                                                                                                                                                   |
| [`internal/scopes`](../../internal/scopes/scopes.go), [`internal/version`](../../internal/version/version.go)                                                                                                                                                  | The OAuth2 scope names the routes require; the build version, set with `-ldflags`.                                                                                                                                                                                                                                                                                          |
| [`internal/database`](../../internal/database)                                                                                                                                                                                                                 | A GORM handle on core/database (PostgreSQL only).                                                                                                                                                                                                                                                                                                                           |
| [`external-integration`](../../external-integration/config.go)                                                                                                                                                                                                 | The `integrations` section: the SLPA webhook secret.                                                                                                                                                                                                                                                                                                                        |
| [`external-integration/customs/asycuda`](../../external-integration/customs/asycuda)                                                                                                                                                                           | SLC Edge: `cusdec`, `cdn` (Cargo Dispatch Notes), `boatnote` (prefill), the `POST /webhooks/slce` handler with its retries and audit, `parkedtask` (finds the task a callback answers), `edgetrace` (whole exchanges at debug level), `document`, `nswid`.                                                                                                                  |
| [`external-integration/slpa`](../../external-integration/slpa)                                                                                                                                                                                                 | SLPA CMS: `ecdn`, `serviceorder`, `invoice`, `consolidation`, `gatepass`, `cms` (reads its answers), `fields`, and `webhook` (`POST /webhooks/slpa`).                                                                                                                                                                                                                       |
| [`external-integration/ephyto`](../../external-integration/ephyto)                                                                                                                                                                                             | IPPC hub: `hub` (SOAP messages), `spscert` (certificate content) and the interpreter behind `NPQS_EPHYTO_HUB`.                                                                                                                                                                                                                                                              |
| [`external-integration/payment/govpay`](../../external-integration/payment/govpay)                                                                                                                                                                             | The GovPay+ gateway for core/payment: presentment, payment update, decryption, payee mapping.                                                                                                                                                                                                                                                                               |
| [`portals/apps/trader-app`](../../portals/apps/trader-app)                                                                                                                                                                                                     | The React SPA, a trader or officer portal by `APP_MODE`, with its `nginx.conf` and Dockerfile. Its shared components and design tokens come from `@opennsw/ui`, and its theming from `@opennsw/theme`, both npm packages from OpenNSW/ui-packages.                                                                                                                          |
| [`migrations`](../../migrations), [`api`](../../api)                                                                                                                                                                                                           | SQL migrations with `@UP` and `@DOWN` blocks; the hand-edited OpenAPI specs.                                                                                                                                                                                                                                                                                                |
| [`configs`](../../configs), [`idp`](../../idp), [`deployments/helm`](../../deployments/helm)                                                                                                                                                                   | Example server and agency configs; ThunderID bootstrap documents for local runs; the `lk-tnsw` chart and `values-example.yaml`.                                                                                                                                                                                                                                             |
| [`test/e2e/replay`](../../test/e2e/replay)                                                                                                                                                                                                                     | Replay tests driven by JSON flow files.                                                                                                                                                                                                                                                                                                                                     |

## OpenNSW modules TNSW builds on

OpenNSW/core is a set of Go modules, each versioned on its own. The root module holds `artifact`, `workflow` and `taskflow`; `platform` is the application layer that shares one principal, one catalog and one audit trail. Pins are from [`go.mod`](../../go.mod); upgrades are in [Dependencies](dependencies.md) and the upstream change process in [Build and release](build-release.md).

| Module                                                                                                                                                                                                                                       | Pinned version                                                             | What TNSW gets from it                                                                                                                                                                                                                                                                                                                                       |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| [`github.com/OpenNSW/core`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/README.md)                                                                                                                         | `v0.0.0-20261214084418-1797681d0498`                                       | `artifact`: versioned registry and loaders (local, GitHub, S3). `workflow`: the JSON graph interpreter on Temporal, with the lifecycle events the workflow metrics count. `taskflow`: task manager, plugin registry, GORM task store, zone-view renderer.                                                                                                    |
| [`core/platform`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/README.md)                                                                                                                          | `v0.0.0-20261215043316-1e14fc12794f`                                       | Principal, catalog, audit, system and security logs, storage routes and file tokens, payload-schema check, task authorization, generic task types, payment glue, caseflow, caseparty, case reads (`cases`, for consignments and the agency case views), task HTTP handlers, workflowadmin, and the workflow, Temporal and outbound-call metrics (`metrics`). |
| [`core/authn`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/authn/README.md)                                                                                                                                | `v0.4.0` (indirect)                                                        | JWT validation against a JWKS, used only through `platform/authn`.                                                                                                                                                                                                                                                                                           |
| [`core/authz`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/authz/README.md)                                                                                                                                | `v0.1.0`                                                                   | The scope check on every route.                                                                                                                                                                                                                                                                                                                              |
| [`core/configyaml`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/configyaml/README.md)                                                                                                                      | `v0.0.0-20260921095813-be9ef41509ea`                                       | Loads `config.yaml`, resolving `{{env:NAME}}` and `{{file:/path}}` placeholders.                                                                                                                                                                                                                                                                             |
| [`core/secret`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/secret/README.md)                                                                                                                              | `v0.2.0`                                                                   | Secret references from env or file, for the GovPay+ private key.                                                                                                                                                                                                                                                                                             |
| [`core/cors`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/cors/README.md), [`core/database`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/database/README.md)             | `v0.1.0`, `v0.3.0`                                                         | CORS middleware; the `database/sql` connection factory with pooling.                                                                                                                                                                                                                                                                                         |
| [`core/httputil`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/httputil/README.md), [`core/pagination`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/pagination/README.md) | `v0.3.0`, `v0.1.0`                                                         | Size-limited JSON decoding, JSON and error responses with a correlation ID; the page envelope for lists.                                                                                                                                                                                                                                                     |
| [`core/payment`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/payment/README.md)                                                                                                                            | `v0.6.0`                                                                   | Payment service, gateway registry, transactions, callback handling.                                                                                                                                                                                                                                                                                          |
| [`core/refid`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/refid/README.md)                                                                                                                                | `v0.5.0`                                                                   | Reference-ID formats with PostgreSQL sequence and random stores.                                                                                                                                                                                                                                                                                             |
| [`core/remote`](https://github.com/OpenNSW/core/blob/f8364bdf1042372554bf91bb6db5ee66f317dec2/remote/README.md)                                                                                                                              | `v0.9.1-0.20261214110025-f8364bdf1042`                                     | The outbound service registry (`services`) with OAuth2, API key, bearer and mutual-TLS settings, and the transport and token-error hooks TNSW traces and measures calls through.                                                                                                                                                                             |
| [`core/notification`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/notification/README.md)                                                                                                                  | `v0.3.0`                                                                   | Email (PingMailer API, SMTP) and SMS (GovSMS) providers.                                                                                                                                                                                                                                                                                                     |
| [`core/staticdata`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/staticdata/README.md)                                                                                                                      | `v0.0.0-20261119094345-8e4e7a003f80`                                       | Versioned reference data served by ID, and titles for generated documents.                                                                                                                                                                                                                                                                                   |
| [`core/storage`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/storage/README.md)                                                                                                                            | `v0.5.0`                                                                   | Local and S3 drivers and presigned URLs, under `platform/storage`.                                                                                                                                                                                                                                                                                           |
| [`core/temporal`](https://github.com/OpenNSW/core/blob/15cc89bc69d6ec9edfc17d7f4cce0bc34d294d6a/temporal/README.md)                                                                                                                          | `v0.1.1-0.20261215042428-15cc89bc69d6`                                     | The Temporal client, with optional TLS or mutual TLS and an option that sets the metrics handler of the Temporal SDK.                                                                                                                                                                                                                                        |
| [`core/telemetry`](https://github.com/OpenNSW/core/blob/9f4422ece4124627b00be61719add6abb98f5419/telemetry/README.md)                                                                                                                        | `v0.0.0-20261214053320-9f4422ece412`                                       | OpenTelemetry: a span and trace ID for every request, the `X-Trace-ID` header, the log handler that adds `trace_id` and `span_id`, Go runtime and connection-pool metrics, and OTLP/HTTP export of traces, metrics and logs.                                                                                                                                 |
| [`core/uiprojector`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/uiprojector/README.md)                                                                                                                    | `v0.3.0`                                                                   | Zone-based assembly of task views.                                                                                                                                                                                                                                                                                                                           |
| [`core/shared`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/shared/README.md), [`core/htmlgen`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/htmlgen/README.md)           | `v0.4.0`; `v0.0.0-20261006063237-d8b90361237e` (indirect)                  | Helpers and the shared audit event type; HTML documents from a template, for `HTML_DOCUMENT_GENERATOR`.                                                                                                                                                                                                                                                      |
| [`core/json`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/json/README.md), [`core/replay`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/replay/README.md)                 | `v0.0.0-20260917101529-36df0ddf30e0`; `v0.0.0-20261119070135-f8da807a00b9` | Test-only: JSON Pointer helpers; the replay engine behind `test/e2e/replay`.                                                                                                                                                                                                                                                                                 |

The portal uses four packages from OpenNSW/ui-packages, resolved in `portals/pnpm-lock.yaml`: `@opennsw/auth` 0.1.1 (the OIDC user manager on oidc-client-ts), `@opennsw/jsonforms-renderers` 0.22.0 (JSONForms renderers on Radix, with file upload and search, and the check of a form's `x-search` values against their search services), `@opennsw/ui` 0.2.0 (shared components and the design tokens in `theme.css`) and `@opennsw/theme` 0.1.0 (paints `branding.theme` into Radix's CSS variables and switches between the light and dark appearance). The migration image builds the OpenNSW/tools migrator at `MIGRATE_VERSION` `v0.1.0`, set in the Dockerfile.

## Request handling

Every request passes through one middleware chain, outermost first ([`internal/bootstrap/app.go`](../../internal/bootstrap/app.go)):

1. **Telemetry** (core/telemetry's `Handler`): an OpenTelemetry server span for every request but `GET` and `HEAD /health`, whether or not export is on. Each span starts a new trace and only links an incoming `traceparent`. Its trace ID goes back in `X-Trace-ID`, onto the request's log lines as `trace_id` and into error bodies as `correlationId`. When metrics are exported it also records HTTP server metrics, health checks included, labelled with the route.
2. **System log** (`systemlog.Middleware`): one `category=system` line per request and a `category=security` line for a 401 or 403; outside CORS, so preflights are logged too.
3. **CORS** (`cors.CORS`), from the `cors` section; startup refuses empty `allowedMethods` or `allowedHeaders`. TNSW's local example lists the agency portals' origins as well as the trader portal's.
4. **Router**: `net/http`'s `ServeMux` with method-and-path patterns such as `GET /api/v1/tasks/{id}`. `telemetry.Routes` and `systemlog.CaptureRoute` wrap it to pass the matched pattern to the metrics and the request log.
5. **Authentication** (`withAuth`): validates the bearer JWT and attaches the principal; 401 otherwise.
6. **Scope** (`withScope`): 403 unless the token's `scope` claim holds the route's scope.
7. **Task gate** (`authzgate`), task routes only: attaches the caller and a lazy lookup of the roles their OU holds on the task's case.
8. **Handler**: reads at most `server.maxRequestBytes` of a JSON body (413 above it; startup warns when the limit is over 1 MiB), checks ownership, does the work and writes audit records.

Three kinds of route skip steps 5 and 6: `GET /health` is public; `POST /webhooks/slpa` is authenticated by its HMAC signature; and, with local storage, `/api/v1/storage/{key}/content` accepts only URLs signed with `storage.local.putSecret`. Some handlers set their own body limits: 1 MiB for a storage upload request and an SLC Edge callback, 1 KiB for a consignment flow start. Error bodies and every route are in [API](api.md).

```mermaid
flowchart TB
  accTitle: Request middleware chain
  accDescr: A request passes the telemetry, system log and CORS middleware to the router, then authentication, the scope check and, on task routes, the task gate before the handler, which works through the task manager on Temporal and PostgreSQL.

  CL["Client"]
  TE["telemetry<br/>span, X-Trace-ID"]
  SL["systemlog<br/>request log"]
  CO["cors<br/>cors section"]
  MUX["ServeMux<br/>method + path"]
  AU["withAuth<br/>JWT, else 401"]
  SC["withScope<br/>scope, else 403"]
  AG["authzgate<br/>task routes only"]
  H["Handler<br/>body limit, audit"]
  TM["TaskManager<br/>core taskflow"]
  TMP["Temporal<br/>Update"]
  PG["PostgreSQL<br/>rows"]

  CL --> TE --> SL --> CO --> MUX
  MUX --> AU --> SC --> AG --> H
  MUX -. "public routes skip auth" .-> H
  H --> TM
  H --> PG
  TM -- "complete" --> TMP
  TM --> PG
```

_The chain `internal/bootstrap/app.go` builds, outermost first, then the per-route wrappers. `GET /health`, `POST /webhooks/slpa` and the local-storage content routes skip authentication and the scope check. A task write reaches Temporal through the task manager; reads and records go to PostgreSQL._

## Authentication and authorization

### Tokens

ThunderID issues every token. Browsers sign in with the OIDC authorization code flow with PKCE (oidc-client-ts). A portal asks for a token for its own API with the RFC 8707 `resource` parameter (`IDP_EXTRA_QUERY_PARAMS`); machine clients send it as `endpointParams.resource`. The ThunderID setup in `idp/` sets no default resource server, so a token request for API scopes that names no resource fails with `invalid_target` instead of returning a token without scopes.

The API checks the signature against `authn.jwksURL` (keys cached for 5 minutes, refetched on an unknown key ID), the issuer (`authn.issuer`) and the audience (`authn.audience`, `https://api.nsw-srilanka.local` in TNSW's examples). The `grant_type` claim tells a user (authorization code) from a machine client (client credentials). A user token without `email`, `ouId` or `ouHandle` gets 401.

> [!WARNING]
> The API creates a `user_records` row the first time a user's token reaches it and never updates it. Creating a consignment reads the trader's company from that row's OU handle, while reads use the OU handle in the current token. A user moved to another company's OU in ThunderID keeps creating consignments for the first company.

### Scopes

Each route requires one scope, named in [`internal/scopes/scopes.go`](../../internal/scopes/scopes.go); scopes reach a token through role grants in ThunderID. The portal has no roles of its own and shows each screen and button by the same scope names ([`src/constants/scopes.ts`](../../portals/apps/trader-app/src/constants/scopes.ts)). Nothing checks that the two lists match, and a mismatch hides a screen without an error. The scope catalogue is in [API](api.md).

### Roles, catalog and case ownership

Artifacts and config use logical names, which the `catalog` section maps to this deployment's identifiers: `catalog.roles` to roles in the token's `roles` claim (`trader: Trader`, `cha: CHA`; `officer: CDA Officer` in CDA), `catalog.clients` to OAuth2 client IDs (`cda: CDA_TO_NSW`).

A company is an OU in ThunderID; its users' tokens carry its handle as `ouHandle`, matching `company_records.ou_handle`. A consignment is a case whose `type` is its flow (`EXPORT`) and whose parties (`case_parties`) are the trader company's OU in role `trader` and, once chosen, the CHA company's OU in role `cha`. To read a consignment, the token's `ouHandle` must fill a slot and the token must hold that slot's role; the read goes through core/platform/cases and looks up no company record. Admin routes check only the admin scopes.

Creating a consignment writes its case, with the trader user as its creator, its `trader` party and a `consignments` row in one transaction. The server never reads that table; it writes it so that a deployment rolled back to an earlier release still lists the consignment. When the trader picks the CHA, the `CHA_PERSIST_WRITER` step checks that the chosen company holds the `cha` company role; `consignment.CHAWriter` then names the case when the trader gave a name, records the CHA company's OU as the `cha` party, replacing an earlier one, and writes the CHA company to the `consignments` row, all in one transaction. Sources: [`internal/consignment/service.go`](../../internal/consignment/service.go), [`internal/consignment/cha.go`](../../internal/consignment/cha.go), [`internal/trade/plugin_cha_persist.go`](../../internal/trade/plugin_cha_persist.go).

### Task reads and writes

A caller may read a task when they hold one of its task template's `read.roles` and their OU owns the task's case in that role. The first eligible role in `read.roles` becomes the caller's claim, such as `role:trader`, which render configs use in `visibleWhen.requireClaim` to show or hide sections. A denied read answers 404, as for a task that does not exist.

Completing a step, saving a draft or completing a step by callback token runs the step template's `authz` extension, a rule of the form `state → command → [logical names]`. A user passes when they hold a listed role and their OU owns the case in it; a machine client passes when a listed name maps to its client ID; `system` admits the server itself, as when the payment service settles a payment or a webhook resumes a step. The task manager is built with `WithRequiredPreResumeExtensions("authz")`, so a step template without an `authz` rule refuses every write with 403.

In an agency, officers can claim a task (`POST /api/v1/tasks/{id}/claim`) so others see who works on it, take it over, or release it. A claim is a hint, not a lock: submitting a step never checks it. Sources: [`internal/bootstrap/app.go`](../../internal/bootstrap/app.go), [`platform/tasks/extensions/authz`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/extensions/authz/README.md), [`platform/tasks/readauthz`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/readauthz/readauthz.go).

### Machine clients

TNSW calls each agency as `NSW_TO_<A>`, requesting `workflow:inject` and `task:write`. Each agency calls TNSW as `<A>_TO_NSW`, requesting `task:write`, `storage:read` and `storage:write`; `NPQS_TO_NSW` is also granted `storage:internalwrite`. SLC Edge and GovPay+ call TNSW as `SLCE_TO_NSW` and `GOVPAY_TO_NSW`. Setting these up is in [ThunderID](thunderid.md) and [Onboarding](onboarding.md).

## Workflow execution

### Artifacts and manifest versions

At startup the API loads every published manifest: `manifest_v1.json`, `manifest_v2.json` and so on, or `manifest.json` as version 1 where there are none. New flows start on the highest version, or the one `artifacts.manifestVersion` pins. A flow keeps its version for life and its tasks resolve every template through it, so with versioned manifests a deploy never changes the forms of a running flow. Files of versioned manifests are cached in memory (`artifacts.fileCacheBytes`, 64 MiB by default), and a replica fetches a newer manifest on demand when a flow needs it. Every commit of the artifacts repository holds only `manifest.json`, release tags included: its release workflow (`release.yml`) tags the commit it runs on and ships the versioned manifests as release assets. Its deploy workflow (`deploy-release.yml`) copies a release into an S3-compatible store for the `s3` loader. A `github` loader on any ref, or a local checkout, reads `manifest.json` as version 1 and fetches files on every use, so with a branch ref a changed file reaches flows already running. Releasing artifacts is in [Artifacts](artifacts.md).

### Two tiers of workflow

Both tiers run on Temporal as the same JSON graph interpreter (`GraphInterpreterWorkflow`), with nodes `START`, `TASK`, `GATEWAY` (exclusive, parallel and batch splits and joins), `SPLIT_TASK` (a dynamic fan-out to child workflows), `SIGNALING` (`EMIT` and `WAIT` between sibling branches) and `END`. The engine also has a `TIMER` node, which no artifact uses at one-trade-artifacts 529291f0.

- **Flow**: a top-level workflow on a case; a consignment is a case with the same ID. `caseflow` records the flow in `case_flows` and starts it on `INTERPRETER_TASK_QUEUE` with the variables `_case_id` and `_manifest_version`. Its workflow ID is `<caseID>:<templateID>:<uuid>` unless the caller gives a stable one.
- **Task**: each `TASK` node in a flow starts a task: a `taskflow_tasks` row whose ID is the parent's step ID, and a task workflow `task-wf-<taskID>` on `MICRO_WORKFLOW_QUEUE`. A task workflow is strictly sequential, one active step at a time, and each step runs the plugin its step template's `task_type` names.

```mermaid
flowchart TB
  accTitle: How one flow runs
  accDescr: caseflow starts a flow workflow; each TASK node starts a task workflow whose steps run plugins; a waiting step is completed through the task manager by a submission, callback, webhook or the payment service; a step whose retries run out parks for an admin.

  SF["caseflow.StartFlow<br/>case_flows row<br/>consignment,<br/>client, webhook"]
  AS["artifact.Set<br/>manifest_vN.json<br/>templates<br/>by version"]
  AA["AWAITING_ADMIN<br/>park category<br/>task row ON_HOLD"]
  ADM["Admin<br/>RETRY, COMPLETE, ABORT"]

  subgraph ns["Temporal namespace"]
    FW["Flow workflow<br/>GraphInterpreterWorkflow<br/>INTERPRETER_TASK_QUEUE"]
    TW["Task workflow<br/>task-wf-&lt;taskID&gt;<br/>MICRO_WORKFLOW_QUEUE"]
    SP["Step plugin<br/>named by task_type<br/>one Activity per attempt"]
  end

  TM["TaskManager<br/>runs PRE_RESUME<br/>taskflow_tasks row"]
  SUB["POST<br/>…/steps/{stepId}"]
  CB["POST<br/>/api/v1/callbacks/<br/>{token}"]
  WH["SLC Edge,<br/>SLPA<br/>webhooks"]
  PAY["Payment<br/>service"]

  SF -- "1 start" --> FW
  AS -.-> FW
  AS -. "load" .-> TW
  FW -- "2 TASK node" --> TW
  TW -- "3 run step" --> SP
  SP -. "4 output, or wait" .-> TW
  SUB ~~~ CB ~~~ WH ~~~ PAY
  SUB & CB & WH & PAY -- "5 complete<br/>step" --> TM
  TM -- "6 CompleteActivation" --> TW
  TW -- "7 task ends" --> FW
  SP -- "8 park" --> AA
  ADM -- "9 admin signal" --> AA
```

_How one flow runs. Both tiers are the same JSON graph interpreter; templates are read from the flow's manifest version (dashed). A synchronous plugin returns its output at once (4); an asynchronous one waits until something completes the step through the task manager (5, 6). When the task workflow ends, the parent's step completes the same way (7). A step whose retries run out, or that fails for good, parks (8) until an admin resolves it with the `AdminResolutionSignal` signal (9)._

### How a step waits and resumes

1. A synchronous plugin (a compute step, `VALUE_WRITER`, `REFID_GENERATOR`) returns its output, and the task moves on at once.
2. An asynchronous plugin (`USER_INPUT`, `EXTERNAL_REVIEW`, `PAYMENT`) suspends. The step waits in the workflow, outside any Temporal Activity, for as long as it takes. A step that waits for Customs or SLPA is a `USER_INPUT` step shown as `QUEUED_EXTERNALLY`.
3. Something completes it: a submission to `POST /api/v1/tasks/{id}/steps/{stepId}`, a callback to `POST /api/v1/callbacks/{token}` with the token the step handed out, a webhook that finds the waiting task by case and template, or the payment service. The `PRE_RESUME` extensions run first.
4. The task manager delivers the completion as a Temporal Update named `CompleteActivation`. Exactly one caller wins; a completion for a step that has stopped waiting gets 409.
5. When the task workflow ends, the task manager marks the row `COMPLETED` and completes the parent's step the same way.
6. When the flow ends, `caseflow` marks it `COMPLETED`, and the case `FINISHED` once every flow on it has completed. A new flow on a finished case sets it back to `IN_PROGRESS`.

### Retries and parking for an admin

Each step's work runs as a Temporal Activity with a 10-minute attempt timeout. A failed attempt is retried from 1 s, doubling to a 1-hour cap, for 36 attempts: about 24 hours. A non-retryable error, such as a workflow definition missing from the artifacts, skips the retries. The node then parks in `AWAITING_ADMIN` with a category such as `INPUT_MAPPING`, `TASK_FAILURE`, `GATEWAY_CONDITION` or `DEFINITION_ERROR`.

The API logs every park at error level (`top-level workflow parked for admin intervention` or `task workflow parked for admin intervention`) and marks a parked task `ON_HOLD`. An admin reads the engine state (`GET /api/v1/admin/workflows/{id}/engine-status` and `.../task/{id}/engine-status`) and resolves the node with `RETRY`, `COMPLETE` or `ABORT`, sent as the Temporal signal `AdminResolutionSignal`; a waiting step can also be force-parked (the `ForceParkActivation` Update). Nothing stores a list of parked nodes: the log line and the engine state are the record. Sources: [`workflow/workflow.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/workflow.go), [`workflow/admin_recovery.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/admin_recovery.go), [`taskflow/README.md`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/taskflow/README.md), [`platform/caseflow/service.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/service.go), [`internal/bootstrap/app.go`](../../internal/bootstrap/app.go).

## Tasks and forms

A task is built from artifacts that refer to each other by ID. At one-trade-artifacts 529291f0, `tnsw/manifest.json` lists 112 workflows, 92 task templates, 191 subtask (step) templates, 377 generic templates, 22 static data files and 2 HTML templates.

- The **task template** names the task's workflow and render config, and holds `read.roles` and, in agencies, `claimable`.
- The **step template** holds `task_type`, `output_namespace` (where its submission lands in the task data), `plugin_properties` and `extensions` such as `authz`, `payload_schema` and `notification`.
- **Generic templates** are render configs, JSONForms schemas and UI schemas, markdown sections and notification templates. **Static data** are the searchable lists forms read through `GET /api/v1/static-data/{id}?manifestVersion=N`. **HTML templates** feed `HTML_DOCUMENT_GENERATOR`.

TNSW registers core's generic task types (`USER_INPUT`, `VALUE_WRITER`, `EXTERNAL_REVIEW`, `PAYMENT`, `AUTH_API_CALL`, `REFID_GENERATOR`, `HTML_DOCUMENT_GENERATOR`, `REMOTE_FILE_ARCHIVER`) and its own: `HSCODE_SPLIT_BUILDER` and `CHA_PERSIST_WRITER` for the trade flow, the per-container split and collect steps, and the `CUSTOMS_*`, `SLPA_*` and `NPQS_EPHYTO_HUB` integration steps ([`internal/bootstrap/app.go`](../../internal/bootstrap/app.go), [`internal/tasks/plugins/wiring.go`](../../internal/tasks/plugins/wiring.go)). What each one does and its properties are in [Artifacts](artifacts.md).

`GET /api/v1/tasks/{id}` returns a zone view. core/uiprojector assembles it from the render config's zones and sections, the task's state and data, and the reader's claims, through projectors: `FORM`, `MARKDOWN` and `RAW` from core, `PAYMENT` from the platform, and TNSW's `SLPA_CONSOLIDATION` and `SLPA_SUNDRY`. The portal draws `FORM` sections with JSONForms and the `@opennsw/jsonforms-renderers` Radix renderers, and markdown with react-markdown. A submission is a `{command, payload}` envelope; the command (such as `submit` or `verify`) is what an `authz` rule names. Drafts go to `PUT /api/v1/tasks/{id}/steps/{stepId}/draft` with no command (one is a 400): the step template names the command a draft counts as (`"draft": {"command": "save_as_draft"}` in TNSW's artifacts), and its `authz` rule must allow that command.

The browser validates each form against its JSON Schema. In a form the user can act on, the portal also looks up each value of a `static-data` search field (`useSearchErrors` from `@opennsw/jsonforms-renderers`); it does not check `cha` values, because its `cha` search service has no lookup by value. A value the service does not return, or one whose lookup failed, is an error on its field like a schema error: an action that needs a valid form, such as a submit, is refused, and one taken on an otherwise valid form while lookups are pending waits for their answers. When the field's `x-search.dependsOn` names a sibling field that holds a value, the field's value counts only if its row lists the sibling's value among its `parents`. Saving a draft does not wait for the lookups. When a step template lists the `payload_schema` extension, the server checks submissions and callbacks against the same schema, and checks that read-only values come back as stored, on drafts too. The schema check includes `x-search` fields: a value must be one the field's search service offers: the `const` of a row of the named static data for `static-data`, and the ID of a company holding the `cha` company role for `cha` (`searchValidators` in `internal/bootstrap/app.go`). The server does not apply `dependsOn`, so any row of the list passes. A failed check answers 400; a form whose search field names any other service fails every submission and draft on its step with 500, and a submission whose value the service cannot look up fails with 500 too. A step without the extension is not validated on the server. Sources: [`platform/payloadschema`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/payloadschema/README.md), [`internal/trade/cha_search.go`](../../internal/trade/cha_search.go), [`FormRenderer.tsx`](../../portals/apps/trader-app/src/features/zone/components/renderers/FormRenderer.tsx), [`static-data/service.ts`](../../portals/apps/trader-app/src/features/static-data/service.ts), [`cha/cha.ts`](../../portals/apps/trader-app/src/features/cha/cha.ts).

## Files

TNSW owns every file; agencies keep none. Callers never see a stored file's key, only a file token: an opaque value sealed with `storage.tokenKeyset` that names its holder and what it allows (read, submit).

```mermaid
sequenceDiagram
  accTitle: Upload and download through file tokens
  accDescr: The browser asks the TNSW API for an upload, puts the bytes straight into object storage, submits the file token with the form, and later trades the token for a time-limited download URL.
  autonumber
  participant P as Portal (browser)
  participant A as TNSW API
  participant S as Object storage
  P->>A: POST /api/v1/storage (name, type, size)
  A-->>P: file token, presigned upload URL
  P->>S: PUT the bytes to that URL
  P->>A: POST …/steps/{stepId}, token in a file field
  A->>A: token resolves to the stored key
  P->>A: GET /api/v1/storage/{token}
  A-->>P: time-limited download URL
  P->>S: GET the file
```

_Upload and download through file tokens. With `storage.type: s3` the URLs point at the bucket; with `local` they point at TNSW's own `/api/v1/storage/{key}/content` route, signed with `storage.local.putSecret`. The browser never sees a storage key._

1. **Upload.** The browser posts the file's name, type and size to `POST /api/v1/storage` (`storage:write`). TNSW checks the type against `storage.allowedUploadTypes` and the extension against `uploadTypeExtensions`, reserves a key, and returns a token and a presigned upload URL. The browser PUTs the bytes straight to that URL: S3, or TNSW's own content route with local storage. The token goes into the form's file field and resolves to the key on submission.
2. **Download.** `GET /api/v1/storage/{token}` (`storage:read`) returns a time-limited URL, the file's extension and MIME type, and whether it opens in the browser (`inlineTypes`) or downloads.
3. **Task views.** TNSW issues each file in a task view as a token for the reader: read, plus submit when the reader may act on the step. A user's readable token lasts `storage.tokenTTLSeconds` (3600 when unset); a user's upload token can only be submitted and never expires; a machine client's token never expires.
4. **Agencies.** When `EXTERNAL_REVIEW` sends a submission to an agency, TNSW replaces each file with a read token for that agency's client. The agency stores those tokens, and its `storage.type: proxy` sends them to TNSW as `<A>_TO_NSW` when an officer opens a file. Officers' uploads go through the same proxy to TNSW's upload route. For a file an agency generates, its proxy reserves a key on TNSW's `POST /api/v1/internal/storage` (`storage:internalwrite`) and PUTs the content to the presigned URL itself, so agency pods need a network path to the bucket. That route accepts the extra types `storage.allowedInternalUploadTypes` grants that client: `text/html` for NPQS in the examples.

> [!WARNING]
> Removing a key from `storage.tokenKeyset` breaks every token it sealed, including the ones agencies store for good. Rotate by putting a new `kid:key` pair first and keeping the old ones.

Sources: [`platform/storage`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/README.md), [`platform/storage/fileaccess`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/fileaccess/README.md), [`internal/bootstrap/app.go`](../../internal/bootstrap/app.go), [`configs/config.example.yaml`](../../configs/config.example.yaml).

## Payments

Four pieces work together: core/payment (service, gateway registry, `payment_transactions`, callback handler), the `govpay` gateway in this repository, core/platform's payment package (references and settling the step) and the `PAYMENT` task type.

1. A `PAYMENT` step names the payee (`org_id` and `service_id`, such as `sltb` and `lab_fee`), the currency and optionally a reference format. The amount is the step's own, or an `amount` input from the workflow, which takes precedence. The step opens a checkout and parks in `PENDING_PAYMENT`.
2. The payment service draws the reference from `refid`: the fee's own format, or `<issuer>/payment_ref`, where `payment.referenceIssuer` names the issuer (`TNSW` when unset). GovPay+ is an instruction flow: the payer pays the reference through their bank's GovPay option.
3. GovPay+ calls the presentment route for what to show the payer, then the update route when the payment completes. The gateway accepts only the `webhook_client_id` client, decrypts the call with the key at `private_key`, and checks the sub-institution and service IDs against the payee's mapping under `payees`.
4. The payment service records the outcome and completes the step as `system` with `submit`. Every TNSW payment step's `authz` rule names only `system` and `submit`, so no trader, CHA or other client can act on a pending payment.

Payment events are not audited: the pinned core/payment takes no auditor, and the API logs `payment audit is not wired: service has no WithAuditor` at startup. It logs the same warning for `storage`, whose service takes no auditor either; storage uploads and downloads are still audited by the storage route handler. Sources: [`external-integration/payment/govpay/README.md`](../../external-integration/payment/govpay/README.md), [`platform/payment`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/payment/README.md), [`internal/bootstrap/app.go`](../../internal/bootstrap/app.go), [`cmd/server/config/config.go`](../../cmd/server/config/config.go).

## Notifications

Email and SMS go out through the `notification` step extension. The `notification.providers` section sets the senders: `email` (PingMailer's API) or `smtp`, and `sms` (GovSMS). With none set, the API logs `notifications disabled: notification.providers sets no provider` at startup and sends nothing; steps still complete.

A step template lists the extension, usually in the `POST_RESUME` phase, which sends in the background after the step is accepted. The recipient is the submitted form's `notifyRecipient` field; the message is inline text or a `template_id` whose Go templates read the task data. A failed send is logged and never stops the step. In TNSW's artifacts, the CHA selection step emails the contact address the trader gives. Source: [`platform/tasks/extensions/notify`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/extensions/notify/README.md).

## Audit, security and system logs

The API writes three streams, told apart by a `category` attribute. Retention, queries and alerting are in [Deploy and operate](deploy-operate.md).

| Stream     | What it holds                                                                                                                                                                                                                                                                                                                                                                                                                                    | Where it goes                                                          |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------- |
| `system`   | Every application log line, plus one line per request (except `GET /health`) with the caller, route, status and duration. On stdout, a line logged with a request's context carries its `trace_id` and `span_id`. No bodies, no `Authorization` header; the token in `/api/v1/callbacks/{token}` is redacted. Calls through `services` are logged at `debug` only, without query strings. At `debug`, `edgetrace` logs whole SLC Edge exchanges. | Stdout, and OTLP when logs are exported; filtered by `server.logLevel` |
| `security` | One line per 401, 403 or annotated denial: caller, route, status, reason.                                                                                                                                                                                                                                                                                                                                                                        | As `system`                                                            |
| `audit`    | Security-relevant actions: consignment creation and reads; task reads, drafts, submissions and claims (files added and removed, body size and SHA-256, never field values); storage upload preparation and downloads; SLC Edge callbacks (`CUSTOMS_EVENT`); admin reads and overrides. Each names its actor (`MEMBER` with `actorOU`, `ADMIN`, `SERVICE`, `SYSTEM`), and an event about a case carries its `caseID`.                             | OTLP only; not filtered by `server.logLevel`                           |

> [!WARNING]
> Without a logs endpoint (`otel.endpoint` or `otel.logs.endpoint`), audit records are kept nowhere. The API warns `otel log export is off: audit records (category=audit) are not retained` at startup.

Sources: [`platform/systemlog`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/systemlog/middleware.go), [`platform/securitylog`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/securitylog/event.go), [`platform/audit`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/audit/doc.go), [`internal/bootstrap/logging.go`](../../internal/bootstrap/logging.go), [`core/remote`](https://github.com/OpenNSW/core/blob/f8364bdf1042372554bf91bb6db5ee66f317dec2/remote/README.md).

## Traces and metrics

Every request but a health check gets an OpenTelemetry span whether or not export is on, so its trace ID always reaches `X-Trace-ID`, error bodies and the log lines written with its context; calls through `services` get a client span and send `traceparent`. A signal is exported when it has an endpoint: `otel.endpoint` sets one for traces, metrics and logs alike, and `otel.traces.endpoint`, `otel.metrics.endpoint` and `otel.logs.endpoint` set or override one signal's. The exported metrics are:

- HTTP server metrics, labelled with the route (`http.route`), and HTTP client metrics for calls through `services`;
- `nsw.workflow.*`: workflows and their nodes started and completed, with their durations, and nodes parked for an admin and resolved by one, with `scope` telling flows (`workflow`) from task workflows (`task`);
- Go runtime metrics, and `db.client.connection.*` for the database connection pool;
- `temporal_*`, the Temporal SDK client and worker metrics;
- `nsw.remote.*`: requests to each `services` entry, their duration and failed token fetches, by `remote.service`.

Sources: [`internal/bootstrap/app.go`](../../internal/bootstrap/app.go), [`core/telemetry`](https://github.com/OpenNSW/core/blob/9f4422ece4124627b00be61719add6abb98f5419/telemetry/README.md), [`platform/metrics`](https://github.com/OpenNSW/core/tree/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/metrics).

## How TNSW and an agency work together

TNSW hands work to an agency by starting one of its flows: a TNSW `EXTERNAL_REVIEW` step calls the agency's `POST /api/v1/internal/cases/{caseId}/flows` as `NSW_TO_<A>` with scope `workflow:inject`, passes a callback token for its own waiting step, and parks in `QUEUED_EXTERNALLY`. The agency's officers work the case in its officer portal, and the agency reads the trader's files from TNSW as `<A>_TO_NSW` ([Files](#files)). The agency's `notify_decision` step, an `AUTH_API_CALL` to its `tnsw` service, then posts the decision to TNSW's `POST /api/v1/callbacks/{callbackToken}` as `<A>_TO_NSW` with scope `task:write`, which completes TNSW's step. The request body, the replies for more information and the failure rules are in [Integrations](integrations.md); the `EXTERNAL_REVIEW` properties and the `authz` rules on both halves are in [Artifacts](artifacts.md). Sources: [`docs/agency.md`](../../docs/agency.md), [`platform/tasktypes`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasktypes/README.md).

## One consignment from start to finish

The figure follows a consignment of HS code `0801.11.90`, which needs a CDA export coconut certificate. Every agency's flow is described in [Business flows](flows.md).

```mermaid
sequenceDiagram
  accTitle: One consignment from start to finish
  accDescr: The trader creates a consignment and picks the CHA, the CHA selects HS codes, TNSW submits the CusDec to SLC Edge and receives its result, starts the CDA review, receives the decision by callback, then receives Customs events until the case finishes.
  autonumber
  participant P as Trader portal
  participant A as TNSW API
  participant E as SLC Edge
  participant C as CDA API
  P->>A: POST /api/v1/consignments
  P->>A: pick CHA, select HS codes
  A->>A: split starts five flows
  P->>A: submit the CusDec
  A->>E: verify, dispatch CusDec
  E->>A: CUSDEC_INTEGRATED
  A->>A: emit cusdec_assessed
  P->>A: submit the CDA application
  A->>C: start cda_officer_verification
  C->>A: decision on the callback token
  E->>A: later Customs events
  A->>A: every flow done: case FINISHED
```

_A consignment of HS code `0801.11.90`, showing only the Customs and CDA flows; the FCAU, NPQS and SLPA flows run alongside. The trader portal stands for both the trader and the CHA. SLC Edge's calls arrive on `POST /webhooks/slce`; the later events are `PAYMENT_CONFIRMED` (when duty is due), `WARRANTING_COMPLETED`, the dispatch-note events and `EXPORT_RELEASED`._

1. **Create.** `POST /api/v1/consignments` creates the case and consignment, records the trader company's OU as the `trader` party, and starts `trade-export`.
2. **Trade steps.** The trader picks the CHA (`CHA_PERSIST_WRITER` records the `cha` party), `REFID_GENERATOR` draws the CusDec registration number, and the CHA selects the HS codes. `HSCODE_SPLIT_BUILDER` maps `0801.11.90` to `cda-certificate-reg`, `fcau-health-certificate-reg`, `npqs-export-phytosanitary-reg`, `customs-workflow` and `slpa-ecdn-submission`, which a `SPLIT_TASK` node starts in parallel.
3. **Customs.** `CUSTOMS_CUSDEC_VERIFY` and `CUSTOMS_CUSDEC_DISPATCH` send the CusDec to SLC Edge, and the task then waits until a `CUSDEC_INTEGRATED` callback completes its waiting step. The Customs flow then emits the `cusdec_assessed` signal.
4. **Agency.** The CDA flow waits for that signal and takes the application; its `EXTERNAL_REVIEW` step starts `cda_officer_verification` on the CDA instance, and the decision comes back by callback. Payment and certificate steps follow.
5. **Later Customs events.** `PAYMENT_CONFIRMED` (when duty is due), `WARRANTING_COMPLETED`, the dispatch-note callbacks and `EXPORT_RELEASED` complete the Customs flow's waiting steps; the EFC approves the boat note meanwhile.
6. **Finish.** `trade-export` ends when every branch has ended, and the case becomes `FINISHED` once all its flows have completed.

Sources: [`tnsw/trade/trade_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/trade_workflow.json), [`transform.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/3-prepare_split_items/transform.json), [`tnsw/customs/customs_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/customs/customs_workflow.json), [`cda_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/cda/1-export-coconut-certificate-registration/cda_workflow.json), [`external-integration/customs/asycuda/handler.go`](../../external-integration/customs/asycuda/handler.go).

## Design decisions

Only decisions the repositories state, with the reason they give.

| Decision                                                                                          | Reason given                                                                                                                                                                                                                                                                                                                            | Source                                                                                                                                                                                                                                               |
| ------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Workflow and form content lives outside the code, in one-trade-artifacts, loaded at run time.     | Keeps the application free of one deployment's content: behaviour is configured through the artifacts, and the Go server is intentionally thin.                                                                                                                                                                                         | [`README.md`](../../README.md), [`Dockerfile`](../../Dockerfile)                                                                                                                                                                                     |
| TNSW stays backward compatible with released artifacts.                                           | A deployment upgrades TNSW without changing its artifacts. What artifacts need is added as something they opt in to; each artifacts release names the oldest TNSW release it works with.                                                                                                                                                | [`AGENTS.md`](../../AGENTS.md)                                                                                                                                                                                                                       |
| A flow keeps the manifest version it started on; published manifests and files never change.      | A deploy never changes the templates of a running flow. This holds only for a store of versioned manifests, such as the one `deploy-release.yml` fills for the `s3` loader; a `manifest.json` source has one version that changes in place. Pinning `artifacts.manifestVersion` rolls new flows back to the last good manifest.         | [`artifact/README.md`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/README.md), [`config.go`](../../cmd/server/config/config.go)                                                                           |
| One backend and one set of images run as TNSW or as an agency, chosen by `mode`, with no default. | An agency cannot start as TNSW by omission; an agency is a second release of the same chart, and only the configuration differs. Agency APIs reuse the NSW API's scope names because the backend checks those names in both modes.                                                                                                      | [`mode.go`](../../cmd/server/config/mode.go), [onboarding guide](../../docs/guides/onboarding-agency-mode-agencies.md)                                                                                                                               |
| Each deployment has its own database and Temporal namespace.                                      | So neither picks up the other's workflows.                                                                                                                                                                                                                                                                                              | [`compose.yml`](../../compose.yml)                                                                                                                                                                                                                   |
| Long-running work runs as durable two-tier workflows on Temporal, with bounded retries.           | Single-window applications span days or weeks and mix human steps with service calls. Retries stop after about 24 hours so an error that never clears parks for an admin instead of retrying forever.                                                                                                                                   | [core README](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/README.md), [`workflow.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/workflow.go)                          |
| Scopes are named in code, in the backend and the portal, not configured.                          | Scopes are part of the API contract: each route names the scope it requires and the portal shows each screen by the same name, so a scope is added, renamed or removed in both at once.                                                                                                                                                 | [`AGENTS.md`](../../AGENTS.md), [`scopes.go`](../../internal/scopes/scopes.go)                                                                                                                                                                       |
| Task writes are closed by default.                                                                | A step that forgets its rule is closed to everyone rather than open to anyone. Denied reads answer 404, so they cannot probe which task IDs exist.                                                                                                                                                                                      | [`app.go`](../../internal/bootstrap/app.go), [`readauthz.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/readauthz/readauthz.go)                                                                   |
| The server checks its config at startup, and required settings have no defaults.                  | A required setting left out fails at startup rather than when it is first used; optional ones take Go's zero value. Secrets enter only through `{{env:NAME}}` or `{{file:/path}}` placeholders; insecure TLS needs `APP_ENV=development`. Without the SLPA webhook secret TNSW could not hear SLPA's decisions, so it refuses to start. | [`config.go`](../../cmd/server/config/config.go), [`slpa/webhook/config.go`](../../external-integration/slpa/webhook/config.go)                                                                                                                      |
| Agencies keep no files, and callers hold tokens, never storage keys.                              | Officers see the documents traders uploaded through a proxy onto TNSW's storage; a token binds a file to its holder and its allowed actions.                                                                                                                                                                                            | [onboarding guide](../../docs/guides/onboarding-agency-mode-agencies.md), [`platform/storage`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/README.md)                                             |
| Logs carry no payloads, and audit is its own OTLP-only channel.                                   | Forms are JSON Schema driven, so field-level redaction cannot list every personal-data key. Audit records are kept out of the pod log.                                                                                                                                                                                                  | [`systemlog`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/systemlog/middleware.go), [`audit/doc.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/audit/doc.go) |
| Generic single-window code lives in OpenNSW/core; this repository holds the Sri Lanka specifics.  | nsw-srilanka is the deployer-specific repository: it wires Sri Lanka's service endpoints, payment gateway and agency configuration on top of the core engine.                                                                                                                                                                           | [`README.md`](../../README.md), [`platform/README.md`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/README.md)                                                                                             |
