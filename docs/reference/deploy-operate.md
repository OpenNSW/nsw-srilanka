# Deploy & operate

One chart release per instance, on services the operator runs. This page covers running TNSW: what a full deployment consists of, the `lk-tnsw` Helm chart, installing and upgrading, daily operation, backups, security operations, troubleshooting and the known issues. The one thing to know: the chart deploys only TNSW's own three images, once for TNSW and once for each agency, and a backend does not start until its PostgreSQL database, its Temporal namespace and its artifact manifests are in place; everything else it uses is the operator's to run.

## A full deployment: one release per instance on shared services

The chart in [`deployments/helm/lk-tnsw`](../../deployments/helm/lk-tnsw) deploys the TNSW backend, the trader portal and the migration Job, and none of the services they depend on ([`README.md`](../../deployments/helm/lk-tnsw/README.md)). A full deployment installs it once for TNSW (`mode: tnsw`) and once for each agency-mode agency (`mode: agency`), each in a Kubernetes namespace of its own with its own values, database and Temporal namespace. The repository's examples have five agencies: CDA, EFC, FCAU, NPQS and SLTB ([`configs/agency`](../../configs/agency)). How the two modes differ is in [Architecture](architecture.md); standing up a new agency is in [Onboarding](onboarding.md).

| Component                             | What runs                                                                                                                                             | Scope                                   | Notes                                                                                                                                                       |
| ------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| TNSW API                              | Deployment `tnsw-api`, image `ghcr.io/opennsw/tnsw-api`, container port 8080 behind Service port 80                                                   | TNSW release                            | Every pod serves the API and runs both Temporal workers.                                                                                                    |
| Trader portal                         | Deployment `tnsw-web`, image `ghcr.io/opennsw/tnsw-web`, nginx on 8080                                                                                | TNSW release                            | Static files only; `config.js` and `branding.json` come from ConfigMaps. nginx proxies nothing: browsers call the API, ThunderID and the bucket themselves. |
| Migration                             | Job `tnsw-api-migrate`, image `ghcr.io/opennsw/tnsw-migrate`                                                                                          | TNSW release                            | A Helm hook before every install and upgrade.                                                                                                               |
| Agency API, officer portal, migration | The same three images in the agency's release, with `mode: agency` and `APP_MODE: "agency"`                                                           | One release per agency                  | An agency keeps no files: its storage is a proxy onto TNSW's (`storage.type: proxy`).                                                                       |
| PostgreSQL                            | The operator's                                                                                                                                        | One database per instance               | The examples put `nsw_db` and the agencies' `cda_db`, `efc_db` and so on, on one server.                                                                    |
| Temporal                              | The operator's                                                                                                                                        | One cluster, one namespace per instance | Two instances must never share a namespace: each would pick up the other's workflows.                                                                       |
| ThunderID 1.1.2                       | The operator's; ThunderID publishes its own Helm chart ([`install/helm`](https://github.com/thunder-id/thunderid/blob/v1.1.2/install/helm/README.md)) | Shared                                  | Signs in every portal user and issues every token the APIs accept ([ThunderID](thunderid.md)).                                                              |
| File bucket                           | S3 or an S3-compatible store                                                                                                                          | TNSW's                                  | The chart has no persistent volume, so a cluster deployment sets `storage.type: s3`.                                                                        |
| Artifact store                        | An S3 bucket filled by the artifacts' deploy workflow, or a GitHub ref                                                                                | One bundle per instance                 | Read at startup and on use ([Artifacts](artifacts.md)).                                                                                                     |
| OTLP backend                          | Any OTLP/HTTP receiver                                                                                                                                | Shared                                  | The only place audit records are kept. Each instance's `otel.serviceName` tells them apart.                                                                 |

```mermaid
flowchart TD
  accTitle: A full deployment on shared services
  accDescr: A TNSW release and one release per agency run on shared PostgreSQL, Temporal, ThunderID, buckets, artifact store and OTLP collector; browsers and external systems reach them only through each release's Route or Ingress.
  TU["Traders, CHAs,<br/>NSW admins"]
  NOTE["Browsers also call<br/>ThunderID and<br/>presigned S3 URLs"]
  AU["Agency officers<br/>and admins"]
  subgraph tnsw["TNSW release (mode: tnsw)"]
    TR["Route or Ingress<br/>portal host, API host"]
    TW["tnsw-web: nginx"]
    TA["tnsw-api pods"]
    TM["tnsw-api-migrate Job"]
  end
  subgraph ext["External systems"]
    SLCE["SLC Edge (Customs)"]
    SLPA["SLPA CMS"]
    GOV["GovPay+"]
    IPPC["IPPC ePhyto hub"]
    MAIL["Email and SMS gateways"]
  end
  subgraph agency["Agency release (mode: agency, one per agency)"]
    AM["migration Job"]
    AR["Route or Ingress<br/>portal host, API host"]
    AP["officer portal"]
    AA["agency API pods"]
  end
  subgraph shared["Shared infrastructure, run by the operator"]
    direction TB
    PG["PostgreSQL"]
    TMP["Temporal"]
    TID["ThunderID"]
    S3["File bucket<br/>(S3)"]
    ART["Artifact<br/>store"]
    OTLP["OTLP<br/>collector"]
  end
  TU --> TR
  TR --> TW
  TR --> TA
  AU --> AR
  AR --> AP
  AR --> AA
  TA <--->|"flows out, decisions back"| AA
  TA -->|calls out| ext
  ext -.->|webhooks in| TR
  tnsw --> shared
  agency ---> shared
```

_Each release has its own database and Temporal namespace on the shared services along the bottom. Browsers, external systems and the other instances come in only through a release's Route or Ingress; the arrow between the API boxes is TNSW starting agency flows and the agencies sending decisions back, through those hosts._

Names in this page assume `fullnameOverride: "tnsw"`, as in `values-example.yaml`. Without it the release name prefixes them: a release named `lk-tnsw` gets `lk-tnsw-api`, a release named `cda` gets `cda-lk-tnsw-api` ([`_helpers.tpl`](../../deployments/helm/lk-tnsw/templates/_helpers.tpl)).

### Network paths to open

| From                                 | To                                                                                                 | For                                                                                                                                                       | Set by                                                                                       |
| ------------------------------------ | -------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| Browsers                             | Portal host and API host, through the Route or Ingress                                             | The single-page app, then every API call with a bearer token                                                                                              | `frontend.route` or `frontend.ingress`, `backend.route` or `backend.ingress`; `API_BASE_URL` |
| Browsers                             | ThunderID                                                                                          | Sign-in and tokens                                                                                                                                        | `IDP_BASE_URL`; ThunderID's CORS server config lists every portal origin                     |
| Browsers                             | The file bucket's endpoint                                                                         | Uploads (a `fetch` `PUT`) and downloads on presigned URLs, so the bucket answers CORS for the portal origins, officer portals included                    | `storage.s3`                                                                                 |
| Backend pods, migration Job          | PostgreSQL                                                                                         | The instance's database                                                                                                                                   | `db`, `migration.config.db`                                                                  |
| Backend pods                         | Temporal frontend (gRPC, port 7233 in the examples)                                                | Workflows and both workers                                                                                                                                | `temporal`                                                                                   |
| Backend pods                         | ThunderID                                                                                          | The JWKS, cached five minutes; client-credentials tokens for outbound calls                                                                               | `authn.jwksURL`, `services[].auth.oauth2.tokenURL`                                           |
| Backend pods                         | Artifact store, file bucket, OTLP endpoint                                                         | Manifests and artifact files; stored and generated documents; telemetry                                                                                   | `artifactLoader`, `storage`, `otel`                                                          |
| TNSW pods                            | SLC Edge and its token endpoint, SLPA CMS and its token endpoint, the IPPC ePhyto hub (mutual TLS) | Integration calls                                                                                                                                         | `services` ([Integrations](integrations.md))                                                 |
| Backend pods that send notifications | PingMailer or an SMTP server, GovSMS                                                               | Email and SMS                                                                                                                                             | `notification`                                                                               |
| TNSW pods and agency pods            | Each other's API host                                                                              | Flow starts and replies one way; decisions, file reads and stored documents the other                                                                     | TNSW's `services` entry per agency; each agency's `tnsw` service                             |
| Agency pods                          | The file bucket                                                                                    | Uploading and fetching files on the URLs TNSW presigns                                                                                                    | TNSW's `storage.s3`                                                                          |
| SLC Edge, SLPA CMS, GovPay+          | TNSW's API host; SLC Edge and GovPay+ also ThunderID's token endpoint                              | `POST /webhooks/slce` (ThunderID token), `POST /webhooks/slpa` (HMAC signature), `POST /api/v1/payments/govpay/webhook` and `/validate` (ThunderID token) | `integrations.slpaWebhookSecret`, `payment`; the clients in ThunderID                        |

A gateway or firewall rule that lists paths must allow the webhook and callback routes; every route is in [API](api.md). Sources: [`tnsw.go`](../../internal/bootstrap/tnsw.go), [`values-example.yaml`](../../deployments/helm/values-example.yaml), [`platform/storage/proxy.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/proxy.go).

## The lk-tnsw chart renders three components

The values have one section per component: `backend` (the API), `migration` (the hook Job) and `frontend` (the portal). [`values.yaml`](../../deployments/helm/lk-tnsw/values.yaml) holds neutral defaults that do not run on their own: `backend.config` is empty and `migration.enabled` is false. [`values-example.yaml`](../../deployments/helm/values-example.yaml) is a complete override, kept outside the chart directory so it is not packaged; start every release's values from it.

### Chart and application versions move in lockstep

`Chart.yaml` holds `0.0.0` placeholders. `release.yml` packages the chart with `--version` and `--app-version` set to the release and pushes it to `oci://ghcr.io/opennsw/charts/lk-tnsw`, once all three images have passed the CVE gate ([`release.yml`](../../.github/workflows/release.yml)). An empty `image.tag` means the chart's `appVersion`, so chart 1.3.1 deploys the 1.3.1 images; the migration image falls back to `backend.image.tag` first. A chart packaged from a checkout keeps `0.0.0`, and rendering it fails with `no image tag: this chart was not packaged by a release` unless both image tags are set. A version tag never moves to another digest; each GitHub Release lists the digests and attaches them as `release-digests.json`.

| Template                                                                                                                                                                           | Renders                                                                                                                                                                                                                | When                                            |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------- |
| [`_helpers.tpl`](../../deployments/helm/lk-tnsw/templates/_helpers.tpl)                                                                                                            | Names (`<fullname>-api`, `-web`, `-api-migrate`, the fullname cut to 50 characters), labels, and the image-tag check above                                                                                             | Always                                          |
| [`backend/configmap.yaml`](../../deployments/helm/lk-tnsw/templates/backend/configmap.yaml)                                                                                        | ConfigMap `tnsw-api-config`: `backend.config` as `config.yaml`, even when empty                                                                                                                                        | Always                                          |
| [`backend/deployment.yaml`](../../deployments/helm/lk-tnsw/templates/backend/deployment.yaml)                                                                                      | Deployment `tnsw-api`: `backend.env` as variables plus `CONFIG_PATH`, `envFrom`, probes, resources, the config volume at `backend.configMountPath`, extra volumes, and a `checksum/config` annotation of the ConfigMap | Always                                          |
| [`backend/service.yaml`](../../deployments/helm/lk-tnsw/templates/backend/service.yaml)                                                                                            | Service `tnsw-api`, port `backend.service.port` (80) to the container's `http` port                                                                                                                                    | Always                                          |
| [`backend/route.yaml`](../../deployments/helm/lk-tnsw/templates/backend/route.yaml), [`frontend/route.yaml`](../../deployments/helm/lk-tnsw/templates/frontend/route.yaml)         | OpenShift `Route` (`route.openshift.io/v1`) with `host` and TLS termination, `edge` by default                                                                                                                         | `*.route.enabled`                               |
| [`backend/ingress.yaml`](../../deployments/helm/lk-tnsw/templates/backend/ingress.yaml), [`frontend/ingress.yaml`](../../deployments/helm/lk-tnsw/templates/frontend/ingress.yaml) | Kubernetes `Ingress` (`networking.k8s.io/v1`); TLS from a Secret created beforehand                                                                                                                                    | `*.ingress.enabled`                             |
| [`migration/configmap.yaml`](../../deployments/helm/lk-tnsw/templates/migration/configmap.yaml)                                                                                    | Hook ConfigMap `tnsw-api-migrate-config` from `migration.config`, hook weight -10                                                                                                                                      | `migration.enabled`                             |
| [`migration/job.yaml`](../../deployments/helm/lk-tnsw/templates/migration/job.yaml)                                                                                                | Hook Job `tnsw-api-migrate`, weight -5, `restartPolicy: Never`, `backoffLimit` retries; refuses to render unless `migration.config.db.driver` is `postgres`                                                            | `migration.enabled`, before install and upgrade |
| [`frontend/configmap.yaml`](../../deployments/helm/lk-tnsw/templates/frontend/configmap.yaml)                                                                                      | ConfigMap `tnsw-web-config`: `window.__APP_CONFIG__ = {…}` as `config.js`, every value a string and maps or lists as JSON strings                                                                                      | Always                                          |
| [`frontend/branding-configmap.yaml`](../../deployments/helm/lk-tnsw/templates/frontend/branding-configmap.yaml)                                                                    | ConfigMap `tnsw-web-branding`: `{"branding": …}` as `branding.json`                                                                                                                                                    | `frontend.branding` is set                      |
| [`frontend/deployment.yaml`](../../deployments/helm/lk-tnsw/templates/frontend/deployment.yaml)                                                                                    | Deployment `tnsw-web`: mounts `config.js` and `branding.json` with `subPath`, probes, and a checksum of `config.js` only                                                                                               | Always                                          |
| [`frontend/service.yaml`](../../deployments/helm/lk-tnsw/templates/frontend/service.yaml)                                                                                          | Service `tnsw-web`, port 80 to the container's `http` port                                                                                                                                                             | Always                                          |

```mermaid
flowchart LR
  accTitle: Helm values to rendered objects to containers
  accDescr: Each values section becomes a ConfigMap, Deployment or hook Job, which puts config.yaml, environment variables, Secret files, config.js and branding.json into the containers.
  subgraph values["Helm values"]
    BC["backend.config"]
    BE["backend.env,<br/>envFrom"]
    BV["backend.volumes"]
    MC["migration.config"]
    ME["migration.env,<br/>envFrom"]
    FC["frontend.config"]
    FB["frontend.branding"]
  end
  subgraph objects["Rendered objects, with fullnameOverride: tnsw"]
    OCM["ConfigMap<br/>tnsw-api-config"]
    ODEP["Deployment<br/>tnsw-api<br/>rolls when<br/>config.yaml<br/>changes"]
    OMCM["hook ConfigMap,<br/>weight -10<br/>tnsw-api-migrate-config"]
    OJOB["hook Job,<br/>weight -5<br/>tnsw-api-migrate"]
    OWC["ConfigMap<br/>tnsw-web-config"]
    OWB["ConfigMap,<br/>only when set<br/>tnsw-web-branding"]
  end
  subgraph inside["Inside the containers"]
    CY["/app/config/config.yaml<br/>CONFIG_PATH<br/>points at it"]
    CE["environment<br/>variables<br/>APP_ENV,<br/>GOMEMLIMIT,<br/>Secret keys"]
    CS["Secret files<br/>/certs/govpay/<br/>go_private.pem"]
    MY["/app/config/config.yaml<br/>in the Job's<br/>container"]
    MP["DB_PASSWORD only<br/>nothing from<br/>backend.env"]
    CJ["config.js<br/>in<br/>/usr/share/nginx/html,<br/>by subPath"]
    CB["configs/branding.json<br/>under<br/>/usr/share/nginx/html,<br/>by subPath"]
  end
  BC --> OCM
  OCM --> CY
  OCM --> ODEP
  BE --> ODEP
  BV --> ODEP
  ODEP --> CE
  ODEP --> CS
  MC --> OMCM
  OMCM --> MY
  OMCM --> OJOB
  ME --> OJOB
  OJOB --> MP
  FC --> OWC
  OWC --> CJ
  FB --> OWB
  OWB --> CB
```

_The three chains are the backend, the migration Job and the portal; each ConfigMap is mounted by its component's Deployment or Job. The backend rolls when config.yaml changes and the portal when config.js changes; a change to branding.json or a Secret rolls nothing._

### What the chart leaves out

- No Gateway API `HTTPRoute`: exposure is an OpenShift `Route` or a Kubernetes `Ingress`. On a Gateway API cluster, write HTTPRoutes outside the chart that point at the Services `tnsw-api` and `tnsw-web` on port 80.
- No init container or hook orders the portal after the backend: both Deployments roll in the same upgrade. To keep the old portal while the backend upgrades, set `frontend.image.tag` to the running version, then remove it once every backend pod runs the new release.
- No PersistentVolumeClaim, HorizontalPodAutoscaler, PodDisruptionBudget, NetworkPolicy or ServiceAccount, and no Secrets: every Secret the values name is created beforehand.

> [!WARNING]
> Of the files and settings the pods read, only `backend.config` and `frontend.config` carry a checksum that rolls pods when they change; a change to the pod spec itself, such as an image tag, `env` or `resources`, rolls them too. A changed Secret value or a change to `frontend.branding` reaches running pods only after `kubectl -n <namespace> rollout restart deployment/<name>`: environment variables are read when a container starts, and `branding.json` is mounted with `subPath`, which Kubernetes does not refresh ([`configuring-portal-branding.md`](../../docs/guides/configuring-portal-branding.md)).

## Values to set in each release

What goes into `backend.config`, `backend.env`, `backend.volumes`, `frontend.config` and `frontend.branding` is in [Configuration](configuration.md), with every secret. These are the values that decide how a release runs:

| Value                                                | Default                                                                           | values-example                                                                                        | Notes                                                                                                                                                                                   |
| ---------------------------------------------------- | --------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `fullnameOverride`                                   | empty                                                                             | `tnsw`                                                                                                | Prefix of every object name.                                                                                                                                                            |
| `backend.image`, `frontend.image`, `migration.image` | `ghcr.io/opennsw/tnsw-api`, `tnsw-web`, `tnsw-migrate`; tag empty; `IfNotPresent` | no tag                                                                                                | Set a tag only to run other images, such as a development build.                                                                                                                        |
| `backend.replicaCount`, `frontend.replicaCount`      | 1                                                                                 | 1                                                                                                     | See [replicas](#request-limits-memory-and-replicas).                                                                                                                                    |
| `backend.resources`                                  | none                                                                              | request 512Mi, limit 1Gi                                                                              | With `GOMEMLIMIT: "870MiB"` in `backend.env`, about 85% of the limit. Size both from what the backend uses.                                                                             |
| `backend.env.APP_ENV`                                | unset                                                                             | `""`                                                                                                  | Leave empty: insecure-TLS flags are honored only with `development`.                                                                                                                    |
| `backend.containerPort`, `backend.service`           | 8080; ClusterIP port 80                                                           | same                                                                                                  | Keep the container port equal to `server.port`; the image's health check calls `127.0.0.1:8080`.                                                                                        |
| `backend.configMountPath`                            | `/app/config`                                                                     | same                                                                                                  | `CONFIG_PATH` is `/app/config/config.yaml` unless `backend.env.CONFIG_PATH` is set. Kept apart from the image's `/app/configs`.                                                         |
| `backend.volumes`, `volumeMounts`                    | none                                                                              | `govpay-go-private-key` at `/certs/govpay`; `temporal-client-tls` at `/certs/temporal`, commented out | The volume name `config` is reserved. The `ippc-hub` service reads `/certs/ippc/nppo.crt` and `nppo.key`, which the example does not mount: add a Secret volume there.                  |
| `backend.livenessProbe`                              | none                                                                              | none                                                                                                  | Deliberate: restarting a healthy pod does not fix a database outage. Add a `tcpSocket` check on `http` to catch a hung process.                                                         |
| `backend.readinessProbe`                             | `GET /health` on `http`, delay 5 s, every 10 s                                    | same                                                                                                  | A pod leaves the Service while its database ping fails.                                                                                                                                 |
| `frontend` probes                                    | liveness and readiness `GET /health`                                              | same                                                                                                  | nginx answers `200 OK` itself, whatever the backend's state.                                                                                                                            |
| `*.podSecurityContext`, `*.securityContext`          | empty                                                                             | unset                                                                                                 | The images run under any UID (files owned by group 0). Set `runAsUser` only where you control UIDs: 1001 for the backend and migrator images, 101 for the portal.                       |
| `*.route`                                            | disabled; TLS `edge`                                                              | enabled with a `host`                                                                                 | OpenShift only.                                                                                                                                                                         |
| `*.ingress`                                          | disabled                                                                          | disabled; `className: nginx`                                                                          | Enable one of the two. TLS needs a `kubernetes.io/tls` Secret, such as `tnsw-api-tls`.                                                                                                  |
| `migration.enabled`                                  | `false`                                                                           | `true`                                                                                                | Without it, nothing migrates the database.                                                                                                                                              |
| `migration.config`, `migration.env`                  | empty                                                                             | the `db` section; `DB_PASSWORD`                                                                       | The migrator's own file; nothing is inherited from `backend`. The chart README recommends a migrator account that owns the schema and a server account that only reads and writes rows. |
| `migration.command`                                  | empty: the image's `migrate up`                                                   | unset                                                                                                 | For example `["migrate", "status"]`.                                                                                                                                                    |
| `migration.backoffLimit`                             | 1                                                                                 | 1                                                                                                     | Retries before the Job fails and the release stops.                                                                                                                                     |

An agency's release uses the same values with `mode: agency`, its own database name, Temporal namespace, catalog, `flows.clients` and artifacts, a `proxy` storage section onto TNSW, a `tnsw` outbound service, no `payment` section and no GovPay+ key volume, and `APP_MODE: "agency"` in `frontend.config`. The full example is in [`onboarding-agency-mode-agencies.md`](../../docs/guides/onboarding-agency-mode-agencies.md); see [Onboarding](onboarding.md).

## Installing from nothing

A backend validates its config, connects to PostgreSQL, loads its artifact manifests and starts its Temporal workers before it listens, so those must exist first. It does not call ThunderID until the first request with a token, but its values need ThunderID's issuer and the machine clients' IDs and secrets. The IDs are fixed in the ThunderID documents; the operator generates each secret.

```mermaid
flowchart TD
  accTitle: Install order from nothing
  accDescr: Infrastructure comes first; ThunderID resources, databases and namespaces, and the artifacts follow; the Secrets hold the same client secrets given to ThunderID; the Helm releases need all of them; connecting and verifying comes last.
  S1["1 Infrastructure<br/>PostgreSQL, Temporal, S3"]
  S2["2 ThunderID resources"]
  S3["3 Databases, namespaces"]
  S4["4 Artifacts in the store"]
  S5["5 Secrets"]
  subgraph helm["Helm releases, in either order"]
    S6["6 TNSW release"]
    S7["7 Agency releases<br/>one per agency"]
  end
  S8["8 Connect, verify<br/>externals, companies"]
  S1 --> S2
  S1 --> S3
  S1 --> S4
  S2 -->|secrets| S5
  S5 -->|"env, files"| helm
  S3 -->|"DB, namespace"| helm
  S4 -->|manifests at startup| helm
  helm --> S8
```

_Each arrow is something a later step needs. Steps 2, 3 and 4 can run in parallel once the infrastructure exists; the client secrets passed to the ThunderID import go into the Secrets too, and ThunderID's issuer and client IDs go into the release values._

1. **Infrastructure.** PostgreSQL; a Temporal cluster; the file bucket, with CORS for every portal origin; an artifact bucket if the `s3` loader is used; an OTLP backend; DNS names and TLS certificates for the portal, API and ThunderID hosts.

2. **ThunderID and its resources.** Deploy ThunderID 1.1.2, for example with its chart, pinning the image: the chart defaults to the image tag `latest` with `pullPolicy: Always`, so any pod restart could upgrade the IdP ([`install/helm/values.yaml`](https://github.com/thunder-id/thunderid/blob/v1.1.2/install/helm/values.yaml)).

   ```bash
   helm install <release> oci://ghcr.io/thunder-id/helm-charts/thunderid --version 1.1.2 \
     --set deployment.image.tag=1.1.2 --set deployment.image.pullPolicy=IfNotPresent
   ```

   Keep its generated key material on durable storage: its chart README warns that losing the `certs` volume invalidates every issued token and the data encrypted with it. Running it for a shared environment (PostgreSQL databases, the admin password, TLS) is in [ThunderID](thunderid.md), under "Running ThunderID". Then create TNSW's organization units, user types, resource servers, roles, groups and applications through the import API as [ThunderID](thunderid.md) describes. Each client's ID is fixed in its document (for example `SLCE_TO_NSW`, `NSW_TO_CDA`, `CDA_TO_NSW`); generate each client secret yourself (for example `openssl rand -hex 32`), pass it to the import as a variable, and store the same value in the release Secrets of step 5. A confidential client imported without `clientSecret` gets a random secret that the import never returns ([ThunderID](thunderid.md), "What an import does not do").

3. **Databases and Temporal namespaces,** one of each per instance ([`onboarding-agency-mode-agencies.md`](../../docs/guides/onboarding-agency-mode-agencies.md)):

   ```bash
   psql -h <db-host> -U postgres -d postgres -c 'CREATE DATABASE nsw_db'
   psql -h <db-host> -U postgres -d postgres -c 'CREATE DATABASE cda_db'   # and one per agency
   temporal operator namespace create --namespace <tnsw-namespace> --address <temporal-host>:7233
   temporal operator namespace create --namespace cda --address <temporal-host>:7233
   ```

   For separate migrator and server accounts, run the chart README's grants as the migrator's account before the first migration (its example names the server account `nsw_app`):

   ```sql
   GRANT USAGE ON SCHEMA public TO nsw_app;
   ALTER DEFAULT PRIVILEGES IN SCHEMA public
     GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO nsw_app;
   ALTER DEFAULT PRIVILEGES IN SCHEMA public
     GRANT USAGE, SELECT ON SEQUENCES TO nsw_app;
   ```

4. **Artifacts.** Use the `s3` loader: run one-trade-artifacts' `deploy-release.yml` for every bundle the releases read (`tnsw`, `cda`, `efc`, `fcau`, `npqs`, `sltb`), dry run first, to fill the artifact bucket with a release ([Artifacts](artifacts.md), "Releasing and deploying artifacts"). The `github` loader, on any ref, reads a `manifest.json` source: one version only, no file cache, GitHub needed at run time, and a ref that moves changes the files running flows read ([Artifacts](artifacts.md), "TNSW reads manifests at startup and files on use"). A backend stops at startup without a manifest, and when a workflow its `flows` section lists is missing from it.

5. **Secrets**, in each release's namespace. The keys are the ones `backend.env` in `values-example.yaml` reads:

   ```bash
   kubectl create namespace tnsw
   kubectl -n tnsw create secret generic nsw-secrets \
     --from-literal=db-password=<db-password> \
     --from-literal=slpa-webhook-secret=<shared-with-slpa> \
     --from-literal=storage-token-keyset="$(date +%Y-%m):$(openssl rand -base64 32)" \
     --from-literal=notification-email-client-secret=<pingmailer-client-secret> \
     --from-literal=notification-sms-password=<sms-password> \
     --from-literal=m2m-cda-secret=<nsw-to-cda-secret> \
     --from-literal=m2m-efc-secret=<nsw-to-efc-secret> \
     --from-literal=m2m-fcau-secret=<nsw-to-fcau-secret> \
     --from-literal=m2m-npqs-secret=<nsw-to-npqs-secret> \
     --from-literal=m2m-sltb-secret=<nsw-to-sltb-secret> \
     --from-literal=m2m-slpa-secret=<slpa-client-secret> \
     --from-literal=m2m-asycuda-secret=<asycuda-client-secret>
   kubectl -n tnsw create secret generic govpay-go-private-key --from-file=go_private.pem=./go_private.pem
   ```

   Add `otel-auth-header`, `temporal-client-tls`, a Secret for the IPPC hub certificate and the ingress TLS Secrets where used. Values typed on a command line stay in shell history; the agency onboarding guide builds its Secret with `read -rs` and `jq` instead.

6. **The TNSW release.**

   ```bash
   helm install lk-tnsw oci://ghcr.io/opennsw/charts/lk-tnsw --version <X.Y.Z> -n tnsw -f tnsw-values.yaml
   kubectl -n tnsw logs job/tnsw-api-migrate     # applied  000001_initial_schema …
   kubectl -n tnsw get pods
   curl -s https://<api-host>/health            # {"status":"ok","service":"tnsw-api","version":"X.Y.Z"}
   ```

7. **The agency releases,** each in its own namespace with its own Secret (`db-password`, its own `storage-token-keyset`, its agency-to-TNSW client secret), on the same chart version:

   ```bash
   helm install cda oci://ghcr.io/opennsw/charts/lk-tnsw --version <X.Y.Z> -n cda -f cda-values.yaml
   ```

8. **Connect and verify.** TNSW's `services` list each agency's API host and each agency's `tnsw` service points at TNSW's; both are read at startup. Register the companies with `otc` inside a backend pod (`kubectl exec -i -n tnsw <pod> -- otc company apply -f /dev/stdin < companies.json`, see [Onboarding](onboarding.md)). Give Customs, SLPA and GovPay+ their URLs and credentials ([Integrations](integrations.md)). Then sign in to each portal, run a consignment through one agency, and open `/admin` as an admin.

## Upgrading TNSW, the agencies and ThunderID

### Read every release's notes first

Each release's section of [`CHANGELOG.md`](../../CHANGELOG.md) opens with a TL;DR and Upgrade notes, and its GitHub Release repeats them with the image digests. Read the notes of every release between the running version and the target: they hold each release's IdP changes, config changes, migrations and order of work. A patch released from a `release/X.Y.x` branch reaches `main`'s CHANGELOG only with the next release from `main`, so read it on its GitHub Release or in CHANGELOG.md at its tag. The version says what to expect ([`CONTRIBUTING.md`](../../CONTRIBUTING.md)): a patch has no migration, no new required setting and no breaking change; a minor may need downtime and lists breaking changes under Upgrade notes; only a major drops compatibility with released artifacts.

### Rollout order

The notes give the order when it matters: some releases need TNSW first, some the agencies first or with TNSW, some everything in one window. Otherwise:

1. **ThunderID first, additions only.** A live ThunderID never reads `idp/bootstrap/`, so make each release's IdP changes on every IdP before deploying. Remove an old resource only after every client has moved off it: a token keeps the scopes it was issued with until it expires. Upgrading ThunderID's own version is in [ThunderID](thunderid.md). Which ThunderID and Temporal versions to run, and how to track their releases and advisories, is in [Dependencies](dependencies.md#keeping-thunderid-and-temporal-current).

2. **TNSW and the agencies, on the same chart version.**

   ```bash
   helm upgrade lk-tnsw oci://ghcr.io/opennsw/charts/lk-tnsw --version <X.Y.Z> -n tnsw -f tnsw-values.yaml
   helm upgrade cda oci://ghcr.io/opennsw/charts/lk-tnsw --version <X.Y.Z> -n cda -f cda-values.yaml
   ```

3. **Artifacts last.** Deploy an artifacts release only when every backend runs at least the TNSW release it names, then restart the backends whose bundles changed: a backend loads manifests at startup, and new flows start on the newest one it loaded then.

4. **Users reload.** A portal tab opened before the upgrade keeps the old code until it is reloaded.

### What helm upgrade does

The migration Job runs before Helm touches the Deployments, against the database the old pods are still using. If it fails, the upgrade stops and nothing else changes; its pod stays for `kubectl logs` until the next upgrade replaces it. If it succeeds, the API and portal Deployments roll at the same time with Kubernetes' default rolling update, so old and new API pods serve side by side against the new schema for a while. `helm rollback` runs no migration: the Job is a pre-install and pre-upgrade hook only.

```mermaid
sequenceDiagram
  accTitle: Helm upgrade sequence, steps 1 to 5: the migration Job
  accDescr: Helm runs the migration Job before it rolls the tnsw-api and tnsw-web Deployments; a failed Job stops the upgrade with the old pods serving.
  autonumber
  participant O as Operator
  participant H as Helm
  participant J as migration Job
  participant DB as PostgreSQL
  O->>H: helm upgrade
  H->>J: hook ConfigMap, Job
  J->>DB: migrate up
  DB-->>J: applied
  J-->>H: Job complete
```

```mermaid
sequenceDiagram
  accTitle: Helm upgrade sequence, steps 6 to 9: the rollout
  accDescr: Helm runs the migration Job before it rolls the tnsw-api and tnsw-web Deployments; a failed Job stops the upgrade with the old pods serving.
  autonumber 6
  participant O as Operator
  participant H as Helm
  participant DB as PostgreSQL
  participant API as tnsw-api pods
  participant W as tnsw-web pods
  H->>API: roll out tnsw-api
  H->>W: roll out tnsw-web
  H-->>O: release deployed
  API->>DB: /health pings DB
  Note over O,W: If step 3 fails, Helm stops before step 6<br/>and the old pods keep serving.
```

_Time runs down, in two parts: steps 1 to 5, then 6 to 9. Steps 6 and 7 happen together, and Helm reports the release deployed once the objects are applied; each new API pod takes traffic only when its readiness probe, GET /health, can ping the database._

> [!WARNING]
> The next release from `main` adds migrations `000002_company_roles`, `000003_cases_type` and `000004_add_customs_exchange_rates`. `000002` drops `company_records.has_cha`, a column v1.3.1 pods read: scale each backend, TNSW's and every agency's, to zero before upgrading, and the upgrade sets the replicas back to `backend.replicaCount` after the Job. Its `otc` takes `"roles": ["cha"]` in apply files in place of `"hasCha": true` (an older `otc` fails on the missing column), and `GET /api/v1/companies` takes `role=cha`. `000003` adds `cases.type`, which the new API reads and writes, so it must run before the new API starts; the Helm migration Job and the compose `migrate` service run it first. An agency's database gets the column empty. `000004` only creates the `customs_exchange_rates` table, which nothing reads or writes.

```bash
kubectl -n tnsw scale deployment/tnsw-api --replicas=0
helm upgrade lk-tnsw oci://ghcr.io/opennsw/charts/lk-tnsw --version <next> -n tnsw -f tnsw-values.yaml
```

### Artifacts stay compatible with TNSW upgrades

TNSW keeps reading every artifact already released, so a TNSW upgrade never needs an artifacts change, and TNSW's notes never pin artifacts. The reverse does not hold: each artifacts release names the oldest TNSW release it works with, and once flows run on it, TNSW cannot go below that version. A running flow keeps the manifest version it started on for life ([Artifacts](artifacts.md)).

### What can be rolled back

| Change                                           | How to roll it back                                                                  | Limits                                                                                                                                                                                                                                                         |
| ------------------------------------------------ | ------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Images, with no migration in between (any patch) | `helm rollback <release> <revision>`, or `helm upgrade` to the earlier chart version | Release notes may forbid it: a backend cannot go below the release that running flows' artifacts need, or to a release that requires config keys the current config leaves out.                                                                                |
| A release with a migration                       | The newer image's `migrate down` first, then the earlier chart (procedure below)     | A `@DOWN` can lose data: `000002`'s keeps only the `cha` role, and `000001`'s drops every table. `000003`'s drops `cases.type`, which applying `000003` again fills from `consignments.flow`. `000004`'s drops `customs_exchange_rates`, which nothing writes. |
| An artifacts release                             | Set `artifacts.manifestVersion` to the last good version and restart                 | New flows only; flows started on the bad version keep it.                                                                                                                                                                                                      |
| IdP changes                                      | Additions need no rollback                                                           | Back up ThunderID's databases and key material before upgrading ThunderID itself.                                                                                                                                                                              |
| Temporal state, the databases                    | Only by restoring backups together                                                   | See [backups](#backups-and-recovery).                                                                                                                                                                                                                          |

To take a database back below a migration, run the `@DOWN` with the image that holds it, with the backend stopped:

1. Scale the backend to zero: `kubectl -n tnsw scale deployment/tnsw-api --replicas=0`.

2. Run the down migration with the running chart version, keeping the backend at zero:

   ```bash
   helm upgrade lk-tnsw oci://ghcr.io/opennsw/charts/lk-tnsw --version <running> \
     -n tnsw -f tnsw-values.yaml \
     --set 'migration.command={migrate,down}' --set backend.replicaCount=0
   ```

   Each run rolls back one migration, the newest applied. Run it once for each migration the earlier release lacks: from the next release back to v1.3.1, three times, for `000004`, `000003` and then `000002`.

3. Deploy the earlier chart version with the normal values. Its Job finds nothing pending, and its pods start on the older schema.

> [!WARNING]
> Never run `migrate down` with an image older than the database's newest migration. The migrator rolls back the highest applied migration among the files it has, so the v1.3.1 image, which holds only `000001`, would run `000001`'s `@DOWN` and drop every table ([the migrator's README](https://github.com/OpenNSW/tools/tree/main/migrator), [`000002_company_roles.sql`](../../migrations/000002_company_roles.sql)).

## Health checks and what a backend needs to start

`GET /health` needs no token and answers JSON ([`app.go`](../../internal/bootstrap/app.go)):

```json
{"status":"ok","service":"tnsw-api","version":"1.3.1"}
{"status":"error","service":"tnsw-api","version":"1.3.1","unhealthy_components":["database"]}
```

It pings the database with a 5-second timeout and answers 503 when the ping fails. Its other check, `authn`, only confirms that the token verifier was built, which a started server always has. It does not check Temporal, ThunderID, object storage, the artifact store or any external system. An agency also answers `"service":"tnsw-api"`; `version` is the build's release, or `dev` for a local build ([`version.go`](../../internal/version/version.go)). The route is not logged or traced, but counts in the HTTP metrics. The image's own `HEALTHCHECK` calls the same route for Docker and Compose.

| Dependency                                 | At startup                                                                                                                       | If it fails while running                                                                                                                                   |
| ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `config.yaml` and its placeholders         | Any problem stops the process with `failed to load configuration`, written only to the container log                             | Read once; change it and roll the pods.                                                                                                                     |
| PostgreSQL                                 | Connect and ping within 10 seconds, or `failed to connect to database`                                                           | `/health` answers 503 and the pod leaves the Service.                                                                                                       |
| Artifact source                            | Every published manifest must load, or `failed to load artifact manifests`; listed workflows must exist                          | Requests that need an uncached file fail; a `manifest.json` source, which includes the `github` loader on any ref, fetches files on every use.              |
| Temporal and the namespace                 | `failed to create temporal client` if unreachable; `failed to start micro workflow worker` if the namespace is missing           | `/health` stays 200 while starting flows and completing steps fail.                                                                                         |
| ThunderID                                  | Not contacted                                                                                                                    | Once the five-minute JWKS cache expires, every token is refused with 401.                                                                                   |
| Object storage, external systems, agencies | Not contacted; the IPPC hub certificate files are read on first use                                                              | Uploads and downloads fail; a failed call follows its step type's rules: retried and parked, or completed with a failure ([Integrations](integrations.md)). |
| OTLP endpoint                              | Not contacted; an endpoint that is not an absolute `http` or `https` URL, or export without `otel.serviceName`, fails the config | Exports fail and audit records are lost.                                                                                                                    |

A failed start flushes telemetry for up to five seconds and prints `failed to bootstrap application: …` to standard error even when `server.logLevel` hides it. On `SIGTERM` the server stops accepting requests, waits up to 30 seconds for those in flight, stops its workers and closes its clients, then flushes telemetry for up to 5 seconds ([`main.go`](../../cmd/server/main.go)).

## Logs: system, security and audit categories

The backend writes one text line per record (`key=value`, Go's `slog` text format) to standard output, and the same lines over OTLP when log export is on. Every line carries `category`: `system` for application lines and the one line per request, `security` for each 401, 403 or annotated denial, and `audit` for audit records, which go to OTLP only and never to standard output. What each category holds is in [Architecture](architecture.md); the code is in [`logging.go`](../../internal/bootstrap/logging.go), [`systemlog`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/systemlog/middleware.go) and [`securitylog`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/securitylog/event.go).

```text
time=<time> level=INFO msg="http request" method=POST path=/api/v1/tasks/<task-id>/steps/<step-id> callerKind=user callerID=<subject> status=200 durationMs=84 requestBytes=2048 pattern="POST /api/v1/tasks/{id}/steps/{stepId}" responseBytes=312 category=system trace_id=<trace-id> span_id=<span-id>
time=<time> level=WARN msg="http denied" category=security method=GET path=/api/v1/consignments callerKind=user callerID=<subject> status=403 reason=forbidden trace_id=<trace-id> span_id=<span-id>
```

- **Level.** `server.logLevel` (`debug`, `info`, `warn`, `error`) filters system and security lines on both outputs; audit ignores it. `debug` adds source locations and lines that hold payloads, such as whole SLC Edge requests, responses and webhook bodies, and the reason a token was refused. Treat debug output as sensitive and turn it on briefly.
- **What is never logged.** Request and response bodies (outside `debug`), the `Authorization` header, the client address, and the token in `/api/v1/callbacks/{token}`, which the path shows as `{token}`. `GET /health` is not logged.
- **Outbound calls.** A call to a `services` entry logs `remote: request started`, `remote: request completed` or `remote: request failed` at `debug` only, with OpenTelemetry attribute names such as `remote.service`, `http.request.method`, `server.address`, `url.path` and `http.response.status_code`, and never the query string. A failed token fetch for an entry logs `remote/auth: oauth2 token fetch failed` at `warn`. A failed call is returned to the step or route that made it, which decides how to log it ([`core/remote`](https://github.com/OpenNSW/core/blob/f8364bdf1042372554bf91bb6db5ee66f317dec2/remote/README.md)).
- **Correlation.** A request's correlation ID is its OpenTelemetry trace ID. Every response other than `/health`'s carries it in `X-Trace-ID`, error bodies as `correlationId` and audit records as `traceID`. A line logged with the request's context carries it as `trace_id`, with `span_id`, on standard output, and in the trace fields of its OTLP log record. Every request starts a trace of its own: an incoming `traceparent` is only linked, and a request's `X-Trace-ID` header is ignored.
- **Retention.** TNSW keeps no logs; the cluster's log collection and the OTLP backend decide how long lines are kept.

| Line                                                                                                   | Level and category | Means                                                                                                                                                                                                                                                                                  |
| ------------------------------------------------------------------------------------------------------ | ------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `top-level workflow parked for admin intervention`, `task workflow parked for admin intervention`      | ERROR, system      | A node waits for an admin. Fields `workflow_id`, `run_id`, `case_id`, `node_id`, `node_type`, `task_template_id`, `manifest_version`, `cause`. No table records a park: alert on this line, or on the `nsw.workflow.node.parked` metric ([`app.go`](../../internal/bootstrap/app.go)). |
| `api_call: call refused`                                                                               | ERROR, system      | A call parked its step at once; `serviceId` and `status` say which and why.                                                                                                                                                                                                            |
| `slce: held callback still not applied; giving up`, `slce: held callback cannot be applied; giving up` | ERROR, system      | An early Customs callback was never applied; its step still waits.                                                                                                                                                                                                                     |
| `slce: callback arrived early; accepted and held for retry`                                            | INFO, system       | A Customs callback is held in this pod's memory ([`retry.go`](../../external-integration/customs/asycuda/retry.go)).                                                                                                                                                                   |
| `http denied`, `invalid callback token`, `webhook auth failed`                                         | WARN, security     | Denials, with `reason` and, for webhooks, `partner`.                                                                                                                                                                                                                                   |
| `otel log export is off: audit records (category=audit) are not retained`                              | WARN, at startup   | Neither `otel.endpoint` nor `otel.logs.endpoint` is set: audit records are dropped. With `server.logLevel: error` the line is logged at ERROR, so it always shows.                                                                                                                     |
| `payment audit is not wired: service has no WithAuditor`, and the same for `storage`                   | WARN, at startup   | Those core services emit no audit events of their own; the file routes audit uploads and downloads themselves.                                                                                                                                                                         |
| `server.maxRequestBytes is above the recommended limit; …`                                             | WARN, at startup   | See [request limits](#request-limits-memory-and-replicas).                                                                                                                                                                                                                             |
| `artifact manifests loaded`                                                                            | INFO, at startup   | With `latest`, `current` and `pinned`: the manifest version new flows start on.                                                                                                                                                                                                        |

## Audit records, metrics and traces go out over OTLP

A signal goes out over OTLP/HTTP when it has an endpoint. `otel.endpoint` is the base for all three: logs go to its `/v1/logs`, metrics to `/v1/metrics` and traces to `/v1/traces`. `otel.logs.endpoint`, `otel.metrics.endpoint` or `otel.traces.endpoint`, a full URL used as given, sends one signal elsewhere. Every export carries `otel.serviceName` as `service.name` and `otel.headers`, and the `OTEL_*` variables for these settings are ignored. A signal with no endpoint is not exported; spans are made either way, for their trace IDs (keys in [Configuration](configuration.md); code in [`core/telemetry`](https://github.com/OpenNSW/core/blob/9f4422ece4124627b00be61719add6abb98f5419/telemetry/README.md) and [`app.go`](../../internal/bootstrap/app.go)).

- **Audit records** exist only in the OTLP backend. TNSW batches them in memory with no store and no delivery guarantee: records can be lost while the backend is unreachable, and when a pod dies before its batch is sent. No setting refuses to start without export; the server starts and logs the warning above. An opt-in `otel.required` setting is tracked in issue #1380. Payments are not audited, tracked in issue #1308. Set the retention in the OTLP backend.
- **An audit record** is a log record with the message `audit`. Its attributes are `category=audit`, `eventType` (`CONSIGNMENT_EVENT`, `TASK_EVENT`, `STORAGE_EVENT`, `CUSTOMS_EVENT` and others), `action`, `status`, `actorType` (`MEMBER`, `ADMIN`, `SERVICE`, `SYSTEM`), `actorID`, `actorOU`, `targetType`, `targetID`, `caseID`, `traceID`, `metadata` and `message` (`actorOU`, `targetID`, `caseID`, `traceID`, `metadata` and `message` only when set); one query on `caseID` finds every record about a case ([`log_sink.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/audit/log_sink.go), [`enums.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/audit/enums.go)).
- **Metrics** are recorded only when `otel.endpoint` or `otel.metrics.endpoint` is set; the table below lists them.
- **Traces** hold one server span per request, except `GET` and `HEAD /health`, and a client span, which carries `traceparent`, for each call to a `services` entry or to its token endpoint. An incoming `traceparent` is linked, never used as the parent. Database queries and workflow steps have no spans.

| Metrics                                                                                                                                                  | Measure                                                                                                                               |
| -------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| `http.server.*`                                                                                                                                          | Requests, per route (`http.route`), without `server.address` and `server.port`                                                        |
| `http.client.*`, `nsw.remote.requests`, `nsw.remote.request.duration`                                                                                    | Calls to the `services` entries and their token endpoints; the `nsw.remote` ones by `remote.service`, method, status code and outcome |
| `nsw.remote.auth.errors`                                                                                                                                 | Failed token fetches for the `services` entries, by `remote.service`                                                                  |
| `nsw.workflow.started`, `nsw.workflow.completed`, `nsw.workflow.duration`                                                                                | Flows (`scope=workflow`) and task workflows (`scope=task`), by `workflow.definition`; completions also by `outcome`                   |
| `nsw.workflow.node.started`, `nsw.workflow.node.completed`, `nsw.workflow.node.duration`, `nsw.workflow.node.parked`, `nsw.workflow.node.admin_resolved` | Nodes, by definition, node, node type and task template; parks and admin resolutions also by `park.category`                          |
| `go.*`                                                                                                                                                   | The Go runtime: memory, goroutines, garbage collection                                                                                |
| `db.client.connection.*`                                                                                                                                 | The PostgreSQL connection pool, as pool `main`                                                                                        |
| `temporal_*`                                                                                                                                             | Client and worker metrics from the Temporal SDK, by namespace, task queue and workflow type                                           |

The workflow, remote and Temporal adapters are in [`core/platform/metrics`](https://github.com/OpenNSW/core/tree/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/metrics); the HTTP, runtime and pool metrics come from `core/telemetry`.

## Temporal: namespaces, task queues and workflow IDs

| Item               | Value                                                                                                                                  | Source                                                                                                                                                                                                                                                   |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Namespace          | `temporal.namespace`: `default` in values-example; `cda`, `efc`, `fcau`, `npqs`, `sltb` in the agency configs                          | [`configs/agency/*/config.yaml`](../../configs/agency/cda/config.yaml)                                                                                                                                                                                   |
| Task queues        | `INTERPRETER_TASK_QUEUE` for flows and their child workflows; `MICRO_WORKFLOW_QUEUE` for task workflows. Every backend pod polls both. | [`app.go`](../../internal/bootstrap/app.go)                                                                                                                                                                                                              |
| Workflow type      | `GraphInterpreterWorkflow`                                                                                                             | [`core/workflow`](https://github.com/OpenNSW/core/tree/1797681d049862999a3351d6d1653adf7a057c2d/workflow)                                                                                                                                                |
| Flow workflow ID   | `<caseID>:<templateID>:<uuid>`, or the caller's ID: a flow TNSW starts on an agency is `<taskId>-<service_workflow_id>`                | [`caseflow/service.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/service.go)                                                                                                                      |
| Task workflow ID   | `task-wf-<taskID>`                                                                                                                     | [`orchestrator/manager.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/taskflow/orchestrator/manager.go)                                                                                                              |
| Updates and signal | `CompleteActivation` (a waiting step completes), `ForceParkActivation` (admin force-park), `AdminResolutionSignal` (admin resolve)     | [`completion.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/completion.go), [`admin_recovery.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/admin_recovery.go) |

Inspect workflows with the Temporal UI (compose runs `temporalio/ui` as `temporal-ui` on port 8233) or the Temporal CLI. A task queue with no pollers means no backend pod is running its workers.

```bash
temporal workflow describe --namespace <ns> --workflow-id task-wf-<task-id> --address <temporal-host>:7233
temporal workflow show --namespace <ns> --workflow-id '<case-id>:<template-id>:<uuid>' --address <temporal-host>:7233
temporal task-queue describe --namespace <ns> --task-queue MICRO_WORKFLOW_QUEUE --address <temporal-host>:7233
temporal operator cluster health --address <temporal-host>:7233
```

> [!WARNING]
> Change workflow state only through the admin debugger or its API routes, which check the admin scopes and write an audit record. A signal, update, termination or reset sent from the Temporal UI or CLI does neither.

## Parked workflows and the admin debugger

A step whose work keeps failing is retried for about 24 hours and then parks its node in `AWAITING_ADMIN`; a permanent error parks it at once, and a parked task workflow puts its task `ON_HOLD`. Which calls retry and which park is in [Integrations](integrations.md); the mechanism is in [Architecture](architecture.md). Nothing stores a list of parked nodes: the error log line and the engine status are the record, so alert on the line, or on the `nsw.workflow.node.parked` metric where metrics are exported.

Admins work at `/admin` in the portal: a search by consignment ID in TNSW, or by case ID in an agency portal, opens the debugger at `/admin/consignments/<id>` or `/admin/cases/<id>`. Reading needs `consignment:adminread`; resolving and force-parking need `consignment:adminwrite`. In the IdP setup these come with the `NSW Admin` role and each agency's admin role. Every search hit, read and override is audited.

```mermaid
flowchart TD
  accTitle: Triage for a parked call
  accDescr: From the alert, search the case at /admin, open the parked node, and decide by its error: fix 401, 403, 404 and 5xx causes then retry; a 409 means a retry cannot succeed, so complete or abort.
  ALERT["ERROR: parked for<br/>admin intervention<br/>or a task on hold"]
  SEARCH["Search the case ID<br/>at /admin<br/>on the side<br/>that made the call"]
  NODE["Open the<br/>AWAITING_ADMIN node<br/>read its category<br/>and last error"]
  E401["401<br/>resource<br/>or secret"]
  E403["403<br/>scope<br/>or catalog"]
  E404["404 flow<br/>not found<br/>flows.clients list"]
  E5XX["5xx or<br/>no answer<br/>receiver was down"]
  E409["409<br/>step stopped<br/>waiting"]
  RETRY["Fix the cause, then RETRY<br/>with a reason"]
  FINISH["COMPLETE or ABORT<br/>a retry cannot succeed"]
  ALERT --> SEARCH --> NODE
  NODE --> E401
  NODE --> E403
  NODE --> E404
  NODE --> E5XX
  NODE --> E409
  E401 --> RETRY
  E403 --> RETRY
  E404 --> RETRY
  E5XX --> RETRY
  E409 --> FINISH
```

_Triage for a parked call between TNSW and an agency, by the status in the node's last error. The retry and parking rules behind it are in [Integrations](integrations.md)._

1. From the log line take `case_id`, and search it at `/admin` on the side that logged it: TNSW for its review steps' flow starts and replies, the agency for its decision callbacks.
2. Open the node in `AWAITING_ADMIN`. Its category and last error say why it parked; the debugger has copy buttons for the error, the cached task result and the workflow variables.
3. Fix the cause. Between TNSW and an agency, a 401 means the token's `resource` is not the receiver's `authn.audience` or the secret is wrong, a 403 that the client lacks the scope or the receiver's catalog does not map it, and a 404 `flow not found` that the agency's `flows.clients` does not list the workflow for TNSW's client.
4. Resolve with a reason. The action is a live signal with no undo.

| Category            | Means                                                           | Usual action                                                            |
| ------------------- | --------------------------------------------------------------- | ----------------------------------------------------------------------- |
| `TASK_FAILURE`      | The node's own work failed, such as a refused or failing call   | Fix the cause, then RETRY; COMPLETE moves past it                       |
| `INPUT_MAPPING`     | A variable the node reads is not set                            | Set it in the variables patch and RETRY                                 |
| `OUTPUT_MAPPING`    | The task ran, but its result lacks a field the node maps        | COMPLETE with the field in the patch, or RETRY to run it again          |
| `GATEWAY_CONDITION` | A routing condition failed, or no edge matched                  | Fix a variable it reads and RETRY; COMPLETE is not offered for gateways |
| `SPLIT_DATA`        | A split or join's items or branch data are missing or malformed | Fix the variable and RETRY                                              |
| `CHILD_FAILURE`     | A child workflow failed                                         | Open the child's own status                                             |
| `DEFINITION_ERROR`  | The workflow definition is invalid                              | Variables do not fix it                                                 |
| `ADMIN_FORCED`      | An admin force-parked a waiting step                            | COMPLETE with the outcome, RETRY or ABORT                               |
| `UNKNOWN`           | Not categorized                                                 | Read the last error                                                     |

RETRY writes the variables patch and runs the node again. COMPLETE writes the patch in place of the node's output and continues on its first outgoing edge. ABORT fails the node and its whole workflow. A step that waits for something that will never come, such as a lost Customs callback, can be force-parked from the debugger and then resolved ([`park_category.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/park_category.go)).

## Request limits, memory and replicas

### Request bodies

`server.maxRequestBytes` caps the JSON bodies of task submissions, drafts and callbacks, the admin resolve and force-park routes and the agency flow start; a larger body gets 413 `request body too large`. It is required; 1 MiB (`1048576`) is recommended, and the server warns at startup when it is larger. Before lowering it, check the largest stored step data; the SLTB application is likely the largest:

```sql
SELECT max(octet_length(data::text)) FROM taskflow_tasks;
```

Files do not pass through these routes: browsers upload straight to the bucket on presigned URLs, and `storage.maxUploadBytes` (32 MiB in values-example) caps each upload when it is reserved. A proxy or ingress in front may have its own body limit; a 413 without TNSW's JSON error body came from it. The other routes' fixed caps are in [API](api.md).

### Memory

The backend holds a task submission in memory at several times its size, so the peak per request follows `server.maxRequestBytes` and concurrent submissions add up. Each pod also keeps up to `artifacts.fileCacheBytes` of artifact files, 64 MiB by default. `values.yaml` sets no resources; give the backend a memory request and limit and set `GOMEMLIMIT` to about 85% of the limit, so the Go runtime collects garbage harder before the container is killed. The example's 512Mi, 1Gi and `870MiB` are a starting point ([chart README](../../deployments/helm/lk-tnsw/README.md)).

### Replicas

The portal is static and scales freely. Two or more backend pods keep the API up while one restarts; every pod runs both workers on the shared task queues, and nothing in the backend runs on a schedule. The project's advice is to raise `backend.replicaCount` above 1 only after confirming it with the platform ([`values-example.yaml`](../../deployments/helm/values-example.yaml)). State that lives in one pod:

| State                                   | Lives in                   | With several pods, or a restart                                                                                                |
| --------------------------------------- | -------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| Early SLC Edge callbacks held for retry | The pod that received them | Lost when that pod stops; given up after 24 hours. Before a planned restart, check its log for held callbacks not yet applied. |
| Artifact manifests and file cache       | Each pod                   | A pod started before a new manifest loads it on demand when a flow needs it; new flows start on it only after a restart.       |
| The JWKS                                | Each pod, five minutes     | A token signed with an unknown key ID forces a refresh, so a ThunderID key rotation needs no restart.                          |
| Files with `storage.type: local`        | The pod's filesystem       | Not shared and lost on restart: use `s3`.                                                                                      |
| Telemetry batches                       | Each pod                   | Flushed on shutdown for up to five seconds.                                                                                    |

`db.postgres.pool.maxOpenConns` (100 in values-example) applies per pod. Every instance's pods, the migration Jobs and Temporal share the PostgreSQL server in the examples, so size its connection limit for all of them.

## Backups and recovery

| What                                                    | Holds                                                                                                             | Back up                                                                                                    |
| ------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| Each instance's database (`nsw_db`, `cda_db` and so on) | Cases, consignments, flows, tasks, payments, reference ID counters, company and user records, Customs submissions | Point-in-time backups, at the same moment as Temporal's                                                    |
| Temporal's persistence                                  | Every namespace's workflow histories and the variables of running flows                                           | With the instance databases, at the same moment                                                            |
| ThunderID's databases and key material                  | Users, groups, roles, applications and client secrets; the signing keys and the key that encrypts stored secrets  | Together; in ThunderID's chart the key material is on the `certs` and `secrets` volumes                    |
| The file bucket                                         | Uploaded and generated documents                                                                                  | Bucket versioning or replication. TNSW deletes no file, so a copy taken after a database backup covers it. |
| The artifact store                                      | Manifests and artifact files                                                                                      | Rebuilt from the one-trade-artifacts releases, whose `snapshot.tar.gz` holds every manifest version        |
| Secrets                                                 | Passwords, client secrets, every `storage.tokenKeyset` key, the GovPay+ private key, certificates                 | The operator's secret store; never drop a keyset key                                                       |
| Release values and `otc` company files                  | Configuration; company records exist only in the database and these files                                         | Version control                                                                                            |
| Audit records                                           | Who did what                                                                                                      | The OTLP backend's own retention and backups                                                               |

What must be restored together ([Data](data.md) explains why):

- An instance's database and Temporal, to one point in time. Either alone leaves task rows and workflows that disagree.
- Every instance. Temporal's persistence holds all the namespaces, and a TNSW review step and the agency flow it started wait on each other's tokens, so restore TNSW's and every agency's database to the same point.
- ThunderID's databases with the same key material: new keys cannot decrypt the stored client secrets and invalidate issued tokens.

A database restored to an earlier point sets the reference ID counters back, so later reference numbers can repeat ones already issued. To restore:

1. Scale every backend to zero, TNSW's and the agencies'.
2. Restore the instance databases and Temporal's to the same point, and the bucket if it was lost.
3. Start Temporal, then scale the backends back up. If the backup predates the running release's migrations, first run `helm upgrade` with the same chart version: its Job applies them.
4. Check `/admin` for parked steps. Held SLC Edge callbacks and whatever Customs, SLPA or GovPay+ sent after the backup point are gone: have them resent, or resolve the waiting steps ([Integrations](integrations.md)).

## Security operations

### Rotating secrets

Each secret's rotation is in the secrets inventory in [Configuration](configuration.md). The rules that break things when missed:

- After changing a Secret, restart the Deployment that reads it.
- `storage.tokenKeyset`: put the new `kid:key` pair first and keep every old one. Tokens given to agencies never expire.
- The SLPA webhook secret and the GovPay+ key pair change together with SLPA and GovPay+: TNSW holds one of each.
- ThunderID client secrets are regenerated in ThunderID, then given to whoever holds them: TNSW, an agency, Customs or GovPay+.
- `APP_ENV` stays unset. The insecure-TLS flags are honored only with `APP_ENV=development`, and a config that sets one otherwise does not load.

### Certificates

| Certificate                                          | Read                                                                                               | On renewal                                              |
| ---------------------------------------------------- | -------------------------------------------------------------------------------------------------- | ------------------------------------------------------- |
| Portal and API host TLS                              | By the OpenShift router (Route, `edge` termination) or the ingress controller (`tls[].secretName`) | Replace the certificate there; the pods are unaffected. |
| Temporal client certificate and CA (`temporal.tls`)  | Once, at startup                                                                                   | Restart the backend.                                    |
| IPPC hub client certificate (`nppo.crt`, `nppo.key`) | On every TLS handshake                                                                             | Replace the mounted files; no restart.                  |
| GovPay+ private key                                  | At startup                                                                                         | Restart, after GovPay+ has the new public key.          |
| ThunderID's token-signing keys                       | Through its JWKS, cached five minutes                                                              | Nothing to do in TNSW.                                  |

### Image CVEs

Trivy scans the three images on pull requests that change them, at release (a fixable CRITICAL finding stops the version tag), and every Monday at 03:00 UTC against the published `latest` images, with findings in the repository's code scanning alerts ([`image-scan.yml`](../../.github/workflows/image-scan.yml)). The weekly scan covers `latest` only: a deployment that runs an older line scans its own images. The fix is a release with rebuilt images, a patch for the line the deployment runs; details are in [Dependencies](dependencies.md) and [Build and release](build-release.md).

### Reporting vulnerabilities

[`SECURITY.md`](../../SECURITY.md) asks for private reports through GitHub's private vulnerability reporting ("Report a vulnerability" on the repository's Security tab), with a first response within 48 hours and a status update within 7 days. Fixes land on `main` and ship in the next release, listed under Security in the CHANGELOG. Its supported-versions text speaks of 0.x releases, while CONTRIBUTING.md's patch rules cover the 1.x line the deployment runs; the two should agree.

## Troubleshooting

Gathered from the code, the guides and the release notes. Set `server.logLevel: debug` briefly where a row says so.

### A backend does not start or is not ready

| Symptom                                                                                                                                         | Cause                                                                                                                                                                                                           | Fix                                                                                                                    |
| ----------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| `failed to load configuration: …`                                                                                                               | A required setting is missing, `mode` is unknown, an `{{env:NAME}}` has no variable, or an insecure-TLS flag is set without `APP_ENV=development`                                                               | The message says what is wrong. For a placeholder, add the Secret key and the `backend.env` entry.                     |
| `failed to load configuration: invalid external integration configuration: slpa webhook: …signing secret is required (set SLPA_WEBHOOK_SECRET)` | TNSW mode with an empty `integrations.slpaWebhookSecret`. If the `{{env:SLPA_WEBHOOK_SECRET}}` variable is unset, the load fails earlier, at placeholder resolution, also under `failed to load configuration`. | Add `slpa-webhook-secret` to the Secret and `SLPA_WEBHOOK_SECRET` to `backend.env`.                                    |
| `failed to connect to database`, or `/health` 503 with `"database"`                                                                             | PostgreSQL unreachable, wrong credentials or `sslMode`, database missing                                                                                                                                        | Check `db` and the database itself.                                                                                    |
| `failed to load artifact manifests`                                                                                                             | Loader settings or credentials; GitHub's rate limit on unauthenticated calls; no `manifest_v1.json` or `manifest.json`; `artifacts.manifestVersion` above the highest published                                 | Fix the loader. For GitHub set a `token` or `useRawHost`, or move to the `s3` loader.                                  |
| `… lists workflow "<id>", which manifest version N does not hold`, or `… reads role "<role>" … not in the catalog's roles`                      | `flows.users` or `flows.clients` names a workflow the current manifest lacks, or a client flow's task reads a role `catalog.roles` does not map                                                                 | Deploy the artifacts or fix the list; add a new role to the IdP and `catalog.roles` before the artifacts that name it. |
| `failed to create temporal client`, `failed to start micro workflow worker`                                                                     | Temporal unreachable or a TLS mismatch; the namespace does not exist                                                                                                                                            | Create the namespace; check `temporal.tls`.                                                                            |
| Helm: `no image tag: this chart was not packaged by a release`                                                                                  | Installing a chart from a checkout                                                                                                                                                                              | Install the released chart, or set both image tags.                                                                    |
| Upgrade stops at the hook                                                                                                                       | The migration Job failed                                                                                                                                                                                        | `kubectl -n tnsw logs job/tnsw-api-migrate`, fix, upgrade again. The old pods were not touched.                        |

### Sign-in, scopes and calls between instances

| Symptom                                                                                           | Cause                                                                                                                                                                      | Fix                                                                                                                                           |
| ------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| A screen shows **Access Restricted**, or buttons and menu entries are missing, with no error      | The token lacks the scope the screen needs: `IDP_SCOPES` does not request it, no role grants it, or the IdP does not define it, in which case it is dropped from the token | Decode the token's `scope` and compare it with the scope catalogue in [API](api.md); fix the role grants or `IDP_SCOPES`, then sign in again. |
| `invalid_target` at sign-in, or a token with no API scopes                                        | `IDP_EXTRA_QUERY_PARAMS` lacks `resource=` the API identifier                                                                                                              | Set it to the value of `authn.audience`.                                                                                                      |
| Every call gets 401 `invalid authentication token` while `/health` is 200                         | The token's audience is not `authn.audience`, its issuer is not `authn.issuer`, or the JWKS cannot be fetched                                                              | At `debug`, `failed to extract principal from token` gives the reason.                                                                        |
| The user menu lists no roles                                                                      | `IDP_ROLE_LABELS` has no entry for the user's roles                                                                                                                        | Add entries keyed by the role names in the token.                                                                                             |
| Officers sign in, but their calls get 403                                                         | A `catalog.roles` value differs from the IdP role name                                                                                                                     | Make them equal.                                                                                                                              |
| Officers see no cases; opening a task answers 404 `task not found`, and acting on one answers 403 | `flows.clients.ouHandle` is not the agency OU's handle                                                                                                                     | Fix it; cases already started hold the old handle in `case_parties`.                                                                          |
| TNSW's review step or an agency's decision parks with 401, 403 or 404                             | Audience or secret; scopes or the receiver's `catalog.clients` (an agency maps TNSW's client as `tnsw`); `flows.clients`                                                   | See [parked workflows](#parked-workflows-and-the-admin-debugger).                                                                             |
| The browser reports a CORS error                                                                  | The origin is missing from `cors.allowedOrigins`, or from ThunderID's CORS config for sign-in                                                                              | At `debug`, `CORS request from disallowed origin blocked` confirms the first.                                                                 |

### Workflows, files and webhooks

| Symptom                                                                                                                                                                                          | Cause                                                                                                                                                                                                                                                                                                                                                                                                     | Fix                                                                                                                                                                                    |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A task is on hold; `… parked for admin intervention` in the log                                                                                                                                  | A step failed for a day of retries, or at once on a permanent error                                                                                                                                                                                                                                                                                                                                       | See [parked workflows](#parked-workflows-and-the-admin-debugger).                                                                                                                      |
| A step waits for Customs that never answers                                                                                                                                                      | An early callback was lost on a restart or given up after 24 hours, or never sent                                                                                                                                                                                                                                                                                                                         | Ask Customs to resend, or force-park and resolve ([Integrations](integrations.md)).                                                                                                    |
| New flows still use the old forms after an artifacts deploy                                                                                                                                      | Manifests are read at startup                                                                                                                                                                                                                                                                                                                                                                             | Restart the backends; `artifact manifests loaded` shows the current version.                                                                                                           |
| Static-data fields error after an upgrade                                                                                                                                                        | A portal tab opened before the upgrade                                                                                                                                                                                                                                                                                                                                                                    | Reload the page.                                                                                                                                                                       |
| A submit is refused and a search field shows **Choose one of the options in the list.**, **Choose only options in the list.** (a multi-select) or **This value couldn't be checked. Try again.** | Before any action but a draft save or a `secondary_action`, the portal looks up each static-data value. This one is not in the list as the task's manifest version holds it, or not under the value of the field it depends on, such as a code from an XML import or a draft; a `{value, label}` field's label differs from the name its `displayTemplate` gives the row; or the list could not be loaded | Pick the value from the list. Each refused click looks a failed value up again; if it keeps failing, check `GET /api/v1/static-data/{id}` for that manifest version ([Data](data.md)). |
| A download answers 403 `this is not a file reference issued to you`                                                                                                                              | The token was sealed with a key that `storage.tokenKeyset` lacks, or issued to another caller, such as an agency whose `catalog.clients` key differs from its service ID                                                                                                                                                                                                                                  | Put the old key back; fix the mapping.                                                                                                                                                 |
| A download answers 410 `this file reference has expired; reload to get a new one`                                                                                                                | Read tokens last `storage.tokenTTLSeconds`                                                                                                                                                                                                                                                                                                                                                                | Reload the page.                                                                                                                                                                       |
| An upload is refused with 415 or 400                                                                                                                                                             | The type is not in `allowedUploadTypes` (415); the name's extension is not one `uploadTypeExtensions` lists for the type (400); or the file is larger than `storage.maxUploadBytes` (400 `file size exceeds … limit`)                                                                                                                                                                                     | Add the type and its extensions, raise the limit, or upload another file.                                                                                                              |
| An upload fails in the browser before TNSW sees it                                                                                                                                               | The bucket's endpoint is unreachable from browsers, or its CORS lacks the portal origin                                                                                                                                                                                                                                                                                                                   | Open the network path and the bucket's CORS.                                                                                                                                           |
| Every GovPay+ call answers 500                                                                                                                                                                   | The GovPay+ private key is not mounted                                                                                                                                                                                                                                                                                                                                                                    | Mount `govpay-go-private-key` at `/certs/govpay`.                                                                                                                                      |
| SLPA webhooks get 401; `webhook auth failed` with `partner=slpa`                                                                                                                                 | The HMAC secret differs from SLPA's                                                                                                                                                                                                                                                                                                                                                                       | Agree one value and switch together.                                                                                                                                                   |
| SLC Edge or GovPay+ webhooks are refused                                                                                                                                                         | The token's audience or scope (`slce-webhooks:write`, `payment-webhooks:process`, `payment-webhooks:validate`), or GovPay+'s client is not `webhook_client_id`                                                                                                                                                                                                                                            | Check the clients in ThunderID and the payment config.                                                                                                                                 |
| 413 `request body too large` on a submit                                                                                                                                                         | `server.maxRequestBytes` is below the form's size                                                                                                                                                                                                                                                                                                                                                         | Raise it, after the check in [request limits](#request-limits-memory-and-replicas).                                                                                                    |
| Backend pods are OOM-killed                                                                                                                                                                      | The limit is too low for the submissions, or `GOMEMLIMIT` is missing                                                                                                                                                                                                                                                                                                                                      | Raise the limit, set `GOMEMLIMIT`, consider a lower `maxRequestBytes`.                                                                                                                 |
| The portal shows old branding, or a changed Secret is ignored                                                                                                                                    | Not rolled                                                                                                                                                                                                                                                                                                                                                                                                | `kubectl rollout restart` the Deployment.                                                                                                                                              |

## Known issues in 1.3.1

The [v1.3.1 release](https://github.com/OpenNSW/nsw-srilanka/releases/tag/v1.3.1) lists these, the same list as 1.3.0, and they hold on `main`.

| Issue                                                                                                                                                 | Impact                                                                                            | Workaround                                                                                                                                                          |
| ----------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| SLC Edge callbacks held for retry are lost on a restart, and dropped after 24 hours.                                                                  | A Customs event that arrived before its step was ready never applies, and the step keeps waiting. | Before a planned restart, check for held callbacks not yet applied; recover a waiting step as [Integrations](integrations.md) describes. Tracked in issue #1335.    |
| With the `github` artifact loader, GitHub is a run-time dependency: definitions are fetched each time they are used.                                  | A GitHub outage or rate limit breaks startup and any step or form that loads a definition.        | Use the `s3` loader with a release store, whose files are cached; at least set a `token` or `useRawHost`.                                                           |
| Audit records are log lines sent over OTLP, with no store and no delivery guarantee. Without `otel.endpoint` they are lost. Payments are not audited. | No audit trail without export; gaps when the collector is down.                                   | Set `otel.endpoint` to a backend that stores logs, with retention set there; on `main`, `otel.logs.endpoint` exports logs alone. Tracked in issues #1380 and #1308. |
| The API connects to Temporal with a client certificate only, not an API key.                                                                          | A Temporal service that accepts only API keys cannot be used.                                     | Use plaintext, TLS or mutual TLS (`temporal.tls`).                                                                                                                  |
| `/health` doesn't check Temporal.                                                                                                                     | Pods stay ready while starting flows and completing steps fail.                                   | Monitor Temporal itself, for example with `temporal operator cluster health`, and alert on API 5xx.                                                                 |
| The Helm chart has no persistent volume, so use S3 for storage.                                                                                       | `storage.type: local` keeps files in the pod's filesystem, unshared and lost on restart.          | `storage.type: s3`, as values-example sets.                                                                                                                         |
| The IdP is set up by hand from `idp/bootstrap/`.                                                                                                      | Each IdP drifts from the repository, and changes are manual.                                      | Apply resources through ThunderID's import API as [ThunderID](thunderid.md) describes. Tracked in issue #679.                                                       |
| Forms and workflows are in English only. The portal's own text is also in Sinhala and Tamil.                                                          | Form labels and messages are English for every user.                                              | None in TNSW; the text lives in the artifacts.                                                                                                                      |
| Admins can't list consignments or cases. They search by ID at `/admin`.                                                                               | An admin needs the ID first.                                                                      | Take `case_id` from the park log line or the audit records. Tracked in issue #1336.                                                                                 |
| Cancelling a CDN in TNSW doesn't cancel it in ASYCUDA World.                                                                                          | The note stays registered in ASYCUDA World: TNSW has no call to cancel it there.                  | None in TNSW; the note has to be handled in ASYCUDA World.                                                                                                          |
