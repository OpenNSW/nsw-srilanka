# Data

TNSW keeps data in PostgreSQL, Temporal, object storage and artifacts. This page covers where TNSW's data lives, the PostgreSQL schema and its migrations, the shape of the main records, and the reference data the running system depends on. A running flow is split between the database, which holds what the portals show, and Temporal, which holds the workflow variables and decides whether a step is still open, so the two are backed up and restored together.

## Six stores hold the data, and some data is not stored

Each TNSW or agency instance has a PostgreSQL database and a Temporal namespace of its own. In the example configs, the agencies keep their files in TNSW's object storage and share one ThunderID with TNSW.

```mermaid
flowchart TD
  accTitle: Where an instance keeps its data
  accDescr: The backend keeps its records in its own PostgreSQL database and Temporal namespace, files in object storage, and exports audit records, logs, metrics and traces over OTLP; identities come from ThunderID tokens and templates from the artifact store.
  tid["ThunderID<br/>OUs, users, roles, clients"]
  art["Artifact store<br/>templates, static data"]
  subgraph inst["One instance: TNSW, or each agency"]
    be["TNSW backend<br/>mode tnsw or agency"]
    pg["PostgreSQL<br/>cases, tasks, profiles"]
    tmp["Temporal namespace<br/>variables, node states"]
  end
  obj["Object storage<br/>files, by key"]
  otlp["OTLP collector<br/>audit, logs, metrics, traces"]
  tid -.->|token claims| be
  art -->|by manifest version| be
  be --> pg
  be --> tmp
  be --> obj
  be -.-> otlp
```

_Each instance (TNSW, or an agency in `mode: agency`) has its own database and Temporal namespace. ThunderID and the artifact store are only read; agencies keep their files in TNSW's object storage through `storage.type: proxy`, and audit records exist only where OTLP sends them._

| Store                                                                                             | Owner                                                                                                                                                                | Holds                                                                                                                                                                                                                                                                                                                              | Reached through                                                                                                                                                                                                                                                                                                                                                                                                                               | Backup notes                                                                                                                                                                                                                   |
| ------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| TNSW PostgreSQL database (`nsw_db` in the examples)                                               | The TNSW backend; one database per deployment                                                                                                                        | Cases and consignments, flows, tasks and their read roles, payments, reference ID counters, company and user profiles, Customs submissions, and the migrator's `__migrations`                                                                                                                                                      | The `db` section of `config.yaml`: one pgx connection pool shared by GORM and `database/sql`. The migrator and `otc` read the same section. [`internal/database/database.go`](../../internal/database/database.go)                                                                                                                                                                                                                            | Back up with Temporal's persistence at one point in time. An older copy restored over a live one sets the reference ID counters back.                                                                                          |
| Agency PostgreSQL databases (`cda_db`, `efc_db`, `fcau_db`, `npqs_db`, `sltb_db` in the examples) | Each agency instance: the same backend in `mode: agency`                                                                                                             | The agency's cases, flows, tasks, officer profiles and reference ID counters, in the same schema                                                                                                                                                                                                                                   | The agency's own `db` section. [`configs/agency/cda/config.yaml`](../../configs/agency/cda/config.yaml)                                                                                                                                                                                                                                                                                                                                       | As TNSW's, together with the agency's Temporal namespace                                                                                                                                                                       |
| Temporal persistence                                                                              | The Temporal server. The Helm chart does not deploy it; compose runs `temporalio/auto-setup:1.28.3` with its database (`DB_NAME=temporal`) on the shared PostgreSQL. | Every workflow execution and its history: workflow variables, node states and parks, timers, signals and split children. Task queues `INTERPRETER_TASK_QUEUE` (flows) and `MICRO_WORKFLOW_QUEUE` (tasks), in one namespace per instance: `default` in the TNSW examples, `cda`, `efc`, `fcau`, `npqs` and `sltb` for the agencies. | The `temporal` section: host, port, namespace, optional TLS. [`compose.yml`](../../compose.yml)                                                                                                                                                                                                                                                                                                                                               | Restore only together with the instance's database ([tasks](#a-task-row-is-a-read-model-temporal-holds-the-rest))                                                                                                              |
| ThunderID databases                                                                               | ThunderID 1.1.2                                                                                                                                                      | OUs, users and groups (`entity`); roles, applications, resource servers, flows and server config (`config`); sessions, consents and revoked tokens (`runtime_persistent`); short-lived state such as flow state and authorization codes (`runtime_transient`)                                                                      | TNSW never connects to them: it reads the tokens ThunderID issues. ThunderID's `database` setting picks SQLite files, its default, or PostgreSQL. [`default.json`](https://github.com/thunder-id/thunderid/blob/v1.1.2/backend/cmd/server/config/default.json)                                                                                                                                                                                | Back up the key material with the databases. In compose it is the `thunderid-certs` and `thunderid-secrets` volumes; without them ThunderID cannot decrypt the client secrets in `configdb.db`. See [ThunderID](thunderid.md). |
| Object storage                                                                                    | TNSW (`storage.type: local` or `s3`). The agencies use `storage.type: proxy` onto TNSW.                                                                              | Uploaded files and generated documents, each under a key `<uuid><ext>`, such as `<uuid>.pdf`                                                                                                                                                                                                                                       | The storage service: presigned S3 URLs, or for local disk the content routes under `/api/v1/storage` over `storage.local.baseDir` (`/app/bucket` in the image). [`core/platform/storage`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/README.md)                                                                                                                                           | TNSW deletes no file, so the store only grows. Keep every key of `storage.tokenKeyset` ([files](#files-keys-in-task-data-tokens-for-callers)).                                                                                 |
| Artifact store                                                                                    | The one-trade-artifacts releases ([Artifacts](artifacts.md))                                                                                                         | Manifests, workflows, task and step templates, forms, render configs, HTML templates and static data                                                                                                                                                                                                                               | `artifactLoader`: a GitHub repository ref, an S3 bucket (`s3://<bucket>/[<prefix>/]<bundle>`, filled by the artifacts' Deploy release workflow) or a local directory. Read-only. Files of versioned manifests are cached in memory (`artifacts.fileCacheBytes`, 64 MiB by default). [`deploy-release.yml`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/workflows/deploy-release.yml) | Releases are immutable and each release's `snapshot.tar.gz` holds every manifest version, so the store can be rebuilt from the GitHub releases. Never delete a manifest version.                                               |

TNSW stores none of the following:

- **Audit records** (`category=audit`) go out over OTLP only. With OTLP log export off, the server warns at startup that they are not retained ([`logging.go`](../../internal/bootstrap/logging.go)). See [Deploy and operate](deploy-operate.md).
- **System and security logs** go to standard output, and also to OTLP when log export is on. Metrics and traces are exported over OTLP, each when its own export is on.
- **A user's roles and scopes** come from each token. No table holds them.
- **Early SLC Edge callbacks** are held for retry in process memory for up to 24 hours, and a restart drops the pending ones ([`retry.go`](../../external-integration/customs/asycuda/retry.go)).
- **A node parked for admin intervention** is logged at error level and shown by the admin engine-status routes, which query Temporal. No table records a park in a top-level flow; a park inside a task's own workflow also sets the task's state to `ON_HOLD`.

## Each instance has its own database, built only by migrations

TNSW and every agency run the same image and apply the same migrations, each to a database of its own. In compose, the `db` container (PostgreSQL 16) holds `nsw_db`, a database for each agency (created by that agency's `<agency>-init` service) and Temporal's database.

The server opens one connection pool through `core/database` with the pgx driver and wraps it in GORM; the `database/sql` stores use the same pool ([`app.go`](../../internal/bootstrap/app.go)). Only the `postgres` driver is accepted, and `db.postgres.sslMode` and the three pool settings have no defaults ([Configuration](configuration.md)). The code reaches the tables in two styles:

- **GORM:** `internal/consignment`'s two write transactions, creating a consignment and recording its CHA; the Customs repositories and `parkedtask`, the SLPA webhook lookups, `core/payment` and `core/taskflow/store/gorm`.
- **database/sql:** `core/platform/profile/company`, `core/platform/profile/user`, the `caseflow`, `caseparty` and `cases` packages and the `workflowadmin` case service of `core/platform`, and `core/refid`'s PostgreSQL stores. `caseflow.CreateCase` and `caseparty.Assign` also run inside `internal/consignment`'s transactions, on the transaction's connection.

No code creates or alters a table at run time. TNSW runs no GORM AutoMigrate and does not call `core/refid`'s `MigrateSequence` or `MigrateRandom`. The core modules use the tables the migrations create, under the names their models give: `taskflow_tasks` and `taskflow_task_roles` (`core/taskflow`), `refid_sequences` and `refid_random_values` (`core/refid`'s defaults) and `payment_transactions` (`core/payment`). Core's models state the columns they need ("The table needs: …" in [`core/taskflow/store/gorm/model.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/taskflow/store/gorm/model.go)), so a core upgrade that reads a new column needs a migration in this repository first.

Agency mode builds none of the consignment routes, the company list or the Customs, SLPA and payment webhooks. With the current artifacts, an agency database fills `cases`, `case_flows`, `case_parties`, the two task tables, `user_records` and, where its flows generate references, the reference ID tables; its other tables stay empty unless an operator writes to them.

## Cases are the hub of the schema

A consignment is a case whose `type` is its flow. The `consignments` row under the same id is written but never read: it is kept for a rollback to an earlier release. Flows, parties and tasks carry the case id, and the profile tables join on the OU handle.

```mermaid
flowchart LR
  accTitle: Tables and how they refer to each other
  accDescr: Cases are the hub: consignments, flows and parties hold foreign keys to cases, and tasks and Customs submissions join on the case id.
  users[user_records]
  consignments[consignments]
  parties[case_parties]
  companies[company_records]
  flows[case_flows]
  cases[cases]
  roles[taskflow_task_roles]
  tasks[taskflow_tasks]
  cusdec[cusdec_declarations]
  dispatch[dispatch_notes]
  subgraph nokey["Tables with no key to another table"]
    standalone["payment_transactions,<br/>refid_sequences,<br/>refid_random_values"]
  end
  users -.->|ou_handle| companies
  consignments -->|"trader_company_id<br/>cha_company_id"| companies
  parties -.->|party_id| companies
  consignments --> cases
  parties -->|case_id| cases
  flows -->|case_id| cases
  roles -.->|task_id| tasks
  tasks -.->|case_id| cases
  cusdec -.->|case_id| cases
  dispatch -.->|case_id| cases
```

_Arrows point from a table to the one it refers to: solid lines are foreign keys in the schema, dashed lines are joins the code makes without one. A consignment shares its id with its case. `customs_house_agents`, `consignments.cha_id` and `customs_exchange_rates`, which nothing writes, are left out._

## Every table, column, key and index

The schema below is the state after the four migrations ([`000001_initial_schema.sql`](../../migrations/000001_initial_schema.sql), [`000002_company_roles.sql`](../../migrations/000002_company_roles.sql), [`000003_cases_type.sql`](../../migrations/000003_cases_type.sql), [`000004_add_customs_exchange_rates.sql`](../../migrations/000004_add_customs_exchange_rates.sql)). `timestamptz` stands for `timestamp with time zone`. Ids are text chosen by the application or, for companies, by the operator; no column uses a PostgreSQL sequence.

| Table                    | Holds                                                                              | Written by                                                                                                                   | Read by                                                                                                                                                                           |
| ------------------------ | ---------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `company_records`        | One row per company: name, OU handle, roles, details                               | `otc`, through `core/platform/profile/company`                                                                               | The company list, `/api/v1/users/me`, consignment creation and the flows a trader or CHA starts, `CHA_PERSIST_WRITER`, the check of `cha` search fields                           |
| `user_records`           | One row per user who has called the API                                            | The authentication middleware, through `core/platform/profile/user`                                                          | `/api/v1/users/me`, consignment creation, claim holder names                                                                                                                      |
| `customs_house_agents`   | Individual agents of a company                                                     | Nothing                                                                                                                      | Nothing: the server never builds `internal/profile/cha`'s service, the only code that reads it                                                                                    |
| `cases`                  | One row per case: name, type, state, creator, attributes                           | `core/platform/caseflow`, which `internal/consignment` calls to create a consignment's case; `internal/consignment` (`name`) | `core/platform/cases` (the consignment list and detail, an agency's case views), `core/platform/caseflow` (the attributes `EXTERNAL_REVIEW` sends), the admin case views          |
| `case_flows`             | One row per top-level workflow of a case                                           | `core/platform/caseflow`                                                                                                     | `core/platform/caseflow`, the admin views                                                                                                                                         |
| `case_parties`           | The party that holds each role on a case                                           | `internal/consignment` (`trader`, `cha`), `core/platform/caseflow` (an agency's own OU)                                      | Task authorization (`core/platform/caseparty`), `core/platform/cases`, the flows a trader or CHA starts (the `trader` party)                                                      |
| `consignments`           | A case's trade detail                                                              | `internal/consignment`: the row at creation, `cha_company_id` when the CHA is chosen                                         | Nothing: kept for a rollback; removing it is tracked in issue #1412                                                                                                               |
| `taskflow_tasks`         | One row per task: render state, active step, claim                                 | The `core/taskflow` task manager only                                                                                        | The task routes, the consignment and agency case details, the admin case view and engine status, `SLPA_CASE_CONTAINERS`, the SLC Edge callbacks (`parkedtask`), the SLPA webhooks |
| `taskflow_task_roles`    | The roles that may read each task                                                  | `core/taskflow`, with the task row                                                                                           | `core/taskflow`'s task listing by role, for the consignment detail and an agency's case detail                                                                                    |
| `refid_sequences`        | One counter per reference ID scope                                                 | `core/refid`                                                                                                                 | `core/refid`                                                                                                                                                                      |
| `refid_random_values`    | Every random reference value issued, per scope                                     | `core/refid`                                                                                                                 | `core/refid`                                                                                                                                                                      |
| `payment_transactions`   | One row per payment checkout                                                       | `core/payment`                                                                                                               | `core/payment`: reference validation and webhooks                                                                                                                                 |
| `cusdec_declarations`    | One row per CusDec submission SLC Edge accepted                                    | `CUSTOMS_CUSDEC_DISPATCH` and the SLC Edge callbacks (`external-integration/customs/asycuda/cusdec`)                         | The callbacks, `CUSTOMS_CASE_DECLARATION`                                                                                                                                         |
| `dispatch_notes`         | One row per Cargo Dispatch Note submission SLC Edge accepted                       | `CUSTOMS_CDN_DISPATCH`, `CUSTOMS_CDN_CANCEL` and the callbacks (`.../asycuda/cdn`)                                           | The same                                                                                                                                                                          |
| `customs_exchange_rates` | One row per currency: the LKR rate Customs publishes for a week                    | Nothing                                                                                                                      | Nothing: no route, step or command calls `internal/exchangerate`, the only code that reads or writes it                                                                           |
| `__migrations`           | One row per applied migration: `version` (primary key), `name`, `applied_at` (UTC) | The migrator                                                                                                                 | The migrator                                                                                                                                                                      |

`company_records`:

| Column       | Type         | Nullable | Default | Notes                                                                  |
| ------------ | ------------ | -------- | ------- | ---------------------------------------------------------------------- |
| `id`         | varchar(100) | no       |         | Primary key, chosen by the operator (`adam-pvt-ltd`)                   |
| `name`       | varchar(255) | no       |         | Display name                                                           |
| `ou_handle`  | varchar(255) | no       |         | Unique. The company's OU handle in ThunderID                           |
| `data`       | jsonb        | no       | `'{}'`  | Company details ([profiles](#user-and-company-profiles-and-cha-links)) |
| `created_at` | timestamptz  | yes      | `now()` |                                                                        |
| `updated_at` | timestamptz  | yes      | `now()` | Set by every write                                                     |
| `roles`      | text\[\]     | no       | `'{}'`  | Company roles such as `cha`; GIN index `idx_company_records_roles`     |

Referenced by `consignments.trader_company_id`, `consignments.cha_company_id` and `customs_house_agents.company_id`. In v1.3.1 the table has a `has_cha boolean NOT NULL DEFAULT false` column in place of `roles`.

`user_records`:

| Column                     | Type         | Nullable | Default             | Notes                                                    |
| -------------------------- | ------------ | -------- | ------------------- | -------------------------------------------------------- |
| `id`                       | varchar(100) | no       |                     | Primary key: a random UUID, the user id used across TNSW |
| `idp_user_id`              | varchar(255) | no       |                     | Unique. The ThunderID subject                            |
| `email`                    | varchar(255) | no       |                     | The `email` claim at the first request                   |
| `phone_number`             | varchar(20)  | yes      |                     | The `phone_number` claim                                 |
| `ou_id`                    | varchar(255) | no       |                     | The `ouId` claim                                         |
| `ou_handle`                | varchar(255) | no       |                     | The `ouHandle` claim; index `idx_user_records_ou_handle` |
| `data`                     | jsonb        | no       |                     | `{}` on insert; nothing writes it later                  |
| `created_at`, `updated_at` | timestamptz  | yes      | `CURRENT_TIMESTAMP` |                                                          |

`customs_house_agents`:

`id varchar(100)` primary key; `name varchar(255) NOT NULL`; `description text`; `email varchar(255)`; `company_id varchar(100) NOT NULL` referencing `company_records(id)`, index `idx_customs_house_agents_company_id`; `created_at` and `updated_at` `timestamptz NOT NULL DEFAULT now()`. No code writes it.

`cases`:

| Column       | Type         | Nullable | Default         | Notes                                                                                                                                                                              |
| ------------ | ------------ | -------- | --------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `id`         | text         | no       |                 | Primary key. A consignment's UUID in TNSW, and the same id in each agency the consignment reaches                                                                                  |
| `name`       | varchar(255) | yes      |                 | Set by `CHA_PERSIST_WRITER` in TNSW, by `flows.clients.caseColumns` in an agency                                                                                                   |
| `state`      | varchar(50)  | no       | `'IN_PROGRESS'` | Check `cases_state_check`: `IN_PROGRESS` or `FINISHED`; index `idx_cases_state`                                                                                                    |
| `created_at` | timestamptz  | no       | `now()`         | Index `idx_cases_created_at` (descending)                                                                                                                                          |
| `updated_at` | timestamptz  | no       | `now()`         |                                                                                                                                                                                    |
| `created_by` | text         | yes      |                 | The trader's user id in TNSW; null in an agency                                                                                                                                    |
| `attributes` | jsonb        | no       | `'{}'`          | Check `cases_attributes_check`: a JSON object. Values about the case that agencies may see                                                                                         |
| `type`       | varchar(50)  | yes      |                 | The case's kind, with no check constraint: in TNSW a consignment's flow, `EXPORT` from the create route; null for a case with no kind, such as an agency's. Index `idx_cases_type` |

`case_flows`:

| Column                     | Type        | Nullable | Default | Notes                                                                 |
| -------------------------- | ----------- | -------- | ------- | --------------------------------------------------------------------- |
| `workflow_id`              | text        | no       |         | Primary key: the flow's Temporal workflow ID                          |
| `case_id`                  | text        | no       |         | References `cases(id)`; index `idx_case_flows_case_id`                |
| `template_id`              | text        | no       |         | The workflow definition, such as `trade-export`                       |
| `status`                   | text        | no       |         | Check `case_flows_status_check`: `STARTING`, `STARTED` or `COMPLETED` |
| `payload`                  | jsonb       | yes      |         | The variables the flow started with; the API never returns it         |
| `created_at`, `updated_at` | timestamptz | no       | `now()` |                                                                       |
| `manifest_version`         | integer     | no       | `0`     | The artifact manifest version the flow runs on                        |

`case_parties`:

| Column                     | Type        | Nullable | Default | Notes                                                                      |
| -------------------------- | ----------- | -------- | ------- | -------------------------------------------------------------------------- |
| `case_id`                  | text        | no       |         | References `cases(id)` `ON DELETE CASCADE`                                 |
| `role`                     | text        | no       |         | A catalog role: `trader` or `cha` in TNSW, the agency's roles in an agency |
| `party_type`               | text        | no       |         | Check `case_parties_party_type_check`: `ou` or `user`                      |
| `party_id`                 | text        | no       |         | An OU handle for `ou`, a user id for `user`                                |
| `assigned_by`              | text        | yes      |         | The user id of whoever gave the role                                       |
| `created_at`, `updated_at` | timestamptz | no       | `now()` |                                                                            |

Primary key `(case_id, role)`, so a case has one party per role; index `idx_case_parties_party` on `(party_id, role)`.

`consignments`:

| Column                     | Type         | Nullable | Default | Notes                                                                                   |
| -------------------------- | ------------ | -------- | ------- | --------------------------------------------------------------------------------------- |
| `id`                       | text         | no       |         | Primary key; references `cases(id)`                                                     |
| `flow`                     | varchar(50)  | no       |         | Check `consignments_flow_check`: `IMPORT` or `EXPORT`. The create route writes `EXPORT` |
| `trader_id`                | varchar(100) | no       |         | The trader's user id                                                                    |
| `created_at`, `updated_at` | timestamptz  | no       | `now()` |                                                                                         |
| `trader_company_id`        | varchar(100) | no       |         | References `company_records(id)`                                                        |
| `cha_company_id`           | varchar(100) | yes      |         | References `company_records(id)`                                                        |
| `cha_id`                   | varchar(100) | yes      |         | References `customs_house_agents(id)`; never written                                    |

Indexes on `cha_company_id`, `cha_id`, `created_at` (descending), `flow`, `trader_company_id` and `trader_id`.

`taskflow_tasks` and `taskflow_task_roles`:

| Column                     | Type        | Nullable | Default | Notes                                                                           |
| -------------------------- | ----------- | -------- | ------- | ------------------------------------------------------------------------------- |
| `task_id`                  | text        | no       |         | Primary key: the parent's step ID, a UUID                                       |
| `task_type`                | text        | yes      |         | The task template's type; `SYSTEM` tasks are left out of the consignment view   |
| `state`                    | text        | yes      |         | The render state ([tasks](#a-task-row-is-a-read-model-temporal-holds-the-rest)) |
| `parent_workflow_id`       | text        | yes      |         | The workflow the TASK node ran in; indexed                                      |
| `task_workflow_id`         | text        | yes      |         | `task-wf-<task_id>`, the task's own workflow; indexed                           |
| `active_task_template_id`  | text        | yes      |         | The active step's step template                                                 |
| `case_id`                  | text        | no       | `''`    | Indexed                                                                         |
| `data`                     | jsonb       | yes      |         | The active step's data                                                          |
| `created_at`, `updated_at` | timestamptz | no       | `now()` |                                                                                 |
| `parent_step_id`           | text        | yes      |         | The parent's Activity to complete when the task ends                            |
| `active_step_id`           | uuid        | yes      |         | The run of the active step                                                      |
| `seq`                      | bigint      | no       | `0`     | Row version; guards every step write                                            |
| `claimed_by`               | text        | yes      |         | The claim holder's user id                                                      |
| `claimed_at`               | timestamptz | yes      |         | When the holder claimed it                                                      |
| `manifest_version`         | integer     | no       | `0`     | The manifest version the task resolves templates through                        |
| `task_template_id`         | text        | no       | `''`    | The task template the task started from                                         |

Indexes on `case_id`, `parent_workflow_id` and `task_workflow_id`, and two expression indexes, `((data -> 'so') ->> 'slug')` and `((data -> 'so') ->> 'service_order_no')`, for the SLPA webhooks, which find the parked task by its service order ([`slpa/webhook/tasks.go`](../../external-integration/slpa/webhook/tasks.go)).

`taskflow_task_roles`: `task_id text NOT NULL`, `role text NOT NULL`, `case_id text NOT NULL DEFAULT ''`; primary key `(task_id, role)`; indexes `idx_taskflow_task_roles_case_role` on `(case_id, role)` and `idx_taskflow_task_roles_role` on `role`. No foreign keys tie either table to `cases`.

`refid_sequences` and `refid_random_values`:

`refid_sequences`: `scope_key text` primary key, `counter bigint NOT NULL DEFAULT 0`, `updated_at timestamptz NOT NULL DEFAULT now()`. `refid_random_values`: `scope_key text NOT NULL`, `value text NOT NULL`, `issued_at timestamptz NOT NULL DEFAULT now()`, primary key `(scope_key, value)`. The store that uses them: [`core/refid/store/postgres/store.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/refid/store/postgres/store.go).

`payment_transactions`:

| Column                     | Type          | Nullable | Default | Notes                                                              |
| -------------------------- | ------------- | -------- | ------- | ------------------------------------------------------------------ |
| `id`                       | text          | no       |         | Primary key, a UUID                                                |
| `reference_number`         | varchar(255)  | no       |         | Unique. What the payer pays against                                |
| `session_id`               | varchar(255)  | yes      |         | The gateway's session                                              |
| `amount`                   | numeric(15,2) | no       |         |                                                                    |
| `currency`                 | varchar(10)   | no       |         |                                                                    |
| `status`                   | varchar(50)   | no       |         | `PENDING`, `SUCCESS`, `FAILED`, `CANCELLED` or `PAID_AFTER_CANCEL` |
| `payment_method`           | varchar(50)   | yes      |         | From the gateway's webhook                                         |
| `gateway_id`               | varchar(255)  | no       | `''`    | The payment method, such as `govpay`                               |
| `expiry_date`              | timestamptz   | no       |         | When the reference stops being payable                             |
| `gateway_metadata`         | jsonb         | yes      |         | Text pairs ([payments](#payments-and-reference-ids))               |
| `created_at`, `updated_at` | timestamptz   | yes      | `now()` |                                                                    |
| `callback_token`           | text          | no       | `''`    | Names the step a settlement completes                              |
| `org_id`, `service_id`     | text          | no       | `''`    | The payee; index `idx_payment_tx_payee` on both                    |

`cusdec_declarations` and `dispatch_notes`:

| Column                                          | Type        | Nullable | Default | Notes                                                                                 |
| ----------------------------------------------- | ----------- | -------- | ------- | ------------------------------------------------------------------------------------- |
| `id`                                            | text        | no       |         | Primary key, a UUID                                                                   |
| `edge_id`                                       | text        | no       |         | Unique index. SLC Edge's id for the submission                                        |
| `status`                                        | text        | no       |         | Indexed. See below                                                                    |
| `cusdec_year`, `cusdec_office`, `cusdec_serial` | text        | yes      |         | The ASYCUDA reference once integrated; index `idx_cusdec_ref` on these and the number |
| `cusdec_number`                                 | integer     | yes      |         |                                                                                       |
| `errors`                                        | jsonb       | yes      |         | Integration errors                                                                    |
| `created_at`, `updated_at`                      | timestamptz | no       | `now()` |                                                                                       |
| `case_id`, `workflow_id`                        | text        | yes      |         | The case and workflow the submission came from, so a callback finds the parked task   |

`dispatch_notes` has the same columns with `cdn_` in place of `cusdec_` and index `idx_cdn_ref`. Statuses: a declaration moves through `SUBMITTED`, `INTEGRATED`, `PAID`, `WARRANTED` and `RELEASED`, or ends `FAILED`; a dispatch note is `SUBMITTED`, `INTEGRATED`, `FAILED`, `ACKNOWLEDGED` or `CANCELLED` ([`cusdec/models.go`](../../external-integration/customs/asycuda/cusdec/models.go), [`cdn/models.go`](../../external-integration/customs/asycuda/cdn/models.go)). The protocol is in [Integrations](integrations.md).

`customs_exchange_rates`:

| Column                           | Type          | Nullable | Default | Notes                                                                                                                                     |
| -------------------------------- | ------------- | -------- | ------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `currency_code`                  | char(3)       | no       |         | Primary key, such as `USD`. Check `chk_customs_exchange_rates_currency_code`: three capital letters, not `LKR`                            |
| `rate`                           | numeric(18,6) | no       |         | The LKR value of one unit of the currency. Check `chk_customs_exchange_rates_rate`: above 0                                               |
| `effective_from`, `effective_to` | date          | no       |         | The first and last day the rate applies. Check `chk_customs_exchange_rates_effective_dates`: `effective_from` is not after `effective_to` |
| `source_url`                     | text          | no       |         | Where Customs published the rate                                                                                                          |
| `updated_at`                     | timestamptz   | no       | `now()` |                                                                                                                                           |

No foreign key and no other index. Nothing writes or reads the table, so it is empty in TNSW's database and in every agency's. [`internal/exchangerate`](../../internal/exchangerate) holds a store on it and a service that validates a week's rates and replaces every row with them in one transaction, unless they look wrong against the stored rates and the update is not forced; nothing calls either. Filling the table for SLTB is tracked in issue #1405.

## Migrations build the schema; an applied one never changes

The schema is the SQL in `migrations/` and nothing else. The standalone migrator from OpenNSW/tools (`migrator/cmd/migrate`) applies it and records each applied version in `__migrations`, running every migration in its own transaction ([`README.md`](../../README.md)).

```mermaid
flowchart TD
  accTitle: How migrations reach each database
  accDescr: The SQL files and the migrator pin build the tnsw-migrate image, which compose, the agency init services and the Helm hook Job run against their databases; the Migration Check tests every change on pull requests.
  subgraph repo["nsw-srilanka repository"]
    sql["migrations/<br/>NNNNNN_name.sql"]
    df["Dockerfile<br/>MIGRATE_VERSION pin"]
  end
  check["Migration Check<br/>apply and roll back"]
  img["tnsw-migrate image<br/>migrate up by default"]
  cm["compose migrate<br/>make dev, make deps"]
  ai["#lt;agency#gt;-init<br/>creates DB, namespace"]
  hj["Helm migration Job<br/>pre-install, pre-upgrade"]
  nswdb["nsw_db<br/>compose db service"]
  agdb["cda_db, efc_db, …<br/>same db service"]
  ddb["Deployment DB<br/>migration.config.db"]
  repo -->|on pull requests| check
  sql --> img
  df --> img
  img --> cm
  img --> ai
  img --> hj
  cm --> nswdb
  ai --> agdb
  hj --> ddb
```

_The `migrate` build target bakes the pinned migrator and `migrations/` into one image. Every runner applies the pending files with `migrate up` and records each in the database's `__migrations` table; the Migration Check applies the same files to a scratch PostgreSQL 16._

| File                                                                                              | What it does                                                                                                                                                                                                                                                                                      | Release         |
| ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------- |
| [`000001_initial_schema.sql`](../../migrations/000001_initial_schema.sql)                         | Creates the whole schema. It installs into an empty database only; its `@DOWN` drops every table.                                                                                                                                                                                                 | v1.3.1 and main |
| [`000002_company_roles.sql`](../../migrations/000002_company_roles.sql)                           | Adds `company_records.roles` (`text[]`, GIN-indexed), gives `{cha}` to every company with `has_cha`, and drops `has_cha`. `@DOWN` restores `has_cha` from the `cha` role and re-creates `data`, `created_at` and `updated_at` after it, keeping their values, so the column order matches 000001. | main only       |
| [`000003_cases_type.sql`](../../migrations/000003_cases_type.sql)                                 | Adds `cases.type` (`varchar(50)`, nullable), sets it from `consignments.flow` for every case that has a consignment, and indexes it (`idx_cases_type`). An agency's database gets the column empty. `@DOWN` drops the index and the column.                                                       | main only       |
| [`000004_add_customs_exchange_rates.sql`](../../migrations/000004_add_customs_exchange_rates.sql) | Creates `customs_exchange_rates` and its three checks; nothing fills the table. `@DOWN` drops it.                                                                                                                                                                                                 | main only       |

### File format

A file is named `NNNNNN_name.sql`: six digits, then a lower-case name of letters, digits and underscores. Versions run from `000001` with no gaps. A file holds an `-- @UP` block with at least one statement and an `-- @DOWN` block. The migrator accepts a file without `@DOWN`, but the Migration Check rolls back every new migration, so every new one here needs it. A statement for one driver goes under a `-- @postgres` or `-- @sqlite` marker nested in the block; any other `--@` line is a parse error. The `@UP` of 000002:

```sql
-- @UP
ALTER TABLE company_records ADD COLUMN roles text[] DEFAULT '{}' NOT NULL;
UPDATE company_records SET roles = '{cha}' WHERE has_cha;
CREATE INDEX idx_company_records_roles ON company_records USING gin (roles);
ALTER TABLE company_records DROP COLUMN has_cha;
```

### The migrator and its pin

The `Dockerfile` pins the migrator in two build arguments, `MIGRATE_PACKAGE=github.com/OpenNSW/tools/migrator/cmd/migrate` and `MIGRATE_VERSION=v0.1.0` (OpenNSW/tools tags it `migrator/v0.1.0`). The Makefile and the Migration Check read those two lines, and compose uses them unless `MIGRATE_VERSION` is set in the environment, so a bump is one edit ([`Dockerfile`](../../Dockerfile)). The `migrate` build target bakes the binary and `migrations/` into the `tnsw-migrate` image, whose default command is `migrate up`.

Its commands are `up`, `down` (rolls back the latest migration), `status` and `generate <name>`. It reads `db` and `migrationDir` (default `./migrations`) from the file `CONFIG_PATH` names, resolving every `{{env:…}}` and `{{file:…}}` placeholder in it. `db.driver` defaults to `sqlite`, so every config the migrator reads sets `driver: postgres`.

### Running migrations

```bash
# Scaffold the next file (no database needed)
make migration name=add_example_table

# Compose: the SQL is baked into the image, so rebuild it after adding a migration
docker compose build migrate
docker compose run --rm migrate status
docker compose run --rm migrate down

# Native: install the pinned migrator and run it on the server's config
go install "$(sed -n 's/^ARG MIGRATE_PACKAGE=//p' Dockerfile)@$(sed -n 's/^ARG MIGRATE_VERSION=//p' Dockerfile)"
set -a; . ./.env; set +a
CONFIG_PATH=./configs/config.yaml migrate up
```

- **Compose:** the `migrate` service ([`compose.yml`](../../compose.yml)) runs on `configs/config.docker.yaml`, and `api` waits for it to complete. Each `<agency>-init` service creates the agency's database and Temporal namespace if missing, then runs `migrate up` on the agency's config ([`compose.yml`](../../compose.yml)). `make clean` drops the volumes, and the next `make deps` migrates from scratch.
- **Kubernetes:** the Helm chart's migration Job (`migration.enabled`, off in the chart's defaults) is a `pre-install` and `pre-upgrade` hook running the `ghcr.io/opennsw/tnsw-migrate` image, whose tag defaults to `backend.image.tag`. A failed migration aborts the release and leaves the running server untouched; `migration.backoffLimit` defaults to 1. It reads its own config, `migration.config`, rendered into a hook ConfigMap, and gets only the secrets `migration.env` and `migration.envFrom` give it, nothing from `backend.env`. The chart refuses to render unless `migration.config.db.driver` is `postgres` ([`job.yaml`](../../deployments/helm/lk-tnsw/templates/migration/job.yaml)). Rollout order is in [Deploy and operate](deploy-operate.md).

```yaml
migration:
  enabled: true
  env:
    DB_PASSWORD:
      valueFrom:
        secretKeyRef: { name: nsw-secrets, key: db-password }
  config:
    db:
      driver: postgres
      postgres:
        host: <db-host>
        port: 5432
        user: <migrator-user>
        password: "{{env:DB_PASSWORD}}"
        name: nsw_db
        sslMode: require
```

The chart README recommends a migrator account that owns the schema and a server account that only reads and writes rows; it gives the default-privilege grants the server account then needs ([chart README](../../deployments/helm/lk-tnsw/README.md)).

### The Migration Check

[`migrations.yml`](../../.github/workflows/migrations.yml) runs on pull requests to `main` and `release/**` and in the merge queue, when `migrations/`, the `Dockerfile`, the workflow or its two scripts change. `check-migrations.sh` checks names and numbering, refuses an edited, renamed or deleted migration that exists on the base branch, and refuses any new migration on a `release/X.Y.x` branch. `test-migrations.sh` applies the migrations with the pinned migrator to PostgreSQL 16: once into an empty database, and once as an upgrade from the base branch in which each new migration is applied, rolled back, compared with the schema from before it (`pg_dump --schema-only`), and applied again.

### Rules

- Never edit, rename or delete a migration that has been merged. The migrator never re-runs an applied version, so an edit never reaches an existing database. Add a new migration.
- Every new migration has a `@DOWN` that restores the schema exactly; the check compares it.
- A patch release adds no migration. Migrations ship in minor and major releases from `main`.
- Note each migration in the pull request's Deployment Notes ([Build and release](build-release.md)).

## Consignments, cases, parties and flows

In TNSW a consignment is a case whose `type` is its flow. Its id is a UUID, which its `consignments` row shares. `POST /api/v1/consignments` reads the trader's user and company records and checks that the current manifest holds `trade-export`, then writes ([`consignment/service.go`](../../internal/consignment/service.go)):

1. in one transaction: the `cases` row (`type` `EXPORT`, `created_by` the trader's user id), the case's `trader` party (type `ou`, the trader company's OU handle, assigned by the trader) and the `consignments` row (flow `EXPORT`, the trader's user and company ids);
2. after the commit, the flow: a `case_flows` row (`STARTING`, the current manifest version, the starting variables), the trader company's name merged into `cases.attributes`, the `trade-export` workflow started in Temporal, and the row marked `STARTED`.

```mermaid
sequenceDiagram
  accTitle: Creating a consignment
  accDescr: Creating a consignment writes the case, its trader party and the consignment in one transaction, then records the flow, starts trade-export in Temporal and marks the flow started.
  autonumber
  participant T as Trader portal
  participant A as TNSW API
  participant P as PostgreSQL
  participant W as Temporal
  T->>A: POST /api/v1/consignments
  A->>P: read user and company
  A->>P: tx: case, trader party, consignment
  A->>P: tx: case_flows STARTING
  A->>W: start trade-export
  A->>P: case_flows STARTED
  A-->>T: 201 Created, detail
```

_Time runs down. Step 3 commits the case, its trader party and the consignment together, so a failure there leaves none of them. Steps 4 to 6 are `core/platform/caseflow`'s `StartFlow`, and step 4 also merges the trader company's name into `cases.attributes`. If the flow does not start, the API answers 500 and the consignment stays, with no tasks._

The list and detail find a consignment in `cases` and `case_parties` alone, through `core/platform/cases` ([`cases/repository.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/cases/repository.go)). A caller reads as their token's OU (`ouHandle`) in each of the roles `trader` and `cha` whose token role they hold, and a consignment is theirs when `case_parties` holds that OU in one of those roles. A list item is the case's id, name, `type` (as `flow`), state, `createdAt` and `updatedAt`, newest first. `updatedAt` is the case's: it moves when the case's state, name or attributes are written and when its CHA is chosen, not on each step. The detail adds, from the two task tables, the tasks whose `read.roles` name a role the caller holds the consignment in, except `SYSTEM` tasks. A consignment the caller does not hold answers 404, as a missing one does; neither read looks at `company_records`.

Nothing reads the `consignments` table. TNSW writes each consignment's row, and its `cha_company_id` once the CHA is chosen, so that a deployment rolled back to a release that lists consignments from that table finds them; removing the table is tracked in issue #1412.

A case's `state` follows its flows: `FINISHED` once every `case_flows` row is `COMPLETED`, `IN_PROGRESS` again when a new flow starts. `core/platform/caseflow` locks the case row while it decides, so two flows finishing at once cannot both leave it open. The state is a label: a finished consignment still takes new flows ([`caseflow/repository.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/repository.go)).

`case_parties` holds one party per role on a case. In TNSW the trader company's OU holds `trader` and the chosen CHA company's OU holds `cha`. In an agency, the agency's own OU (`flows.clients.ouHandle`) holds every role the client flow's task reads. Task authorization gives a user each role their token's `ouHandle` holds on the task's case ([`caseparty.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseparty/caseparty.go)).

`case_flows` has one row per top-level workflow. Its `workflow_id` is `<caseId>:<templateId>:<uuid>` unless the caller passes a stable one: the SLC Edge amendment flows pass their own, and an agency uses the `flowId` TNSW sends, its task id and the agency workflow's id joined by `-`. A retried start reuses the row, its manifest version and its payload. The attributes a consignment's case gets:

```json
{ "traderCompany": { "name": "ADAM PVT LTD" } }
```

Only the keys `consignment.SharedCaseAttributes` lists (`traderCompany`) are sent to agencies. The `trade-export` flow starts with the trader company record alone, under `traderCompany`. A flow a trader or CHA starts on the consignment (`POST /api/v1/consignments/{id}/flows`) also gets `consignmentId`, and its `traderCompany` is the company whose OU holds the case's `trader` party. The SLC Edge callbacks start `customs-cusdec-amended`, `customs-cdn-amended` and `customs-cusdec-cancelled` with `consignmentId`, the CusDec or CDN number and the amended document or the cancellation time. The payload of a flow a trader or CHA starts:

```json
{
  "consignmentId": "<case id>",
  "traderCompany": {
    "id": "adam-pvt-ltd",
    "name": "ADAM PVT LTD",
    "ouHandle": "adam-pvt-ltd",
    "roles": ["cha"],
    "data": { "tin_no": "<TIN>", "slpacmsuser_key": "<SLPA CMS key>" },
    "createdAt": "<time>",
    "updatedAt": "<time>"
  }
}
```

An agency's client flow starts with the names its released artifacts read, where `<workflow>` is the agency workflow the flow runs and `notification` is the input TNSW sent ([`bootstrap/agency.go`](../../internal/bootstrap/agency.go)):

```json
{
  "taskId": "<TNSW task id>-<workflow>",
  "taskCode": "<workflow>",
  "consignmentId": "<case id>",
  "notification": { },
  "callbackToken": "<token>"
}
```

> [!NOTE]
> The payload and the flow's Temporal variables hold a copy of the trader company record, `data` included. A later change to the company does not reach flows already started.

## A task row is a read model; Temporal holds the rest

`taskflow_tasks` has one row per task, that is, per run of a TASK node; only `core/taskflow`'s task manager writes it. Temporal completes each step exactly once and decides whether a step is still open; core's architecture guide calls the database "only ever a read model of it" ([`architecture.md`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/taskflow/docs/architecture.md)).

- **Identity:** `task_id` is the parent's step ID; `task_workflow_id` is `task-wf-<task_id>`; `parent_workflow_id` and `parent_step_id` name the parent node to wake when the task ends.
- **State:** A string for rendering. Plugins set their own, such as `PENDING_USER`, `QUEUED_EXTERNALLY`, `PENDING_PAYMENT` or `NOTIFIED`; the task manager writes `STARTING`, `STARTING_STEP`, `ADVANCING`, `COMPLETED`, `CANCELLED` and `ON_HOLD`.
- **Data:** The active step's mapped inputs (dot paths nested), what its plugin adds, and the step's submission or draft under its `output_namespace`. It is replaced, not merged, when the next step starts. Keys starting with `__`, such as `__command`, reach the workflow but are never stored. The row written at task start also holds `_task_id` and `_manifest_version`.
- **Guards:** `active_step_id` and `seq` change only in guarded statements, so a late write from an earlier step changes nothing.
- **Claims:** `claimed_by` is the holder's user id and `claimed_at` when they claimed; both stay after the task completes.
- **Read roles:** `taskflow_task_roles` holds the task template's `read.roles`, written with the task row in one transaction and never changed.

Only Temporal holds:

- the workflow variables, that is, everything earlier steps submitted, since a task row holds only its current step's data;
- each node's state, including a node parked in `AWAITING_ADMIN` with its park category and last error;
- gateway decisions, timers, signals and the child workflows of splits;
- the workflow's own audit trail ([`WorkflowInstance`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/manager.go)).

The admin engine-status routes read these from Temporal ([API](api.md)).

> [!WARNING]
> Restore the database and Temporal from the same point in time. A task row whose workflow is missing from Temporal can never complete a step, and a workflow whose task row is missing retries its step while the portals have nothing to show.

## Manifest versions pin templates and static data to a flow

`case_flows.manifest_version` and `taskflow_tasks.manifest_version` record the artifact manifest version current when the flow was recorded. Every task, form, render and static-data lookup of that flow resolves through it, so a new artifacts release never changes the templates under a running flow. New flows start on the highest published version, or on `artifacts.manifestVersion` when the config pins one ([`core/artifact`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/README.md)).

> [!NOTE]
> The pin holds only for a store of released manifests (`manifest_v1.json`, `manifest_v2.json`, …). A source with only `manifest.json`, such as a checkout of the repository, loads as version 1 and its files are read again on every use, so moving its ref changes templates under running flows. See [Artifacts](artifacts.md).

## Payments and reference IDs

`payment_transactions` has one row per checkout a `PAYMENT` step opens. `core/payment` writes it as `PENDING` before it calls the gateway, so a callback that races the gateway's answer still finds the row ([`core/payment/models.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/payment/models.go)). The GovPay protocol is in [Integrations](integrations.md).

- **`reference_number`:** Issued from a refid format: the fee's own when the step's `plugin_properties.reference` names one, otherwise `payment_ref` of the issuer `payment.referenceIssuer` names, `TNSW` when it is unset.
- **`org_id`, `service_id`:** The payee the step names, for example `sltb` and `levy_fee`. The gateway's ids are never stored: each reference validation and webhook resolves them from the payment section's current `payees`, so keep a payee mapped while references issued for it can still be paid.
- **`expiry_date`:** One year after the checkout opens. Following fee changes instead is tracked in issue #899.
- **`callback_token`:** Names the step the settlement completes; it is never sent to the gateway.
- **`gateway_metadata`:** The checkout's metadata (the task id, the method, the fee's reference format and one `reference_param.<name>` key per format parameter), then the gateway's transaction id and webhook time.

```json
{
  "task_id": "<task id>",
  "method_id": "govpay",
  "reference_issuer": "SLTB",
  "reference_id_type": "levy_payment_ref",
  "gateway_transaction_id": "<gateway transaction id>",
  "webhook_timestamp": "<time>"
}
```

The reference ID tables back `REFID_GENERATOR` steps and payment references ([`bootstrap/refid.go`](../../internal/bootstrap/refid.go)). A sequence keeps its last number in `refid_sequences`; a random format records every value it issues in `refid_random_values` to avoid repeats. Each row is keyed by the format's `scopeKey` template, filled in. The example TNSW config uses ([`config.example.yaml`](../../configs/config.example.yaml)):

| Issuer and format                            | Scope key template                                                 | Table                 |
| -------------------------------------------- | ------------------------------------------------------------------ | --------------------- |
| `TNSW` `payment_ref`                         | `{issuer}:{idType}`                                                | `refid_random_values` |
| `TNSW` `cusdec_registration_no`              | `{issuer}:{idType}`                                                | `refid_sequences`     |
| `CDA` `fee_payment_ref`                      | `{issuer}:{idType}:{exporterId}:{mainCategory}:{subCategory}`      | `refid_sequences`     |
| `SLTB` `blend_sheet_no`                      | `{issuer}:{idType}:{yyyy}` (a new counter each year, Asia/Colombo) | `refid_sequences`     |
| `SLTB` `levy_payment_ref`, `lab_payment_ref` | `{issuer}:{idType}`                                                | `refid_random_values` |
| `NPQS` `npqs_payment_ref`                    | `{issuer}:{idType}:{yyyyMM}` (a new counter each month)            | `refid_sequences`     |

Without a `refid` section, `REFID_GENERATOR` steps and payments fail and the server logs it at startup; a malformed section stops the server. The formats themselves are in [Configuration](configuration.md).

## Files: keys in task data, tokens for callers

Files have no table. The backend (`storage.type` `local` or `s3`) keeps each file under a key made of a random UUID and the file name's extension (the bare UUID when the extension would not make a valid key), and task data holds that key where a form's file field or a document step put it. Callers never see a key, only file tokens ([`core/platform/storage`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/README.md)).

- **Upload:** `POST /api/v1/storage` reserves a key and returns a token for the caller and a URL to send the file to. A user's upload token can only be submitted as a file field's value; on submission the server swaps it for the key.
- **Download:** `GET /api/v1/storage/{key}` takes a token and returns a URL valid for `storage.presignTTLSeconds`.
- **Tokens:** Compact JWEs (`dir` with `A256GCM`) sealed with `storage.tokenKeyset`, comma-separated `kid:key` pairs, newest first. A user's readable token lasts `storage.tokenTTLSeconds` (3600 by default); upload tokens and tokens issued to machine clients never expire ([`filetoken`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/filetoken/README.md)).
- **Generated documents:** `HTML_DOCUMENT_GENERATOR` and `REMOTE_FILE_ARCHIVER` store the file and write `{key, name, mime_type, size}` under the step's `output_namespace`.
- **Agencies:** An agency runs `storage.type: proxy` onto TNSW. Its files are in TNSW's storage, and its task data holds the tokens TNSW issued to its machine client.
- **Deletion:** TNSW mounts no delete route and deletes no file. A document generated again by a re-run, or left by a retried step, stays in storage with nothing referring to it.

> [!WARNING]
> Keep every key in `storage.tokenKeyset` for as long as the tokens it sealed must open. Agencies hold TNSW tokens that never expire, so dropping a key cuts them off from those files. To rotate, put a new key first and keep the old ones.

## User and company profiles and CHA links

### User profiles

The authentication middleware calls `GetOrCreateUser` on every authenticated user request. The first call inserts a `user_records` row keyed by the ThunderID subject, with a random UUID as its id and the token's `email`, `phone_number`, `ouId` and `ouHandle` claims; later calls return that id and change nothing ([`user/service.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/profile/user/service.go)). `data` is `{}` and nothing writes it. Roles are never stored.

`user_records.id` is the user id TNSW uses everywhere: `cases.created_by`, `consignments.trader_id`, `case_parties.assigned_by` and `taskflow_tasks.claimed_by`. A claim holder is shown by the email on this row.

> [!WARNING]
> Creating a consignment finds the trader's company through `user_records.ou_handle`, while listing and opening consignments use the token's `ouHandle` claim. A user moved to another OU in ThunderID keeps the old handle in this row, and their new consignments go to the old company. Update `ou_id` and `ou_handle` on the row when you move a user; no code does.

### Company profiles

`company_records` has one row per company that trades or acts as a CHA. The server only reads it; `otc` writes it ([`cmd/otc`](../../cmd/otc/main.go), procedure in [Onboarding](onboarding.md)):

- `otc company apply -f <file>` upserts every company in a JSON file by `id`, replacing its name, OU handle, roles and the whole `data`. It never deletes a company missing from the file, and it refuses unknown keys.
- `otc company add` and `otc company edit <id>` are interactive; `edit` asks for the name, OU handle and roles, then can replace the whole `data` in a text editor (`EDITOR`). `otc company list` and `view <id>` read.

```mermaid
flowchart TD
  accTitle: Company records and their readers
  accDescr: The operator writes company records from a JSON file with otc; the consignment routes, the CHA picker, the check of submitted CHA choices and CHA_PERSIST_WRITER read them, matched to users by the OU handle.
  unc["Customs UNCMPTAB<br/>field meanings"]
  json["companies JSON file<br/>roles, data"]
  otc["otc company apply<br/>upsert by id"]
  cr["company_records<br/>roles text[], data jsonb"]
  ou["ThunderID OU<br/>ouHandle claim"]
  routes["Consignment routes<br/>find by ou_handle"]
  picker["CHA picker<br/>companies?role=cha"]
  chaCheck["Submit check<br/>cha search fields"]
  writer["CHA_PERSIST_WRITER<br/>cha party, cha output"]
  unc -.-> json
  ou -.->|same handle| json
  json --> otc
  otc --> cr
  cr --> routes
  cr --> picker
  cr --> chaCheck
  cr --> writer
```

_The operator applies a JSON file whose `data` keys follow Customs' company fields; the server only reads the table. The `ouHandle` in the file must be the company's OU handle in ThunderID, or its users find no company._

`otc` ships in the `tnsw-api` image at `/usr/local/bin/otc` and connects with the `db` section of the file `CONFIG_PATH` names (default `configs/config.yaml`); every placeholder in that file must resolve. It also loads a `.env` file from the working directory when there is one, without overriding variables already set. In compose, the `seed-companies` service applies `configs/companies.json`, which `make setup` copies from [`companies.example.json`](../../configs/companies.example.json), on every `up` ([`compose.yml`](../../compose.yml)).

```json
{
  "companies": [
    {
      "id": "adam-pvt-ltd",
      "name": "ADAM PVT LTD",
      "ouHandle": "adam-pvt-ltd",
      "roles": ["cha"],
      "data": {
        "tin_no": "<TIN>",
        "address": "<address>",
        "tel": "<phone>",
        "contact_email": "<email>",
        "slpacmsuser_key": "<SLPA CMS key>",
        "agencies": { "cda": { "registration_number": "<number>" }, "customs": { "status": 1 } }
      }
    }
  ]
}
```

The file takes `roles`; v1.3.1 takes a `hasCha` boolean, which `apply` on main refuses as an unknown key.

`ou_handle` must equal the company's OU handle in ThunderID, the `ouHandle` claim of its users' tokens; `otc` uses the `id` when it is left empty. `roles` are trimmed and de-duplicated, and a blank role is refused. `cha` is the only role the code acts on: the CHA picker lists companies through `GET /api/v1/companies?role=cha`, the CHA selection step refuses with 400 a submitted `cha_company_id` that is not one of them (its `payload_schema` check of `cha` search fields), and `CHA_PERSIST_WRITER` refuses a company without it. v1.3.1 filters with `has_cha=true`.

Nothing checks the keys or types inside `data`. Its registration, tax, address, contact and status fields follow Customs' ASYCUDA company table (UNCMPTAB). The keys of [`companies.example.json`](../../configs/companies.example.json):

| Key                                 | Meaning                                                                                                                                                               | Read by the artifacts                    |
| ----------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------- |
| `br_no`, `vat_no`                   | Business registration and VAT numbers                                                                                                                                 | No                                       |
| `tin_no`                            | Taxpayer identification number, a string                                                                                                                              | Yes, also forwarded as the CHA's details |
| `tin_valid_from`, `tin_valid_to`    | TIN validity, RFC 3339 with `+05:30`; `null` means no end date                                                                                                        | No                                       |
| `address`, `address2` to `address4` | Address lines; `address` holds the whole address                                                                                                                      | `address`                                |
| `tel`, `fax`, `web`                 | Contact details, as strings so a leading `+` or zero stays                                                                                                            | `tel`                                    |
| `contact_email`                     | Contact email                                                                                                                                                         | Yes                                      |
| `slpacmsuser_key` (secret)          | The CMS client key SLPA issued to the company, sent as the `slpacmsuser-key` header on its SLPA calls ([`slpa/cms`](../../external-integration/slpa/cms/response.go)) | The SLPA workflows                       |
| `agencies.cda.registration_number`  | The company's CDA registration number                                                                                                                                 | The TNSW CDA flows                       |
| `agencies.customs.status`           | Customs company status as a JSON number: `1` active, `0` deactivated                                                                                                  | No                                       |

### CHA links

A consignment's CHA is its case's `cha` party. The trader picks the CHA company, and may name the consignment, in the trade flow's CHA selection step. `CHA_PERSIST_WRITER` ([`plugin_cha_persist.go`](../../internal/trade/plugin_cha_persist.go)) then checks that the company holds `cha` and records the choice through `consignment.CHAWriter` ([`cha.go`](../../internal/consignment/cha.go)), in one transaction: it sets `cases.name` from `consignment_name` when one was given, failing the step for an admin when the case does not exist, makes the company's OU the `cha` party in place of any earlier choice, and writes `consignments.cha_company_id`. Access is company-wide: every user of that OU with the CHA role can act, and no individual agent is recorded. The step outputs the CHA's details for the agency flows:

```json
{
  "cha": {
    "id": "adam-pvt-ltd",
    "name": "ADAM PVT LTD",
    "data": { "tin_no": "<TIN>", "tel": "<phone>", "contact_email": "<email>", "address": "<address>" }
  }
}
```

`cha_data_fields` in the step's `plugin_properties` is an allowlist, `["tin_no", "tel", "contact_email", "address"]` ([`1b-persist_cha`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/1b-persist_cha/transform.json)). Only listed fields holding a non-blank string go, so the SLPA key never reaches a trader's workflow this way. `customs_house_agents` and `consignments.cha_id` take no part.

## Reference data the running system needs

Besides user data, the system depends on the following. Static data lists are detailed in [the next subsection](#static-data-format-api-and-lists).

| Data                                                  | Source of truth and format                                                                                                                                                                                                                                                                                                      | Loaded                                                                                 | Updated by                                                                    | If missing or stale                                                                                                                                                                                |
| ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Static data: Customs code lists, HS codes, NPQS lists | `static_data` artifacts in one-trade-artifacts, JSON files listed in each bundle's manifest                                                                                                                                                                                                                                     | Per manifest version from the artifact store, served by `GET /api/v1/static-data/{id}` | The one-trade-artifacts maintainers, by a release ([Artifacts](artifacts.md)) | An id the manifest lacks is a 404, so the field shows no options, and a document that names it fails its step for an admin. A list that lags ASYCUDA's own tables offers codes Customs may refuse. |
| HS code to workflow mapping                           | `plugin_properties.mappings` and `replaces` of the split step ([`3-prepare_split_items`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/3-prepare_split_items/transform.json)): 124 codes, each mapped to the workflows it starts                                      | With the artifacts                                                                     | The one-trade-artifacts maintainers, by a release                             | A selected code with no mapping fails the split step. A code missing from `hs_codes` cannot be picked. See [Flows](flows.md).                                                                      |
| Company records                                       | `company_records`, written by `otc` from a JSON file or interactively                                                                                                                                                                                                                                                           | Per request                                                                            | The operator, with `otc` ([Onboarding](onboarding.md))                        | With no row for the user's OU, creating a consignment fails, and the consignment list is empty: only a company's OU becomes a party. A company without `cha` is not offered as a CHA.              |
| OUs, users and roles                                  | ThunderID resources                                                                                                                                                                                                                                                                                                             | As token claims: `ouHandle`, roles, scopes                                             | The ThunderID administrators ([ThunderID](thunderid.md))                      | An OU handle that differs from `company_records.ou_handle` acts as a missing company. A token role that differs from the catalog's mapping matches no logical role.                                |
| Catalog                                               | `catalog` in `config.yaml`: logical roles (`trader`, `cha`) to token roles, and clients to OAuth client ids                                                                                                                                                                                                                     | At startup                                                                             | The operator: a config change and restart ([Configuration](configuration.md)) | The server stops at startup if a client flow's task reads a role the catalog lacks.                                                                                                                |
| Reference ID formats and counters                     | Formats in `config.yaml` `refid`; counters in the two refid tables                                                                                                                                                                                                                                                              | Formats compiled at startup                                                            | The operator (formats); only the server (counters)                            | No section: `REFID_GENERATOR` steps and payments fail. A lost or restored counter issues numbers again.                                                                                            |
| Fees and payees                                       | `PAYMENT` steps' `plugin_properties` (`org_id`, `service_id`, `amount`, `currency`, `reference`), for example [sltb levy](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/sltb/2-levy_payment/payment.json); the `payees` of the payment section map each payee to GovPay ids | Artifacts per manifest version; config at startup                                      | The artifacts maintainers (fees); the operator (payees)                       | A payee no method maps refuses the checkout, and the validation and webhooks of references already issued for it fail. A workflow input `amount` overrides the artifact's.                         |
| CHA details allowlist                                 | `cha_data_fields` of `1b-persist_cha`                                                                                                                                                                                                                                                                                           | With the artifacts                                                                     | The one-trade-artifacts maintainers                                           | A field not listed never reaches the agency flows.                                                                                                                                                 |
| Values in code                                        | The ePhyto build reads a country as `Name - XX` or a bare two-letter code, maps only the full names Sri Lanka, India and Maldives, sends a blank or unrecognised origin as `LK` and a blank weight unit as `KGM` ([`ephyto/build.go`](../../external-integration/ephyto/build.go))                                              | Built in                                                                               | The TNSW maintainers, by a release                                            | A country given only by another full name resolves to no code. See [Integrations](integrations.md).                                                                                                |

## Static data: format, API and lists

Static data lists ship as artifacts of kind `static_data`, one JSON file each. [`schemas/staticdata.schema.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/schemas/staticdata.schema.json) defines the format: an object with a `data` array of at least one row. Each row has a non-empty string `const` (the value a form stores) and `title` (the label), an optional `parents` list for dependent fields, and any other keys with string, number or boolean values. Key names use letters, digits and underscores, and a row may not use `id` or `name`, which the trader portal sets from `const` and `title`. Every row of a file has the keys of its first row. Content under a published id and version never changes; new content ships as a new version.

```json
{
  "data": [
    { "const": "BHD", "title": "Bahraini Dinar" },
    { "const": "JPY", "title": "Japanese Yen" }
  ]
}
```

`GET /api/v1/static-data/{id}?manifestVersion=N` ([`core/staticdata`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/staticdata/README.md)) returns the file as stored, cached by the browser for a year as private and immutable. With `q`, `offset` or `limit` it returns one page of rows ranked on `searchKeys` (default `title,const`), keeping only rows whose `parents` include `parent` when it is given. An unknown id or version is a 404. On the server, an HTML document template prints a code's title with `{{ staticdata "<id>" <value> }}`.

```mermaid
flowchart TD
  accTitle: How static data reaches its readers
  accDescr: Static data files are released into manifest versions, deployed to the artifact store, loaded by TNSW per manifest version, served to the trader portal's pickers and to document templates, and used to check the search values a step submits.
  files["static-data files<br/>tnsw/*/static-data"]
  rel["Release workflow<br/>manifest_vN.json"]
  dep["Deploy release<br/>copies to S3"]
  store["Artifact store<br/>S3 bucket"]
  set["TNSW artifact Set<br/>per manifest version"]
  api["Static data API<br/>GET /api/v1/static-data/<br/>{id}?manifestVersion=N"]
  portal["Trader portal<br/>x-search pickers"]
  docs["HTML documents<br/>staticdata resolver"]
  sdCheck["Submit check<br/>static-data search fields"]
  files --> rel
  rel --> dep
  dep --> store
  store -->|read, cached| set
  set --> api
  api --> portal
  set --> docs
  set --> sdCheck
```

_Upper part: the artifacts maintainers release and deploy ([Artifacts](artifacts.md)). Lower part: TNSW serves each file as the task's manifest version lists it, so a running task keeps the list it started with; a document template prints a code's title on the server, and the submit check reads the same version of the list. A `github` loader on the repository, or a local checkout of it, reads `manifest.json` instead of released versions._

A form field names a list by id in its `x-search` keyword, and the trader portal asks this API with the task's manifest version; [Artifacts](artifacts.md) covers how a form uses a list. A step whose template lists the `payload_schema` extension refuses with 400 a submitted value that is not the `const` of a row of that list in the task's manifest version; drafts and read-only values are not checked ([`form-validation.md`](../../docs/guides/form-validation.md)). The portals check too (the trader portal and each officer portal, which share its build), before any action but a draft save or a `secondary_action`: it looks each value up in the same list, among the rows whose `parents` include the value of the field it depends on when that field is set, and refuses the action while a value is missing from those rows or could not be looked up. On an otherwise valid form, a click made while lookups are still running waits for them ([`FormRenderer.tsx`](../../portals/apps/trader-app/src/features/zone/components/renderers/FormRenderer.tsx), [`service.ts`](../../portals/apps/trader-app/src/features/static-data/service.ts)). The artifacts CI validates every file against the schema, checks that rows agree, and checks that every field and document names an id its manifest lists with the keys it uses ([`validate-staticdata.yml`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/workflows/validate-staticdata.yml) with [`check_static_data_rows.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/scripts/check_static_data_rows.py), [`validate-static-data-fields.yml`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/workflows/validate-static-data-fields.yml) with [`check_static_data_fields.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/scripts/check_static_data_fields.py), and [`check_static_data_refs.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/scripts/check_static_data_refs.py) for document templates).

Every static data list in the artifacts:

Paths are relative to `tnsw/` in [`tnsw/manifest.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/manifest.json). Every id is at version 1. Source tables come from the field descriptions and commit messages of one-trade-artifacts; a dash means the repository does not name one.

| id                                              | File                                                          | Rows   | Source                                                 | Used by                                |
| ----------------------------------------------- | ------------------------------------------------------------- | ------ | ------------------------------------------------------ | -------------------------------------- |
| `trade-hscode-selection--hs-codes`              | `trade/static-data/hs_codes.data.json`                        | 124    | The tea and coconut product codes the flows handle     | HS code selection                      |
| `customs-cusdec--declaration-procedures`        | `customs/static-data/declaration_procedures.data.json`        | 5      | UNMODTAB, export procedures 1, 2, 3, 8, 9              | CusDec box 1, SLTB application         |
| `customs-cusdec--office-codes`                  | `customs/static-data/customs_office_codes.data.json`          | 234    | UNCUOTAB                                               | CusDec boxes A and 29                  |
| `customs-cusdec--countries`                     | `customs/static-data/countries.data.json`                     | 248    | UNCTYTAB                                               | CusDec, CDN and SLTB country fields    |
| `customs-cusdec--delivery-terms`                | `customs/static-data/delivery_terms.data.json`                | 17     | UNTODTAB                                               | CusDec box 20                          |
| `customs-cusdec--mode-of-transport`             | `customs/static-data/mode_of_transport.data.json`             | 9      | UNMOTTAB                                               | CusDec box 25                          |
| `customs-cusdec--banks`                         | `customs/static-data/banks.data.json`                         | 73     | UNBNKTAB                                               | CusDec box 28                          |
| `customs-cusdec--extended-procedures`           | `customs/static-data/extended_procedure.data.json`            | 55     | The CPC list, export procedures only                   | CusDec box 37                          |
| `customs-cusdec--national-procedures`           | `customs/static-data/national_procedures.data.json`           | 549    | -                                                      | CusDec box 37                          |
| `customs-cusdec--port-of-entry-and-discharge`   | `customs/static-data/port_of_entry_and_discharge.data.json`   | 48,985 | UNLOCTAB                                               | CusDec box 27, CDN ports               |
| `customs-cusdec--sheds`                         | `customs/static-data/shed.data.json`                          | 13     | UNSHDTAB                                               | Location of goods                      |
| `customs-cusdec--supporting-document-codes`     | `customs/static-data/supporting_document_code_list.data.json` | 151    | UNATADTAB                                              | CusDec document references             |
| `customs-cusdec--scanned-document-codes`        | `customs/static-data/scanned_document_code_list.data.json`    | 122    | -                                                      | CusDec scanned documents               |
| `customs-cusdec--currencies`                    | `customs/static-data/currencies.data.json`                    | 191    | UNCURTAB                                               | CusDec and SLTB currencies             |
| `customs-cusdec--package-types`                 | `customs/static-data/package_type.data.json`                  | 307    | -                                                      | CDN kind of packages                   |
| `customs-cusdec--container-types`               | `customs/static-data/container_type.data.json`                | 604    | -                                                      | CDN container type                     |
| `npqs-apply-phyto-cert--importing-countries`    | `npqs/static-data/importing_countries.data.json`              | 219    | -                                                      | NPQS application and NPQS agency forms |
| `npqs-apply-phyto-cert--commodity-common-names` | `npqs/static-data/commodity_common_names.data.json`           | 283    | -                                                      | NPQS application and NPQS agency forms |
| `npqs-apply-phyto-cert--scientific-names`       | `npqs/static-data/scientific_names.data.json`                 | 5      | -; each row's `parents` are commodity names            | NPQS application                       |
| `npqs-apply-phyto-cert--plant-parts`            | `npqs/static-data/plant_parts.data.json`                      | 37     | -                                                      | NPQS product description               |
| `npqs-apply-phyto-cert--weight-units`           | `npqs/static-data/weight_units.data.json`                     | 33     | UN/ECE unit codes, passed on to the ePhyto certificate | NPQS net and gross weight              |
| `npqs-apply-phyto-cert--package-types`          | `npqs/static-data/package_types.data.json`                    | 80     | -; codes passed on to the ePhyto certificate           | NPQS package type                      |

The NPQS agency bundle has its own copies of the importing countries, commodity common names and scientific names under `npqs/static-data/` in the repository root, listed in `npqs/manifest.json`. The other agency bundles have no static data.

## Back up and restore the stores together

Procedures are in [Deploy and operate](deploy-operate.md). What the data requires:

- Back up an instance's database and its Temporal persistence at one point in time, and restore them together.
- Restoring a database to an earlier point sets the reference ID counters and the record of issued random values back, so later IDs can repeat ones already issued.
- Back up object storage with the databases that refer to its files: TNSW's holds keys and each agency's holds TNSW tokens. Files are never deleted, so a later copy of the storage covers an earlier database.
- Keep every `storage.tokenKeyset` key, and ThunderID's key material with ThunderID's databases.
- Keep the files applied with `otc`: company records exist only in the database and in those files.
- Audit records exist only where OTLP sends them; retain them there.
- The artifact store can be rebuilt from the artifacts' GitHub releases. Manifest versions run from 1 with no gaps, and a gap hides every later version.
