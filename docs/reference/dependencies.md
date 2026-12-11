# Dependencies

TNSW pins its code dependencies; the operator picks service versions. This page lists what TNSW uses but does not build: the services it runs against, the images it publishes, the OpenNSW modules, Go and frontend packages, build and CI tools, external systems and licences, with the file that pins each version and how each one moves. The repository pins service versions only for local development and CI. The Helm chart deploys TNSW's three images and nothing else, so the deployment chooses its own PostgreSQL, Temporal, ThunderID, object storage and telemetry backend.

## Four layers: TNSW code, OpenNSW modules, libraries, services

TNSW's own code sits on OpenNSW modules that LSF maintains, which in turn pull in third-party libraries; those libraries talk to services the deployment runs. This repository pins the first three layers in `go.mod`, `portals/pnpm-lock.yaml` and the `Dockerfile`. It pins services only for its local stack and CI.

```mermaid
flowchart LR
  accTitle: TNSW dependency layers
  accDescr: TNSW's backend, integrations, portal and Dockerfile use OpenNSW modules, which use third-party libraries such as the Temporal SDK, the AWS SDK and oidc-client-ts, which connect to the Temporal server, S3 storage, ThunderID and other services the operator runs.
  subgraph tnsw ["TNSW code (this repository)"]
    backend["Backend<br/>cmd/, internal/"]
    integ["Integrations<br/>external-integration/"]
    portal["Trader portal<br/>portals/"]
    docker["Dockerfile<br/>MIGRATE_VERSION"]
  end
  subgraph opennsw ["OpenNSW modules (go.mod, npm, Dockerfile)"]
    coreroot["core (root)<br/>workflow, taskflow"]
    platform["core/platform<br/>application layer"]
    coremore["21 more core modules<br/>storage, remote, …"]
    npm["@opennsw/* on npm<br/>renderers, auth"]
    migrator["tools migrator<br/>tnsw-migrate image"]
  end
  subgraph libs ["Libraries (go.mod, pnpm-lock.yaml)"]
    tsdk["Temporal Go SDK"]
    pgx["pgx, GORM"]
    aws["AWS SDK for S3"]
    oidc["oidc-client-ts"]
    otel["OpenTelemetry"]
    react["React, JSON Forms"]
  end
  subgraph svcs ["Services the operator runs"]
    tserver["Temporal server"]
    pg["PostgreSQL"]
    s3["S3 storage"]
    thunder["ThunderID"]
    otlp["OTLP backend"]
    mail["Email and SMS"]
  end
  backend --> coreroot
  backend --> platform
  integ --> coremore
  portal --> npm
  docker --> migrator
  coreroot --> tsdk
  coremore --> aws
  npm --> oidc
  tsdk --> tserver
  pgx --> pg
  aws --> s3
  oidc --> thunder
  otel --> otlp
```

_Read left to right; an arrow means "uses". The first three columns are pinned in this repository, the fourth is chosen by the operator. TNSW's code also imports some libraries directly, such as pgx and the Temporal SDK, and `core/notification` calls the email and SMS providers over HTTP or SMTP without a third-party client._

## Runtime services and the versions the repository runs

The backend does not start unless PostgreSQL and a Temporal server are reachable, and users and machine clients get their tokens from ThunderID. A cluster deployment also needs S3-compatible object storage, and an OTLP backend if audit records are to be kept. The versions below are the ones [`compose.yml`](../../compose.yml) runs for local development, which is also where the replay end-to-end tests run. The [chart README](../../deployments/helm/lk-tnsw/README.md) says these services are deployed separately and the backend config points at them; how to run them is in [Deployment and operations](deploy-operate.md).

| Service             | What TNSW uses it for                                                                                                              | Version in the repository                                                                                                                                          | What the code requires                                                                                                                                                                                                                                                                                                                                                       |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| PostgreSQL          | TNSW's database. In the local stack the same server also holds Temporal's database and one database for each agency-mode instance. | `postgres:16-alpine`: the `db` service ([`compose.yml`](../../compose.yml)), the five agency `*-init` images and the Migration Check's service container.          | PostgreSQL only: `core/database` also speaks MySQL and SQLite, but [`internal/database/database.go`](../../internal/database/database.go) refuses any driver but PostgreSQL. No minimum version is stated; CI tests the migrations on PostgreSQL 16.                                                                                                                         |
| Temporal server     | Runs the workflows of each case and the steps of each task.                                                                        | `temporalio/auto-setup:1.28.3` ([`compose.yml`](../../compose.yml)), storing its data in the shared PostgreSQL.                                                    | No minimum is stated. The engine hands a waiting step its result through a Workflow Update ([`workflow/manager.go`](https://github.com/OpenNSW/core/blob/ae68af6d5868ce16dfe5078adc9b2ac0b3cbe087/workflow/manager.go)), so the server must support Updates, as 1.28.3 does. The client connects in plaintext, over TLS or with a client certificate, not with an API key.   |
| Temporal UI and CLI | Inspecting workflows; creating an agency's namespace with `temporal operator namespace create`.                                    | `temporalio/ui:2.48.0`; the CLI is copied from `temporalio/auto-setup:1.28.3` into the agency init images.                                                         | Not needed by TNSW at run time. No `admin-tools` image is used.                                                                                                                                                                                                                                                                                                              |
| ThunderID           | Sign-in, access tokens and the JWKS that verifies them, and machine clients.                                                       | `ghcr.io/thunder-id/thunderid:1.1.0` in the three ThunderID services ([`compose.yml`](../../compose.yml)); [`idp/README.md`](../../idp/README.md) records the pin. | The repository pins and tests 1.1.0. The local stack keeps ThunderID's data in SQLite; ThunderID's own Helm chart defaults its databases to PostgreSQL and allows SQLite for a single pod only ([`install/helm/values.yaml`](https://github.com/thunder-id/thunderid/blob/v1.1.0/install/helm/values.yaml)). See [ThunderID](thunderid.md).                                  |
| Object storage      | Uploaded and generated files; also the artifact store when `artifactLoader.type` is `s3`.                                          | None. The local stack sets `storage.type: local` and writes to the `bucket_data` volume.                                                                           | AWS S3, or an S3-compatible store named by `storage.s3.endpoint`, always with path-style addressing ([`storage/factory.go`](https://github.com/OpenNSW/core/blob/ae68af6d5868ce16dfe5078adc9b2ac0b3cbe087/storage/factory.go)). The chart creates no persistent volume (a volume can be added through `backend.volumes`), and `values-example.yaml` sets `storage.type: s3`. |
| OTLP backend        | Metrics, traces and logs, audit records included.                                                                                  | OpenObserve, `public.ecr.aws/zinclabs/openobserve:v0.14.7` ([`compose.yml`](../../compose.yml)), started only by `make otel` (Compose profile `otel`).             | Any OTLP/HTTP receiver at `otel.endpoint`. Without one TNSW runs, but audit records (`category=audit`) are lost, and startup logs a warning saying so ([`internal/bootstrap/logging.go`](../../internal/bootstrap/logging.go)).                                                                                                                                              |
| Email               | Notification email.                                                                                                                | None.                                                                                                                                                              | PingMailer's API, which relays to SMTP, authenticated with OAuth2 client credentials; or an SMTP server directly, with STARTTLS (the default), implicit TLS or none. Both go through `core/notification`. Without a `notification` section TNSW sends no email. ThunderID has SMTP settings of its own.                                                                      |
| SMS                 | Notification SMS.                                                                                                                  | None.                                                                                                                                                              | The GovSMS V1 API, through `core/notification`.                                                                                                                                                                                                                                                                                                                              |
| nginx               | Serves the trader portal and its `/health` route.                                                                                  | `nginx/nginx-unprivileged:stable-alpine3.24`, inside the `tnsw-web` image.                                                                                         | Nothing to deploy separately.                                                                                                                                                                                                                                                                                                                                                |

The container platform is Kubernetes or OpenShift with Helm 3. The chart uses `apps/v1`, `batch/v1`, `networking.k8s.io/v1` Ingress and `route.openshift.io/v1` Route objects and declares no `kubeVersion`; CI lints and renders it with Helm v3.16.2.

> [!WARNING]
> ThunderID's own Helm chart defaults to the image tag `latest` with `pullPolicy: Always` ([`install/helm/values.yaml`](https://github.com/thunder-id/thunderid/blob/v1.1.0/install/helm/values.yaml)). Set the tag to the version TNSW is tested with, `1.1.0`; the OCI tag has no `v` prefix, unlike the git tag. With `latest`, any pod restart can upgrade the identity provider.

## Images TNSW publishes and the base images under them

`release.yml` builds three images from two Dockerfiles and publishes them to GHCR under the repository's owner, as manifest lists for `linux/amd64` and `linux/arm64` with an SBOM and SLSA provenance attached. It pushes the `lk-tnsw` Helm chart to `oci://ghcr.io/<owner>/charts` at the same version. How the build and release run is in [Build and release](build-release.md).

| Image          | Built from                                                                       | Build stage                                                                                                                          | Final stage                                                                                                                                                 |
| -------------- | -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `tnsw-api`     | [`Dockerfile`](../../Dockerfile), default target `runtime`                       | `golang:1.27-alpine3.24` on the build platform, `CGO_ENABLED=0`, cross-compiled for the target; builds the server and the `otc` CLI. | `alpine:3.24` with `ca-certificates` and `tzdata`; UID 1001; port 8080; health check on `/health`. Carries the example config templates, not the artifacts. |
| `tnsw-migrate` | [`Dockerfile`](../../Dockerfile), target `migrate`                               | `golang:1.27-alpine3.24` plus `git`; fetches and builds the OpenNSW/tools migrator at `MIGRATE_VERSION`.                             | `alpine:3.24` with `ca-certificates` and `tzdata`; UID 1001; the migrator and `migrations/`; default command `migrate up`.                                  |
| `tnsw-web`     | [`portals/apps/trader-app/Dockerfile`](../../portals/apps/trader-app/Dockerfile) | `node:24-alpine3.24`; pnpm through corepack; `pnpm install --frozen-lockfile`, then `pnpm --filter trader-app build`.                | `nginx/nginx-unprivileged:stable-alpine3.24` plus `apk upgrade`; UID 101; port 8080. `config.js` is mounted at run time.                                    |

- **Release build:** `sha-<full commit>`, pushed first and scanned (see [image CVE scanning](#image-cve-scanning-and-the-trivyignore-rule)).
- **Release X.Y.Z:** `X.Y.Z` and `X.Y`; the highest release also gets `X` and `latest`. A pre-release gets its version only. A version tag never moves to another digest.
- **Push to main:** `dev-<run number>-<commit>`, from `build-backend-dev.yaml`, `build-portal-dev.yaml` and `build-migrate-dev.yaml` (each calls `build-image-dev.yaml`) when their files change; the chart as `0.0.0-dev.<run number>` from `chart-build-dev.yml` when `deployments/helm/` changes.

The base images are named by tag, not digest, so a rebuild takes the newest Go 1.27, Node 24, Alpine 3.24 and stable nginx builds behind those tags. The release and pull request builds build the final stage of each image without its layer cache, so its `apk` steps install current packages every time.

| Source                                | What the builds and the local stack fetch from it                                                                                                            |
| ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Docker Hub                            | `golang`, `alpine`, `node`, `nginx/nginx-unprivileged`, `postgres`, `temporalio/auto-setup`, `temporalio/ui`; the lychee and Vale images for the docs checks |
| ghcr.io                               | `thunder-id/thunderid`; TNSW's own images and chart                                                                                                          |
| public.ecr.aws                        | `zinclabs/openobserve`                                                                                                                                       |
| Go module proxy and checksum database | Every Go module, as zips; the builds need no git clone                                                                                                       |
| npm registry                          | Every frontend package, `@opennsw/*` included                                                                                                                |
| GitHub releases                       | The gitleaks binary in the Secret Scan workflow                                                                                                              |

> [!WARNING]
> [`values.yaml`](../../deployments/helm/lk-tnsw/values.yaml) defaults the image repositories to `ghcr.io/opennsw/tnsw-api`, `ghcr.io/opennsw/tnsw-migrate` and `ghcr.io/opennsw/tnsw-web`, while the workflows publish under the repository's owner. Once the repository has a new owner, change these defaults (or set `backend.image.repository`, `migration.image.repository` and `frontend.image.repository`) and the `oci://ghcr.io/opennsw/charts/lk-tnsw` references in the chart README and `_helpers.tpl`.

## OpenNSW modules TNSW pins

TNSW's engine and much of its HTTP surface come from [`OpenNSW/core`](https://github.com/OpenNSW/core/blob/ae68af6d5868ce16dfe5078adc9b2ac0b3cbe087/README.md), which LSF maintains. Core is one repository of many Go modules. The root module, `github.com/OpenNSW/core`, holds the `artifact`, `taskflow` and `workflow` packages; every other directory with a `go.mod` is a module with its own tags, named `<module>/vX.Y.Z` (for example `storage/v0.5.0`). [`go.mod`](../../go.mod) pins 23 core modules. Each tagged module is pinned at its newest tag. The root, `configyaml`, `htmlgen`, `json`, `platform`, `replay` and `staticdata` have no tags, so they are pinned by commit as Go pseudo-versions.

| Module              | Pin                                                                    | What it gives TNSW                                                                                                                                                                                                                                                                                                                            |
| ------------------- | ---------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `core` (root)       | commit `ae68af6d5868` (2026-12-07); v1.3.1 pins commit `7302004a6913`. | The artifact registry and its loaders (local, GitHub, S3); the `taskflow` task engine and its GORM store; the `workflow` graph interpreter on Temporal.                                                                                                                                                                                       |
| `core/platform`     | commit `8c7853b274fa` (2026-12-11)                                     | The application layer of a single window: the authenticated principal, the catalog of roles and clients, audit, file routes and file tokens, payload schema checks, the generic task types, the task HTTP handlers and task authorization, case flows and parties, workflow administration, agency wiring, and the request and security logs. |
| `core/authn`        | `v0.4.0`, indirect                                                     | JWT validation against the identity provider's JWKS, through `platform/authn`.                                                                                                                                                                                                                                                                |
| `core/authz`        | `v0.1.0`                                                               | Scope-based authorization middleware.                                                                                                                                                                                                                                                                                                         |
| `core/configyaml`   | commit `be9ef41509ea` (2026-09-21)                                     | Loads `config.yaml` and resolves its `{{env:NAME}}` and `{{file:/path}}` placeholders.                                                                                                                                                                                                                                                        |
| `core/cors`         | `v0.1.0`                                                               | CORS middleware.                                                                                                                                                                                                                                                                                                                              |
| `core/database`     | `v0.3.0`                                                               | A `database/sql` connection factory with pool settings and a health check. TNSW opens PostgreSQL through it and wraps the pool in GORM.                                                                                                                                                                                                       |
| `core/htmlgen`      | commit `d8b90361237e` (2026-10-06), indirect                           | HTML documents from templates, for the `HTML_DOCUMENT_GENERATOR` task type.                                                                                                                                                                                                                                                                   |
| `core/httputil`     | `v0.3.0`                                                               | JSON request bodies read within a size limit; JSON and error responses.                                                                                                                                                                                                                                                                       |
| `core/json`         | commit `36df0ddf30e0` (2026-09-17)                                     | JSON Pointer and JSON-tree helpers.                                                                                                                                                                                                                                                                                                           |
| `core/notification` | `v0.3.0`                                                               | Email through PingMailer or SMTP, and SMS through GovSMS.                                                                                                                                                                                                                                                                                     |
| `core/pagination`   | `v0.1.0`                                                               | Paging parameters and the list envelope.                                                                                                                                                                                                                                                                                                      |
| `core/payment`      | `v0.6.0`                                                               | Payment gateway orchestration, webhooks and idempotency; TNSW adds the GovPay+ gateway.                                                                                                                                                                                                                                                       |
| `core/refid`        | `v0.5.0`                                                               | Reference ID formats, with PostgreSQL sequence and random stores.                                                                                                                                                                                                                                                                             |
| `core/remote`       | `v0.9.0`                                                               | The registry of outbound services, with API key, bearer, OAuth2 and mutual TLS authentication.                                                                                                                                                                                                                                                |
| `core/replay`       | commit `f8da807a00b9` (2026-11-19)                                     | The replay end-to-end test engine; tests only.                                                                                                                                                                                                                                                                                                |
| `core/secret`       | `v0.2.0`                                                               | Secret values from an environment variable, a file or a literal.                                                                                                                                                                                                                                                                              |
| `core/shared`       | `v0.4.0`                                                               | Small helpers: deep copy, config validation, audit types.                                                                                                                                                                                                                                                                                     |
| `core/staticdata`   | commit `8e4e7a003f80` (2026-11-19)                                     | Versioned reference data served by ID.                                                                                                                                                                                                                                                                                                        |
| `core/storage`      | `v0.5.0`                                                               | Local and S3 file storage with presigned URLs.                                                                                                                                                                                                                                                                                                |
| `core/temporal`     | `v0.1.0`                                                               | The Temporal client, with TLS and mutual TLS.                                                                                                                                                                                                                                                                                                 |
| `core/trace`        | `v0.2.0`                                                               | Trace ID propagation and log correlation.                                                                                                                                                                                                                                                                                                     |
| `core/uiprojector`  | `v0.3.0`                                                               | Zone-based UI projection from workflow state; TNSW's SLPA projectors build on it.                                                                                                                                                                                                                                                             |

> [!NOTE]
> Links into core on this page show the commit the root module pins. A nested module pinned by tag can differ from that commit. Read the exact pinned code in the Go module cache (`go env GOMODCACHE`, under `github.com/!open!n!s!w/core/`) or on GitHub at the module's tag.

Three more pieces come from OpenNSW repositories:

| Piece                          | Pin                                  | Where it comes from                                                                                                                                                                                                                                                                                 | Pinned in                                                                |
| ------------------------------ | ------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `@opennsw/jsonforms-renderers` | `0.21.0` (range `^0.21.0`)           | The npm registry, published from OpenNSW/ui-packages (tag `jsonforms-renderers-v0.21.0`). The JSON Forms controls every task form is drawn with. The repository holds no vendored copy.                                                                                                             | `portals/apps/trader-app/package.json` and `portals/pnpm-lock.yaml`      |
| `@opennsw/auth`                | `0.1.1` (range `^0.1.1`)             | The npm registry, from OpenNSW/ui-packages. The portals' shared OIDC setup: user manager defaults, IdP config parsing, role mapping and bearer headers.                                                                                                                                             | The same two files                                                       |
| Migrator                       | `v0.1.0` (git tag `migrator/v0.1.0`) | The Go module `github.com/OpenNSW/tools/migrator`; the image builds its command `github.com/OpenNSW/tools/migrator/cmd/migrate`. It has its own `go.mod` (pgx, `modernc.org/sqlite`, `core/configyaml`, `core/database`) and is built in a throwaway module, so TNSW's `go.mod` does not affect it. | [`Dockerfile`](../../Dockerfile) `MIGRATE_PACKAGE` and `MIGRATE_VERSION` |

## Moving an OpenNSW pin

A change TNSW needs from an OpenNSW repository merges there first; TNSW then pins the merged result. How to propose and land an upstream change is in [Build and release](build-release.md).

```mermaid
flowchart TD
  accTitle: Moving an OpenNSW pin
  accDescr: A change merges in OpenNSW core, ui-packages or tools first and gets a tag or a commit; nsw-srilanka then moves the pin in go.mod, the lockfile or the Dockerfile in one pull request, and a later TNSW release ships it.
  subgraph core ["OpenNSW/core"]
    cmerge["PR merges to main"]
    ctag["Tag or commit<br/>storage/v0.5.0 or SHA"]
  end
  subgraph ui ["OpenNSW/ui-packages"]
    umerge["PR merges to main"]
    urel["Release to npm<br/>tag &lt;pkg&gt;-vX.Y.Z"]
  end
  subgraph tools ["OpenNSW/tools"]
    tmerge["PR merges to main"]
    ttag["Tag the release<br/>migrator/vX.Y.Z"]
  end
  subgraph nsw ["nsw-srilanka"]
    goget["GOWORK=off go get<br/>then go mod tidy"]
    pnpm["pnpm add<br/>package.json, lockfile"]
    dock["Edit the Dockerfile<br/>ARG MIGRATE_VERSION"]
    pr["Pull request<br/>make check; CI checks"]
    relpr["Release PR merges<br/>version.txt, CHANGELOG.md"]
    pub["release.yml publishes<br/>images and chart"]
  end
  cmerge --> ctag
  umerge --> urel
  tmerge --> ttag
  ctag --> goget
  urel --> pnpm
  ttag --> dock
  goget --> pr
  pnpm --> pr
  dock --> pr
  pr --> relpr
  relpr --> pub
```

_Time runs downward. Each change merges in its OpenNSW repository first and gets a tag (or, for an untagged core module, a commit). nsw-srilanka then moves the matching pin in a pull request, and the next TNSW release ships it._

### Core modules

1. Merge the change in OpenNSW/core. Pin the module's tag if it has one for the change; otherwise pin the merged commit on core's main branch.

2. From the repository root, raise the pin and tidy:

   ```bash
   # a tagged module: the tag without its module prefix (core tags it storage/v0.5.0)
   GOWORK=off go get github.com/OpenNSW/core/storage@v0.5.0
   # an untagged module, or the root module: the merged commit; Go writes a pseudo-version
   GOWORK=off go get github.com/OpenNSW/core/platform@8c7853b274fa
   GOWORK=off go mod tidy
   ```

3. Run `make check`. For an engine or task change, also run `make deps` and then `make test-e2e`.

4. Commit `go.mod` and `go.sum` in the pull request that needs the new code. The Quality Gate fails a pull request whose `go.mod` or `go.sum` is not tidy.

Raising the root module can raise other core modules too: the root's own `go.mod` requires `remote` v0.9.0, `shared` v0.4.0 and `uiprojector` v0.3.0, and Go keeps the highest version any module requires.

To build against a core change before it merges, use a local `go.work` workspace, as [Build and release](build-release.md) describes; the builds and checks set `GOWORK=off` and ignore it.

### Form renderers and the auth package

1. Release the package from OpenNSW/ui-packages; its release workflow publishes it to npm.
2. From `portals/`, run `pnpm --filter trader-app add @opennsw/jsonforms-renderers@^X.Y.Z`. This changes `apps/trader-app/package.json` and `pnpm-lock.yaml`; commit them with any app code the new version needs.
3. Run `pnpm type-check`, `pnpm test` and `pnpm build`, then check forms in the running portal (see [bumps that need more than a green CI run](#bumps-that-need-more-than-a-green-ci-run)).

`pnpm-workspace.yaml` exempts `@opennsw/*` from pnpm's minimum release age, so a version installs as soon as it is published. A caret range on a 0.x version accepts patch releases only, so each minor renderer release is a deliberate bump.

### Migrator

1. Release the migrator from OpenNSW/tools (tag `migrator/vX.Y.Z`).
2. Set `ARG MIGRATE_VERSION=vX.Y.Z` in the Dockerfile, without the `migrator/` prefix. `make migration` and the Migration Check read the pin from there, and Compose passes `MIGRATE_VERSION` through for a one-off build (`MIGRATE_VERSION=<version> docker compose build migrate`).
3. The Migration Check runs because the Dockerfile changed. It installs the new migrator for a fresh install, and the base branch's migrator for the upgrade pass, which applies the base's migrations with the old one before the change's own.

## Go modules

[`go.mod`](../../go.mod) declares `go 1.27` with no `toolchain` line, and `go.sum` checksums every module. There is no `replace` directive and no vendored code. The direct requirements outside OpenNSW:

| Module                                                                                                                   | Version                   | Purpose                                                                                                                                                                                                      |
| ------------------------------------------------------------------------------------------------------------------------ | ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `github.com/jackc/pgx/v5`                                                                                                | v5.13.0                   | PostgreSQL driver. `internal/database` registers its `database/sql` driver, which `core/database` opens. The company store reads `pgconn` error codes and encodes and decodes the roles array with `pgtype`. |
| `gorm.io/gorm`, `gorm.io/driver/postgres`                                                                                | v1.31.2, v1.6.3           | ORM over the same pool: consignments, CHA profiles, the Customs and SLPA records, and core's task store. The user and company profile stores use `database/sql` directly.                                    |
| `go.temporal.io/sdk`                                                                                                     | v1.52.0                   | Temporal client and workers.                                                                                                                                                                                 |
| `go.opentelemetry.io/otel` with `/metric`, `/trace`, `/sdk`, `/sdk/metric`, `/sdk/log`                                   | v1.47.0                   | OpenTelemetry API and SDK.                                                                                                                                                                                   |
| `go.opentelemetry.io/otel/exporters/otlp/` `otlptrace/otlptracehttp`, `otlpmetric/otlpmetrichttp`, `otlplog/otlploghttp` | v1.47.0, v1.47.0, v0.23.0 | OTLP/HTTP exporters for traces, metrics and logs.                                                                                                                                                            |
| `go.opentelemetry.io/contrib/bridges/otelslog`                                                                           | v0.21.0                   | Sends `slog` records, audit records included, to the OTLP log exporter.                                                                                                                                      |
| `go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp`                                                          | v0.72.0                   | HTTP server spans and metrics.                                                                                                                                                                               |
| `github.com/google/uuid`                                                                                                 | v1.6.0                    | IDs.                                                                                                                                                                                                         |
| `github.com/shopspring/decimal`                                                                                          | v1.6.0                    | Amounts in the GovPay+ gateway.                                                                                                                                                                              |
| `github.com/golang-jwt/jwt/v5`                                                                                           | v5.3.1                    | Token validation inside `core/authn`; TNSW's own code uses it in the replay test only.                                                                                                                       |
| `gopkg.in/yaml.v3`                                                                                                       | v3.0.1                    | Parses YAML inside `core/configyaml`; TNSW's own code imports it in tests only.                                                                                                                              |
| `go.opentelemetry.io/proto/otlp`, `google.golang.org/protobuf`                                                           | v1.11.1, v1.36.12         | The OTLP messages the exporters send; a startup test also decodes the logs TNSW exports with them.                                                                                                           |
| `github.com/stretchr/testify`, `github.com/DATA-DOG/go-sqlmock`                                                          | v1.12.1, v1.5.2           | Tests: assertions, mocks and SQL mocks. Unit tests never reach a real database; only the replay tests do.                                                                                                    |

Indirect requirements worth knowing, from [`go.mod`](../../go.mod):

| Module                                                                                                               | Version                              | Pulled in by                                             | What it does for TNSW                                                                                 |
| -------------------------------------------------------------------------------------------------------------------- | ------------------------------------ | -------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| `github.com/aws/aws-sdk-go-v2`, `service/s3`, `config`, `credentials`                                                | v1.48.2, v1.116.2, v1.33.23, v1.21.5 | `core/storage`, `core/artifact/loaders/s3`               | S3 file storage and the S3 artifact loader; static credentials from config, or the default AWS chain. |
| `github.com/expr-lang/expr`                                                                                          | v1.18.1                              | `core/workflow`                                          | Evaluates the conditions on workflow gateways.                                                        |
| `github.com/go-jose/go-jose/v4`                                                                                      | v4.1.9                               | `core/platform/storage/filetoken`                        | Seals file tokens as compact JWE (`dir` with A256GCM) under `storage.tokenKeyset`.                    |
| `github.com/santhosh-tekuri/jsonschema/v6`                                                                           | v6.0.3                               | `core/platform/payloadschema`                            | Checks each step submission against its form's JSON Schema on the server.                             |
| `go.temporal.io/api`, `google.golang.org/grpc`                                                                       | v1.64.3, v1.85.0                     | Temporal SDK                                             | Temporal's gRPC API and transport.                                                                    |
| `github.com/nexus-rpc/sdk-go`, `robfig/cron`, `facebookgo/clock`, `golang/mock`, `gogo/protobuf`, `grpc-ecosystem/*` | various                              | Temporal SDK                                             | SDK internals; they move with the SDK.                                                                |
| `github.com/jackc/pgpassfile`, `pgservicefile`, `puddle/v2`; `github.com/jinzhu/inflection`, `now`                   | various                              | pgx; GORM                                                | Driver and ORM internals.                                                                             |
| `github.com/cenkalti/backoff/v5`, `github.com/felixge/httpsnoop`                                                     | v5.0.3, v1.1.0                       | OTLP exporters; `otelhttp` and `core/platform/systemlog` | Export retries; capturing response status and size.                                                   |

## Frontend packages

The trader portal is a pnpm workspace in `portals/`: the app `apps/trader-app` and two private packages, `@portals/ui` (generic components and design tokens) and `@portals/theme` (paints a deployment's colours into Radix's CSS variables). Neither package has a build step; Vite compiles their TypeScript source. The versions below are the ones `pnpm-lock.yaml` resolves, all from the npm registry.

| Role               | Packages and resolved versions                                                                                                                                                                              | Notes                                                                                                                                                                               |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Framework          | `react` and `react-dom` 19.3.1                                                                                                                                                                              | Peers of `@portals/ui`.                                                                                                                                                             |
| Language           | TypeScript 6.0.3 (range `~6.0.3`)                                                                                                                                                                           | The app builds with `tsc -b && vite build`.                                                                                                                                         |
| Build              | Vite 8.4.0, `@vitejs/plugin-react` 6.3.0                                                                                                                                                                    | The image builds on Alpine; the lockfile carries the musl builds of the native addons (`@rolldown/binding`, `@tailwindcss/oxide`, `lightningcss`).                                  |
| UI kit and styling | `@radix-ui/themes` 3.3.0, `@radix-ui/react-icons` 1.3.2, Tailwind CSS 4.3.5 with `@tailwindcss/vite` 4.3.5, `@fontsource-variable/inter` 5.3.0                                                              | `@portals/ui` holds the design tokens; `@portals/theme` applies `branding.theme`.                                                                                                   |
| Forms              | `@jsonforms/core` and `@jsonforms/react` 3.8.0, `@opennsw/jsonforms-renderers` 0.21.0                                                                                                                       | The renderers bring `@e965/xlsx` 0.20.3, `@formulajs/formulajs` 4.6.1, `date-fns` 4.4.0, `fast-formula-parser` 1.0.19 and `fast-xml-parser` 5.11.2; JSON Forms brings `ajv` 8.20.0. |
| Authentication     | `oidc-client-ts` 3.5.0, `react-oidc-context` 3.3.1, `@opennsw/auth` 0.1.1                                                                                                                                   | OIDC sign-in against ThunderID; `src/oidcUserManager.ts` builds the user manager with `@opennsw/auth`.                                                                              |
| Translation        | `i18next` 27.2.10, `react-i18next` 18.0.3, `i18next-browser-languagedetector` 8.3.1                                                                                                                         | English, Sinhala and Tamil portal text.                                                                                                                                             |
| Routing            | `react-router-dom` 7.18.7                                                                                                                                                                                   |                                                                                                                                                                                     |
| Data fetching      | None                                                                                                                                                                                                        | `fetch`, wrapped by `src/services/http.ts` and the app's own `useQuery` hook.                                                                                                       |
| Validation         | `zod` 4.6.7                                                                                                                                                                                                 | Checks the branding and role-label config.                                                                                                                                          |
| Markdown           | `react-markdown` 10.1.0                                                                                                                                                                                     | Markdown zones on task screens.                                                                                                                                                     |
| Unit tests         | Vitest 5.1.2 on jsdom 31.0.1; `@testing-library/react` 16.3.3 and `/dom` 10.4.2; `@testing-library/user-event` 14.6.13 in `@portals/ui`; `@vitest/coverage-v8` 5.1.2 in both packages                       | Tests import from `vitest`; no globals.                                                                                                                                             |
| Lint and format    | ESLint 10.15.0 with `@eslint/js` 10.0.1, `typescript-eslint` 8.74.0, `eslint-plugin-react-hooks` 7.1.1, `eslint-plugin-react-refresh` 0.5.8, `eslint-plugin-path` 3.0.0, `globals` 17.14.0; Prettier 3.10.1 | Portals CI runs ESLint without failing on its findings; Prettier is enforced.                                                                                                       |
| Types              | `@types/react` 19.3.3, `@types/react-dom` 19.3.0, `@types/node` 26.6.11                                                                                                                                     |                                                                                                                                                                                     |

[`pnpm-workspace.yaml`](../../portals/pnpm-workspace.yaml) also shapes what installs:

- **`overrides`:** Raises two transitive packages of JSON Forms and ajv to patched versions: `lodash` `>=4.17.24` and `fast-uri` `^3.1.8`.
- **`packageExtensions`:** Gives `@jsonforms/react` a dependency on `ajv` `^8.18.0`, so type-checking does not pick up the ajv 6 that ESLint pulls in.
- **`allowBuilds`:** Lets `@swc/core` and `esbuild` run install scripts; `core-js` may not.
- **`engineStrict`:** An install fails when Node.js or pnpm do not satisfy `engines`.
- **`minimumReleaseAgeExclude`:** `@opennsw/*` installs as soon as it is published; every other package waits pnpm's minimum release age.

## Developer and CI tooling

The versions below are the ones the repository pins; where CI and the Makefile differ, both are listed. The workflows themselves are described in [Build and release](build-release.md).

| Tool                         | Version                                                                       | Pinned in                                                                                                                                                                                     | Notes                                                                                                                                                                                                  |
| ---------------------------- | ----------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Go                           | 1.27                                                                          | `go.mod`; `golang:1.27-alpine3.24` in the Dockerfile and `compose.override.yml`                                                                                                               | CI's `actions/setup-go` reads `go.mod`.                                                                                                                                                                |
| Node.js                      | 24.22.2 to run scripts; 24.15.0 or newer to install                           | [`portals/package.json`](../../portals/package.json) `devEngines.runtime` and `engines`; `node:24-alpine3.24` in the portal Dockerfile and `compose.override.yml`                             | pnpm runs the scripts on the `devEngines` version, downloading it if needed. CI's `actions/setup-node` reads `package.json`.                                                                           |
| pnpm                         | 12.16.1                                                                       | `packageManager` in `portals/package.json`                                                                                                                                                    | The image enables it with corepack; CI installs it with `pnpm/action-setup` v6.1.1.                                                                                                                    |
| Docker                       | BuildKit and Compose v2                                                       | `CONTRIBUTING.md` (prerequisite)                                                                                                                                                              | The Dockerfiles use `FROM --platform=$BUILDPLATFORM`, which needs BuildKit (the default in Docker 23 or later and in Compose v2); `compose.override.yml` uses the `!reset` and `!override` merge tags. |
| air                          | v1.65.3                                                                       | `compose.override.yml`                                                                                                                                                                        | Rebuilds the Go server on save in `make dev`.                                                                                                                                                          |
| golangci-lint                | v2.14.0 in CI; any v2 locally                                                 | [`backend-ci.yml`](../../.github/workflows/backend-ci.yml); `make tools` refuses v1                                                                                                           | Rules in `.golangci.yml`.                                                                                                                                                                              |
| gosec                        | v2.30.0 in CI; v2.27.1 from `make tools`                                      | `backend-ci.yml`; [`Makefile`](../../Makefile)                                                                                                                                                | Static analysis; findings go to code scanning and never fail the build.                                                                                                                                |
| govulncheck                  | v1.1.4 from `make tools`; CI's `golang/govulncheck-action@v1` sets no version | Makefile; `backend-ci.yml`                                                                                                                                                                    | Advisory, on pull requests only.                                                                                                                                                                       |
| gitleaks                     | v8.30.1                                                                       | `secret-scan.yml`; Makefile                                                                                                                                                                   | The pre-commit hook runs whichever gitleaks is installed.                                                                                                                                              |
| markdownlint-cli2            | 0.23.2                                                                        | [`Makefile`](../../Makefile) `MDLINT_VERSION`; `.githooks/pre-commit`                                                                                                                         | Markdown Lint, a required check.                                                                                                                                                                       |
| Prettier for Markdown tables | 3.9.9                                                                         | Makefile `PRETTIER_VERSION`                                                                                                                                                                   | Only `make mdlint-fix` uses it; the portals use 3.10.1.                                                                                                                                                |
| lychee                       | `lycheeverse/lychee:0.24.2`                                                   | Makefile                                                                                                                                                                                      | Link Check.                                                                                                                                                                                            |
| Vale                         | `jdkato/vale:v3.24.0`                                                         | Makefile                                                                                                                                                                                      | Prose Check, advisory.                                                                                                                                                                                 |
| Trivy                        | v0.69.3, installed by `aquasecurity/setup-trivy` v0.3.1                       | `docker-validation.yml`, `image-scan.yml`, `release.yml`                                                                                                                                      | The image CVE gate.                                                                                                                                                                                    |
| Helm                         | v3.16.2, installed by `azure/setup-helm@v5`                                   | `chart-validation.yml`, `chart-build-dev.yml`, `release.yml`                                                                                                                                  | Lints, renders, packages and pushes the chart.                                                                                                                                                         |
| Migrator                     | v0.1.0                                                                        | Dockerfile `MIGRATE_VERSION`                                                                                                                                                                  | `make migration`, the Migration Check and the `tnsw-migrate` image.                                                                                                                                    |
| Python 3                     | `3.x`; 3.12 for the deploy job                                                | The one-trade-artifacts workflows ([`deploy-release.yml`](https://github.com/OpenNSW/one-trade-artifacts/blob/b06423a88fccdd2b14f2168f669fd48404222352/.github/workflows/deploy-release.yml)) | The artifacts repository's CI installs `check-jsonschema` unpinned, and `boto3` 1.36 or newer to deploy to S3 (`moto` in its tests). See [One Trade Artifacts](artifacts.md).                          |

GitHub Actions the workflows use:

| Action                                                                          | Version                                                 |
| ------------------------------------------------------------------------------- | ------------------------------------------------------- |
| `actions/checkout`                                                              | v4; pinned by commit in `image-scan.yml`                |
| `actions/setup-go`, `actions/setup-node`                                        | v7                                                      |
| `pnpm/action-setup`                                                             | v6.1.1, pinned by commit                                |
| `golangci/golangci-lint-action`                                                 | v9                                                      |
| `securego/gosec`                                                                | v2.30.0                                                 |
| `golang/govulncheck-action`                                                     | v1                                                      |
| `github/codeql-action/upload-sarif`                                             | v4.39.5; pinned by commit in `image-scan.yml`           |
| `actions/dependency-review-action`                                              | v5                                                      |
| `docker/setup-qemu-action`, `docker/setup-buildx-action`, `docker/login-action` | v4; `login-action` pinned by commit in `image-scan.yml` |
| `docker/metadata-action`                                                        | v6                                                      |
| `docker/build-push-action`                                                      | v7                                                      |
| `aquasecurity/setup-trivy`                                                      | v0.3.1, pinned by commit                                |
| `azure/setup-helm`                                                              | v5                                                      |
| `actions/upload-artifact`, `actions/download-artifact`                          | v7, v8                                                  |
| `actions/github-script`                                                         | v9                                                      |
| `amannn/action-semantic-pull-request`                                           | v6                                                      |
| `softprops/action-gh-release`                                                   | v3                                                      |

## External systems TNSW calls or is called by

Each system's protocol, payloads, callbacks and failure handling are in [Integrations](integrations.md), and their credentials are listed in [Configuration](configuration.md).

| System                                            | What TNSW uses it for                                        | How they connect                                                                                                                                                                                  | Configured in                                             |
| ------------------------------------------------- | ------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| Sri Lanka Customs: ASYCUDA World through SLC Edge | Customs declarations and cargo dispatch notes                | TNSW calls SLC Edge over HTTPS with OAuth2 client credentials; SLC Edge calls back as the machine client that `catalog.clients.slce` names.                                                       | `services` entry `customs-asycuda`; `catalog.clients`     |
| SLPA Cargo Management System                      | Port service orders, gate passes, consolidation and invoices | TNSW calls with OAuth2 client credentials against SLPA's own token endpoint; SLPA sends service-order webhooks signed with a shared secret.                                                       | `services` entry `slpa`; `integrations.slpaWebhookSecret` |
| GovPay+                                           | Paying fees                                                  | The gateway uses this deployment's RSA key pair, whose public key GovPay+ holds; GovPay+ calls back as the machine client that `catalog.clients.govpay` names.                                    | `payment` method `govpay`                                 |
| IPPC ePhyto Hub                                   | Exchanging phytosanitary certificates                        | Mutual TLS: the `tls` block of the service entry names the client certificate and key files.                                                                                                      | `services` entry `ippc-hub`                               |
| Agency-mode instances: CDA, EFC, NPQS, SLTB, FCAU | Agency work on tasks                                         | Each runs TNSW's own images with `mode: agency`. TNSW calls them with OAuth2 client credentials and the scopes `workflow:inject` and `task:write`; they call TNSW as `*_TO_NSW` clients.          | `services`; `catalog.clients`                             |
| ThunderID                                         | Sign-in and tokens                                           | OIDC and OAuth2; the backend checks tokens against `authn.jwksURL`.                                                                                                                               | `authn`; the portal's `IDP_*` settings                    |
| Email and SMS providers                           | Notifications                                                | See the runtime services table above.                                                                                                                                                             | `notification`                                            |
| GitHub, or an S3 bucket                           | The workflow, task and form artifacts                        | With the `github` loader, definitions are fetched from GitHub each time they are used, so GitHub is a run-time dependency (`CHANGELOG.md`, Known issues). The `s3` loader reads a bucket instead. | `artifactLoader`                                          |

## Licences: TNSW has no LICENSE file; upstream is mostly Apache-2.0 and MIT

What nsw-srilanka and one-trade-artifacts say about their own licence:

- Neither nsw-srilanka nor one-trade-artifacts has a `LICENSE` file, and GitHub shows no licence for either.
- `release.yml` labels the published images `org.opencontainers.image.licenses=Apache-2.0` ([`release.yml`](../../.github/workflows/release.yml)).
- `portals/package.json` says `"license": "ISC"`, beside empty `description` and `author` fields. The trader app and the two workspace packages are private and name no licence.
- `CONTRIBUTING.md` says the licence policy is pending and asks for no licence headers in source files.

> [!WARNING]
> These statements disagree. Choose a licence for each repository, add a `LICENSE` file, and make the image label and `package.json` match it.

The upstream licences below were read from the `LICENSE` files of the pinned Go modules and of the repositories, and from the `package.json` of each exact npm version.

| Component                                                                                                                                                                                                                              | Licence                                                        |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------- |
| OpenNSW/core, every module TNSW pins ([`LICENSE`](https://github.com/OpenNSW/core/blob/ae68af6d5868ce16dfe5078adc9b2ac0b3cbe087/LICENSE); source files carry SPDX headers naming the Lanka Software Foundation)                        | Apache-2.0                                                     |
| OpenNSW/tools migrator v0.1.0; `@opennsw/jsonforms-renderers` 0.21.0 and `@opennsw/auth` 0.1.1                                                                                                                                         | Apache-2.0                                                     |
| ThunderID 1.1.0 ([`LICENSE`](https://github.com/thunder-id/thunderid/blob/v1.1.0/LICENSE))                                                                                                                                             | Apache-2.0                                                     |
| Temporal Go SDK v1.52.0 and API v1.64.3; pgx v5.13.0; GORM v1.31.2 and its PostgreSQL driver v1.6.3                                                                                                                                    | MIT                                                            |
| OpenTelemetry Go v1.47.0 and contrib; AWS SDK for Go v2; gRPC v1.85.0; go-jose v4.1.9; jsonschema v6.0.3                                                                                                                               | Apache-2.0                                                     |
| expr v1.18.1; shopspring/decimal v1.6.0; golang-jwt v5.3.1; testify v1.12.1 (tests)                                                                                                                                                    | MIT                                                            |
| google/uuid v1.6.0; protobuf v1.36.12; go-sqlmock v1.5.2 (tests)                                                                                                                                                                       | BSD-3-Clause                                                   |
| `gopkg.in/yaml.v3` v3.0.1                                                                                                                                                                                                              | MIT for the files ported from libyaml, Apache-2.0 for the rest |
| React 19.3.1; Radix Themes 3.3.0 and icons 1.3.2; JSON Forms 3.8.0; react-oidc-context 3.3.1; i18next 27.2.10, react-i18next 18.0.3 and the language detector 8.3.1; React Router 7.18.7; zod 4.6.7; react-markdown 10.1.0; ajv 8.20.0 | MIT                                                            |
| The renderers' dependencies: date-fns 4.4.0, formulajs 4.6.1, fast-formula-parser 1.0.19, fast-xml-parser 5.11.2                                                                                                                       | MIT                                                            |
| `oidc-client-ts` 3.5.0; `@e965/xlsx` 0.20.3; TypeScript 6.0.3                                                                                                                                                                          | Apache-2.0                                                     |
| The Inter font, `@fontsource-variable/inter` 5.3.0                                                                                                                                                                                     | OFL-1.1                                                        |
| Build and test tools: Vite 8.4.0, Vitest 5.1.2, Tailwind CSS 4.3.5, ESLint 10.15.0, Prettier 3.10.1, jsdom 31.0.1                                                                                                                      | MIT                                                            |

The licences of the service images (PostgreSQL, the Temporal server and UI, OpenObserve, nginx, Alpine) were not checked here; check them with their publishers.

## Dependabot and the CI checks that watch dependencies

[`.github/dependabot.yml`](../../.github/dependabot.yml) opens update pull requests for four ecosystems:

| Ecosystem        | Directory                          | Groups                                                                                                                                                                                                             |
| ---------------- | ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `gomod`          | `/`                                | `aws-sdk` (`github.com/aws/*`), `temporal` (`go.temporal.io/*`), `gorm` (`gorm.io/*`), `opennsw` (`github.com/OpenNSW/*`), and `minor-and-patch` for the rest                                                      |
| `npm`            | `/portals`                         | `react-ecosystem` (React, React DOM and their types), `vite-ecosystem` (`vite`, `@vitejs/*`, `@tailwindcss/*`), `eslint-ecosystem` (`eslint*`, `@eslint/*`, `typescript-eslint`, `globals`), and `minor-and-patch` |
| `github-actions` | `/`                                | `actions`: minor and patch updates of every action                                                                                                                                                                 |
| `docker`         | `/` and `/portals/apps/trader-app` | `minor-and-patch`; its comment lists the base images of the two Dockerfiles                                                                                                                                        |

Each runs weekly on Monday with up to ten open pull requests, labelled `dependencies` plus `go`, `javascript`, `github_actions` or `docker`, with the commit prefix `build` (`ci` for actions). A major update outside a named group arrives as its own pull request. The PR Labels workflow gives bot pull requests `skip-changelog`; remove it when deployers need to hear about the bump.

The file has no entry for Compose files, the Makefile, the git hooks or workflow inputs, so these move only when someone edits them:

- the service and helper images in `compose.yml`, and the dev images in `compose.override.yml`;
- the tool versions set in the Makefile, the git hooks, workflow inputs and the dev container: Trivy, Helm, golangci-lint, gitleaks, markdownlint-cli2, lychee, Vale, air, and the gosec and govulncheck that `make tools` installs;
- the migrator pin, `MIGRATE_VERSION`.

Other checks that watch dependencies:

- **govulncheck** (Backend CI): known vulnerabilities in Go code TNSW calls. Advisory, on pull requests only.
- **gosec** (Backend CI): static analysis, uploaded to Security → Code scanning; never fails the build.
- **pnpm audit** `--prod --audit-level=high` and **Dependency Review** (Portals CI): advisory, on pull requests only. Dependency Review keeps `continue-on-error` until a repository admin enables GitHub's dependency graph.
- **Trivy** on the three images: see the next subsection. Its **Docker images** check is required for merging.

## Image CVE scanning and the .trivyignore rule

Every scan runs [`.github/scripts/trivy-image.sh`](../../.github/scripts/trivy-image.sh) with Trivy v0.69.3 and the same policy. Only HIGH and CRITICAL findings with a fix available count (`--ignore-unfixed`). A fixable CRITICAL fails the check, and so does a platform Trivy could not scan; fixable HIGH findings are reported without failing.

| When                         | Workflow                                                   | What it scans                                                     | What a failure does                                                                                |
| ---------------------------- | ---------------------------------------------------------- | ----------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| Pull request and merge queue | `docker-validation.yml`                                    | Each of the three images it builds, from the local Docker daemon. | The required **Docker images** check fails.                                                        |
| Release                      | `release.yml`                                              | Each pushed `sha-` digest, once per platform.                     | No image gets the version or `latest` tag, and no chart or GitHub Release is created.              |
| Weekly, Mondays 03:00 UTC    | [`image-scan.yml`](../../.github/workflows/image-scan.yml) | The published `latest` image of each, once per platform.          | The run fails and blocks nothing. Release and weekly findings also go to Security → Code scanning. |

The release gate runs in this order:

```mermaid
flowchart LR
  accTitle: Release image CVE gate
  accDescr: A release pushes each image under its sha tag, scans every platform with Trivy, and adds the version tags, chart and GitHub Release only when no image has a fixable CRITICAL finding.
  push["Push sha- tag<br/>each image"]
  scan["Trivy scan<br/>each platform"]
  gate["Gate fails?<br/>fixable CRITICAL"]
  tag["Tag Images<br/>X.Y.Z and X.Y"]
  chart["Push chart<br/>and GitHub<br/>Release"]
  stop["Release stops<br/>images keep<br/>sha- tags only"]
  push --> scan
  scan --> gate
  gate -- "no" --> tag
  tag --> chart
  gate -- "yes, for<br/>any image" --> stop
```

_The release gate in `release.yml`. A fixable CRITICAL finding, or a platform Trivy could not scan, in any of the three images stops the release before any version tag is added. The highest release also gets the `X` and `latest` tags._

To clear a finding, rebuild first: the final stage of each image is built without its layer cache, and `tnsw-web` runs `apk upgrade`, so a rebuild takes the Alpine fixes published since the base image. If that is not enough, raise the base image.

List a CVE in [`.trivyignore`](../../.trivyignore) only when updating the image cannot fix it, and only in a pull request: the reason goes on the line above, and an expiry date after the ID. From that date the CVE counts again. The file lists no CVEs at this commit.

```text
# Reachable only through <component>, which this image does not run.
CVE-2026-12345 exp:2026-12-31
```

## Bumps that need more than a green CI run

### Temporal Go SDK

TNSW's unit tests never run a Temporal worker, and CI does not run the replay end-to-end tests that do, so a green CI run says little about an SDK bump. Core's `workflow` package tests run the engine on Temporal's test environment, and the root core module requires the SDK too (v1.52.0), so Go builds TNSW with the higher of the two versions.

1. In a core checkout at the commit TNSW pins, raise the SDK and run the engine tests:

   ```bash
   cd ../core && git checkout ae68af6d5868
   go get go.temporal.io/sdk@<new version> && go test -race ./workflow/...
   ```

2. Prefer landing the bump in core first, then in TNSW, where Dependabot's `temporal` group raises `go.temporal.io/*` together.

3. Run `make deps` and then `make test-e2e`, which drive real flows through Temporal and PostgreSQL.

4. Finish a flow that was started on the old version. A worker replays a running workflow's history on the code it has, so a change that breaks replay shows only on flows already in progress.

### pgx and GORM

The unit tests use go-sqlmock and never reach a real server; only the replay tests do. To check a pgx or GORM bump, run `make deps` and `make test-e2e`, then connect once to a server with the deployment's `db.postgres.sslMode`. Read the code that uses pgx directly: `internal/database`, which registers the driver, and the company store, which reads `pgconn` error codes and encodes the roles array with `pgtype`. The migrator pins pgx in its own `go.mod`, so the `tnsw-migrate` image does not follow TNSW's pgx version.

### Form renderers

`@opennsw/jsonforms-renderers` draws every task form, and TNSW must keep working with the forms in artifacts already released ([One Trade Artifacts](artifacts.md)). The server checks each submission against the same JSON Schema the browser used, so a renderer change that alters the data a form submits can make the server refuse it. Before merging a bump, read what changed in OpenNSW/ui-packages since the pinned tag, check its peer ranges (`@jsonforms/core` and `@jsonforms/react` `^3.2.1`, `@radix-ui/themes` `^3.2.1`, `@radix-ui/react-icons` `^1.3.2`, `react` and `react-dom` `^19.2.0`) against the lockfile, run the portal tests, and open and submit each agency's forms in `make dev` against the released artifacts.

### ThunderID

Raise the three ThunderID services in `compose.yml` together, and the pin recorded in `idp/README.md`. `idp/deployment.yaml` is decoded strictly, so a key that ThunderID renames or drops stops the server at startup; read upstream's configuration changes first. Bootstrap resources and their import are in [ThunderID](thunderid.md).

### PostgreSQL and the Temporal server

The repository states no supported version range for either. Try a new version in the local stack first: change the images listed in the next table, then run `make clean`, `make deps` and `make test-e2e`. A new PostgreSQL major version cannot open the old data volume, which is why `make clean` comes first; it deletes the local data.

## Pins that must move together

| Pin               | Every place it appears                                                                                                                                                                                       | Why                                                                                       |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------- |
| Go                | `go.mod` (`go 1.27`); `golang:1.27-alpine3.24` in both Go stages of the Dockerfile and in `compose.override.yml`; the Go badge in `README.md`; the prerequisites in `CONTRIBUTING.md` and `AGENTS.md`        | The images and the dev container must build what `go.mod` requires.                       |
| Node.js and pnpm  | `portals/package.json` (`packageManager`, `engines`, `devEngines.runtime`); `node:24-alpine3.24` in the portal Dockerfile and `compose.override.yml`; the prerequisites in `CONTRIBUTING.md` and `AGENTS.md` | `engineStrict` fails an install on the wrong versions.                                    |
| PostgreSQL        | `postgres:16-alpine` in the `db` service, the five agency `*-init` images, and the Migration Check's service container                                                                                       | The Migration Check tests on "the image compose.yml runs".                                |
| Temporal          | `temporalio/auto-setup:1.28.3` in the `temporal` service and in the five agency `*-init` images (the CLI); `temporalio/ui:2.48.0`                                                                            | One server version for the stack and its CLI.                                             |
| ThunderID         | `thunderid-db-init`, `thunderid-setup` and `thunderid` in `compose.yml`; `idp/README.md`                                                                                                                     | The three services share one database volume.                                             |
| Trivy             | `docker-validation.yml`, `image-scan.yml`, `release.yml`                                                                                                                                                     | Pull requests, releases and the weekly scan must judge an image the same way.             |
| Helm              | `chart-validation.yml`, `chart-build-dev.yml`, `release.yml`                                                                                                                                                 | The chart is checked with the Helm that packages it.                                      |
| markdownlint-cli2 | Makefile `MDLINT_VERSION` and `.githooks/pre-commit`                                                                                                                                                         | The hook and CI must agree.                                                               |
| Temporal Go SDK   | TNSW's `go.mod` and core's root `go.mod`                                                                                                                                                                     | Go takes the higher; core's tests cover only core's version.                              |
| JSON Forms        | `@jsonforms/core` and `@jsonforms/react`                                                                                                                                                                     | `@jsonforms/react` 3.8.0 requires `@jsonforms/core` at exactly 3.8.0.                     |
| React             | `react`, `react-dom`, `@types/react`, `@types/react-dom`, and the `@portals/ui` peer ranges                                                                                                                  | Dependabot's `react-ecosystem` group raises them together, majors included.               |
| Translation       | `i18next` and `react-i18next`                                                                                                                                                                                | `react-i18next` 18.0.3 requires `i18next` 27.0.1 or newer.                                |
| OIDC              | `oidc-client-ts`, `react-oidc-context`, `@opennsw/auth`                                                                                                                                                      | Both packages take `oidc-client-ts` 3 as a peer (`^3.1.0` and `^3.0.0`).                  |
| Migrator          | Dockerfile `MIGRATE_VERSION` only                                                                                                                                                                            | `make migration` and the Migration Check read it from there, so one edit moves all three. |
