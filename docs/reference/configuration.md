# Configuration & secrets

One YAML file configures each backend; secrets enter by reference. This page lists every setting of the TNSW backend and its agency instances, the portals and the Helm chart, and every secret the system uses, ThunderID's included. The rule behind all of it: each backend reads one `config.yaml` at startup and only two environment variables of its own. A secret enters that file only as an `{{env:NAME}}` or `{{file:/path}}` placeholder, and one that does not resolve stops the process before it serves a request.

## How the server loads and checks its configuration

The server (`cmd/server`) takes no command-line flags. It reads the file named by the `CONFIG_PATH` environment variable; when that is unset or blank it reads `configs/config.yaml`, relative to the working directory (`/app` in the image). The file is mandatory. The `otc` CLI reads the same path and decodes only its `db` section; the schema migrator reads `db` and `migrationDir` from the file its own `CONFIG_PATH` names (default `./config.yaml`).

1. Read the file and parse it as YAML.
2. Resolve every placeholder in every string value of the whole file, including sections the reading program ignores. An unresolved placeholder stops the load and names its YAML path.
3. Decode into the `Config` struct. Unknown keys are ignored. A value that does not parse, such as `readTimeout: soon` or `logLevel: loud`, stops the load.
4. Validate every section (list below). There are no built-in defaults for required settings: one left out or empty stops the server.
5. Build the components. Several of them check their settings again and stop the start on a fault, still before the port opens.

```mermaid
flowchart TD
  accTitle: Server startup and configuration faults
  accDescr: The server picks its file, parses it, resolves placeholders, decodes, validates and builds its components before it serves; a fault at any of those steps makes it exit before the port opens.
  pick["Pick file<br/>CONFIG_PATH"] --> parse["Parse<br/>YAML"] --> resolve["Resolve<br/>placeholders"] --> decode["Decode<br/>into Config"] --> validate["Validate<br/>each section"] --> build["Build<br/>DB, Temporal"] --> serve["Serve<br/>server.port"]
  parse -.-> exitn
  resolve -. "unset variable" .-> exitn
  decode -.-> exitn
  validate -. "missing key" .-> exitn
  build -.-> exitn
  exitn["Exit before the port opens;<br/>the error names the key or YAML path"]
```

_Startup runs top to bottom. A fault at any step from parsing to building the components (dashed arrows) stops the process before it listens; there is no partial start._

Source: [`cmd/server/config/config.go`](../../cmd/server/config/config.go), [`configyaml/configyaml.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/configyaml/configyaml.go), [`secret/secret.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/secret/secret.go).

### Placeholder syntax

| Written as the value | Resolves to                                                                | Fails the load when                                                                      |
| -------------------- | -------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| `"{{env:NAME}}"`     | The value of environment variable `NAME`.                                  | `NAME` is unset or empty.                                                                |
| `"{{file:/path}}"`   | The file's content, with surrounding whitespace trimmed.                   | The path is not a regular file, is larger than 4,096 bytes, cannot be read, or is empty. |
| `"{{literal:text}}"` | `text` as written.                                                         | Never.                                                                                   |
| Any other `{{...}}`  | The text inside the braces, as a literal (an unknown scheme is a literal). | Never.                                                                                   |

- The placeholder must be the whole value: `"{{env:A}}-suffix"` is left as written.
- Quote it. Unquoted, YAML reads `{` as the start of a mapping.
- The resolved text is re-typed, so a placeholder may fill a number or boolean field.
- Resolution happens once, at startup. A changed secret takes effect after a restart.
- The prefixes `env:` and `file:` without braces are a different mechanism: `core/secret` references, read only by fields typed for them. In this code base that is the GovPay+ `private_key` (see [payment](#payment-payment-methods-and-govpay)).

```yaml
db:
  postgres:
    password: "{{env:DB_PASSWORD}}"     # whole value, quoted
storage:
  tokenKeyset: "{{file:/path}}"         # file content, trimmed, at most 4,096 bytes
```

### What stops the server at startup

Load-time validation runs in this order: `mode`; `server`; `db`; `storage`; `authn`; `catalog`; the mode's own checks (TNSW: `integrations.slpaWebhookSecret` set; agency: `flows.clients` enabled with at least one workflow); the `APP_ENV` gate on `authn.insecureSkipTLSVerify`; `services` not empty, with the same gate on each `services[].auth.oauth2.insecureSkipTLSVerify`; `temporal`; `cors`; `notification`; `artifactLoader`; `otel`; `artifacts`; `flows` against the catalog.

The bootstrap then stops the start when: the OTLP exporters cannot be built; the database does not answer a ping within 10 seconds; a payment method's gateway, payee mapping or key file is invalid; a `refid` format does not compile; the artifact manifests cannot be loaded or a pinned `manifestVersion` is not published; a `flows` workflow is missing from the current manifest; a service's `auth` block is invalid; a `storage.allowedInternalUploadTypes` name is not a catalog client; a `services[].tls` block names only one of its two files; the Temporal client cannot read its TLS files or reach the server (it connects eagerly); or, in TNSW mode, `catalog.roles` does not map `trader` and `cha`.

Some faults show only on first use: an unparsable `services[].timeout` fails every call to that service, and an empty `url` makes every call to it panic; a missing mTLS file fails each call that needs it; a missing GovPay+ key answers every GovPay+ call with 500; with no `refid` issuers every payment and `REFID_GENERATOR` step fails; when `refid` has no `payment_ref` format under the issuer `payment.referenceIssuer` names, every payment of a fee without a format of its own fails; with no notification provider the server logs a warning and sends nothing. The exception is the service `storage.proxy.service` names, whose client is built at startup: there either `services` fault stops the start, the empty `url` with a panic.

> [!WARNING]
> Unknown keys are ignored. A misspelled optional key (for example `fileCacheByte`) silently keeps its default; a misspelled required key surfaces as that key missing.

## Which file each process reads

The repositories hold templates and local-development values only. The live copies are listed in `.gitignore` (`.env*` except examples, `configs/config.yaml`, `configs/config.docker.yaml`, `configs/companies.json`, `certs/ippc/`, `certs/govpay/`, `bucket/`) and in `.dockerignore`, so no build bakes them. `make setup` creates each live copy from its template when it is missing.

| Template                                                                                                     | Live copy                                      | Read by                                                                                                                                                                                                                                               |
| ------------------------------------------------------------------------------------------------------------ | ---------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [`configs/config.example.yaml`](../../configs/config.example.yaml)                                           | `configs/config.yaml`                          | The server and `otc` on a native run; services on `localhost`.                                                                                                                                                                                        |
| [`configs/config.docker.example.yaml`](../../configs/config.docker.example.yaml)                             | `configs/config.docker.yaml`                   | The compose `api`, `migrate` and `seed-companies` containers (`CONFIG_PATH: configs/config.docker.yaml`); services by container hostname.                                                                                                             |
| [`configs/agency/<code>/config.yaml`](../../configs/agency/cda/config.yaml)                                  | Tracked as is                                  | An agency backend run natively with `<code>.env`.                                                                                                                                                                                                     |
| [`configs/agency/<code>/config.docker.yaml`](../../configs/agency/cda/config.docker.yaml)                    | Tracked as is                                  | The compose `<code>-init` (migrator) and `<code>-api` containers.                                                                                                                                                                                     |
| [`deployments/helm/values-example.yaml`](../../deployments/helm/values-example.yaml)                         | The operator's values file                     | `backend.config` becomes the server's file; `migration.config` the migration Job's.                                                                                                                                                                   |
| [`.env.example`](../../.env.example)                                                                         | `.env`                                         | Docker Compose variable interpolation, `make test-e2e`, and `otc` (which loads `.env` from its working directory for variables not already set). The server itself never reads `.env`; for a native run export it first (`set -a; . ./.env; set +a`). |
| [`idp/.env.example`](../../idp/.env.example)                                                                 | `idp/.env`                                     | The `thunderid-setup` and `thunderid` containers (`env_file`).                                                                                                                                                                                        |
| [`portals/apps/trader-app/public/config.example.js`](../../portals/apps/trader-app/public/config.example.js) | `public/config.js`                             | The trader portal under Vite and under compose.                                                                                                                                                                                                       |
| [`configs/agency/<code>/portal-config.js`](../../configs/agency/cda/portal-config.js), `branding.json`       | Tracked as is                                  | The compose agency portal containers.                                                                                                                                                                                                                 |
| [`configs/companies.example.json`](../../configs/companies.example.json)                                     | `configs/companies.json`                       | `otc company apply -f` (compose `seed-companies`). Each company lists its `roles`, such as `["cha"]`; `otc` refuses a file that names `hasCha`.                                                                                                       |
| none (generated)                                                                                             | `certs/govpay/go_private.pem`, `go_public.pem` | The local GovPay+ key pair `make setup` generates with `openssl`; local runs only.                                                                                                                                                                    |
| none (operator-supplied)                                                                                     | `certs/ippc/nppo.crt`, `nppo.key`              | The IPPC hub mTLS pair compose mounts at `/certs/ippc`.                                                                                                                                                                                               |

The runtime image bakes `/app/configs` with the example templates and the agency directories, which hold local-development values only. A deployment always supplies its own file.

## Top-level sections and the modes that use them

The reference below follows the field order of `Config` in [`cmd/server/config/config.go`](../../cmd/server/config/config.go). Two differences from the order the repository's contributor rules (`AGENTS.md`) state: `AGENTS.md` names a `consignment` section between `integrations` and `otel`, where the struct has `flows` (a `consignment:` key in a file is ignored); and the five agency config files place `flows` directly after `catalog`. The loader does not care about order.

| Section          | Go type                                                                        | TNSW mode                                    | Agency mode                       |
| ---------------- | ------------------------------------------------------------------------------ | -------------------------------------------- | --------------------------------- |
| `mode`           | `config.Mode`                                                                  | `tnsw`                                       | `agency`                          |
| `server`         | `config.ServerConfig`                                                          | Required                                     | Required                          |
| `db`             | `core/database` `Config` (v0.3.0)                                              | Required                                     | Required, its own database        |
| `temporal`       | `core/temporal` `Config` (commit `15cc89bc69d6`)                               | Required                                     | Required, its own namespace       |
| `storage`        | `core/platform/storage` `Config`                                               | `local` or `s3`                              | `proxy` to TNSW                   |
| `authn`          | `core/platform/authn` `Config`                                                 | Required                                     | Required, its own audience        |
| `catalog`        | `core/platform/catalog` `Catalog`                                              | Roles `trader`, `cha`; one client per caller | The agency's roles; client `tnsw` |
| `artifactLoader` | `core/artifact/loaders` `Config`                                               | Required                                     | Required                          |
| `artifacts`      | `config.ArtifactsConfig`                                                       | Optional                                     | Optional                          |
| `cors`           | `core/cors` `Config` (v0.1.0)                                                  | Required                                     | Required                          |
| `services`       | `[]core/remote.ServiceConfig` (commit `f8364bdf1042`)                          | Required; eight entries in the examples      | Required; one entry, `tnsw`       |
| `payment`        | `config.PaymentConfig`: `core/payment` `Config` (v0.6.0) and `referenceIssuer` | GovPay+                                      | Left out                          |
| `refid`          | `core/refid` `Config` (v0.5.0)                                                 | Needed by payments and `REFID_GENERATOR`     | Only for the agency's own formats |
| `notification`   | `config.NotificationConfig`                                                    | Optional                                     | Optional                          |
| `integrations`   | `external-integration` `Config`                                                | `slpaWebhookSecret` required                 | Not read                          |
| `flows`          | `core/platform/caseflow` `Config`                                              | `users`, optional                            | `clients`, required               |
| `otel`           | `core/telemetry` `Config` (commit `9f4422ece412`)                              | Optional                                     | Optional                          |

In the tables that follow, "Default" is what the code uses when the key is left out, and a dash means the key has none. (secret) marks a key whose value must be a placeholder.

## `mode`: TNSW or agency

Defined in [`cmd/server/config/mode.go`](../../cmd/server/config/mode.go).

| Key    | Type   | Default | Required   | Meaning                                                                                                                                                                                                                                                                   |
| ------ | ------ | ------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `mode` | string | -       | (required) | `tnsw` or `agency`. There is no default, so an agency cannot start as TNSW by omission. The modes are exclusive: TNSW serves the consignment, company, payment and webhook routes; an agency serves inject and case routes instead (see [Architecture](architecture.md)). |

```yaml
mode: tnsw
```

## `server`: listener, timeouts and log level

Defined and validated in [`cmd/server/config/config.go`](../../cmd/server/config/config.go); logging in [`internal/bootstrap/logging.go`](../../internal/bootstrap/logging.go).

| Key                 | Type                             | Default | Required   | Meaning                                                                                                                                                                                                                                                                                                      |
| ------------------- | -------------------------------- | ------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `port`              | int                              | -       | (required) | Listen port, 1 to 65535. Keep it equal to Helm `backend.containerPort` (8080); the image's health check calls `127.0.0.1:8080`.                                                                                                                                                                              |
| `serviceURL`        | URL                              | -       | (required) | This API's base URL as callers reach it; must be an absolute http or https URL. The server validates it and reads it nowhere else.                                                                                                                                                                           |
| `logLevel`          | `debug`, `info`, `warn`, `error` | `info`  | no         | Minimum level of the system log (text on stdout, and OTLP when log export is on). `debug` adds source locations and logs each call through `services`; it also logs in full each submission to Customs' SLC Edge, its answer and each SLC Edge callback, declaration data included. Audit records ignore it. |
| `maxRequestBytes`   | int, bytes                       | -       | (required) | Largest JSON request body the task, workflow-admin and agency client-flow handlers accept; above zero. The server warns at startup when it is above 1 MiB (1048576), because a task submission is held in memory at several times its size. Uploads have their own limit, `storage.maxUploadBytes`.          |
| `readHeaderTimeout` | Go duration                      | -       | (required) | Above zero, for example `5s`.                                                                                                                                                                                                                                                                                |
| `readTimeout`       | Go duration                      | -       | (required) | Above zero (`15s` in the examples).                                                                                                                                                                                                                                                                          |
| `writeTimeout`      | Go duration                      | -       | (required) | Above zero (`30s`).                                                                                                                                                                                                                                                                                          |
| `idleTimeout`       | Go duration                      | -       | (required) | Above zero (`60s`).                                                                                                                                                                                                                                                                                          |

```yaml
server:
  port: 8080
  serviceURL: "https://<api-host>"
  logLevel: info
  maxRequestBytes: 1048576
  readHeaderTimeout: 5s
  readTimeout: 15s
  writeTimeout: 30s
  idleTimeout: 60s
```

## `db`: the PostgreSQL connection

Defined in [`database/config.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/database/config.go) (core/database v0.3.0); the extra checks are in [`internal/database/config.go`](../../internal/database/config.go). The server, `otc` and the migrator share this shape. Schema and migrations are in [Data](data.md).

| Key                                    | Type   | Default        | Required   | Meaning                                                                                                                                                                                                                                          |
| -------------------------------------- | ------ | -------------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `driver`                               | string | -              | (required) | `postgres`. core/database also names `mysql` and `sqlite`; the server refuses them when it connects. The migrator defaults an unset driver to `sqlite`, so always set it.                                                                        |
| `postgres.host`                        | string | -              | (required) | Database host.                                                                                                                                                                                                                                   |
| `postgres.port`                        | int    | -              | (required) | 1 to 65535.                                                                                                                                                                                                                                      |
| `postgres.user`                        | string | -              | (required) | Database account.                                                                                                                                                                                                                                |
| `postgres.password` (secret)           | string | -              | (required) | `"{{env:DB_PASSWORD}}"` in every example.                                                                                                                                                                                                        |
| `postgres.name`                        | string | -              | (required) | Database name: `nsw_db` for TNSW in the examples, `<code>_db` for an agency.                                                                                                                                                                     |
| `postgres.sslMode`                     | string | -              | (required) | libpq `sslmode`. The examples use `disable` locally and `require` in Helm. Left empty, the driver would fall back to `prefer` and silently connect in plaintext when TLS fails, so the server refuses it. The migrator defaults it to `require`. |
| `postgres.pool.maxIdleConns`           | int    | -              | (required) | Above zero (10 in the examples).                                                                                                                                                                                                                 |
| `postgres.pool.maxOpenConns`           | int    | -              | (required) | Above zero (100). Unset would mean no limit, so the server refuses it.                                                                                                                                                                           |
| `postgres.pool.maxConnLifetimeSeconds` | int    | -              | (required) | Above zero (3600).                                                                                                                                                                                                                               |
| `migrationDir` (migrator only)         | path   | `./migrations` | no         | Top-level key the migrator reads; the `tnsw-migrate` image bakes the SQL at `/app/migrations`.                                                                                                                                                   |

```yaml
db:
  driver: postgres
  postgres:
    host: <db-host>
    port: 5432
    user: <db-user>
    password: "{{env:DB_PASSWORD}}"
    name: nsw_db
    sslMode: require
    pool:
      maxIdleConns: 10
      maxOpenConns: 100
      maxConnLifetimeSeconds: 3600
```

## `temporal`: the Temporal frontend and its TLS

Defined in [`temporal/config.go`](https://github.com/OpenNSW/core/blob/15cc89bc69d6ec9edfc17d7f4cce0bc34d294d6a/temporal/config.go) (core/temporal at commit `15cc89bc69d6`, after v0.1.0). Temporal operations are in [Deploy and operate](deploy-operate.md).

| Key                                    | Type   | Default           | Required        | Meaning                                                                                                                                                                                                                                   |
| -------------------------------------- | ------ | ----------------- | --------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `host`                                 | string | -                 | (required)      | Temporal frontend host.                                                                                                                                                                                                                   |
| `port`                                 | int    | -                 | (required)      | 1 to 65535 (7233 in the examples).                                                                                                                                                                                                        |
| `namespace`                            | string | -                 | (required)      | `default` for TNSW in the examples; each agency has its own (`cda`, `efc`, `fcau`, `npqs`, `sltb`) so no worker picks up another deployment's workflows. The namespace must exist; the compose `<code>-init` jobs create the agency ones. |
| `tls`                                  | object | absent: plaintext | no              | TLS to the frontend; mutual TLS when `certFile` and `keyFile` are set.                                                                                                                                                                    |
| `tls.caFile`                           | path   | system roots      | no              | PEM CA bundle that signs the server certificate.                                                                                                                                                                                          |
| `tls.certFile`, `tls.keyFile` (secret) | paths  | -                 | both or neither | PEM client certificate and key. The files are read once at startup: restart after a renewal.                                                                                                                                              |
| `tls.serverName`                       | string | `host`            | no              | Name the server certificate must carry.                                                                                                                                                                                                   |

```yaml
temporal:
  host: <temporal-host>
  port: 7233
  namespace: default
  tls:                                  # leave out for plaintext
    caFile: /certs/temporal/ca.crt
    certFile: /certs/temporal/tls.crt
    keyFile: /certs/temporal/tls.key
```

## `storage`: uploaded files and file tokens

`type` picks the backend: `local` (files under a directory), `s3` (an S3 or S3-compatible bucket) or `proxy` (another deployment's storage, which agencies use). Clients never see storage keys: they hold file tokens sealed with `tokenKeyset`, which every type needs. Defined in [`platform/storage/config.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/config.go), with the backend blocks from [`storage/config.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/storage/config.go), [`storage/drivers/local_config.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/storage/drivers/local_config.go) and [`storage/drivers/s3_config.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/storage/drivers/s3_config.go) (core/storage v0.5.0).

| Key                                            | Type                     | Default                      | Required        | Meaning                                                                                                                                                                                                                                                                                                                                  |
| ---------------------------------------------- | ------------------------ | ---------------------------- | --------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `type`                                         | string                   | -                            | (required)      | `local`, `s3` or `proxy`.                                                                                                                                                                                                                                                                                                                |
| `tokenKeyset` (secret)                         | string                   | -                            | (required)      | Comma-separated `kid:key` pairs, newest first. Each `kid` matches `[a-z0-9_-]{1,32}`; each key is 32 random bytes in standard base64. The first pair seals new tokens; any listed pair opens a token that names it. Different in every deployment.                                                                                       |
| `tokenTTLSeconds`                              | int                      | 3600                         | no              | Lifetime of the read tokens a task view gives a user. Upload tokens and machine clients' tokens never expire. Negative is refused.                                                                                                                                                                                                       |
| `presignTTLSeconds`                            | int                      | -                            | `local`, `s3`   | Lifetime of presigned upload and download URLs; above zero (900 in the examples).                                                                                                                                                                                                                                                        |
| `allowedUploadTypes`                           | list                     | -                            | `local`, `s3`   | MIME types users may upload, compared exactly (lower case, no parameters); others get 415.                                                                                                                                                                                                                                               |
| `allowedInternalUploadTypes`                   | map: client name to list | none                         | no              | Extra types a machine client may store on `POST /api/v1/internal/storage` (scope `storage:internalwrite`), keyed by `catalog.clients` name. The examples grant `npqs: [text/html]` for the documents NPQS generates.                                                                                                                     |
| `uploadTypeExtensions`                         | map: type to list        | -                            | `local`, `s3`   | File-name extensions each type may have, preferred first. A name with another extension gets 400; a name without one gets the first. Every type in the two lists above needs an entry.                                                                                                                                                   |
| `inlineTypes`                                  | list                     | -                            | `local`, `s3`   | Types a download opens in the browser; everything else downloads as an attachment. A type users may upload may be listed only if it is one of `application/pdf`, `image/png`, `image/jpeg`, `image/gif`, `image/webp`, `text/plain`; otherwise startup fails, because a type such as `text/html` would run script from the API's origin. |
| `maxUploadBytes`                               | int                      | -                            | `local`, `s3`   | Largest upload; above zero (33554432, 32 MiB, in the examples).                                                                                                                                                                                                                                                                          |
| `local.baseDir`                                | path                     | -                            | `local`         | Directory for files (`./bucket`, which is `/app/bucket` in the image; mount a volume there).                                                                                                                                                                                                                                             |
| `local.publicURL`                              | URL                      | -                            | `local`         | Origin presigned local URLs are built on: this API's public URL.                                                                                                                                                                                                                                                                         |
| `local.putSecret` (secret)                     | string                   | -                            | `local`         | HMAC key that signs presigned upload URLs.                                                                                                                                                                                                                                                                                               |
| `local.routePrefix`                            | path                     | `/api/v1/storage`            | no              | Must be unset or `/api/v1/storage`.                                                                                                                                                                                                                                                                                                      |
| `s3.bucket`, `s3.region`                       | string                   | -                            | `s3`            | Bucket and region (`auto` for Cloudflare R2, as in values-example).                                                                                                                                                                                                                                                                      |
| `s3.endpoint`                                  | URL                      | AWS S3                       | no              | Endpoint of an S3-compatible store.                                                                                                                                                                                                                                                                                                      |
| `s3.accessKey`, `s3.secretKey` (secret)        | string                   | AWS default credential chain | both or neither | Static credentials; leave both out to use the default chain (for example IRSA).                                                                                                                                                                                                                                                          |
| `s3.publicURL`                                 | URL                      | none                         | no              | Base URL files are served from, for a CDN-fronted bucket.                                                                                                                                                                                                                                                                                |
| `proxy.service`                                | string                   | -                            | `proxy`         | The `services[].id` of the owning deployment (`tnsw` for agencies), which supplies URL and credentials.                                                                                                                                                                                                                                  |
| `proxy.uploadPath`, `proxy.internalUploadPath` | path                     | -                            | `proxy`         | `/api/v1/storage` and `/api/v1/internal/storage` on TNSW.                                                                                                                                                                                                                                                                                |
| `proxy.downloadPath`, `proxy.deletePath`       | path                     | -                            | `proxy`         | Must contain `{key}`: `/api/v1/storage/{key}`.                                                                                                                                                                                                                                                                                           |
| `proxy.allowedUploadTypes`                     | list                     | -                            | `proxy`         | What this deployment's users may send; others get 415 before the file leaves. The owning service's own list still decides.                                                                                                                                                                                                               |

In `proxy` mode the top-level `allowedUploadTypes`, `allowedInternalUploadTypes`, `uploadTypeExtensions`, `inlineTypes`, `maxUploadBytes` and `presignTTLSeconds` are not read.

```yaml
storage:
  type: s3
  presignTTLSeconds: 900
  allowedUploadTypes: [application/pdf, image/jpeg, image/png]
  allowedInternalUploadTypes:
    npqs: [text/html]
  uploadTypeExtensions:
    application/pdf: [.pdf]
    image/jpeg: [.jpg, .jpeg, .jfif]
    image/png: [.png]
    text/html: [.html]
  inlineTypes: [application/pdf, image/png, image/jpeg, text/plain, text/html]
  maxUploadBytes: 33554432
  tokenKeyset: "{{env:STORAGE_TOKEN_KEYSET}}"
  tokenTTLSeconds: 3600
  s3:
    bucket: <bucket>
    region: <region>
    accessKey: "{{env:STORAGE_S3_ACCESS_KEY}}"
    secretKey: "{{env:STORAGE_S3_SECRET_KEY}}"
```

## `authn`: which tokens the API accepts

Defined in [`platform/authn/config.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/authn/config.go); the built-in claims are in [`platform/authn/principal.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/authn/principal.go). ThunderID's side is in [ThunderID](thunderid.md).

| Key                                       | Type   | Default | Required   | Meaning                                                                                                                                                                                                                                                                                                                                       |
| ----------------------------------------- | ------ | ------- | ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `jwksURL`                                 | URL    | -       | (required) | The IdP's key set, `<idp>/oauth2/jwks`. May be an in-cluster address.                                                                                                                                                                                                                                                                         |
| `issuer`                                  | URL    | -       | (required) | Must equal the `iss` in tokens. ThunderID issues its `jwt.issuer`, which defaults to its `server.public_url`.                                                                                                                                                                                                                                 |
| `audience`                                | string | -       | (required) | The API resource identifier tokens must carry in `aud`: `https://api.nsw-srilanka.local` for TNSW in the examples, and `https://api.<code>.nsw-agency.local` for each agency API, set in that agency's own `authn.audience` (`https://api.cda.nsw-agency.local` in [`configs/agency/cda/config.yaml`](../../configs/agency/cda/config.yaml)). |
| `insecureSkipTLSVerify`                   | bool   | false   | no         | Skips TLS verification of the JWKS fetch. Refused unless `APP_ENV=development`.                                                                                                                                                                                                                                                               |
| `extraUserClaims.required`, `.optional`   | lists  | none    | no         | Further top-level claims read from user tokens. A required one missing gets 401 on every request. `email`, `phone_number`, `ouId`, `ouHandle` and the claims the token library binds (`client_id`, `grant_type`, `scope`, `roles` and the registered JWT claims such as `sub`) cannot be listed.                                              |
| `extraClientClaims.required`, `.optional` | lists  | none    | no         | The same for `client_credentials` tokens; here only the library's own claims are refused.                                                                                                                                                                                                                                                     |

Every user token must carry `email`, `ouId` and `ouHandle` (`phone_number` is read when present), so the IdP must release them into the access token.

```yaml
authn:
  jwksURL: "https://<idp-host>/oauth2/jwks"
  issuer: "https://<idp-host>"
  audience: "https://api.nsw-srilanka.local"
  insecureSkipTLSVerify: false
```

## `catalog`: logical names to IdP roles and client IDs

Configuration and artifacts name principals by logical names (`trader`, `cda`); the catalog maps them onto this deployment's IdP role names and OAuth2 client IDs. Defined in [`platform/catalog/catalog.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/catalog/catalog.go).

| Key       | Type                   | Default | Required                                   | Meaning                                                                                                                                                                               |
| --------- | ---------------------- | ------- | ------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `roles`   | map: name to role      | -       | at least one entry in `roles` or `clients` | Role name as the token carries it. TNSW must map `trader` and `cha`. An agency maps every role its tasks name; for client flows the server checks the task's `read.roles` at startup. |
| `clients` | map: name to client ID | -       | as above                                   | Client ID a machine caller presents. TNSW maps each agency (`cda`, `efc`, `fcau`, `npqs`, `sltb`), `slce` and `govpay`. An agency maps `tnsw` to the TNSW-to-agency client.           |

Empty values are refused. The task authz rules in the artifacts, `storage.allowedInternalUploadTypes` and `flows` all use these names. In TNSW an agency's key must also equal its `services[].id`: TNSW issues the file tokens it sends that agency to the client mapped under the service's name. Values must match the role names and client IDs ThunderID holds in each environment (see [ThunderID](thunderid.md)).

```yaml
catalog:
  roles:
    trader: Trader
    cha: CHA
  clients:
    cda: CDA_TO_NSW
    efc: EFC_TO_NSW
    fcau: FCAU_TO_NSW
    npqs: NPQS_TO_NSW
    sltb: SLTB_TO_NSW
    slce: SLCE_TO_NSW
    govpay: GOVPAY_TO_NSW
```

## `artifactLoader`: where artifacts come from

Only the block for `type` is read. Defined in [`artifact/loaders/factory.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/loaders/factory.go) and its [`github`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/loaders/github/config.go), [`local`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/loaders/local/config.go) and [`s3`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/loaders/s3/config.go) configs. Releasing artifacts into a store is in [One Trade Artifacts](artifacts.md).

A shared or production environment uses `type: s3` on a store that the artifacts repository's `deploy-release.yml` fills, with `prefix` set to `[<S3_PREFIX>/]<bundle>` (`tnsw` for TNSW). Only that store holds the versioned `manifest_vN.json` files. The `github` and `local` loaders read a repository tree, which holds only `manifest.json`, and are for development. Core loads such a source as version 1 ([`artifact/set.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/set.go)), with these effects:

- Every flow records manifest version 1, and `artifacts.manifestVersion` has nothing to pin.
- Files are not cached: each is fetched from the source on every use, so with `github` GitHub is a run-time dependency of every step.
- Moving the `ref`, or editing the tree, changes the templates of flows already running.

This holds for any `github.ref`, a release tag or a SHA included: a one-trade-artifacts release tag points at a `main` commit ([`release.yml`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/workflows/release.yml)), whose `tnsw/` folder holds only `manifest.json`; the versioned bundles are the release's assets.

| Key                                         | Type   | Default                             | Required        | Meaning                                                                                                                                                 |
| ------------------------------------------- | ------ | ----------------------------------- | --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `type`                                      | string | -                                   | (required)      | `local`, `github` or `s3`.                                                                                                                              |
| `local.root`                                | path   | -                                   | `local`         | Directory holding the manifests; must exist at startup.                                                                                                 |
| `github.owner`, `github.repo`, `github.ref` | string | -                                   | `github`        | `OpenNSW`, `one-trade-artifacts`, and a ref (`main` in the examples). Whatever the ref, the source is a `manifest.json` tree, as above.                 |
| `github.basePath`                           | path   | repository root                     | no              | `tnsw` for TNSW; an agency's bundle folder for an agency.                                                                                               |
| `github.token` (secret)                     | string | none                                | no              | Needed for a private repository; lifts the API rate limit on a public one.                                                                              |
| `github.baseURL`                            | URL    | `https://api.github.com`            | no              | REST root for GitHub Enterprise Server.                                                                                                                 |
| `github.useRawHost`                         | bool   | false                               | no              | Fetch from the raw-content host instead of the REST API: no token, no REST rate limit, but branch refs are cached for a few minutes.                    |
| `github.rawBaseURL`                         | URL    | `https://raw.githubusercontent.com` | no              | Raw-content host.                                                                                                                                       |
| `s3.bucket`, `s3.region`                    | string | -                                   | `s3`            | The artifact store.                                                                                                                                     |
| `s3.endpoint`                               | URL    | AWS S3                              | no              | S3-compatible endpoint (path-style addressing).                                                                                                         |
| `s3.accessKey`, `s3.secretKey` (secret)     | string | AWS default credential chain        | both or neither | Static credentials.                                                                                                                                     |
| `s3.prefix`                                 | string | bucket root                         | no              | Key prefix. The artifacts repository's `deploy-release.yml` writes each bundle to `s3://<bucket>/[<prefix>/]<bundle>`, so TNSW's prefix ends in `tnsw`. |

```yaml
# A shared environment: the store deploy-release.yml fills
artifactLoader:
  type: s3
  s3:
    bucket: <artifact-bucket>
    region: <region>
    endpoint: "https://<s3-endpoint>"   # leave out for AWS S3
    prefix: <S3_PREFIX>/tnsw            # or tnsw when S3_PREFIX is empty
    accessKey: "{{env:ARTIFACT_S3_ACCESS_KEY}}"
    secretKey: "{{env:ARTIFACT_S3_SECRET_KEY}}"
```

## `artifacts`: manifest version and file cache

Defined in [`cmd/server/config/config.go`](../../cmd/server/config/config.go).

| Key               | Type | Default    | Required | Meaning                                                                                                                                                                                                                                                          |
| ----------------- | ---- | ---------- | -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `manifestVersion` | int  | 0          | no       | 0 starts new flows on the highest published `manifest_vN.json`. N pins them to version N, to roll back or to publish a manifest before turning it on; N must be published or startup fails. Negative is refused. Running flows keep the version they started on. |
| `fileCacheBytes`  | int  | 0 (64 MiB) | no       | Bytes of artifact files kept in memory, least recently used evicted. Negative turns the cache off. Only versioned manifests are cached; a source with only `manifest.json` is fetched every time.                                                                |

```yaml
artifacts:
  manifestVersion: 0
  fileCacheBytes: 0
```

## `cors`: browser origins

Defined in [`cors/config.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/cors/config.go) (core/cors v0.1.0); the server also requires the methods and headers lists.

| Key                | Type         | Default             | Required   | Meaning                                                                                                                                                                                                             |
| ------------------ | ------------ | ------------------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `allowedOrigins`   | list         | -                   | (required) | Exact origins of the portals that call this API, each an absolute http or https URL. TNSW lists the agency portals too, because they call its storage directly. `*` is allowed only with `allowCredentials: false`. |
| `allowedMethods`   | list         | -                   | (required) | `[GET, POST, PUT, DELETE, OPTIONS]` in the examples. Empty would refuse every preflight.                                                                                                                            |
| `allowedHeaders`   | list         | -                   | (required) | `[Content-Type, Authorization]`.                                                                                                                                                                                    |
| `allowCredentials` | bool         | false               | no         | `true` in the examples.                                                                                                                                                                                             |
| `maxAge`           | int, seconds | 0 (header not sent) | no         | Preflight cache time (3600).                                                                                                                                                                                        |

```yaml
cors:
  allowedOrigins: ["https://<trader-portal-host>"]
  allowedMethods: [GET, POST, PUT, DELETE, OPTIONS]
  allowedHeaders: [Content-Type, Authorization]
  allowCredentials: true
  maxAge: 3600
```

## `services`: outbound systems and their credentials

Calls to agencies and partner systems go through this registry; notification providers, the artifact loader and OTLP export have their own settings. Code and artifacts call a service by its `id` (`service_id` in a task template, `storage.proxy.service`), so the ids are fixed by the artifacts. Defined in [`remote/manager.go`](https://github.com/OpenNSW/core/blob/f8364bdf1042372554bf91bb6db5ee66f317dec2/remote/manager.go), [`remote/auth/build.go`](https://github.com/OpenNSW/core/blob/f8364bdf1042372554bf91bb6db5ee66f317dec2/remote/auth/build.go) and [`remote/auth/oauth2.go`](https://github.com/OpenNSW/core/blob/f8364bdf1042372554bf91bb6db5ee66f317dec2/remote/auth/oauth2.go) (core/remote at commit `f8364bdf1042`, after v0.9.0). Each system's protocol is in [Integrations](integrations.md).

| Key                                                | Type                         | Default | Required               | Meaning                                                                                                                                                                                                         |
| -------------------------------------------------- | ---------------------------- | ------- | ---------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `id`                                               | string                       | -       | (required)             | Name the code and artifacts use.                                                                                                                                                                                |
| `url`                                              | URL                          | -       | (required)             | Base URL; a trailing slash is dropped. Not validated: building the client of an entry without one panics, which happens on each call to the service, or at startup for the entry `storage.proxy.service` names. |
| `timeout`                                          | Go duration                  | `30s`   | no                     | Per-request timeout.                                                                                                                                                                                            |
| `auth.type`                                        | `apiKey`, `bearer`, `oauth2` | no auth | no                     | Exactly the block named by `type` must be set.                                                                                                                                                                  |
| `auth.oauth2.tokenURL`, `.clientID`                | string                       | -       | with `oauth2`          | Token endpoint and client for the `client_credentials` grant.                                                                                                                                                   |
| `auth.oauth2.clientSecret` (secret)                | string                       | -       | with `oauth2`          | Sent as HTTP Basic (`client_secret_basic`).                                                                                                                                                                     |
| `auth.oauth2.scopes`                               | list                         | none    | no                     | Scopes to request.                                                                                                                                                                                              |
| `auth.oauth2.endpointParams`                       | map: string or list          | none    | no                     | Extra token-request parameters; `resource` names the target API. `grant_type`, `scope`, `client_id` and `client_secret` are refused.                                                                            |
| `auth.oauth2.insecureSkipTLSVerify`                | bool                         | false   | no                     | Token request only; refused unless `APP_ENV=development`.                                                                                                                                                       |
| `auth.apiKey.key`, `.value` (secret)               | string                       | -       | with `apiKey`          | Header name and value.                                                                                                                                                                                          |
| `auth.bearer.token` (secret)                       | string                       | -       | with `bearer`          | Sent as `Authorization: Bearer`.                                                                                                                                                                                |
| `tls.clientCertFile`, `tls.clientKeyFile` (secret) | paths                        | none    | both when `tls` is set | PEM client certificate and key for mutual TLS, read on every TLS handshake, so a replaced file takes effect on the next connection.                                                                             |

The registry logs each call at `debug` only, with its method, host and path but never its query string; a failed token request is logged at `warn`, while a failed call is returned to the code that made it, which decides how to log it.

### The services TNSW and the agencies declare

| id                                   | System                            | Authentication                                                                                                                                                                                                                                                                | Called by                                                                                                               |
| ------------------------------------ | --------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| `cda`, `efc`, `fcau`, `npqs`, `sltb` | The agency backends (agency mode) | OAuth2 client `NSW_TO_<CODE>` at ThunderID, scopes `workflow:inject` and `task:write`, `endpointParams.resource` set to the agency's API identifier, `https://api.<code>.nsw-agency.local` in the examples (the agency's `authn.audience`); secret `M2M_NSW_TO_<CODE>_SECRET` | `EXTERNAL_REVIEW` steps, which start flows on the agency and reply on its parked steps, and a few `AUTH_API_CALL` steps |
| `slpa`                               | SLPA Cargo Management System      | OAuth2 at SLPA's own token endpoint (`/api/nsw/v1/token` in the examples), client issued by SLPA; secret `M2M_NSW_TO_SLPA_SECRET`; timeout `60s`                                                                                                                              | The `SLPA_*` task types and `REMOTE_FILE_ARCHIVER`                                                                      |
| `customs-asycuda`                    | Customs declarations API          | OAuth2 at the token endpoint the entry names, no scopes; secret `M2M_NSW_TO_ASYCUDA_SECRET`                                                                                                                                                                                   | The `CUSTOMS_*` task types                                                                                              |
| `ippc-hub`                           | IPPC ePhyto hub                   | Mutual TLS only (`tls` block); timeout `60s`                                                                                                                                                                                                                                  | `NPQS_EPHYTO_HUB`                                                                                                       |
| `tnsw` (in each agency)              | TNSW's API                        | OAuth2 client `<CODE>_TO_NSW`, scopes `task:write`, `storage:read`, `storage:write` (NPQS adds `storage:internalwrite`), `resource` set to TNSW's API identifier, `https://api.nsw-srilanka.local`; secret `M2M_<CODE>_TO_NSW_SECRET`                                         | `AUTH_API_CALL` (decision callbacks) and `EXTERNAL_REVIEW` steps, and `storage.proxy`                                   |

```yaml
services:
  - id: cda
    url: "https://<cda-api-host>"
    timeout: 30s
    auth:
      type: oauth2
      oauth2:
        tokenURL: "https://<idp-host>/oauth2/token"
        clientID: NSW_TO_CDA
        clientSecret: "{{env:M2M_NSW_TO_CDA_SECRET}}"
        scopes: [workflow:inject, task:write]
        endpointParams:
          resource: https://api.cda.nsw-agency.local
  - id: ippc-hub
    url: "https://<hub-host>/hub"
    timeout: 60s
    tls:
      clientCertFile: /certs/ippc/nppo.crt
      clientKeyFile: /certs/ippc/nppo.key
```

## `payment`: payment methods and GovPay+

Each method has display data, its gateway's own `config`, and the ids it collects each payee's fees under. A PAYMENT step names its payee by `org_id` and `service_id`; the method's entry for that payee is the service's map merged over the org's `defaults`. `referenceIssuer` names the `refid` issuer of the default payment reference format. The methods are defined in [`payment/registry.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/payment/registry.go), [`payment/payee.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/payment/payee.go) and [`payment/gateway_info.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/payment/gateway_info.go) (core/payment v0.6.0); `referenceIssuer` and its `TNSW` default in `PaymentConfig` in [`cmd/server/config/config.go`](../../cmd/server/config/config.go); the fallback to the default format in [`platform/payment/ref_generator.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/payment/ref_generator.go); the GovPay+ block in [`external-integration/payment/govpay/types.go`](../../external-integration/payment/govpay/types.go). An agency leaves the section out.

| Key                                     | Type                        | Default | Required           | Meaning                                                                                                                                                                                                                                                                            |
| --------------------------------------- | --------------------------- | ------- | ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `referenceIssuer`                       | string                      | `TNSW`  | no                 | The `refid` issuer of the default payment reference format, `<issuer>/payment_ref`, which every fee without a format of its own takes. Blank counts as unset. Not checked at startup: when `refid` has no such format, payments of those fees fail.                                |
| `methods[].id`                          | string                      | -       | per method         | `govpay` is the only id with a gateway in this code base; another id registers display data only.                                                                                                                                                                                  |
| `methods[].is_active`                   | bool                        | false   | no                 | Inactive methods are not offered.                                                                                                                                                                                                                                                  |
| `methods[].render_info.*`               | object                      | empty   | no                 | `display_name`, `description`, `logo_url`, `display_order`, `primary_color`: what the portal shows.                                                                                                                                                                                |
| `config.webhook_client_id` (govpay)     | string                      | -       | yes, for callbacks | The OAuth2 client GovPay+ calls back as (`GOVPAY_TO_NSW`). Empty, the server starts but refuses every callback as not configured.                                                                                                                                                  |
| `config.private_key` (govpay) (secret)  | `file:` or `env:` reference | none    | yes, for calls     | This government organization's RSA private key, PEM (PKCS#1 or PKCS#8), at least 2048 bits. GovPay+ encrypts every call to the matching public key. Unset: the server starts and answers every GovPay+ call with 500. Set but unreadable: startup fails. An inline PEM is refused. |
| `config.base_url` (govpay)              | string                      | none    | no                 | Accepted; no code reads it.                                                                                                                                                                                                                                                        |
| `payees.<org_id>.defaults`              | map                         | none    | no                 | Keys shared by the org's services.                                                                                                                                                                                                                                                 |
| `payees.<org_id>.services.<service_id>` | map                         | -       | per payee          | For `govpay`: `subinst_id` and `service_id`, both required and quoted (unquoted, `001` becomes the number 1). A mapping missing either stops startup; a fee whose payee is not mapped fails its PAYMENT step.                                                                      |

> [!WARNING]
> Write the key as `private_key: "file:/certs/govpay/go_private.pem"`, without braces. As a `{{file:...}}` placeholder the loader would replace it with the PEM text, which the gateway refuses.

```yaml
payment:
  referenceIssuer: TNSW
  methods:
    - id: govpay
      is_active: true
      render_info:
        display_name: GovPay
        display_order: 1
      config:
        webhook_client_id: GOVPAY_TO_NSW
        private_key: "file:/certs/govpay/go_private.pem"
      payees:
        npqs:
          defaults: { subinst_id: "<subinst-id>" }
          services:
            certificate_fee: { service_id: "<service-id>" }
```

## `refid`: reference number formats

Formats for payment references and `REFID_GENERATOR` steps. Every fee without a format of its own takes the `payment_ref` format of the issuer `payment.referenceIssuer` names (`TNSW`/`payment_ref` by default), so the TNSW deployment's `refid` must define that format. The artifacts name the other formats, so every environment needs the same set. With no issuers the server starts, but every payment and `REFID_GENERATOR` step fails. Counters live in the database (see [Data](data.md)). Defined in [`refid/config.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/refid/config.go) (core/refid v0.5.0).

Every `refid` key:

| Key                                                      | Meaning                                                                                                                                                                  |
| -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `issuers[].issuer`                                       | Issuer name, unique; `{issuer}` in scope keys.                                                                                                                           |
| `issuers[].formats[].idType`                             | Format name, unique within the issuer; `{idType}` in scope keys.                                                                                                         |
| `formats[].timezone`                                     | IANA zone (`Asia/Colombo` in the examples). Required when the format has a date segment or a `{yyyy}`, `{yyyyMM}` or `{yyyyMMdd}` scope placeholder; `Local` is refused. |
| `formats[].segments[].type`                              | `literal`, `list`, `date`, `sequence`, `random` or `param`. Outputs are concatenated; at most one `sequence` or `random` per format.                                     |
| `value`                                                  | Text of a `literal` segment.                                                                                                                                             |
| `list`, `param`                                          | A `list` segment takes the caller's `param` value and checks it against `lists.<list>`.                                                                                  |
| `param`, `pattern`                                       | A `param` segment takes the caller's value, which must match the anchored RE2 `pattern`.                                                                                 |
| `format`                                                 | Date pattern: `yyyy`, `yy`, `MM`, `M`, `dd`, `d`, `HH`, `H`, `mm`, `m`, `ss`, `s`; quoted text is literal.                                                               |
| `sequence.scopeKey`, `sequence.padding`                  | Durable counter per resolved scope key; zero-padded to 1 to 18 digits.                                                                                                   |
| `random.scopeKey`, `.charset`, `.length`, `.maxAttempts` | Value unique within the scope key; `numeric`, `alpha` or `alphanumeric`; length at least 1; collision retries 0 to 100, default 10.                                      |
| `lists.<name>`                                           | Allowed values for `list` segments.                                                                                                                                      |

TNSW's example formats: `TNSW` (`payment_ref`, `cusdec_registration_no`, `cusdec_year`), `CDA` (`fee_payment_ref`), `SLTB` (`blend_sheet_no`, `levy_payment_ref`, `lab_payment_ref`) and `NPQS` (`npqs_payment_ref`).

```yaml
refid:
  issuers:
    - issuer: TNSW
      formats:
        - idType: payment_ref
          segments:
            - type: literal
              value: "TNSW"
            - type: random
              random: { scopeKey: "{issuer}:{idType}", charset: alphanumeric, length: 8 }
```

## `notification`: email and SMS providers

One block per channel; every block is optional. With none, the server logs that notifications are disabled and sends nothing. `email` (through PingMailer's API) and `smtp` (straight to an SMTP server) both send email, so at most one may be set. Defined in [`cmd/server/config/notification.go`](../../cmd/server/config/notification.go) with [`providers/email.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/notification/providers/email.go), [`providers/smtp.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/notification/providers/smtp.go) and [`providers/sms.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/notification/providers/sms.go) (core/notification v0.3.0).

| Key                                                        | Default                | Required     | Meaning                                                                                                                      |
| ---------------------------------------------------------- | ---------------------- | ------------ | ---------------------------------------------------------------------------------------------------------------------------- |
| `providers.email.baseURL`                                  | -                      | with `email` | PingMailer API; https unless `allowInsecureHTTP` or a loopback host.                                                         |
| `providers.email.path`                                     | `/notify`              | no           | Endpoint the email is posted to.                                                                                             |
| `providers.email.allowInsecureHTTP`                        | false                  | no           | Allows a plain-http in-cluster `baseURL`; the access token travels on that call.                                             |
| `providers.email.auth` (secret)                            | -                      | with `email` | A `services`-style `auth` block; the examples use `oauth2` with `clientSecret: "{{env:NOTIFICATION_EMAIL_CLIENT_SECRET}}"`.  |
| `providers.email.smtpHost`, `.smtpPort`                    | -                      | with `email` | SMTP server PingMailer relays to; port 1 to 65535.                                                                           |
| `providers.email.sender`, `.senderName`                    | -, none                | `sender`     | From address (also the SMTP identity) and display name.                                                                      |
| `providers.smtp.host`                                      | -                      | with `smtp`  | SMTP server; also the name its certificate is checked against.                                                               |
| `providers.smtp.tlsMode`                                   | `starttls`             | no           | `starttls`, `tls` or `none`; `none` cannot carry credentials.                                                                |
| `providers.smtp.port`                                      | 587, 465 or 25 by mode | no           | SMTP port.                                                                                                                   |
| `providers.smtp.username`, `.password` (secret)            | none                   | no           | AUTH PLAIN credentials; without a username the provider sends unauthenticated.                                               |
| `providers.smtp.sender`, `.senderName`                     | -, none                | `sender`     | Envelope and From address, display name.                                                                                     |
| `providers.sms.baseURL`                                    | -                      | with `sms`   | GovSMS service, https unless loopback; messages go to `<baseURL>/send`.                                                      |
| `providers.sms.sidCode`, `.userName`, `.password` (secret) | -                      | with `sms`   | Sent in every request body. All three are typed as strings, so a value that looks like a number keeps its digits as written. |

```yaml
notification:
  providers:
    smtp:
      host: <smtp-host>
      tlsMode: starttls
      username: <smtp-user>
      password: "{{env:NOTIFICATION_SMTP_PASSWORD}}"
      sender: <sender-address>
    sms:
      baseURL: "https://<sms-host>"
      userName: <sms-user>
      password: "{{env:NOTIFICATION_SMS_PASSWORD}}"
      sidCode: <sid-code>
```

## `integrations`: the SLPA webhook secret

What partner systems need from the deployment beyond `services`. Defined in [`external-integration/config.go`](../../external-integration/config.go) and [`external-integration/slpa/webhook/config.go`](../../external-integration/slpa/webhook/config.go).

| Key                          | Type   | Default | Required                | Meaning                                                                                                                                                                                                                                        |
| ---------------------------- | ------ | ------- | ----------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `slpaWebhookSecret` (secret) | string | -       | (required) in TNSW mode | Shared with SLPA out of band. The Cargo Management System signs each callback body with it (`X-NSW-Signature: sha256=<hex>`, HMAC-SHA256), and that signature is the only authentication of `POST /webhooks/slpa`. An agency does not read it. |

```yaml
integrations:
  slpaWebhookSecret: "{{env:SLPA_WEBHOOK_SECRET}}"
```

## `flows`: workflows users and systems may start

Flows that something outside this deployment's own code may start on a case. `users` serves `POST /api/v1/consignments/{id}/flows` in TNSW; `clients` serves `POST /api/v1/internal/cases/{caseId}/flows` in an agency. Both lists are checked even when disabled. Defined in [`platform/caseflow/config.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/config.go).

| Key                           | Default | Required              | Meaning                                                                                                                   |
| ----------------------------- | ------- | --------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `users.enabled`               | false   | no                    | Turns the user list on (TNSW).                                                                                            |
| `users.workflows[].id`        | -       | per entry             | A workflow in the current manifest, listed once.                                                                          |
| `users.workflows[].label`     | -       | per entry             | Text of the portal's button.                                                                                              |
| `users.workflows[].roles`     | -       | per entry             | Catalog roles; the caller must own the consignment in one of them.                                                        |
| `clients.enabled`             | false   | agency: must be true  | Turns the client list on. An agency without it, or without workflows, does not start.                                     |
| `clients.ouHandle`            | -       | with client workflows | The agency's OU handle, recorded as owner of each case a client flow starts, in every role the flow's task reads.         |
| `clients.caseColumns`         | none    | no                    | Only `name`, mapped to a JSON Pointer into the attributes the client sends (`/traderCompany/name` in the agency configs). |
| `clients.workflows[].id`      | -       | per entry             | A workflow with exactly one task, whose template's `read.roles` are non-empty catalog roles.                              |
| `clients.workflows[].clients` | -       | per entry             | Catalog client names that may start it (`tnsw`).                                                                          |

```yaml
# TNSW: the example's commented-out entry
flows:
  users:
    enabled: true
    workflows:
      - id: slpa-sundry-payment
        label: SLPA sundry payment
        roles: [trader, cha]
```

```yaml
# An agency (CDA)
flows:
  clients:
    enabled: true
    ouHandle: cda
    caseColumns: { name: /traderCompany/name }
    workflows:
      - { id: cda_officer_verification, clients: [tnsw] }
```

## `otel`: OTLP export

Optional export of traces, metrics and logs over OTLP/HTTP. Defined in [`telemetry/config.go`](https://github.com/OpenNSW/core/blob/9f4422ece4124627b00be61719add6abb98f5419/telemetry/config.go) (core/telemetry at commit `9f4422ece412`). Each signal goes to its own endpoint when one is set, otherwise to `endpoint`; a signal with neither is not exported, so with no endpoint at all export is off. Audit records go only to OTLP logs: with log export off the server warns at startup that they are not retained (see [Deploy and operate](deploy-operate.md)).

| Key                                                    | Type   | Default | Required                    | Meaning                                                                                                                                                                                                                                     |
| ------------------------------------------------------ | ------ | ------- | --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `endpoint`                                             | URL    | none    | no                          | OTLP/HTTP base, an absolute http or https URL; `/v1/traces`, `/v1/metrics` and `/v1/logs` are appended for each signal without an endpoint of its own. A URL ending in one of those is cut back to the base, and a query string is dropped. |
| `traces.endpoint`, `metrics.endpoint`, `logs.endpoint` | URL    | none    | no                          | That signal's full OTLP/HTTP URL, path included, used as written in place of `endpoint`; it may point at another backend. It must be an absolute http or https URL.                                                                         |
| `serviceName`                                          | string | -       | when any signal is exported | `service.name` on every signal (`tnsw-api` in the examples), so TNSW and each agency can be told apart.                                                                                                                                     |
| `headers` (secret)                                     | map    | none    | no                          | Sent with every export, to every endpoint; put authentication here, never in the URL.                                                                                                                                                       |

An endpoint that is not an absolute http or https URL, or a missing `serviceName` while a signal is exported, stops startup.

Export on or off, every request except a `/health` probe gets a span and a trace ID: the response carries the ID in `X-Trace-ID`, and stdout lines logged in the request's context carry `trace_id` and `span_id`. A route handler's JSON error body carries the ID as `correlationId`; the 401 and 403 answers of the authentication and scope middleware and the plain-text answers of the payment callbacks do not (see [API](api.md)). With metrics export on, the server sends HTTP server and client metrics, workflow and task lifecycle metrics (`nsw.workflow.*`), Go runtime metrics, database pool metrics (`db.client.connection.*`), Temporal SDK metrics (`temporal_*`) and metrics of outbound calls per service (`nsw.remote.*`).

```yaml
otel:
  endpoint: "https://<otlp-host>/api/default"
  serviceName: tnsw-api
  headers:
    Authorization: "{{env:OTEL_AUTH_HEADER}}"
```

## Environment variables outside config.yaml

The server reads two variables itself. Everything else it takes from the environment arrives through a placeholder, or is read by the Go runtime or a library.

| Variable                      | Read by                         | Effect                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| ----------------------------- | ------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `CONFIG_PATH`                 | Server, `otc`, migrator         | Config file path. Unset: `configs/config.yaml` (server, `otc`) or `./config.yaml` (migrator). The chart sets `<configMountPath>/config.yaml` unless `env` names one.                                                                                                                                                                                                                                                                                                                    |
| `APP_ENV`                     | Server                          | `development` (any case) lets the two `insecureSkipTLSVerify` switches through. Unset or any other value counts as production and the server refuses them. `make dev`, `make preview` and `make test-e2e` export `development`; leave it unset in any real deployment.                                                                                                                                                                                                                  |
| Every `{{env:NAME}}` variable | Server, `otc`, migrator         | Each reader resolves every placeholder in the file it reads, so give each process every variable its file names. See [Secrets inventory](#secrets-inventory).                                                                                                                                                                                                                                                                                                                           |
| `GOMEMLIMIT`                  | Go runtime                      | Soft memory limit. values-example sets `870MiB` under a `1Gi` container limit.                                                                                                                                                                                                                                                                                                                                                                                                          |
| `OTEL_*`                      | OpenTelemetry SDK and exporters | Settings `otel` has no key for come from the standard variables, for example `OTEL_EXPORTER_OTLP_TIMEOUT`, `OTEL_EXPORTER_OTLP_COMPRESSION`, `OTEL_EXPORTER_OTLP_CERTIFICATE` and `OTEL_TRACES_SAMPLER`; `OTEL_RESOURCE_ATTRIBUTES` adds resource attributes other than `service.name`. The endpoint variables, `OTEL_EXPORTER_OTLP_HEADERS` and `OTEL_SERVICE_NAME` are ignored: endpoints, headers and the service name come only from `otel`. Nothing in the repositories sets them. |
| `EDITOR`                      | `otc company edit`              | Editor to open; otherwise the first of `nano`, `vim`, `vi` on the path.                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `E2E`, `GOWORK`               | Replay tests, Go toolchain      | `make test-e2e` sets `E2E=1`; the make targets set `GOWORK=off`. Development only.                                                                                                                                                                                                                                                                                                                                                                                                      |

The variables in `.env.example` and what reads them:

| Variable                                                                    | Read by                                                                                                                                                                                                    |
| --------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `CONFIG_PATH`                                                               | A native run once exported; compose pins its own.                                                                                                                                                          |
| `DB_PORT`                                                                   | Compose: host port of the `db` container (compose default 5432; the file sets 55432 to match `config.example.yaml`).                                                                                       |
| `DB_USERNAME`, `DB_NAME`                                                    | Compose: the Postgres container's user and database; Temporal and the agency init jobs use `DB_USERNAME`.                                                                                                  |
| `DB_SSLMODE`                                                                | Nothing in the compose stack or the server. Only the CI migration test reads a variable of this name (`.github/scripts/test-migrations.sh`, run by `migrations.yml`).                                      |
| `DB_PASSWORD`                                                               | Compose: `db`, `temporal`, the agency init jobs; every config reader through `{{env:DB_PASSWORD}}`.                                                                                                        |
| `M2M_NSW_TO_<CODE>_SECRET` for NPQS, FCAU, CDA, SLPA, EFC, SLTB and ASYCUDA | `services` placeholders.                                                                                                                                                                                   |
| `STORAGE_LOCAL_PUT_SECRET`, `STORAGE_TOKEN_KEYSET`                          | `storage` placeholders.                                                                                                                                                                                    |
| `NOTIFICATION_SMTP_PASSWORD`, `NOTIFICATION_SMS_PASSWORD` (commented out)   | `notification` placeholders. Compose's shared environment passes `NOTIFICATION_EMAIL_CLIENT_SECRET` and `NOTIFICATION_SMTP_PASSWORD` but not the SMS password; add it there before turning SMS on locally. |
| `ARTIFACT_GITHUB_TOKEN` (commented out)                                     | `artifactLoader.github.token` placeholder.                                                                                                                                                                 |
| `ARTIFACT_LOCAL_ROOT` (commented out)                                       | Compose: host directory mounted read-only at `/app/artifacts`.                                                                                                                                             |
| `TRADER_PORTAL_PORT`                                                        | Compose: host port of the trader portal (5173).                                                                                                                                                            |
| `GOWORK`, `CORE_PATH`, `CORE_REMOTE_PATH` (commented out)                   | `compose.override.yml`: workspace mode and sibling `core` mounts for the hot-reload `api` container.                                                                                                       |
| `SLPA_WEBHOOK_SECRET`                                                       | `integrations` placeholder.                                                                                                                                                                                |

Compose also reads variables the file does not list: `APP_ENV`, `BACKEND_PORT` (8080), `IDP_PORT` (8090, loopback only), `TEMPORAL_PORT` (7233), `TEMPORAL_UI_PORT` (8233), `OPENOBSERVE_PORT` (5080), `NOTIFICATION_EMAIL_CLIENT_SECRET`, and per agency `<CODE>_STORAGE_TOKEN_KEYSET`, `M2M_<CODE>_TO_NSW_SECRET` and `<CODE>_ARTIFACT_LOCAL_ROOT`. Source: [`compose.yml`](../../compose.yml).

Build arguments are not runtime settings: `BUILD_VERSION` sets the server and `otc` version string and the portal footer's `VITE_APP_VERSION`; `MIGRATE_PACKAGE` and `MIGRATE_VERSION` pick the migrator in `tnsw-migrate`. See [Build and release](build-release.md).

## Portal runtime configuration and branding

The trader portal and every agency officer portal are the same build (the `tnsw-web` image). In the browser it loads `/config.js`, which sets `window.__APP_CONFIG__`, then fetches `/configs/branding.json`. Neither file holds a secret, and every URL in them must be the one the browser reaches, not an in-cluster name. nginx serves `config.js` with `Cache-Control: no-store, no-cache, must-revalidate`. Read by [`src/runtimeConfig.ts`](../../portals/apps/trader-app/src/runtimeConfig.ts), [`src/oidcUserManager.ts`](../../portals/apps/trader-app/src/oidcUserManager.ts), [`src/constants/index.ts`](../../portals/apps/trader-app/src/constants/index.ts), [`src/constants/roles.ts`](../../portals/apps/trader-app/src/constants/roles.ts), [`src/features/case/mode.ts`](../../portals/apps/trader-app/src/features/case/mode.ts) and [`FormRenderer.tsx`](../../portals/apps/trader-app/src/features/zone/components/renderers/FormRenderer.tsx); a blank value counts as unset. The scope and query-parameter parsing is in the `@opennsw/auth` package (OpenNSW/ui-packages). The portal has no build-time settings apart from the version string: `portals/apps/trader-app/.env.example` is empty.

| Key                      | When unset                        | Meaning                                                                                                                                                                                                                                                                                                                                              |
| ------------------------ | --------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `API_BASE_URL`           | The portal fails to load          | Base URL of the backend this portal calls.                                                                                                                                                                                                                                                                                                           |
| `IDP_BASE_URL`           | `http://localhost:8090`           | OIDC authority: ThunderID's public URL.                                                                                                                                                                                                                                                                                                              |
| `IDP_CLIENT_ID`          | `TRADER_PORTAL_APP`               | The portal's public client (PKCE, no secret). The local bootstrap uses `OGA_PORTAL_APP_<CODE>` for agency portals.                                                                                                                                                                                                                                   |
| `APP_URL`                | The page's origin                 | Redirect URI after sign-in and sign-out; must be registered on the client.                                                                                                                                                                                                                                                                           |
| `IDP_SCOPES`             | `openid profile email group role` | Comma- or space-separated scopes to request. They must include the API scopes: the backend checks them on every call, and the portal shows a screen or button only when the token holds its scope (see [API](api.md)).                                                                                                                               |
| `IDP_EXTRA_QUERY_PARAMS` | none                              | Query string added to `/authorize`, such as `resource=https://api.nsw-srilanka.local`; the resource must equal the backend's `authn.audience`. Parameters the OIDC client sets itself (`client_id`, `redirect_uri`, `response_type`, `scope`, `state`, `nonce`, `code_challenge`, `code_challenge_method`, `response_mode`, `dpop_jkt`) are refused. |
| `IDP_ROLE_CLAIM_NAME`    | `roles`                           | ID-token claim holding the user's roles, which the user menu reads (needs the `role` scope).                                                                                                                                                                                                                                                         |
| `IDP_ROLE_LABELS`        | The menu lists no roles           | JSON map from role name, as the token carries it, to `{title, description}`. Roles not named are left out; a malformed value is logged and ignored.                                                                                                                                                                                                  |
| `SHOW_AUTOFILL_BUTTON`   | `false`                           | `"true"` shows a form autofill button; the local example turns it on, the Helm example off.                                                                                                                                                                                                                                                          |
| `APP_MODE`               | `tnsw`                            | `agency` lists an agency's cases instead of consignments.                                                                                                                                                                                                                                                                                            |

### How each environment supplies config.js

- Vite (`pnpm dev-trader`) serves `public/config.js` as is.
- Compose: the one-shot `trader-portal-config` copies `config.example.js` to `config.js` if it is missing, and `trader-portal` mounts it read-only at `/usr/share/nginx/html/config.js`. Each agency portal mounts `configs/agency/<code>/portal-config.js` there and its `branding.json` at `/usr/share/nginx/html/configs/branding.json`.
- Helm: `frontend.config` becomes ConfigMap `<fullname>-web-config` holding `window.__APP_CONFIG__ = {...};`. Every value is rendered as a string; a map or list, such as `IDP_ROLE_LABELS`, becomes a JSON string. Write it as plain YAML. A change rolls the portal pods.

```yaml
frontend:
  config:
    API_BASE_URL: "https://<api-host>"
    IDP_BASE_URL: "https://<idp-host>"
    IDP_CLIENT_ID: "<portal client ID>"
    IDP_EXTRA_QUERY_PARAMS: "resource=https://api.nsw-srilanka.local"
    APP_URL: "https://<portal-host>"
    IDP_SCOPES: "openid,profile,email,group,role,ou,consignment:read,consignment:write,consignment:flow:write,task:read,task:write,company:read,storage:read,storage:write,profile:read,consignment:adminread,consignment:adminwrite"
    IDP_ROLE_CLAIM_NAME: "roles"
    IDP_ROLE_LABELS:
      "Trader": { title: "Trader" }
      "CHA": { title: "Customs House Agent" }
    SHOW_AUTOFILL_BUTTON: "false"
    APP_MODE: "tnsw"
```

Agency portals use the same keys with `APP_MODE: 'agency'`, the agency's API URL, client and resource, and a scope list without `consignment:write`, `consignment:flow:write` and `company:read`.

### branding.json

Validated against the schema in [`src/configs/types.ts`](../../portals/apps/trader-app/src/configs/types.ts). An invalid or missing file is logged and the portal falls back to the names `NSW` and `Trader Portal`. The image bakes a default file from `public/configs/branding.json`; Helm `frontend.branding`, when non-empty, becomes ConfigMap `<fullname>-web-branding` holding `{"branding": ...}`, mounted over it. Logos and themes are covered in [`docs/guides/configuring-portal-branding.md`](../../docs/guides/configuring-portal-branding.md).

Every `branding` key:

| Key                                                                                       | Meaning                                                                                                                       |
| ----------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `systemName`, `appName`                                                                   | Required, non-empty.                                                                                                          |
| `portalName`                                                                              | Display name; `appName` when unset.                                                                                           |
| `description`, `tagline`                                                                  | Text shown on the sign-in screen.                                                                                             |
| `logoUrl`, `systemLogoUrl`, `logoUrlDark`, `systemLogoUrlDark`, `favicon`, `heroImageUrl` | Image URLs; the dark variants replace the others in the dark appearance.                                                      |
| `partnerLogos[]`                                                                          | `{url, alt}` entries.                                                                                                         |
| `footerLinks[]`                                                                           | `{key, url}`: `key` is `policy`, `accessibility` or `support`; `url` an absolute http or https URL.                           |
| `copyrightNotice`                                                                         | Footer text.                                                                                                                  |
| `theme`                                                                                   | `accent` and `gray` (Radix scale names), `colors` (Radix step names to values) and `dark` (the same for the dark appearance). |

The npm package `@opennsw/theme` defines which scale and step names `branding.theme` accepts, and paints its colours into Radix's CSS variables. The schema also has top-level `theme` and `features` keys outside `branding`; the chart renders only `branding`.

> [!WARNING]
> Editing `frontend.branding` alone does not restart the portal pods, and a file mounted by `subPath` is not refreshed in a running pod. Restart the portal Deployment after a branding change.

## Helm values that carry configuration and secrets

The chart itself, install order and upgrades are in [Deploy and operate](deploy-operate.md). These are the values that turn into configuration. Sources: [`lk-tnsw/values.yaml`](../../deployments/helm/lk-tnsw/values.yaml), [`values-example.yaml`](../../deployments/helm/values-example.yaml) and the templates under [`lk-tnsw/templates`](../../deployments/helm/lk-tnsw/templates/_helpers.tpl). With `fullnameOverride: "tnsw"` (values-example) the names are `tnsw-api`, `tnsw-api-migrate` and `tnsw-web`.

```mermaid
flowchart LR
  accTitle: Helm values that carry configuration and secrets
  accDescr: Each Helm value becomes a ConfigMap or names a Secret, which reaches the API server, the migration Job or the browser as a mounted file or an environment variable.
  subgraph helm["Helm value"]
    v1["backend.config"]
    v2["backend.env"]
    v3["backend.volumes"]
    v4["migration.config"]
    v5["frontend.config"]
    v6["frontend.branding"]
  end
  subgraph k8s["Kubernetes object"]
    k1["ConfigMap<br/>tnsw-api-config"]
    k2["Secret<br/>nsw-secrets"]
    k3["Secret<br/>govpay-go-<br/>private-key"]
    k4["ConfigMap (hook)<br/>tnsw-api-<br/>migrate-config"]
    k5["ConfigMap<br/>tnsw-web-config"]
    k6["ConfigMap<br/>tnsw-web-branding"]
  end
  subgraph ctr["In the container"]
    c1["File<br/>/app/config/<br/>config.yaml"]
    c2["Env variables<br/>DB_PASSWORD, …"]
    c3["File<br/>/certs/govpay"]
    c4["File<br/>/app/config/<br/>config.yaml"]
    c5["File<br/>…/html/config.js"]
    c6["File<br/>…/configs/<br/>branding.json"]
  end
  subgraph reader["Read by"]
    api["API server<br/>tnsw-api"]
    job["Migration Job<br/>tnsw-api-migrate"]
    web["Browser<br/>served by tnsw-web"]
  end
  v1 --> k1 --> c1 --> api
  v2 -.-> k2 --> c2 --> api
  v3 -.-> k3 --> c3 --> api
  v4 --> k4 --> c4 --> job
  v5 --> k5 --> c5 --> web
  v6 --> k6 --> c6 --> web
```

_Each Helm value leads to the object it becomes, with `fullnameOverride: "tnsw"`. Dashed arrows mark values that only name a Secret the operator creates beforehand; the chart never creates Secrets._

| Value                                                                      | Becomes                                                                                              | Notes                                                                                                                                                                                                      |
| -------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `backend.config`                                                           | ConfigMap `<fullname>-api-config`, key `config.yaml`, mounted read-only at `backend.configMountPath` | The server's whole `config.yaml`, non-secret values and placeholders only. Always rendered; empty by default, so the override file sets it. A change rolls the pods (checksum annotation).                 |
| `backend.configMountPath`                                                  | Mount directory, default `/app/config`                                                               | `CONFIG_PATH` is set to `<dir>/config.yaml` unless `backend.env.CONFIG_PATH` is set.                                                                                                                       |
| `backend.env`                                                              | Container `env`: a plain value, or a map such as `valueFrom`                                         | `APP_ENV`, `GOMEMLIMIT` and every placeholder variable, each from a Secret key. A changed Secret does not roll the pods; restart them.                                                                     |
| `backend.envFrom`                                                          | Container `envFrom`                                                                                  | Whole ConfigMaps or Secrets as variables.                                                                                                                                                                  |
| `backend.volumes`, `backend.volumeMounts`                                  | Extra volumes                                                                                        | Secret files: `govpay-go-private-key` at `/certs/govpay`; `temporal-client-tls` at `/certs/temporal` (commented out); IPPC hub certificates (not in the example; add them). The name `config` is reserved. |
| `backend.containerPort`                                                    | Container port, default 8080                                                                         | Keep equal to `server.port`.                                                                                                                                                                               |
| `backend.resources`                                                        | Requests and limits                                                                                  | values-example: 512Mi request, 1Gi limit, with `GOMEMLIMIT: "870MiB"`.                                                                                                                                     |
| `migration.enabled`                                                        | Pre-install and pre-upgrade hook Job                                                                 | False in values.yaml, true in values-example.                                                                                                                                                              |
| `migration.config`                                                         | Hook ConfigMap `<fullname>-api-migrate-config`                                                       | The migrator's own file: `db` and optional `migrationDir`. The chart refuses to render unless `db.driver` is `postgres`.                                                                                   |
| `migration.env`, `migration.envFrom`                                       | Job environment                                                                                      | Only the database secret; nothing is inherited from `backend.env`.                                                                                                                                         |
| `migration.configMountPath`, `migration.command`, `migration.backoffLimit` | Job settings                                                                                         | `/app/config`; default command `["migrate", "up"]` (for example `["migrate", "status"]`); 1 retry.                                                                                                         |
| `frontend.config`                                                          | ConfigMap `<fullname>-web-config` at `/usr/share/nginx/html/config.js`                               | See [Portal runtime configuration](#portal-runtime-configuration-and-branding).                                                                                                                            |
| `frontend.branding`                                                        | ConfigMap `<fullname>-web-branding` at `/usr/share/nginx/html/configs/branding.json`                 | Only when non-empty.                                                                                                                                                                                       |
| `frontend.envFrom`                                                         | Container `envFrom`                                                                                  | The portal reads no environment variables.                                                                                                                                                                 |
| `*.imagePullSecrets`, `*.ingress.tls[].secretName`                         | Pod pull secrets; ingress TLS                                                                        | Secrets created out of band.                                                                                                                                                                               |

Adding a secret takes three steps: a key in the Kubernetes Secret, an entry in `backend.env` (or `migration.env`), and a placeholder in `backend.config` (or `migration.config`).

```yaml
backend:
  env:
    DB_PASSWORD:
      valueFrom:
        secretKeyRef: { name: nsw-secrets, key: db-password }
  config:
    db:
      postgres:
        password: "{{env:DB_PASSWORD}}"
```

## What differs in each agency instance

An agency runs the same images and chart as TNSW with `mode: agency`. Each `configs/agency/<code>/` directory holds `config.yaml` (native run), `config.docker.yaml` (compose: container hostnames, port 8080, artifacts at `/app/artifacts`), `<code>.env` (`CONFIG_PATH`, `APP_ENV`, `DB_PASSWORD`, `STORAGE_TOKEN_KEYSET`, `M2M_<CODE>_TO_NSW_SECRET`; load it with `set -a; . configs/agency/<code>/<code>.env; set +a`), `portal-config.js`, `branding.json` and a README. Against TNSW's file, every agency file differs the same way:

- No `payment`, `integrations` or `artifacts` section; `refid` holds only the agency's own formats (or `issuers: []`).
- `storage.type: proxy` to service `tnsw`, with the agency's own `tokenKeyset`.
- `catalog.roles` maps the agency's roles; `catalog.clients` is `{tnsw: NSW_TO_<CODE>}`.
- `flows.clients` is enabled with `ouHandle: <code>`, `caseColumns: {name: /traderCompany/name}` and the workflows TNSW may start.
- `services` holds one entry, `tnsw`, as described in [services](#services-outbound-systems-and-their-credentials).
- `authn.audience` is the agency's own API identifier, `https://api.<code>.nsw-agency.local` (`https://api.cda.nsw-agency.local` for CDA), the identifier of the agency's resource server in `idp/bootstrap/20-agency-<code>.yaml`; `jwksURL` and `issuer` are the shared IdP's.
- `artifactLoader` is `local`, reading `../one-trade-artifacts/<code>` natively or `/app/artifacts` in compose. A shared environment points the `s3` loader at the agency's bundle, with `prefix` ending in the agency's folder, for the reasons in [`artifactLoader`](#artifactloader-where-artifacts-come-from).
- `cors.allowedOrigins` is the agency portal's origin.

| Agency                                          | API port (host) | Portal port | API identifier (`authn.audience`)   | Database, namespace | Catalog roles                                                                                                                          | Client flows | refid                                                                                                       |
| ----------------------------------------------- | --------------- | ----------- | ----------------------------------- | ------------------- | -------------------------------------------------------------------------------------------------------------------------------------- | ------------ | ----------------------------------------------------------------------------------------------------------- |
| [`CDA`](../../configs/agency/cda/config.yaml)   | 8083            | 5176        | `https://api.cda.nsw-agency.local`  | `cda_db`, `cda`     | `officer` and ten staff roles (`application_reviewer`, `certificate_authorizer`, `asycuda_officer`, their in-lieu variants and others) | 12           | `CDA`: `pqc_*` formats, list `pqc_cert_type`                                                                |
| [`EFC`](../../configs/agency/efc/config.yaml)   | 8085            | 5178        | `https://api.efc.nsw-agency.local`  | `efc_db`, `efc`     | `officer`                                                                                                                              | 1            | none                                                                                                        |
| [`FCAU`](../../configs/agency/fcau/config.yaml) | 8082            | 5175        | `https://api.fcau.nsw-agency.local` | `fcau_db`, `fcau`   | `officer`, `director`, `assistant_director`, `food_drugs_inspector`                                                                    | 12           | none                                                                                                        |
| [`NPQS`](../../configs/agency/npqs/config.yaml) | 8081            | 5174        | `https://api.npqs.nsw-agency.local` | `npqs_db`, `npqs`   | `officer`, `nppo_assistant`, `nppo_inspector`, `nppo_officer`                                                                          | 24           | `NPQS`: `phyto_request_ref`, `lab_sample_ref`, `phytosanitary_certificate_ref`, list `npqs_office_location` |
| [`SLTB`](../../configs/agency/sltb/config.yaml) | 8086            | 5179        | `https://api.sltb.nsw-agency.local` | `sltb_db`, `sltb`   | `officer`                                                                                                                              | 11           | `SLTB`: `sample_ref`                                                                                        |

On TNSW's side each agency needs a `services` entry under its code, a `catalog.clients` entry with the same key, its portal origin in `cors.allowedOrigins`, and `M2M_NSW_TO_<CODE>_SECRET`. NPQS also needs `storage.allowedInternalUploadTypes.npqs`, because it stores the HTML documents it generates in TNSW. Onboarding a new agency is in [Onboarding](onboarding.md).

## ThunderID's own deployment settings

ThunderID's server file (`idp/deployment.yaml`), its `idp/.env` variables and the key material `setup.sh` generates are covered in [ThunderID](thunderid.md), under "Running ThunderID"; the secrets among them are rows in the [secrets inventory](#secrets-inventory) below.

## Values that must agree across components

Nothing checks these across files. A mismatch shows up as the symptom in the last column. The machine-to-machine calls between TNSW and an agency need the most of them to line up, one set per direction, as the CDA example below shows.

```mermaid
sequenceDiagram
  accTitle: Machine-to-machine values between TNSW and CDA
  accDescr: TNSW gets a token as NSW_TO_CDA for CDA's API and starts a flow on CDA; CDA gets a token as CDA_TO_NSW for TNSW's API and calls back; each side checks the audience and, on TNSW, the catalog client.
  autonumber
  participant T as TNSW backend<br/>services[cda]
  participant I as ThunderID<br/>/oauth2/token
  participant C as CDA backend<br/>services[tnsw]
  T->>I: client NSW_TO_CDA
  I-->>T: token, aud CDA API
  T->>C: start flow
  Note right of C: authn.audience
  C->>I: client CDA_TO_NSW
  I-->>C: token, aud TNSW API
  C->>T: decision callback
  Note left of T: catalog.clients.cda
```

_Time runs down; dashed arrows are replies. TNSW's `services[cda]` gets a token whose audience is the `resource` it asks for, `https://api.cda.nsw-agency.local`, which CDA's `authn.audience` must equal; CDA's `services[tnsw]` gets one for `https://api.nsw-srilanka.local`, and TNSW also matches the caller against `catalog.clients.cda`._

| This value                                             | Must equal                                                                                                                                                 | Otherwise                                                    |
| ------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------ |
| TNSW `authn.audience`                                  | The `resource` in the trader portal's `IDP_EXTRA_QUERY_PARAMS`, in each agency's `services[tnsw]` `endpointParams`, and TNSW's API identifier in ThunderID | 401 on every call with the wrong audience                    |
| An agency's `authn.audience`                           | The `resource` in TNSW's `services[<code>]` entry and in the agency portal's `IDP_EXTRA_QUERY_PARAMS`                                                      | 401 on flow starts and officer calls                         |
| `authn.issuer`                                         | ThunderID's `jwt.issuer`, by default its `server.public_url`                                                                                               | Every token rejected                                         |
| `catalog.roles` values, `IDP_ROLE_LABELS` keys         | Role names in ThunderID, exactly                                                                                                                           | 403 on tasks; the user menu lists no roles                   |
| `catalog.clients` values                               | Client IDs in ThunderID                                                                                                                                    | Machine callers refused by task authz                        |
| `services[].id`                                        | The `service_id` in the artifacts' task templates, and `storage.proxy.service`                                                                             | The step fails: service not found in the registry            |
| TNSW's `catalog.clients` key for an agency             | That agency's `services[].id`                                                                                                                              | Steps that send it files fail: the service maps to no client |
| `flows.clients.ouHandle`                               | The agency's OU handle in ThunderID                                                                                                                        | Officers see no cases and get 403 on every task              |
| GovPay+ `webhook_client_id`                            | The client GovPay+ authenticates as                                                                                                                        | Every payment callback refused                               |
| `M2M_NSW_TO_<CODE>_SECRET`, `M2M_<CODE>_TO_NSW_SECRET` | The secrets of `NSW_TO_<CODE>` and `<CODE>_TO_NSW` in ThunderID                                                                                            | The token request fails                                      |
| `cors.allowedOrigins`                                  | The origin of every portal that calls this API                                                                                                             | The browser blocks the calls                                 |
| Portal `APP_URL`                                       | A redirect URI registered on the portal's client                                                                                                           | Sign-in fails                                                |
| `server.port`                                          | `backend.containerPort` and the image health check (8080)                                                                                                  | Pods never become ready                                      |
| `backend.config.db` database                           | `migration.config.db` database                                                                                                                             | The server runs on a schema the Job did not migrate          |

## Secrets inventory

Every secret the system uses, in one table. Rows tagged (sync pipeline) exist only if the operator adopts the ThunderID sync pipeline that [ThunderID](thunderid.md) proposes (its "A sync pipeline" and "Common changes" parts); nothing in the repositories runs it. Values belong in the operator's secret store and reach the processes as described; the repositories hold only placeholders and local-development defaults, which must never be used elsewhere. Key names are those of [`values-example.yaml`](../../deployments/helm/values-example.yaml) and the [chart README](../../deployments/helm/lk-tnsw/README.md).

```mermaid
flowchart TB
  accTitle: How secrets reach the server and the CI workflows
  accDescr: At run time a secret goes from the operator's store to a Kubernetes Secret, then to an environment variable or a mounted file that a placeholder in config.yaml names; in CI the built-in token and the artifacts repository's environment secrets feed the release workflows.
  subgraph rt["Run time (Kubernetes)"]
    direction LR
    store["Secret store<br/>the operator's"] --> ksec["Kubernetes<br/>Secret<br/>nsw-secrets, …"]
    ksec --> envv["Env variable<br/>backend.env"]
    ksec --> mnt["Mounted file<br/>backend.volumes"]
    helmv["Helm values<br/>backend.config"] --> cfg["config.yaml<br/>ConfigMap,<br/>CONFIG_PATH"]
    envv -- "{{env:NAME}}" --> start["Server startup<br/>resolves<br/>placeholders"]
    mnt -- "path or<br/>file: ref" --> start
    cfg -- "names both" --> start
  end
  subgraph ci["CI (GitHub Actions)"]
    direction LR
    tok["Built-in token<br/>GITHUB_TOKEN"] --> rel["release.yml<br/>nsw-srilanka"] --> ghcr["GHCR<br/>images, chart"]
    esec["Environment secrets<br/>S3_ACCESS_KEY_ID, …"] --> dep["deploy-release.yml<br/>one-trade-artifacts"] --> bucket["Artifact bucket<br/>read by the s3 loader"]
  end
  rt ~~~ ci
```

_Top: a run-time secret reaches the server only as an environment variable named by a placeholder, or as a mounted file whose path the rendered `config.yaml` names. Bottom: the repositories' workflows use only GitHub's built-in token and the artifacts repository's environment secrets; `deploy-release.yml` fills the bucket the `s3` loader reads._

| Secret                                                                                                      | Used by                                                                                                                                                                                         | Supplied as                                                                                                                                                                                                                        | What it is and how to make it                                                                                                                                                                                                                                                                        | Rotation                                                                                                                                                              |
| ----------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `DB_PASSWORD` (`db.postgres.password`) (secret)                                                             | TNSW backend, `otc`, migration Job; each agency backend with its own account. Compose also gives it to `db`, `temporal` and the agency init jobs.                                               | Env var. Helm: `backend.env` and `migration.env` from Secret `nsw-secrets`, key `db-password`.                                                                                                                                     | PostgreSQL password; any string. The chart README recommends a separate schema-owning account for the migrator, with its own key.                                                                                                                                                                    | Change it in PostgreSQL, update the Secret, restart the backend. The next upgrade's Job reads the new value.                                                          |
| `STORAGE_TOKEN_KEYSET` (`storage.tokenKeyset`) (secret)                                                     | TNSW backend; each agency backend its own (compose: `<CODE>_STORAGE_TOKEN_KEYSET` on the host).                                                                                                 | Env var; key `storage-token-keyset`.                                                                                                                                                                                               | Seals file tokens. `kid:key` pairs, newest first; make one with `"$(date +%Y-%m):$(openssl rand -base64 32)"`.                                                                                                                                                                                       | Put a new pair first, keep the old ones, restart. Tokens given to agencies never expire, so their keys stay for good.                                                 |
| `STORAGE_LOCAL_PUT_SECRET` (`storage.local.putSecret`) (secret)                                             | TNSW backend with `storage.type: local`.                                                                                                                                                        | Env var.                                                                                                                                                                                                                           | HMAC key for presigned upload URLs; a long random string such as the output of `openssl rand -base64 32`.                                                                                                                                                                                            | Replace and restart; upload URLs signed before stop working.                                                                                                          |
| `STORAGE_S3_ACCESS_KEY`, `STORAGE_S3_SECRET_KEY` (secret)                                                   | TNSW backend with `storage.type: s3` and static credentials.                                                                                                                                    | Env vars added to `backend.env` from a Secret.                                                                                                                                                                                     | Key pair for the upload bucket; both or neither (then the AWS default chain).                                                                                                                                                                                                                        | New pair at the provider, update the Secret, restart.                                                                                                                 |
| `ARTIFACT_GITHUB_TOKEN` (`artifactLoader.github.token`) (secret)                                            | Backends with the `github` loader.                                                                                                                                                              | Env var added to `backend.env`.                                                                                                                                                                                                    | GitHub token that can read the artifacts repository; needed for a private one.                                                                                                                                                                                                                       | Replace and restart; it is used at startup and for files fetched later.                                                                                               |
| `ARTIFACT_S3_ACCESS_KEY`, `ARTIFACT_S3_SECRET_KEY` (secret)                                                 | Backends with the `s3` loader and static credentials.                                                                                                                                           | Env vars.                                                                                                                                                                                                                          | Key pair for the artifact bucket; the loader only reads.                                                                                                                                                                                                                                             | As for the storage keys.                                                                                                                                              |
| `M2M_NSW_TO_<CODE>_SECRET` for CDA, EFC, FCAU, NPQS, SLTB (secret)                                          | TNSW backend, `services[<code>]`.                                                                                                                                                               | Env vars; keys `m2m-cda-secret`, `m2m-efc-secret`, `m2m-fcau-secret`, `m2m-npqs-secret`, `m2m-sltb-secret`.                                                                                                                        | Secret of the `NSW_TO_<CODE>` client in ThunderID (defined with the agency's other resources, locally in `idp/bootstrap/20-agency-<code>.yaml`), with which TNSW starts flows on the agency and replies to it. A long random string.                                                                 | Change it in ThunderID, update TNSW's Secret, restart TNSW.                                                                                                           |
| `M2M_NSW_TO_SLPA_SECRET` (secret)                                                                           | TNSW backend, `services[slpa]`.                                                                                                                                                                 | Env var; key `m2m-slpa-secret`.                                                                                                                                                                                                    | Issued by SLPA's own OAuth2 server for the CMS client; not a ThunderID client.                                                                                                                                                                                                                       | Get a new one from SLPA, update, restart.                                                                                                                             |
| `M2M_NSW_TO_ASYCUDA_SECRET` (secret)                                                                        | TNSW backend, `services[customs-asycuda]`.                                                                                                                                                      | Env var; key `m2m-asycuda-secret`.                                                                                                                                                                                                 | Client secret for the token endpoint in that entry's `tokenURL`. The examples use a placeholder host; the repositories do not name the issuer.                                                                                                                                                       | With the issuer; update, restart.                                                                                                                                     |
| `M2M_<CODE>_TO_NSW_SECRET` for CDA, EFC, FCAU, NPQS, SLTB (secret)                                          | Each agency backend, `services[tnsw]`.                                                                                                                                                          | Env var in the agency's release (native: `<code>.env`).                                                                                                                                                                            | Secret of the `<CODE>_TO_NSW` client in ThunderID (locally in `idp/bootstrap/15-tnsw-agency-clients.yaml`), for decision callbacks and storage calls.                                                                                                                                                | Change it in ThunderID, update the agency's Secret, restart the agency backend.                                                                                       |
| `SLCE_TO_NSW` client secret (secret)                                                                        | Customs' SLC Edge, for tokens to call `POST /webhooks/slce`.                                                                                                                                    | Held by ThunderID and Customs; TNSW never holds it.                                                                                                                                                                                | ThunderID client secret, defined locally in `idp/bootstrap/10-nsw-platform.yaml` (value from `M2M_CLIENT_SECRET`).                                                                                                                                                                                   | Change it in ThunderID and hand it to Customs.                                                                                                                        |
| `GOVPAY_TO_NSW` client secret (secret)                                                                      | GovPay+, for `POST /api/v1/payments/{gatewayId}/webhook` and `/validate`.                                                                                                                       | Held by ThunderID and GovPay+.                                                                                                                                                                                                     | ThunderID client secret, defined locally in `idp/bootstrap/10-nsw-platform.yaml`; `webhook_client_id` names the client.                                                                                                                                                                              | Change it in ThunderID and hand it to GovPay+.                                                                                                                        |
| `SLPA_WEBHOOK_SECRET` (`integrations.slpaWebhookSecret`) (secret)                                           | TNSW backend; required in TNSW mode.                                                                                                                                                            | Env var; key `slpa-webhook-secret`.                                                                                                                                                                                                | HMAC-SHA256 key shared with SLPA out of band; any non-empty string.                                                                                                                                                                                                                                  | TNSW holds one value, so switch with SLPA at the same moment; callbacks signed with the other value are refused.                                                      |
| GovPay+ private key (`private_key: "file:/certs/govpay/go_private.pem"`) (secret)                           | TNSW backend.                                                                                                                                                                                   | Mounted file. Helm: Secret `govpay-go-private-key`, key `go_private.pem`, through `backend.volumes` at `/certs/govpay`. Compose: `./certs/govpay`.                                                                                 | RSA, PEM, at least 2048 bits, at most 4,096 bytes: `openssl genrsa -out go_private.pem 2048`, then `openssl rsa -in go_private.pem -pubout -out go_public.pem`; GovPay+ gets the public key. The pair `make setup` writes to `certs/govpay/` is for local runs and is never registered with GovPay+. | New pair, register the public key with GovPay+, replace the Secret, restart. GovPay+ encrypts to the key it holds, so switch both together.                           |
| IPPC hub client certificate and key (`services[ippc-hub].tls`) (secret)                                     | TNSW backend (`NPQS_EPHYTO_HUB`).                                                                                                                                                               | Mounted files `nppo.crt` and `nppo.key`. Compose: `./certs/ippc` at `/certs/ippc`. Helm: values-example names `/certs/ippc/` but mounts nothing there; add a Secret volume.                                                        | PEM pair for the hub connection, made in the hub's Admin Console.                                                                                                                                                                                                                                    | Replace the files; they are read on every TLS handshake.                                                                                                              |
| Temporal client TLS (`temporal.tls`) (secret)                                                               | Backends whose Temporal needs TLS.                                                                                                                                                              | Mounted files. Helm: Secret `temporal-client-tls` with `ca.crt`, `tls.crt`, `tls.key` (the keys of a cert-manager Certificate Secret) at `/certs/temporal`.                                                                        | PEM CA, client certificate and key issued for the Temporal deployment.                                                                                                                                                                                                                               | Read once at startup: restart after renewal.                                                                                                                          |
| `NOTIFICATION_EMAIL_CLIENT_SECRET` (secret)                                                                 | Backends with `notification.providers.email`.                                                                                                                                                   | Env var; key `notification-email-client-secret`.                                                                                                                                                                                   | OAuth2 client secret for PingMailer's API.                                                                                                                                                                                                                                                           | Replace and restart.                                                                                                                                                  |
| `NOTIFICATION_SMTP_PASSWORD` (secret)                                                                       | Backends with `notification.providers.smtp`.                                                                                                                                                    | Env var; key `notification-smtp-password`.                                                                                                                                                                                         | SMTP password.                                                                                                                                                                                                                                                                                       | Replace and restart.                                                                                                                                                  |
| `NOTIFICATION_SMS_PASSWORD` (secret)                                                                        | Backends with `notification.providers.sms`.                                                                                                                                                     | Env var; key `notification-sms-password`. Compose does not pass it.                                                                                                                                                                | GovSMS password, sent with `userName` and `sidCode`.                                                                                                                                                                                                                                                 | Replace and restart.                                                                                                                                                  |
| `OTEL_AUTH_HEADER` (`otel.headers.Authorization`) (secret)                                                  | Backends exporting OTLP.                                                                                                                                                                        | Env var; Secret `otel-auth-header`, key `Authorization`.                                                                                                                                                                           | Full header value; for OpenObserve `"Basic $(printf '%s:%s' email password \| base64)"`.                                                                                                                                                                                                             | Replace and restart.                                                                                                                                                  |
| Per-company SLPA client key (secret)                                                                        | TNSW's SLPA steps, as header `slpacmsuser-key`.                                                                                                                                                 | Database: company field `data.slpacmsuser_key`, set with `otc company apply -f configs/companies.json` or `otc company edit`.                                                                                                      | SLPA issues one per registered company.                                                                                                                                                                                                                                                              | Update the company record.                                                                                                                                            |
| Ingress TLS certificates (secret)                                                                           | The ingress controller.                                                                                                                                                                         | `kubernetes.io/tls` Secrets named in `backend.ingress.tls[].secretName` and `frontend.ingress.tls[].secretName`.                                                                                                                   | `kubectl create secret tls tnsw-api-tls --cert=tls.crt --key=tls.key`.                                                                                                                                                                                                                               | Replace the Secret.                                                                                                                                                   |
| Registry pull credentials (secret)                                                                          | The kubelet.                                                                                                                                                                                    | `backend.imagePullSecrets`, `frontend.imagePullSecrets`, `migration.imagePullSecrets`.                                                                                                                                             | Only if the registry needs a login.                                                                                                                                                                                                                                                                  | Replace the Secret.                                                                                                                                                   |
| `ADMIN_USERNAME`, `ADMIN_PASSWORD` (secret)                                                                 | ThunderID setup (bootstrap admin), the console and admin API.                                                                                                                                   | `idp/.env` (compose `env_file`).                                                                                                                                                                                                   | The management entry point; a strong, unique password outside local runs. Unset, `setup.sh` generates one and prints it once.                                                                                                                                                                        | Set before the first bootstrap; later changes are covered in [ThunderID](thunderid.md).                                                                               |
| `M2M_CLIENT_SECRET`, `SAMPLE_USER_PASSWORD` (secret)                                                        | The local bootstrap documents only.                                                                                                                                                             | `idp/.env`.                                                                                                                                                                                                                        | One secret for every M2M client and one password for every sample user. Never for a shared IdP.                                                                                                                                                                                                      | Not applicable.                                                                                                                                                       |
| `SMTP_PASSWORD` and the other `SMTP_*` (secret)                                                             | ThunderID's own email.                                                                                                                                                                          | `idp/.env` into `deployment.yaml`.                                                                                                                                                                                                 | Credentials of ThunderID's mail server; an unset one stops ThunderID.                                                                                                                                                                                                                                | Replace and restart ThunderID.                                                                                                                                        |
| ThunderID key material (secret)                                                                             | ThunderID.                                                                                                                                                                                      | Files under `config/certs/` (`server.cert`/`.key`, `signing.cert`/`.key`, `ecdsa-signing.cert`/`.key`, `crypto.key`) and `config/secrets/direct_auth_secret`; compose volumes `thunderid-certs`, `thunderid-secrets`.              | Generated by `setup.sh` on first run: a TLS pair, RSA and ECDSA signing key pairs, a 32-byte hex AES key that encrypts stored data such as client secrets, and the Direct API secret (`openssl rand -hex 32`).                                                                                       | Back them up. Losing or changing them invalidates issued tokens and leaves encrypted data unreadable; see [ThunderID](thunderid.md).                                  |
| ThunderID database and cache passwords (`database.<db>.postgres.password`, `cache.redis.password`) (secret) | ThunderID in a shared environment, on PostgreSQL for its four databases (`config`, `runtime_transient`, `entity`, `runtime_persistent`) and the Redis cache when it runs more than one replica. | `{{.NAME}}` placeholders in `deployment.yaml`, filled from ThunderID's environment, which the operator's secret store supplies. The repository defines no names: the local setup uses SQLite.                                      | Passwords of ThunderID's database accounts and Redis.                                                                                                                                                                                                                                                | Change the account, update the variable, restart ThunderID.                                                                                                           |
| `IDP_SYNC_CLIENT_SECRET` (secret) (sync pipeline)                                                           | The `idp-sync` and drift jobs, to get a `system` token as client `TNSW_IDP_SYNC`; the install-time bootstrap that creates that client.                                                          | CI environment secret, one per environment, beside the variables `IDP_URL` and `IDP_SYNC_CLIENT_ID`; never in Git or on a laptop.                                                                                                  | Secret of the sync client, which can change anything in ThunderID. Make it with `openssl rand -hex 32` (no quotes or backslashes, because it lands in quoted YAML).                                                                                                                                  | On a schedule and when someone with access leaves: import the sync client's document with the new secret, authenticated with the old one, then replace the CI secret. |
| `IDP_SECRET_VARIABLES` (secret) (sync pipeline)                                                             | The `idp-sync` job, as the import request's variables.                                                                                                                                          | CI environment secret: one JSON object with one variable per M2M client secret, named after the client, such as `SLCE_TO_NSW_SECRET`, `CDA_TO_NSW_SECRET`, and for a new agency `NSW_TO_<CODE>_SECRET` and `<CODE>_TO_NSW_SECRET`. | The values ThunderID stores for `SLCE_TO_NSW`, `GOVPAY_TO_NSW`, each `NSW_TO_<CODE>` and each `<CODE>_TO_NSW`. Each must equal the caller's copy: TNSW's `M2M_NSW_TO_<CODE>_SECRET`, the agency's `M2M_<CODE>_TO_NSW_SECRET`, or the external party's. Make each with `openssl rand -hex 32`.        | Change the variable, run the sync with `--apply`, then update the caller's copy at once: token requests with the old secret fail from the apply.                      |
| `INITIAL_PASSWORD` and one variable per further user (secret) (sync pipeline)                               | The one-off user bundles that onboard traders, CHA users and officers.                                                                                                                          | Import variables sent with the bundle when it is imported once, from the operator's secret store; never committed.                                                                                                                 | A new user's first password, handed to the user through a separate channel.                                                                                                                                                                                                                          | Used once; give each user a new one.                                                                                                                                  |
| `GITHUB_TOKEN` (nsw-srilanka CI) (secret)                                                                   | `release.yml`, the `build-*-dev` and `chart-build-dev` workflows, `image-scan`, `pr-title`, `auto-tag`, `docs-ci`, `version-check`.                                                             | The built-in Actions token; the workflows reference no other secret.                                                                                                                                                               | Pushes `ghcr.io/opennsw/tnsw-api`, `tnsw-migrate`, `tnsw-web` and the chart to `oci://ghcr.io/opennsw/charts`; needs `packages: write`.                                                                                                                                                              | Issued per run by GitHub.                                                                                                                                             |
| `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` (one-trade-artifacts CI) (secret)                                | [`deploy-release.yml`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/workflows/deploy-release.yml).                                      | Secrets of the GitHub environment chosen at dispatch, beside its variables `S3_ENDPOINT_URL`, `S3_BUCKET`, `S3_PREFIX`, `S3_REGION`.                                                                                               | Read and write access to the artifact bucket. The workflow also uses the built-in token, as does the artifacts `release.yml`.                                                                                                                                                                        | Replace the environment secrets.                                                                                                                                      |

> [!NOTE]
> Not listed: values the files mark as fixed local defaults rather than secrets (the local OpenObserve root user), the throwaway database of the CI migration test, and the server credentials of PostgreSQL and Temporal themselves, which belong to those deployments.

## Checklist for a new environment

Environment-specific values and secret values live in the operator's own deployment repository and secret store, never in these repositories. Start from `values-example.yaml` (or the agency onboarding guide for an agency) and work through this table.

| Area                          | Set for each environment                                                                                                                                                                                                                                                                                                    | Can keep the example's value                                                              |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| Process environment           | Every secret variable; `GOMEMLIMIT` under the memory limit; `APP_ENV` left unset                                                                                                                                                                                                                                            | -                                                                                         |
| `server`                      | `serviceURL`                                                                                                                                                                                                                                                                                                                | `port` 8080, the timeouts, `maxRequestBytes` 1 MiB, `logLevel: info`                      |
| `db`                          | `host`, `port`, `user`, `name`, `sslMode: require` or stricter                                                                                                                                                                                                                                                              | Pool sizes, unless load says otherwise                                                    |
| `temporal`                    | `host`, `port`, `namespace`, `tls` if the server needs it                                                                                                                                                                                                                                                                   | -                                                                                         |
| `storage`                     | `type` and its bucket or volume, credentials, a new `tokenKeyset`                                                                                                                                                                                                                                                           | Upload types, extensions, inline types, size and TTL limits, `allowedInternalUploadTypes` |
| `authn`                       | `jwksURL`, `issuer`, `audience`                                                                                                                                                                                                                                                                                             | No extra claims                                                                           |
| `catalog`                     | Role names and client IDs as this environment's ThunderID holds them                                                                                                                                                                                                                                                        | The logical names (keys)                                                                  |
| `artifactLoader`, `artifacts` | `type: s3` with the bucket, region, endpoint and `prefix` (`[<S3_PREFIX>/]tnsw`) of the store `deploy-release.yml` fills; its read credentials. The examples' `github` loader on `main` is for development only (see [`artifactLoader`](#artifactloader-where-artifacts-come-from) and [One Trade Artifacts](artifacts.md)) | `manifestVersion: 0`; `fileCacheBytes: 0`                                                 |
| `cors`                        | The portals' origins                                                                                                                                                                                                                                                                                                        | Methods, headers, `maxAge`                                                                |
| `services`                    | Every `url`, `tokenURL`, `clientID` and `resource`; the IPPC hub URL; the mTLS files                                                                                                                                                                                                                                        | The ids, scopes and timeouts                                                              |
| `payment`                     | GovPay+ `subinst_id` and `service_id` for each payee, issued for this environment; the key file; `webhook_client_id`                                                                                                                                                                                                        | Display data; `referenceIssuer: TNSW`                                                     |
| `refid`                       | -                                                                                                                                                                                                                                                                                                                           | All formats; the artifacts name them                                                      |
| `notification`                | Provider endpoints, sender and credentials                                                                                                                                                                                                                                                                                  | -                                                                                         |
| `integrations`                | The `slpaWebhookSecret` agreed with SLPA                                                                                                                                                                                                                                                                                    | -                                                                                         |
| `flows`                       | The `users` list, if traders may start extra flows                                                                                                                                                                                                                                                                          | Disabled                                                                                  |
| `otel`                        | `endpoint` (or a signal's own endpoint), `serviceName`, the auth header                                                                                                                                                                                                                                                     | Off, at the cost of audit records                                                         |
| Portal                        | `API_BASE_URL`, `IDP_BASE_URL`, `IDP_CLIENT_ID`, `APP_URL`, `IDP_EXTRA_QUERY_PARAMS`, `IDP_SCOPES`, `IDP_ROLE_LABELS`, branding                                                                                                                                                                                             | `IDP_ROLE_CLAIM_NAME`, `APP_MODE: "tnsw"`, `SHOW_AUTOFILL_BUTTON: "false"`                |
| Migration Job                 | `migration.config.db` for the migrator's account                                                                                                                                                                                                                                                                            | `migrationDir`                                                                            |
| ThunderID                     | `public_url`, TLS in place of `http_only`, SMTP, a strong admin password, and the resources (see [ThunderID](thunderid.md))                                                                                                                                                                                                 | -                                                                                         |
