# Build & release

One Makefile builds TNSW; merging version.txt releases it. This page covers how to build, run, test, release and contribute to nsw-srilanka, and what a new owner must set up for its CI to work. The one thing to know: nobody tags by hand. Merging a pull request that changes `version.txt`, together with its `CHANGELOG.md` section, tags the merge commit and publishes the three images and the Helm chart at that version.

## Toolchain to install

Install these before `make setup`. Each version comes from the file named; every build and CI tool version is listed in [Dependencies](dependencies.md).

| Tool                                      | Version                        | Pinned in                                                                                                  | Needed for                                               |
| ----------------------------------------- | ------------------------------ | ---------------------------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| Go                                        | 1.27                           | `go.mod` (`go 1.27`, no toolchain line); the Dockerfile builds on `golang:1.27-alpine3.24`                 | The backend, `otc`, Go tests, `make migration`           |
| Docker with BuildKit, Compose v2          | Not pinned                     | The Dockerfiles use `FROM --platform=$BUILDPLATFORM`, which the legacy builder can't parse                 | The local stack, image builds, the link and prose checks |
| Node.js                                   | 24.15.0 or later               | `engines` in `portals/package.json`; `devEngines.runtime` names 24.22.2, which pnpm downloads when missing | The portals; `npx` for markdownlint and Prettier         |
| pnpm                                      | 12.16.1                        | `packageManager` in `portals/package.json`; `engineStrict` fails an install on pnpm older than 12          | The portals                                              |
| golangci-lint                             | v2; CI pins v2.14.0            | `.github/workflows/backend-ci.yml`                                                                         | `make lint`, the pre-commit hook                         |
| openssl                                   | Any                            | Not pinned                                                                                                 | The local GovPay+ key `make setup` generates             |
| gosec, govulncheck, gitleaks              | v2.27.1, v1.1.4, v8.30.1       | `Makefile`; `make tools` installs them                                                                     | `make vuln`, `make secrets`, the hooks                   |
| markdownlint-cli2, Prettier, lychee, Vale | 0.23.2, 3.9.9, 0.24.2, v3.24.0 | `Makefile`; run through `npx` or as Docker images                                                          | The docs checks                                          |

The Makefile also runs under Windows `cmd.exe` and Git Bash, with separate recipes for `cmd.exe`.

## Repository layout

The Go module is `github.com/OpenNSW/nsw-srilanka`. [Architecture](architecture.md) maps the packages inside `internal/` and `external-integration/`.

| Path                                 | Holds                                                                                                                                                                                                                                                                                                                                                    |
| ------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `cmd/server/`                        | The API server's `main.go` and its `config` package; each top-level `config.yaml` section is a field of `Config`.                                                                                                                                                                                                                                        |
| `cmd/otc/`                           | The `otc` CLI: `otc company add \| list \| view \| edit \| apply`, on the database a config's `db` section names.                                                                                                                                                                                                                                        |
| `internal/`                          | TNSW's own Go code: `bootstrap` (wiring and routes), `consignment`, `profile`, `tasks`, `trade`, `scopes`, `database`, `version`, and `exchangerate` (the Customs exchange rates; nothing calls it).                                                                                                                                                     |
| `external-integration/`              | The Customs, SLPA, GovPay+ and ePhyto integrations ([Integrations](integrations.md)).                                                                                                                                                                                                                                                                    |
| `api/`                               | Ten OpenAPI specs, edited by hand ([TNSW API](api.md)).                                                                                                                                                                                                                                                                                                  |
| `migrations/`                        | `000001_initial_schema.sql`, `000002_company_roles.sql`, `000003_cases_type.sql` and `000004_add_customs_exchange_rates.sql` ([Data](data.md)).                                                                                                                                                                                                          |
| `configs/`                           | `config.example.yaml` (native runs), `config.docker.example.yaml` (Compose), `companies.example.json`, and `agency/<agency>/` for `cda`, `efc`, `fcau`, `npqs` and `sltb`: `config.yaml`, `config.docker.yaml`, `<agency>.env`, `portal-config.js`, `branding.json`, `README.md`.                                                                        |
| `idp/`                               | ThunderID's `deployment.yaml`, `.env.example`, `README.md` and `bootstrap/`: `10-nsw-platform.yaml`, `15-tnsw-agency-clients.yaml`, five `20-agency-<agency>.yaml`, `90-sample-data.yaml` ([ThunderID](thunderid.md)).                                                                                                                                   |
| `deployments/helm/`                  | The `lk-tnsw` chart and `values-example.yaml`.                                                                                                                                                                                                                                                                                                           |
| `portals/`                           | A pnpm workspace: `apps/trader-app` (the trader portal, and the officer portal in agency mode) and a `Makefile`. The portal's shared components, design tokens and theming come from `@opennsw/*` npm packages ([Trying unreleased renderers](#trying-unreleased-renderers)). `apps/trader-app/workload.yaml` is an OpenChoreo descriptor nothing reads. |
| `test/`                              | `e2e/replay`, the replay suite, and `single_node`, a fixture nothing loads.                                                                                                                                                                                                                                                                              |
| `docs/`                              | `WORKFLOW_GUIDE.md`, `agency.md`, `guides/` (onboarding, branding, form validation), `diagrams/` and `reference/`, this technical reference.                                                                                                                                                                                                             |
| `.github/`                           | 18 workflows, `scripts/` (release, migration and Trivy helpers), `styles/` (the Vale vocabulary), issue and PR templates, `release.yml` (release-notes categories), `dependabot.yml`.                                                                                                                                                                    |
| `.githooks/`                         | `pre-commit` and `pre-push`.                                                                                                                                                                                                                                                                                                                             |
| `.agents/skills/`, `.claude/skills/` | The `draft-changelog` and `create-pull-request` skills for coding agents; the `.claude` copies point at `.agents`.                                                                                                                                                                                                                                       |
| Root files                           | `Makefile`, `Dockerfile`, `compose.yml`, `compose.override.yml`, `.air.toml`, `.env.example`, `version.txt`, `CHANGELOG.md`, `CONTRIBUTING.md`, `AGENTS.md`, `README.md`, `SECURITY.md`, `go.mod`, `go.sum`, and the settings of each check below.                                                                                                       |

## make setup prepares a clone

Run `make setup` once per clone. It never overwrites a file, so running it again is safe. [`Makefile`](../../Makefile)

1. It runs `make tools`: it stops if golangci-lint is v1 or missing (under `cmd.exe` it installs the latest when missing), then installs gosec, govulncheck and gitleaks with `go install`. Every target puts `$(go env GOPATH)/bin` first on the `PATH`.

2. It runs `git config core.hooksPath .githooks` and makes the hooks executable.

3. It copies each example file whose target does not exist yet:

   | Creates                                    | From                                 | Holds                                                                                                                                         |
   | ------------------------------------------ | ------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------- |
   | `.env`                                     | `.env.example`                       | The secrets the config files reference as `{{env:NAME}}`, and the host ports Compose publishes                                                |
   | `idp/.env`                                 | `idp/.env.example`                   | `ADMIN_USERNAME`, `ADMIN_PASSWORD`, `SAMPLE_USER_PASSWORD`, `M2M_CLIENT_SECRET` and the `SMTP_*` settings the IdP bootstrap is templated from |
   | `portals/apps/trader-app/public/config.js` | `config.example.js` beside it        | The trader portal's runtime config for local runs                                                                                             |
   | `configs/companies.json`                   | `configs/companies.example.json`     | The company records the `seed-companies` job applies                                                                                          |
   | `configs/config.yaml`                      | `configs/config.example.yaml`        | The server config for a native run, with `localhost` addresses                                                                                |
   | `configs/config.docker.yaml`               | `configs/config.docker.example.yaml` | The server config under Compose, with container hostnames                                                                                     |

4. It generates a 2048-bit RSA key pair with `openssl`: `certs/govpay/go_private.pem` and `go_public.pem`, skipped when either file exists or `openssl` is missing. It is for local use only; never register it with GovPay+. Compose mounts `certs/govpay` read-only into the `api` container.

Every created file is git-ignored and kept out of Docker build contexts by `.dockerignore`; the example values suit a local stack only. Nothing generates the IPPC hub's client certificate: put `nppo.crt` and `nppo.key` in `certs/ippc/` if you need the hub. What each setting means is in [Configuration](configuration.md).

## The local stack: make dev and make preview

Compose merges `compose.override.yml` into any bare `docker compose` command. The override turns the `api` and `trader-portal` services into hot-reloading containers, so a plain `docker compose up` gives the development stack; `-f compose.yml` runs the images the Dockerfiles build. `make dev` and `make preview` both export `APP_ENV=development`, the only value that lets a config's insecure-TLS settings start the server.

| Target                       | Runs                                                        | Use it to                                                                      |
| ---------------------------- | ----------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `make dev`                   | `docker compose up -d`                                      | Run everything, with hot reload for the API and the trader portal              |
| `make preview`, `make build` | `docker compose -f compose.yml up --build -d`, `... build`  | Build and run, or only build, the real images                                  |
| `make deps`                  | `docker compose up -d` with all but the twelve app services | Run the API or a portal on the host                                            |
| `make otel`                  | `docker compose --profile otel up -d openobserve`           | Start OpenObserve on `http://localhost:5080` as a local OTLP backend           |
| `make logs`, `ps`, `config`  | `logs -f`, `ps`, `config`                                   | Follow logs, list containers, print the merged Compose file                    |
| `make down`, `make clean`    | `down`, `down -v`                                           | Stop the stack; `clean` also deletes the volumes (databases, IdP state, files) |

> [!WARNING]
> A script that calls `docker compose` directly gets the hot-reload stack unless it passes `-f compose.yml`.

```mermaid
flowchart TD
  accTitle: The make dev stack
  accDescr: Under make dev, the browser loads TNSW's portal and five officer portals, whose APIs share one Postgres, Temporal and ThunderID, while one-shot jobs prepare them.

  BR["Browser"]

  subgraph tnsw["TNSW hot reload under make dev"]
    TP["trader-portal<br/>:5173<br/>Vite HMR"]
    API["api<br/>:8080<br/>air rebuild"]
  end

  subgraph agencies["Five agencies built images"]
    AAPI["#lt;agency#gt;-api<br/>:8081–8086<br/>mode: agency"]
    APORT["#lt;agency#gt;-portal<br/>:5174–5179<br/>APP_MODE agency"]
  end

  subgraph backing["Backing services"]
    direction LR
    DB["db<br/>:55432 (DB_PORT)"]
    TID["thunderid<br/>127.0.0.1:8090"]
    TMP["temporal<br/>:7233, stores in db"]
    TUI["temporal-ui<br/>:8233"]
    DB ~~~ TID
    TID ~~~ TMP
  end

  subgraph jobs["One-shot jobs exit when done"]
    direction LR
    J1["thunderid-db-init, thunderid-setup"]
    J2["migrate, seed-companies"]
    J3["#lt;agency#gt;-init ×5"]
    J4["trader-portal-config"]
    J1 ~~~ J2
    J3 ~~~ J4
  end

  API <-- "both ways" --> AAPI
  BR -- "trader portal" --> TP
  BR -- "officer portals" --> APORT
  TP -- "REST" --> API
  APORT -- "REST" --> AAPI
  API -- "nsw_db, namespace default" --> backing
  AAPI -- "#lt;agency#gt;_db, namespace #lt;agency#gt;" --> backing
  TUI --> TMP
  backing ~~~ jobs
```

_The `make dev` stack. The portals run in the browser and call their own APIs; TNSW and the five agencies share one Postgres, Temporal and ThunderID, each with its own database and namespace. The browser also signs in at `thunderid`. The one-shot jobs prepare the IdP, the databases and `config.js`, then exit._

| Service (container)                    | Built from                                                                             | On the host                                                     | Does                                                                                                                             |
| -------------------------------------- | -------------------------------------------------------------------------------------- | --------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `db` (`nsw-postgres`)                  | `postgres:16-alpine`                                                                   | `localhost:${DB_PORT}`: 55432 with the seeded `.env`, else 5432 | Holds `nsw_db`, each `<agency>_db` and Temporal's data                                                                           |
| `thunderid-db-init`, `thunderid-setup` | `ghcr.io/thunder-id/thunderid:1.1.2`                                                   | None                                                            | One-shot: seed the IdP's databases into an empty volume; generate its keys and import the image's documents and `idp/bootstrap/` |
| `thunderid`                            | The same image                                                                         | `http://localhost:8090`, loopback only; console at `/console`   | Signs users in and issues every token                                                                                            |
| `temporal`, `temporal-ui`              | `temporalio/auto-setup:1.28.3`, `temporalio/ui:2.48.0`                                 | `localhost:7233`, `http://localhost:8233`                       | Runs workflows; shows them                                                                                                       |
| `migrate` (`tnsw-migrate`)             | `Dockerfile`, target `migrate`                                                         | None                                                            | One-shot `migrate up` on `nsw_db`; `api` starts only after it succeeds                                                           |
| `seed-companies`                       | `Dockerfile`, default stage                                                            | None                                                            | One-shot `otc company apply -f configs/companies.json`, an upsert by id                                                          |
| `api` (`tnsw-api`)                     | `Dockerfile`; under `make dev`, `golang:1.27-alpine3.24` with air                      | `http://localhost:8080`                                         | The TNSW backend                                                                                                                 |
| `trader-portal-config`                 | `alpine:3.22`                                                                          | None                                                            | One-shot: creates `config.js` from `config.example.js` when missing                                                              |
| `trader-portal` (`tnsw-web`)           | `portals/apps/trader-app/Dockerfile`; under `make dev`, `node:24-alpine3.24` with Vite | `http://localhost:5173`                                         | The trader portal                                                                                                                |
| `<agency>-init`                        | `postgres:16-alpine` plus the Temporal CLI and the migrator                            | None                                                            | One-shot: creates `<agency>_db` and the `<agency>` namespace when missing, then runs `migrate up` on it                          |
| `<agency>-api`                         | `Dockerfile`, also under `make dev`                                                    | NPQS 8081, FCAU 8082, CDA 8083, EFC 8085, SLTB 8086             | The backend in `mode: agency`, on `configs/agency/<agency>/config.docker.yaml`                                                   |
| `<agency>-portal` (`<agency>-web`)     | The trader-app image, also under `make dev`                                            | NPQS 5174, FCAU 5175, CDA 5176, EFC 5178, SLTB 5179             | The officer portal, with the agency's `portal-config.js` and `branding.json`                                                     |

`BACKEND_PORT`, `TRADER_PORTAL_PORT`, `IDP_PORT`, `TEMPORAL_PORT`, `TEMPORAL_UI_PORT`, `DB_PORT` and `OPENOBSERVE_PORT` in `.env` move the host ports. The agency ports are fixed, because the portal configs and TNSW's `services` entries name them.

### Hot reload

- **api** mounts the repository at `/src`, installs air v1.65.3 once into the `go-bin` volume, and runs `air -c .air.toml`, which rebuilds and restarts the server a second after a `.go` file changes. air ignores `configs/`, `migrations/`, `portals/`, `bucket/` and `tmp/`; after a config change, run `docker compose restart api`.
- **trader-portal** mounts `portals/`, runs `pnpm install --frozen-lockfile`, then Vite on 5173 with hot module replacement. Its `node_modules` live in named volumes, so the host's native binaries never reach the container.
- The dev API runs from `/src`, so uploads land in the repository's git-ignored `bucket/` folder (`storage.local.baseDir: ./bucket`); under `make preview` they land in the `bucket_data` volume.
- The other services run images, not your source, even under `make dev`. Rebuild an agency after a change, for example with `docker compose up -d --build cda-api cda-portal`.

### Agency instances

CDA, EFC, FCAU, NPQS and SLTB run the same backend image in `mode: agency`, and the trader-app image as their officer portal. Their configs use the `local` artifact loader: Compose mounts `../one-trade-artifacts/<agency>`, or `<AGENCY>_ARTIFACT_LOCAL_ROOT` from `.env`, at `/app/artifacts`. Clone one-trade-artifacts next to this repository before `make dev`, or the agency APIs have no artifacts to load. TNSW itself reads `OpenNSW/one-trade-artifacts` at `main`, under `tnsw/`, through GitHub's REST API, which allows 60 requests an hour without a token. If loads start failing, set `artifactLoader.github.useRawHost: true`, or `artifactLoader.github.token` to `"{{env:ARTIFACT_GITHUB_TOKEN}}"` with the token in `.env`. How agency mode works is in [Architecture](architecture.md).

> [!WARNING]
> TNSW's `config.docker.yaml` reaches the agencies at `host.docker.internal:<port>`, and `compose.yml` declares no `extra_hosts`. Docker Desktop resolves that name; Docker Engine on Linux does not unless the `api` service gets `extra_hosts: ["host.docker.internal:host-gateway"]`. In this stack an agency also can't store a document it generates in TNSW (tracked in issue #1269).

### Signing in locally

`idp/bootstrap/90-sample-data.yaml` creates two sample companies as organization units, ADAM PVT LTD (`adam-pvt-ltd`) and EDWARD PVT LTD (`edward-pvt-ltd`), and these users with their group memberships. Each signs in with `SAMPLE_USER_PASSWORD` from `idp/.env`. The ThunderID console is at `http://localhost:8090/console`, with `ADMIN_USERNAME` and `ADMIN_PASSWORD` from the same file. The roles and scopes each group grants are in [ThunderID](thunderid.md).

| Usernames                                                                                                                                                                                                                                                                                                         | Groups                                                                                                             | Sign in at                                                    |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------- |
| `nswadmin`                                                                                                                                                                                                                                                                                                        | NSW Admins                                                                                                         | The trader portal, `http://localhost:5173`; lands on `/admin` |
| `suresh`                                                                                                                                                                                                                                                                                                          | Traders and CHA; in ADAM PVT LTD                                                                                   | The trader portal                                             |
| `gomesh`; `ramesh`                                                                                                                                                                                                                                                                                                | Traders; CHA. Both in ADAM PVT LTD                                                                                 | The trader portal                                             |
| `naresh`                                                                                                                                                                                                                                                                                                          | CHA; in EDWARD PVT LTD                                                                                             | The trader portal                                             |
| `cda_officer`, `efc_officer`, `fcau_officer`, `npqs_officer`, `sltb_officer`                                                                                                                                                                                                                                      | That agency's Officers group, such as CDA Officers; `cda_officer` is also in the ten CDA staff groups              | That agency's portal                                          |
| `cda_admin`, `efc_admin`, `fcau_admin`, `npqs_admin`, `sltb_admin`                                                                                                                                                                                                                                                | That agency's Admins group, such as CDA Admins                                                                     | That agency's portal                                          |
| `cda_application_reviewer`, `cda_payment_officer`, `cda_technical_support_officer`, `cda_certificate_authorizer`, `cda_processing_senior_officer`, `cda_marketing_senior_officer`, `cda_asycuda_officer`, `cda_application_reviewer_in_lieu`, `cda_certificate_authorizer_in_lieu`, `cda_asycuda_officer_in_lieu` | One CDA staff group each, such as CDA Application Reviewing Officers or CDA ASYCUDA Green Check Officers (In Lieu) | The CDA portal, `http://localhost:5176`                       |
| `nppo_assistant`, `nppo_inspector`, `nppo_officer`                                                                                                                                                                                                                                                                | NPPO Assistants, NPPO Inspectors, NPPO Officers                                                                    | The NPQS portal, `http://localhost:5174`                      |
| `fcau_director`, `fcau_assistant_director`, `fcau_food_drugs_inspector`                                                                                                                                                                                                                                           | FCAU Directors, FCAU Assistant Directors, FCAU Food and Drugs Inspectors                                           | The FCAU portal, `http://localhost:5175`                      |

## Native development and a local OpenNSW core

Run the API on the host for a debugger, or to build against an OpenNSW/core change that isn't released yet.

1. Run `make deps`. It starts every service except `api`, `trader-portal` and each agency's `-api` and `-portal`; the `migrate`, `seed-companies` and `<agency>-init` jobs still run. If `make dev` is running, stop its `api` container first, since it holds port 8080.

2. Load `.env`, which sets `CONFIG_PATH=./configs/config.yaml` and the secrets that file references, then start the server:

   ```bash
   set -a; . ./.env; set +a
   go run ./cmd/server
   ```

3. Keep `db.postgres.port` in `configs/config.yaml` equal to `DB_PORT` in `.env`; both examples say 55432.

An agency runs the same way from its own files: `docker compose run --rm cda-init` once, then source `configs/agency/cda/cda.env` and `go run ./cmd/server` (`configs/agency/cda/README.md`).

### Using a local OpenNSW/core

Go reads a `go.work` workspace when one exists, and `go.work` is git-ignored. Clone OpenNSW/core next to this repository, then:

```bash
go work init . ../core          # the root module
go work use ../core/platform    # each nested module you edit
go run ./cmd/server             # honours go.work
```

Everything that must build the pinned versions ignores the workspace: the Makefile sets `GOWORK=off` for `lint`, `tidy`, `test`, `vuln`, `test-e2e` and `migration`, and so do the Dockerfiles, the hooks and CI. Run `go test ./...` directly to test against the workspace. The dev `api` container passes `GOWORK` through from `.env` (default `off`) and mounts `${CORE_PATH:-../core}` at `/core`; `.env.example` documents `GOWORK=/src/go.work` for building against a local core inside it. A pull request still builds from `go.mod`, so the core change is merged and pinned first ([upstream changes](#changing-an-upstream-opennsw-module)).

## Portal development with pnpm

From `portals/`, run `pnpm install`, then `pnpm dev-trader`: Vite serves the trader portal on 5173, with `apps/trader-app/public/config.js` as its runtime config. `make -C portals dev-trader` first creates `config.js` from `config.example.js` when missing. Stop the `trader-portal` container first, or use `make deps`, which leaves it out. For an officer portal, put an agency's `portal-config.js` values in `config.js` (they set `APP_MODE: 'agency'`) and serve on that agency's portal port, which its `APP_URL` and the IdP's redirect URI name, for example `pnpm --filter trader-app exec vite --port 5176` for CDA.

| From `portals/`                             | Does                                                |
| ------------------------------------------- | --------------------------------------------------- |
| `pnpm lint`, `pnpm type-check`, `pnpm test` | ESLint, `tsc` without output, Vitest, in trader-app |
| `pnpm format:check`, `pnpm format`          | Prettier check; Prettier write, then `eslint --fix` |
| `pnpm build`                                | `tsc -b` and `vite build`                           |

Add a dependency with `pnpm --filter trader-app add <package>` and commit `pnpm-lock.yaml`, since CI and the image build install with `--frozen-lockfile`.

### Trying unreleased renderers

Forms render with `@opennsw/jsonforms-renderers` (`^0.22.0`), sign-in uses `@opennsw/auth` (`^0.1.1`), the generic components and the design tokens in `theme.css` are `@opennsw/ui` (`^0.2.0`), and `@opennsw/theme` (`^0.1.0`) paints a deployment's `branding.theme` into Radix's CSS variables. All four are published to npm from OpenNSW/ui-packages, and a change to one is made there. The repository has no script that links a local build.

1. Work on the renderers in a ui-packages clone first: `pnpm --filter @opennsw/jsonforms-renderers run dev` runs the package's own development app.
2. To see a change inside the trader portal, build the package (`pnpm --filter @opennsw/jsonforms-renderers run build`; its `exports` point at `dist/`), run `pnpm pack` in `packages/jsonforms-renderers`, and install the tarball for a native run with `pnpm --filter trader-app add <path-to-tarball>`. A packed tarball takes its peer dependencies, React, JSON Forms and Radix, from trader-app. `@opennsw/ui` and `@opennsw/theme` also build to `dist/`, which their `exports` point at, from `packages/ui` and `packages/theme`.
3. Don't commit the changed `package.json` or `pnpm-lock.yaml`; restore them with `git checkout`. The image build sees only `portals/` and installs from the lockfile, so a local tarball never reaches `make preview` or CI.

## Tests, and what CI leaves out

### Go unit tests

`make test` runs `go test -race -count=1 ./...` with `GOWORK=off`. Tests sit beside the code as `*_test.go` and use `testing`, Testify and go-sqlmock; they need no database, Temporal or IdP. The pre-push hook and **Test & Security** run the same command. No coverage threshold is set.

### Frontend tests

Vitest with jsdom and Testing Library. Tests sit beside the code as `*.test.ts` or `*.test.tsx` and import from `vitest`; no globals are configured. `pnpm test` runs them in trader-app, and **Quality Check & Build** runs them on every portals change.

### The replay suite

`test/e2e/replay` drives the whole backend through JSON flow files, with the engine from OpenNSW/core's `replay` module. The harness builds the app inside the test process with `bootstrap.Build` from `configs/config.example.yaml`, keeps the real authn middleware but signs its own tokens, and replaces agencies and GovPay+ with mocks.

```mermaid
flowchart TB
  accTitle: The replay test suite
  accDescr: The replay suite runs the TNSW app inside the go test process with a local JWKS and mock agency and gateway, against Postgres and Temporal from make deps and artifacts from GitHub.

  subgraph gotest["go test ./test/e2e/... with E2E=1"]
    RE["Replay engine<br/>core replay, flows/"]
    MG["Mock GovPay+<br/>govpay.json"]
    APP["TNSW app in process<br/>bootstrap.Build"]
    JWKS["Local JWKS<br/>signedauth_test.go"]
    MA["Mock agency<br/>fcau.json"]
  end

  PG["Postgres<br/>from make deps"]
  TMP["Temporal<br/>from make deps"]
  GH["GitHub raw host<br/>one-trade-artifacts<br/>main, tnsw/"]
  STOP["api container:<br/>stopped"]

  RE -- "requests, signed tokens" --> APP
  MG -- "webhook" --> APP
  APP -- "keys" --> JWKS
  APP <-- "injects, callbacks" --> MA
  APP ---> PG
  APP ---> TMP
  APP ---> GH
  JWKS ~~~ PG
  MA ~~~ TMP
```

_The replay suite runs the TNSW app inside the test process. It signs its own tokens against a local JWKS, and mocks stand in for agencies and GovPay+. It needs Postgres and Temporal from `make deps`, reads the artifacts at one-trade-artifacts `main`, and runs with the `api` container stopped._

1. Start the backing services with `make deps` (or `make dev`). `.env` must exist: the harness resolves the example config's placeholders from it.
2. Run `make test-e2e`. It stops the `api` container, whose Temporal workers would take the harness's tasks, sources `.env`, and runs `go test -v -count=1 -timeout 240s ./test/e2e/...` with `E2E=1` and `GOWORK=off`. Without `E2E=1` the tests skip, which is why `make test` passes with no services.

The flows are `trade_up_to_hscode.json`, `fcau_application_approve.json` and `consignment_flows.json`, each run by one `TestReplay_*` function in `runner_e2e_test.go`. Run one suite at a time, since the workers share fixed Temporal task queues. The harness reads artifacts from GitHub's raw-content host, which has no REST rate limit, and follows `main`: when an artifact change breaks a flow file, update the flow. To run offline, point `artifactLoader` in `configs/config.example.yaml` at a local clone without committing it. A new flow is a JSON file in `flows/` plus a `TestReplay_<Name>` function calling `runFlow`; a new agency, member or payment gateway needs only a JSON file under `configs/`. [`test/e2e/replay/README.md`](../../test/e2e/replay/README.md)

### test/single_node

A one-task workflow, `test-single-node-v1`, with its parent workflow, task template, task workflow, subtask template, form, render config and manifest. Nothing in the code, tests or CI loads it, and it can't be loaded as it is: its manifest lists paths from the repository root, such as `test/single_node/parent_workflow.json`, while every loader reads the manifest at its own root. Compose mounts `test/` read-only at `/app/test` in the `api` container.

### What CI leaves out

CI runs the Go and frontend tests, builds and scans the images, and checks the chart and the migrations ([CI workflows](#ci-workflows-the-merge-queue-and-required-checks)). No workflow runs the replay suite, starts the Compose stack, installs the chart in a cluster or imports `idp/bootstrap/` into ThunderID. ESLint runs but can't fail its job (tracked in issue #110), and gosec, govulncheck, pnpm audit and the dependency review are advisory. Run the replay suite locally before merging a change to workflows, tasks or integrations.

## Quality gates and git hooks

| Gate                     | Run it with                                                | Settings                                                          | Also runs in                                |
| ------------------------ | ---------------------------------------------------------- | ----------------------------------------------------------------- | ------------------------------------------- |
| Go, all                  | `make check`: tidy, fmt, lint, test                        | As below                                                          | Quality Gate, Test & Security               |
| Go format                | `make fmt` (`gofmt -w`)                                    | `gofmt` and `goimports` in `.golangci.yml`                        | pre-commit, Quality Gate                    |
| Go lint                  | `make lint`                                                | `.golangci.yml`                                                   | pre-commit (changed packages), Quality Gate |
| Tidy modules             | `make tidy`                                                | None                                                              | pre-commit, Quality Gate                    |
| Vulnerabilities          | `make vuln` (govulncheck)                                  | None                                                              | Go Vulnerability Check, advisory            |
| Secrets                  | `make secrets` (gitleaks over all history)                 | `.gitleaks.toml`: the default rules, example files allowed        | pre-commit (staged files), Secret Scan      |
| Markdown                 | `make mdlint`; `make mdlint-fix` fixes and aligns tables   | `.markdownlint-cli2.jsonc`                                        | pre-commit (staged files), Markdown Lint    |
| Links and anchors        | `make linkcheck` (lychee)                                  | `lychee.toml`                                                     | Link Check                                  |
| Spelling and term casing | `make prose` (Vale)                                        | `.vale.ini`, `.github/styles/config/vocabularies/TNSW/accept.txt` | Prose Check, advisory                       |
| Docs, all                | `make docs-check`: mdlint, linkcheck, prose                | As above                                                          | Docs CI                                     |
| Frontend                 | `pnpm lint`, `type-check`, `format:check`, `test`, `build` | `portals/apps/trader-app/eslint.config.js`, `portals/.prettierrc` | Quality Check & Build                       |

**golangci-lint.** [`.golangci.yml`](../../.golangci.yml) (v2 format) enables only `errcheck`, `govet`, `staticcheck`, `unused`, `misspell`, `godot`, `gosec`, `noctx`, `gocyclo` (over 15 fails) and `gocritic` (without `appendAssign`). gosec skips G304, G115 and G706, each with its reason in the file; test files are exempt from `errcheck`, `gosec` and `noctx`.

**Formatting.** `.editorconfig` sets tabs for Go and Makefiles, two spaces for JS, TS, JSON, YAML and TOML, and LF endings; `.gitattributes` stores text with LF. Prettier in `portals/` uses 120 columns, no semicolons, single quotes and trailing commas. Markdown keeps each paragraph on one line, so CHANGELOG paragraphs become clean release notes, and pads table columns.

**Links and prose.** lychee checks `#anchors` too. It skips private and Compose-only hosts, `example.com`, this repository's release-tag links and every GitHub pull request, issue and commit link; **Release version** checks the ones a release adds. When Vale flags a correct project word, add it to the TNSW vocabulary.

**Git hooks.** They warn and skip a step when gitleaks, golangci-lint or `npx` is missing; CI runs every gate either way.

| Hook         | Steps, in order                                                                                                                                                                              | Skip one with                                                                               |
| ------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| `pre-commit` | `gitleaks protect --staged`; `gofmt -l` on staged Go files; golangci-lint on their packages; `go build ./...`; the `go mod tidy` check; markdownlint on staged Markdown, read from the index | `SKIP_GITLEAKS`, `SKIP_FMT`, `SKIP_LINT`, `SKIP_BUILD`, `SKIP_TIDY`, `SKIP_MDLINT` set to 1 |
| `pre-push`   | `go test -race -count=1 ./...`                                                                                                                                                               | `SKIP_TESTS=1`                                                                              |

## CI workflows, the merge queue and required checks

Each code and docs workflow starts with a **Detect changes** job that diffs the pull request, or merge-queue entry, against its base. When none of its files changed, the other jobs skip, and a skipped required check counts as passed; if Detect changes fails, they run. The code, docs and secret checks run for pull requests into `main` and `release/**`; the title, label and version checks run for every pull request.

| Workflow                 | Runs on                                                                                                                                    | Does                                                                                                                                                 | Checks (required in bold)                                     |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| `auto-tag.yml`           | Push to `main` or `release/**` changing `version.txt`                                                                                      | Runs the release checks, tags the merge commit `vX.Y.Z`, dispatches `release.yml` on the tag                                                         | Tag and Release                                               |
| `backend-ci.yml`         | PRs and queue: Go code, module files, Dockerfile, `migrations/`, Makefile                                                                  | Tidy check, golangci-lint; `go test -race`, gosec to code scanning; govulncheck on PRs                                                               | **Quality Gate**, **Test & Security**, Go Vulnerability Check |
| `build-backend-dev.yaml` | Push to `main`: `cmd/`, `internal/`, `external-integration/`, `configs/`, module files, Dockerfile, `.dockerignore`; by hand               | Dev `tnsw-api` image                                                                                                                                 | None                                                          |
| `build-migrate-dev.yaml` | Push to `main`: `migrations/`, Dockerfile; by hand                                                                                         | Dev `tnsw-migrate` image                                                                                                                             | None                                                          |
| `build-portal-dev.yaml`  | Push to `main`: `portals/`; by hand                                                                                                        | Dev `tnsw-web` image                                                                                                                                 | None                                                          |
| `build-image-dev.yaml`   | Called by the three above                                                                                                                  | Builds one image for `linux/amd64` and `linux/arm64` and pushes it as `dev-<run>-<sha>`, unscanned                                                   | None                                                          |
| `chart-build-dev.yml`    | Push to `main`: `deployments/helm/`; by hand                                                                                               | Lints the chart with stand-in tags, pushes `lk-tnsw` `0.0.0-dev.<run>`                                                                               | None                                                          |
| `chart-validation.yml`   | PRs and queue: `deployments/helm/`                                                                                                         | Packages the chart as a release does (`0.0.0-ci.<run>`), lints and renders it with `values-example.yaml`; Helm v3.16.2                               | **Lint, Render & Package Helm Chart**                         |
| `docker-validation.yml`  | PRs and queue: `portals/`, Go code, module files, Dockerfile, `migrations/`, `configs/`, `.dockerignore`, `.trivyignore`, `trivy-image.sh` | Builds the three images without pushing, final stage uncached, and scans each with Trivy                                                             | Validate &lt;image> image, **Docker images**                  |
| `docs-ci.yml`            | PRs and queue: Markdown, docs settings, Makefile                                                                                           | `make mdlint`, `make linkcheck`, `make prose`                                                                                                        | **Markdown Lint**, Link Check, Prose Check (advisory)         |
| `image-scan.yml`         | Mondays 03:00 UTC; by hand                                                                                                                 | Trivy on each image's `latest` tag, results to code scanning; fails on a fixable CRITICAL, blocks nothing                                            | Scan &lt;image>                                               |
| `migrations.yml`         | PRs and queue: `migrations/`, Dockerfile, the check's scripts                                                                              | `check-migrations.sh`, then `test-migrations.sh` on `postgres:16-alpine` with the pinned migrator                                                    | **Migrations**                                                |
| `portals-ci.yml`         | PRs and queue: `portals/`                                                                                                                  | Frozen install, type-check, ESLint (can't fail), Prettier check, Vitest, build; on PRs, dependency review and `pnpm audit --prod --audit-level=high` | **Quality Check & Build**, Security Scan (advisory)           |
| `pr-labels.yml`          | PR opened, edited, reopened, pushed, labelled, unlabelled                                                                                  | Labels the PR from its title and author, then fails until it has a release-notes label                                                               | **Release notes label**                                       |
| `pr-title.yml`           | PR opened, edited, reopened, pushed                                                                                                        | Checks the title is a Conventional Commit                                                                                                            | **Conventional Commit Title**                                 |
| `release.yml`            | A pushed `v*.*.*` tag, or a dispatch with a version                                                                                        | The release ([Releasing](#releasing-versiontxt-and-changelogmd))                                                                                     | None                                                          |
| `secret-scan.yml`        | PRs into `main` and `release/**`; skips in the queue                                                                                       | gitleaks v8.30.1 over the PR's commits, findings redacted                                                                                            | **Secret Scan**                                               |
| `version-check.yml`      | PR opened, reopened, pushed; queue                                                                                                         | When `version.txt` changes, the checks the release will make; fails a `CHANGELOG.md` change without one                                              | **Release version**                                           |

### The merge queue

`main` merges through a merge queue, and these eleven checks must pass, on a maintenance branch too, without the queue: **Conventional Commit Title**, **Release notes label**, **Release version**, **Secret Scan**, **Quality Gate**, **Test & Security**, **Quality Check & Build**, **Docker images**, **Lint, Render & Package Helm Chart**, **Migrations** and **Markdown Lint**. The queue tests each PR as one squash commit on top of `main` and the PRs ahead of it. The code checks, Markdown Lint and Release version run again there when the combined change touches their files; the title, label and secret checks look at the PR itself and skip. [`CONTRIBUTING.md`](../../CONTRIBUTING.md)

```mermaid
flowchart TD
  accTitle: CI, merge queue and release workflows
  accDescr: A pull request passes its checks and the merge queue onto main; a push to main builds dev images, and a version.txt change tags the commit and runs release.yml.

  PR["Pull request<br/>to main"]
  CHK["PR checks<br/>11 required"]
  MQ["Merge queue<br/>re-tests on main"]
  MAIN["main<br/>squash commit"]
  DEV["Dev builds<br/>dev-#lt;run#gt;-#lt;sha#gt;"]
  TAG["auto-tag.yml<br/>tags vX.Y.Z"]
  REL["release.yml<br/>dispatched on the tag"]

  subgraph jobs["release.yml jobs"]
    direction LR
    RN["Release Notes<br/>checks the notes"]
    BP["Build and Publish<br/>×3: sha- tag, Trivy"]
    TI["Tag Images<br/>X.Y.Z, X.Y, X, latest"]
    DC["Digests + chart<br/>two parallel jobs"]
    GR["GitHub Release<br/>notes, digests"]
    RN --> BP --> TI --> DC --> GR
  end

  SCAN["image-scan.yml"]

  PR --> CHK --> MQ --> MAIN --> DEV
  MAIN -- "version.txt changed" --> TAG
  TAG --> REL
  REL --> RN
  TI -.-> SCAN
```

_A pull request passes its required checks, then the merge queue tests it again on top of `main`. A push to `main` that touches a build context publishes dev images or a dev chart; one that changes `version.txt` makes `auto-tag.yml` tag the commit and dispatch `release.yml`, whose jobs run in order in the `release.yml` jobs group. Only the highest release gets the `X` and `latest` tags, which `image-scan.yml` scans every Monday._

### Dev images and the dev chart

The `build-*-dev` workflows push `ghcr.io/<owner>/<image>:dev-<run>-<sha>` for both platforms, with that string as `BUILD_VERSION`. The dev chart, `0.0.0-dev.<run>`, sorts below every release, so `helm install` takes it only with `--devel` or `--version`. Its `appVersion` stays the `0.0.0` placeholder: set `backend.image.tag` and `frontend.image.tag` to dev tags when you install it.

> [!WARNING]
> With `migration.enabled`, `migration.image.tag` defaults to `backend.image.tag`. Each dev workflow counts its own runs and builds on different paths, so a backend dev tag rarely exists for `tnsw-migrate`. Set `migration.image.tag` to a `tnsw-migrate` tag that exists.

### Image scanning

Trivy scans each image through [`.github/scripts/trivy-image.sh`](../../.github/scripts/trivy-image.sh) in `docker-validation.yml`, in `release.yml` before any version tag is added, and weekly in `image-scan.yml`; a failing release scan stops the release. The policy, the release gate and the `.trivyignore` rule are in [Dependencies](dependencies.md).

## Images and the Helm chart

| Image          | Built from                                                                                                | Holds                                                                                                                                                                          | Runs as                          |
| -------------- | --------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------- |
| `tnsw-api`     | `Dockerfile`, stage `runtime` (the last, default stage), on `alpine:3.24`                                 | `/app/server`; `otc` at `/usr/local/bin/otc`; `/app/configs` with only the example templates; a group-writable `/app/bucket`. Exposes 8080; its `HEALTHCHECK` calls `/health`. | UID 1001, files owned by group 0 |
| `tnsw-migrate` | `Dockerfile`, `--target migrate`, on `alpine:3.24`                                                        | The OpenNSW/tools migrator (`MIGRATE_VERSION` v0.1.0) and `migrations/` at `/app/migrations`. Runs `migrate up` on the `db` section of the config at `CONFIG_PATH`.            | UID 1001                         |
| `tnsw-web`     | `portals/apps/trader-app/Dockerfile`, context `portals/`, on `nginx/nginx-unprivileged:stable-alpine3.24` | The Vite build and `nginx.conf` as a template; `config.js` is mounted at run time. Runs `apk upgrade`, exposes 8080, answers `/health` itself.                                 | UID 101                          |

Every build stage runs on `$BUILDPLATFORM`; the Go stages cross-compile with `CGO_ENABLED=0` and `GOWORK=off`, and the portal's output is the same on every platform. `builder` builds `server` and `otc` with `-X github.com/OpenNSW/nsw-srilanka/internal/version.version=${BUILD_VERSION}`; `migrate-builder` fetches the migrator in a throwaway module, so it never enters `go.mod`; the portal's builder runs `pnpm --filter trader-app build` with `VITE_APP_VERSION` from `BUILD_VERSION`. `BUILD_VERSION` is the version in a release, `dev-<run>-<sha>` in a dev build and `dev` locally; `/health` reports it as `version` and the portal footer shows it. No image holds a live config, secret or artifact: `.dockerignore` leaves out `.env*`, `idp/`, `certs/`, `bucket/` and every non-example file in `configs/`.

| Published by          | Where                                                                                                                                       | Tags                                                                                                                                                                                                                                |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `release.yml`         | `ghcr.io/<owner>/tnsw-api`, `tnsw-web`, `tnsw-migrate`; the owner is the repository owner in lower case, `opennsw` for OpenNSW/nsw-srilanka | `sha-<commit>` on every build; `X.Y.Z` and `X.Y`; `X` and `latest` on the highest release only; a pre-release gets `X.Y.Z` only. Each is a manifest list for `linux/amd64` and `linux/arm64`, with provenance and an SBOM attached. |
| `build-*-dev`         | The same repositories                                                                                                                       | `dev-<run>-<sha>`                                                                                                                                                                                                                   |
| `release.yml`         | `oci://ghcr.io/<owner>/charts/lk-tnsw`                                                                                                      | Chart `X.Y.Z` with `appVersion` `X.Y.Z`                                                                                                                                                                                             |
| `chart-build-dev.yml` | The same chart repository                                                                                                                   | `0.0.0-dev.<run>`                                                                                                                                                                                                                   |

The chart is released in lockstep with the app. `Chart.yaml` holds `0.0.0` placeholders that nobody bumps; `release.yml` packages it with `--version` and `--app-version` set to the release, image tags default to `appVersion`, and the `lk-tnsw.imageTag` helper fails a render that would use `0.0.0`. So chart X.Y.Z deploys the X.Y.Z images, and a chart-only change ships in the next release. Each GitHub Release attaches `release-digests.json`, mapping each image to its manifest-list digest, for a deployment pipeline to check. Installing is in [Deploy and operate](deploy-operate.md).

## Releasing: version.txt and CHANGELOG.md

`version.txt` holds the released version as its tag name, such as `v1.3.0`; `CHANGELOG.md` headings use the number alone, `## [1.3.0] - 2026-12-03`. The changelog follows Keep a Changelog 1.1.0 and SemVer, dates each release the day it merged in Sri Lanka time (UTC+05:30), keeps `## [Unreleased]` at the top and a compare link per version at the foot. A version's section holds, in order and when not empty, **TL;DR**, **Upgrade notes**, **Added**, **Changed**, **Fixed**, **Security** and **Known issues**, with absolute links, because the GitHub Release copies it.

On `main`, `version.txt` reads `v1.3.0` and `CHANGELOG.md` has no 1.3.1 section: v1.3.1 is released from `release/1.3.x`, and the next release PR from `main` copies its section in. That next release is a minor or major one, because it adds migrations `000002`, `000003` and `000004`, which a patch may not carry.

### Only a release PR writes CHANGELOG.md

A feature or fix PR never edits `CHANGELOG.md`, and **Release version** fails a PR that changes it without `version.txt`. What a deployer must do goes in the PR template's **Deployment Notes**: a migration, a new or changed setting, an IdP change. The release section is written from those notes by the `draft-changelog` skill (`.agents/skills/draft-changelog`). Its `collect.sh` lists every PR since the previous release with its labels and Deployment Notes, plus the diffs of migrations, `.env.example`, the Helm values, the scopes and `go.mod`. The skill edits only `CHANGELOG.md` and `version.txt`, and never tags, pushes or merges.

### Release-notes labels

Every PR needs one of these labels; `.github/release.yml` groups GitHub's generated PR list by them. `pr-labels.yml` adds `Type/New Feature` to a `feat` title, `Type/Bug` to a `fix` title and `breaking change` to a title with `!`, and gives PRs opened by bots `skip-changelog`. A fork's PR runs with a read-only token, so the check names the labels and a maintainer adds them.

| Label                                              | Release notes section                                                                                   |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| `breaking change`                                  | Breaking changes. Add it beside another label whenever deployers must act; never with `skip-changelog`. |
| `Type/New Feature`, `Type/Improvement`, `Type/Bug` | New features, Improvements, Bug fixes                                                                   |
| `Type/Task`                                        | Other changes, where anything unlabelled also lands                                                     |
| `skip-changelog`                                   | Left out: CI, tests, refactors and anything else deployers won't notice                                 |

### Cutting a release

1. Branch from `main` (the skill uses `chore/release-vX.Y.Z`). Set `version.txt` to `vX.Y.Z`, move `## [Unreleased]` under `## [X.Y.Z] - YYYY-MM-DD` dated the day the PR will merge in Sri Lanka (`TZ=Asia/Colombo date +%F`), and update the compare links at the foot.
2. Open the PR. **Release version** checks that the version is `v` plus SemVer and higher than the base branch's, that a maintenance branch releases only a patch of its line, that this change writes the section, that every linked pull request is merged and every linked issue and commit exists, and that the tag doesn't exist yet.
3. Merge it only when you mean to ship: the merge is the release. If the PR waited, fix the heading's date first; the release run warns when it differs from the merge day.
4. `auto-tag.yml` repeats the checks, tags the merge commit with an annotated `vX.Y.Z` and dispatches `release.yml` on the tag. It dispatches because a tag pushed with the workflow token starts no workflow.

| release.yml job                           | Does                                                                                                                                                                                                       | When it fails                                                                                                                                                                                                                                                          |
| ----------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Release Notes                             | Checks that `version.txt` names this version and this commit wrote its section; extracts the section; works out whether this is the highest release and which release precedes it in this commit's history | Nothing was built. Fix the cause in a new release PR.                                                                                                                                                                                                                  |
| Build and Publish (×3)                    | Builds each image for both platforms, final stage uncached; pushes it under its `sha-` tag only; scans that digest per platform and uploads the results                                                    | No image gets a version tag. A CVE in an Alpine package can clear on a re-run of the failed jobs, because the final stage is built without its cache. One in the code, or one accepted in `.trivyignore`, needs a new release, since the run builds the tagged commit. |
| Tag Images                                | Adds the version tags to the scanned digests once every image passed; refuses to move a version tag that points elsewhere                                                                                  | Re-run only the failed jobs: re-running all builds new digests, which this job then refuses.                                                                                                                                                                           |
| Collate Image Digests, Publish Helm Chart | Write `release-digests.json`; package, lint and push the chart                                                                                                                                             | Re-run the failed jobs.                                                                                                                                                                                                                                                |
| Create GitHub Release                     | Publishes "TNSW X.Y.Z": the CHANGELOG section, image digests, pull and `helm install` commands, then GitHub's list of PRs since the previous release. Only the highest release becomes GitHub's latest.    | Re-run the failed jobs.                                                                                                                                                                                                                                                |

A tag pushed by hand also starts `release.yml`, but releases only if `version.txt` and `CHANGELOG.md` at that commit agree with it. Never run `git push --tags`: a local clone can hold stale tags with release names.

### What a version number promises

- **Patch (X.Y.Z)**: drop-in fixes. No migration, no new required configuration, no breaking change.
- **Minor (X.Y.0)**: features and planned upgrades. It may break things or need downtime, always listed under Upgrade notes, and stays compatible with released workflow artifacts.
- **Major (X.0.0)**: milestones, and any release that drops compatibility with released artifacts.

Contracts released apart from TNSW, the artifacts and the external integrations, stay backward compatible. Elsewhere, a change that is easy to accept the old way, such as ignoring an old config key, warns for one minor release first; otherwise it fails fast with a clear error and an upgrade note. A TNSW release ships no artifacts and its notes never pin them: each one-trade-artifacts release names the oldest TNSW release it works with ([Artifacts](artifacts.md)). [`CONTRIBUTING.md`](../../CONTRIBUTING.md)

## Patch releases from release/X.Y.x

A patch ships fixes to the version a deployment runs while `main` holds work for the next minor or major release. The maintenance branches `release/1.2.x` and `release/1.3.x` exist; v1.3.1, the latest release, came from `release/1.3.x`.

1. **Fix main first.** The fix merges to `main` through a normal PR. If everything on `main` since the last release is a fix, release the patch from `main` and stop.
2. **Cut the maintenance branch**, once per line: a maintainer creates `release/X.Y.x` from the line's newest tag. Its protection matches `main`'s, without the merge queue.
3. **Backport each fix.** Branch from `release/X.Y.x` as `<type>/<issue>-<short-slug>-X.Y.x`, run `git cherry-pick -x <sha>` on the fix's squash commit, and open a PR into `release/X.Y.x` with the fix's title and label and "Backport of #N" under Related Issues.
4. **Release it.** A release PR into `release/X.Y.x` sets `version.txt` to the next patch and adds its CHANGELOG section. Merging it tags and releases the patch as on `main`.
5. **Bring the notes to main.** The next release PR on `main` copies in the sections of the patches released since, and leaves their fixes out of its own section.

```mermaid
gitGraph
  accTitle: Patch release from release/X.Y.x
  accDescr: A fix merges to main, a backport branch off release/X.Y.x cherry-picks it and merges back by PR, a release PR on the line releases vX.Y.1, and main's next release copies its notes.

  commit id: "tag vX.Y.0"
  branch release/X.Y.x
  commit id: "2 cut from the tag"
  branch "‹type›/‹issue›-‹slug›-X.Y.x"
  checkout main
  commit id: "1 fix merges to main"
  checkout "‹type›/‹issue›-‹slug›-X.Y.x"
  cherry-pick id: "1 fix merges to main" tag: "cherry-pick -x"
  checkout release/X.Y.x
  merge "‹type›/‹issue›-‹slug›-X.Y.x" id: "3 backport PR"
  commit id: "4 release vX.Y.1" tag: "tags X.Y.1 and X.Y"
  checkout main
  commit id: "5" tag: "next release copies notes" tag: "CHANGELOG section from vX.Y.1"
```

_Time runs left to right. The fix merges to `main` (1); `release/X.Y.x` is cut from the line's newest tag (2); a backport branch off it cherry-picks the fix and merges back by PR (3); a release PR on the line releases `vX.Y.1` (4); `main`'s next release copies that CHANGELOG section (5)._

A patch carries fixes and security updates only: the **Migrations** check refuses a new migration on `release/*`, and **Release version** accepts only `vX.Y.Z` of the branch's own line. A patch to an older line, such as 1.2.1 after 1.3.0, gets the `1.2.1` and `1.2` image tags only; the major tag, `latest` and GitHub's latest release stay with the highest release. Patch only the line the deployment runs: once it moves to a newer minor version, the old line gets no more patches.

## Contribution rules

From [`AGENTS.md`](../../AGENTS.md) and [`CONTRIBUTING.md`](../../CONTRIBUTING.md):

| Topic               | Rule                                                                                                                                                                                                                                                                                                                                                                                                                          |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Issues and branches | Create the issue first. Name the branch `<type>/<issue>-<short-slug>`, such as `chore/952-order-config-sections`, and settle the name before pushing: renaming a fork's branch closes its PR.                                                                                                                                                                                                                                 |
| Commits and titles  | Conventional Commits, such as `fix(storage): describe refused file type`, with `!` for a breaking change. PR titles follow the same format, and each PR lands as one squash commit.                                                                                                                                                                                                                                           |
| Pull requests       | Fill in every section of `.github/pull_request_template.md`: Summary, Type of Change, Changes Made, Testing, Checklist, Related Issues, Screenshots/Demo for UI changes, Deployment Notes, Additional Notes. Add a release-notes label. The `create-pull-request` skill fills the template for coding agents.                                                                                                                 |
| Tests               | A change that adds or changes behaviour brings tests in the same PR: each new or changed function, handler or component gets a test beside it for its main path, error paths and edge cases. A change that can't be tested that way, such as styling or wiring, says why under Testing.                                                                                                                                       |
| API contract        | Edit the spec in `api/*.openapi.yaml` in the same PR as any change to a path, parameter, field or status code, and grep `api/` for a field, since several schemas can carry it. A removed or renamed field goes in Deployment Notes with `!` in the title ([TNSW API](api.md)).                                                                                                                                               |
| Scopes              | Add, rename or remove a scope in `internal/scopes/scopes.go` and `portals/apps/trader-app/src/constants/scopes.ts` together, plus every other place that names it. Nothing checks that they match, and a mismatch hides portal screens without an error.                                                                                                                                                                      |
| Config sections     | Keep the top-level sections in this order: `mode`, `server`, `db`, `temporal`, `storage`, `authn`, `catalog`, `artifactLoader`, `artifacts`, `cors`, `services`, `payment`, `refid`, `notification`, `integrations`, `flows`, `otel`. It applies to both example configs, the agency configs, `backend.config` in the Helm values example and the `Config` struct. `AGENTS.md` says `consignment` where the code has `flows`. |
| Migrations          | `make migration name=<description>` creates the next `NNNNNN_name.sql` with `-- @UP` and `-- @DOWN` blocks, and the `@DOWN` must undo every schema change. Never edit an applied migration or add one on a maintenance branch ([Data](data.md)).                                                                                                                                                                              |
| Artifacts           | Keep TNSW compatible with every released artifact: add what artifacts need as something they opt in to, and never change how TNSW reads what they already use. Deployment Notes never ask for an artifacts release.                                                                                                                                                                                                           |
| Comments            | Describe the code as it is. Leave out earlier behaviour, renames, the PRs that changed it and words that mark a change over time; that history belongs in the commit message. Planned work goes in a `TODO(#NNN)` naming an open issue.                                                                                                                                                                                       |
| Style               | gofmt, goimports and `.golangci.yml`; Prettier with single quotes, no semicolons, trailing commas; PascalCase React components and `useX` hooks; the existing package boundaries and ESLint import rules.                                                                                                                                                                                                                     |
| Licence headers     | Don't add them; TNSW's licence policy is pending. OpenNSW/core is the opposite: it requires an SPDX header on every Go file.                                                                                                                                                                                                                                                                                                  |
| Security            | No credentials in commits; document placeholders in the example files. Report vulnerabilities through GitHub's private vulnerability reporting (`SECURITY.md`).                                                                                                                                                                                                                                                               |

## Changing an upstream OpenNSW module

TNSW builds on three repositories LSF maintains: OpenNSW/core (Go modules), OpenNSW/ui-packages (npm packages) and OpenNSW/tools (the migrator). A change TNSW needs there is made and merged there first; TNSW then moves its pin. `go.mod` has no `replace` directive and the builds ignore `go.work`, so a TNSW pull request builds exactly what `go.mod` pins: pin only what is merged upstream.

1. **Propose it upstream** in an issue or PR on that repository. Core holds only generic code; Sri Lanka-specific behaviour stays in nsw-srilanka. Core's own rules apply there: an SPDX header on every Go file, golangci-lint v2.15.0, core's CI.
2. **Develop against it locally** with a `go.work` workspace ([Native development](#native-development-and-a-local-opennsw-core)) or a packed ui-packages tarball ([Portal development](#portal-development-with-pnpm)).
3. **Pin the merged result**: a core module's tag when one covers the change, otherwise the merged commit on core's `main`; a published npm version; a migrator tag. The commands for each are in [Dependencies](dependencies.md) ("Moving an OpenNSW pin").
4. **Prove it.** Run `make check`, and the replay suite for a change to the engine, tasks or integrations. Commit `go.mod` and `go.sum` in the PR that needs the new code.

| Upstream                                                                                               | Pinned in                                                                                                                | Released as                                                                                                                                                                    |
| ------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| OpenNSW/core modules                                                                                   | `go.mod`, `go.sum`                                                                                                       | `<module>/vX.Y.Z` tags on some modules, pseudo-versions for the rest. Dependabot groups `github.com/OpenNSW/*` into one weekly PR.                                             |
| `@opennsw/jsonforms-renderers`, `@opennsw/auth`, `@opennsw/ui`, `@opennsw/theme` (OpenNSW/ui-packages) | `portals/apps/trader-app/package.json`, `pnpm-lock.yaml`                                                                 | npm, from a `<package-dir>-v<version>` tag; a maintainer approves each staged version. Bump with `pnpm --filter trader-app add @opennsw/<package>@^X.Y.Z`.                     |
| The migrator (OpenNSW/tools)                                                                           | `ARG MIGRATE_PACKAGE` and `ARG MIGRATE_VERSION` in the `Dockerfile`, which `make migration` and the Migration Check read | A `migrator/vX.Y.Z` tag; the Dockerfile takes the version without the prefix. The Migration Check also keeps a fallback to an older migrator package (tracked in issue #1374). |

Which bumps need more than a green CI run, and which pins move together, is in [Dependencies](dependencies.md).

## Repository settings the workflows need

The workflows need no repository secrets: every job authenticates with the run's `GITHUB_TOKEN` (`secrets.GITHUB_TOKEN` or `github.token`). No workflow reads a `vars.*` variable or uses an `environment:`. Whoever owns the repository sets these up; a new owner also changes the names that point at OpenNSW.

| Area               | What the workflows expect                                                                                                                                                                                                                                                                                                                                                                                    |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Token permissions  | Jobs request what they need: `contents: write` (push the tag, create the release), `actions: write` (dispatch `release.yml`), `packages: write` (images and charts), `security-events: write` (SARIF uploads), `id-token: write` (release attestations), `pull-requests: write` (PR labels). Jobs without a `permissions` block get the repository's default.                                                |
| Allowed actions    | If the organization limits actions, allow `actions/*`, `docker/*`, `azure/setup-helm`, `golangci/golangci-lint-action`, `securego/gosec`, `golang/govulncheck-action`, `github/codeql-action/upload-sarif`, `pnpm/action-setup`, `aquasecurity/setup-trivy`, `amannn/action-semantic-pull-request` and `softprops/action-gh-release`. Most are referenced by tag rather than commit (tracked in issue #359). |
| Packages           | Images and charts go to `ghcr.io/<owner>`, the repository owner in lower case, so they publish under whoever owns the repository. Give the repository write access to `tnsw-api`, `tnsw-web`, `tnsw-migrate` and `charts/lk-tnsw`, check where the existing `ghcr.io/opennsw` packages end up, and make sure the cluster can pull them: public packages, or `imagePullSecrets` in the chart.                 |
| Branch protection  | `main`: the merge queue and the eleven required checks, under their exact job names. `release/X.Y.x`: the same checks without a queue. A ruleset that protects `v*` tags must let GitHub Actions through, or `auto-tag.yml` can't push.                                                                                                                                                                      |
| Merge method       | Squash. The queue's checks treat `HEAD^` as the base of one squash commit per PR, and `collect.sh` finds each PR by the `(#N)` ending a first-parent commit subject.                                                                                                                                                                                                                                         |
| Labels             | Labels move with the repository. Keep the release-notes labels, `Type/Docs` (an issue template) and Dependabot's `dependencies`, `go`, `javascript`, `github_actions` and `docker`.                                                                                                                                                                                                                          |
| Dependabot         | `.github/dependabot.yml` runs weekly on Mondays for Go modules (`/`), npm (`/portals`), GitHub Actions and Docker base images (`/` and `/portals/apps/trader-app`), grouping related packages. Security Scan's dependency review needs the dependency graph turned on.                                                                                                                                       |
| Security reporting | Turn on private vulnerability reporting, where `SECURITY.md` sends reporters.                                                                                                                                                                                                                                                                                                                                |

> [!WARNING]
> The gosec SARIF upload in the required **Test & Security** job has no `continue-on-error`. On a private repository, code scanning needs GitHub's Code Security; without it the upload fails, and so does every backend pull request.

### Names that point at OpenNSW

- `deployments/helm/lk-tnsw/values.yaml`: the default image repositories under `ghcr.io/opennsw/`; `_helpers.tpl`: the chart URL in the `lk-tnsw.imageTag` error.
- The `org.opencontainers.image.source` labels in both Dockerfiles. Release builds set the label from the repository; dev builds keep the Dockerfile's.
- `lychee.toml`'s patterns for this repository's release-tag links; the absolute and compare links in `CHANGELOG.md`.
- The skills: `REPO=OpenNSW/nsw-srilanka` in `collect.sh`, and the canonical repository in `create-pull-request`.
- `artifactLoader.github.owner: OpenNSW` in both example configs, the Helm values example and the agency configs' commented blocks, once one-trade-artifacts moves too.
- The Go module path `github.com/OpenNSW/nsw-srilanka`, also in the Dockerfile's `-X` flag. Nothing imports this module, so it can stay.
