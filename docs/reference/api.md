# TNSW API

The TNSW API: scope-gated routes in hand-kept OpenAPI specs. This page is the reference for TNSW's own HTTP API: the ten OpenAPI specs in `api/`, the conventions the routes share, how tokens are checked, all 34 routes the backend can serve in its two modes, and the 16 OAuth2 scopes with every place their names must match. Nothing generates or tests the specs, so the route registrations in `internal/bootstrap` are the source of truth, and the specs stay right only when each change edits them by hand.

## Ten OpenAPI specs describe the routes

One Go binary serves the API in one of two modes, set by `mode` in `config.yaml`: `tnsw` for the trade single window, `agency` for a government agency's own back office ([Architecture](architecture.md) explains the modes). `Build` in `internal/bootstrap/app.go` registers the routes both modes serve, then `mountTNSW` or `mountAgency` adds the mode's own. A route the running mode does not register answers 404.

Every route sits under `/api/v1` except the health check (`/health`) and the Customs and port webhooks (`/webhooks/slce`, `/webhooks/slpa`). The path prefix is the only versioning: there is no version header, and each spec's `info.version` (1.0.0, or 1.3.0 for the SLCE spec) does not follow TNSW's release number. All ten specs are OpenAPI 3.0.3. The tasks, admin, cases, profile, static data, storage and payment specs describe routes whose handlers live in OpenNSW core modules, yet the specs live in this repository: a core upgrade that changes one of those routes needs a spec edit here.

| Spec                                                                 | Covers                                                                   | Handler code                                                                        | Served in                               |
| -------------------------------------------------------------------- | ------------------------------------------------------------------------ | ----------------------------------------------------------------------------------- | --------------------------------------- |
| [`consignment.openapi.yaml`](../../api/consignment.openapi.yaml)     | Create, list and read the caller's own consignments; start a flow on one | `internal/consignment`, reading cases through `core/platform/cases`                 | TNSW                                    |
| [`cases.openapi.yaml`](../../api/cases.openapi.yaml)                 | List and read the cases the caller's agency OU owns                      | `core/platform/cases`                                                               | Agency                                  |
| [`tasks.openapi.yaml`](../../api/tasks.openapi.yaml)                 | A task's view, step submissions, drafts, reviewer callbacks, claims      | `core/platform/tasks`                                                               | Both                                    |
| [`admin.openapi.yaml`](../../api/admin.openapi.yaml)                 | Admin views of any consignment, case or workflow; resolve and force-park | `internal/consignment` (consignment view), `core/platform/workflowadmin` (the rest) | Both; the consignment view in TNSW only |
| [`profile.openapi.yaml`](../../api/profile.openapi.yaml)             | The caller's own profile; the company directory                          | `core/platform/profile`, `core/platform/profile/company`                            | Profile both; companies TNSW only       |
| [`staticdata.openapi.yaml`](../../api/staticdata.openapi.yaml)       | Static reference data, raw or searched                                   | `core/staticdata`                                                                   | Both                                    |
| [`storage.openapi.yaml`](../../api/storage.openapi.yaml)             | Upload reservations, machine uploads, download URLs                      | `core/platform/storage`                                                             | Both; machine uploads in TNSW only      |
| [`payment.openapi.yaml`](../../api/payment.openapi.yaml)             | GovPay+ presentment and payment-update callbacks                         | `core/payment` with `external-integration/payment/govpay`                           | TNSW                                    |
| [`webhooks.slce.openapi.yaml`](../../api/webhooks.slce.openapi.yaml) | ASYCUDA World events delivered by SLC Edge                               | `external-integration/customs/asycuda`                                              | TNSW                                    |
| [`webhooks.slpa.openapi.yaml`](../../api/webhooks.slpa.openapi.yaml) | Service-order and invoice events from SLPA's Cargo Management System     | `external-integration/slpa/webhook`                                                 | TNSW                                    |

No spec covers `GET /health`, the agency client-flow start route or the local storage content routes; this page and the code are their only description. Route registration: [`internal/bootstrap/app.go`](../../internal/bootstrap/app.go), [`internal/bootstrap/tnsw.go`](../../internal/bootstrap/tnsw.go), [`internal/bootstrap/agency.go`](../../internal/bootstrap/agency.go).

## Conventions the routes share

### Content types and field names

- Requests and responses are JSON. The exceptions are the file bytes of the local storage content routes, the plain-text errors of the payment callbacks, and Go's own plain-text 404 and 405 for a path or method no route matches (a 405 carries an `Allow` header).
- The JSON handlers do not check the request's `Content-Type`; send `application/json` anyway.
- Field names differ by area, and callers depend on them as they are. Consignment, profile, company and case shapes use `camelCase` (`startableFlows`, `workflowNodes`), apart from the `depends_on` on their workflow nodes; the task view, storage and the admin engine views use `snake_case` (`step_id`, `upload_url`, `global_variables`); the payment callbacks take GovPay+'s own fields.
- Times are date-time strings, except `expires_at` on a download, which is Unix seconds. Consignment IDs are UUIDs; other IDs are opaque strings.

### Request body limits

Each route caps the request body it reads. `server.maxRequestBytes` is required and must be above zero; the examples set 1048576 (1 MiB), and the server logs a warning at startup when it is larger, because a task submission is held in memory at several times its size. File contents are not counted here: callers send them to the presigned `upload_url`, and the upload reservation refuses a `size` over `storage.maxUploadBytes` (see [Configuration](configuration.md)).

| Routes                            | Limit                                  | Over the limit                                         | Unknown fields, data after the JSON value          |
| --------------------------------- | -------------------------------------- | ------------------------------------------------------ | -------------------------------------------------- |
| Task submit, draft, callback      | `server.maxRequestBytes`               | 413 `request body too large`                           | Unknown fields ignored; trailing data 400          |
| Admin resolve and force-park      | `server.maxRequestBytes`               | 413                                                    | Both 400; an unknown field is named in the message |
| Agency client-flow start          | `server.maxRequestBytes`               | 413                                                    | Both ignored                                       |
| Start a consignment flow          | 1 KiB                                  | 413                                                    | Both 400 `invalid request body`                    |
| Storage upload and machine upload | 1 MiB                                  | 400 `invalid request body`                             | Both ignored                                       |
| Payment callbacks                 | 1 MiB                                  | 400, plain text `request body too large or unreadable` | Parsed by the gateway                              |
| SLCE and SLPA webhooks            | 1 MiB                                  | 400 `invalid request payload`                          | Parsed per event                                   |
| Local storage content upload      | The `maxSizeBytes` signed into the URL | 413                                                    | Raw bytes                                          |

[`core/httputil/request.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/httputil/request.go) [`cmd/server/config/config.go`](../../cmd/server/config/config.go)

### Pagination

`GET /api/v1/consignments`, `GET /api/v1/companies`, `GET /api/v1/cases` and a static data search take `offset` (default 0, at least 0) and `limit` (default 50, at least 1). A `limit` above 100 is cut to 100, not refused; a value that is not a whole number in range is 400 `invalid pagination parameters`. They answer with one envelope, where `offset` and `limit` are the values applied:

```json
{"items": [], "total": 0, "offset": 0, "limit": 50}
```

Consignments and agency cases come newest first. There are no cursors; a client pages until `offset + items.length` reaches `total`, as the portal's CHA picker does. [`core/pagination/pagination.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/pagination/pagination.go)

### CORS

The `cors` section (core/cors) applies only to browser calls, which carry an `Origin` header. `allowedOrigins`, `allowedMethods` and `allowedHeaders` are all required, origins match exactly, and `*` is refused together with `allowCredentials: true`. A preflight from an allowed origin gets 204 with the configured methods, headers and `maxAge`; one from any other origin gets 204 with no CORS headers, so the browser refuses the call. The examples allow `GET, POST, PUT, DELETE, OPTIONS` and the headers `Content-Type, Authorization`. [`core/cors/cors.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/cors/cors.go)

## Errors come in three shapes

The specs say every error uses one envelope, but the body depends on which layer refused the request:

| Layer                                                        | Statuses                | Body                                                                                                                                                                                                                                                                                                  |
| ------------------------------------------------------------ | ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Route handlers (core/httputil)                               | 4xx, 5xx                | `{"error": "<message>", "correlationId": "<trace id>"}`. A 500 says `An error occurred while processing your request`; the cause is only in the server log, under the same trace ID.                                                                                                                  |
| Authentication and scope middleware (core/authn, core/authz) | 401, 403                | `{"error": "unauthorized", "message": "authentication required"}` without an `Authorization` header; `{"error": "unauthorized", "message": "invalid authentication token"}` for any token problem; `{"error": "forbidden", "message": "insufficient scope"}` for a missing scope. No `correlationId`. |
| Payment callbacks (core/payment)                             | 400, 401, 404, 422, 500 | Plain text: `unauthorized`, `unknown payment reference`, `unsupported payment status`, `payment amount mismatch`, `request body too large or unreadable`, `internal server error`. The gateway's own answers, including validation refusals, are JSON (see [Integrations](integrations.md)).          |

The outermost middleware (core/telemetry) gives every request but a health check an OpenTelemetry span, whether or not export is on, and returns the span's trace ID, 32 hex characters, in an `X-Trace-ID` response header. Each request starts a new trace: an incoming `traceparent` is only linked, and an `X-Trace-ID` the caller sends is ignored. The same value is the `correlationId` in handler errors and the `trace_id` on the request's log lines, so it is the thing to ask a caller for when they report a failure. [`core/telemetry/telemetry.go`](https://github.com/OpenNSW/core/blob/9f4422ece4124627b00be61719add6abb98f5419/telemetry/telemetry.go) [`internal/bootstrap/logging.go`](../../internal/bootstrap/logging.go) [`core/httputil/response.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/httputil/response.go) [`core/authz/authorizer.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/authz/authorizer.go)

A 404 often means "not yours". A consignment, task, agency case or agency client flow the caller may not see answers 404 with the not-found message, never 403, so the answer reveals nothing about which IDs exist. The consignment and task read routes record such a denial in the audit log.

## Retries, idempotency and stale requests

- **Creating a consignment and starting a consignment flow are not idempotent.** Each `POST /api/v1/consignments` creates another consignment, and each `POST /api/v1/consignments/{id}/flows` starts another flow. Check with a GET before retrying.
- **A submission names its step.** `{stepId}` on a submission or draft must be the task's active `step_id`; otherwise the answer is 409 and nothing changes, so refetch the task. The view's `version` increases each time the task moves on; a draft changes neither the step nor the version.
- **A callback token is the reviewer's idempotency key.** It names one step of one task, is the same on every retry of one dispatch and differs for every step. A callback for a step that has moved on, including a repeat of one already applied, is 409.
- **A claim is a hint, not a lock.** Claiming takes the claim over from any holder, and submitting never checks it. A completed task, or a claim that changed during a takeover, is 409.
- **An admin resolve names one parking.** Once a node is resolved and parks again under a new step, a resolve for the old `{stepId}` is 409. A 204 means the resolution was handed to the workflow, not that it took effect; two admins resolving the same node at once can both get 204, and only the first takes effect. A force-park that failed part way can be sent again.
- **An agency client flow is keyed by `flowId`.** Repeating a start with the same `flowId` returns the recorded flow without starting a second one (a flow left `STARTING` by a failed start is started again); the same `flowId` with a different case or workflow is 409.
- The webhooks have their own delivery contracts: TNSW holds an SLC Edge callback that arrives early and applies it itself (202), asks the SLPA CMS to retry with 404 and 409, and answers GovPay+ with 400, 404 or 422 when a retry cannot help. Details are in [Integrations](integrations.md).

## Tokens are ThunderID JWTs bound to the API's audience

Every route except `/health`, the SLPA webhook and the local storage content routes needs `Authorization: Bearer <access token>`. The backend validates each token itself and calls ThunderID only to fetch its signing keys (core/authn, wrapped by core/platform/authn):

1. Read the header. The scheme must be `Bearer` (case-insensitive). Without the header the answer is 401 `authentication required`.
2. Check the signature: RS256, RS384 or RS512, with the key named by the token's `kid`, from the JWKS at `authn.jwksURL`. The key set is cached for five minutes and fetched again at once when a token names an unknown `kid`, so a key rotation needs no restart.
3. Check the claims: `iss` must equal `authn.issuer`, `aud` must include `authn.audience`, `exp` must be present and unexpired (time claims get 30 seconds' leeway), and `client_id` must be present.
4. Take the kind of caller from `grant_type`: `authorization_code` is a user, `client_credentials` is a machine client, and any other value is refused.
5. Read the identity. A user token needs `sub` and non-empty `email`, `ouId` and `ouHandle`; `phone_number` is read when present. Both kinds read `roles` (absent, or an array of strings; any other shape is refused) and `scope` (a space-separated string; an array of strings is accepted too). Claims listed in `authn.extraUserClaims` or `authn.extraClientClaims` are read too, and a token missing a `required` one is refused.
6. For a user, find the `user_records` row for `sub`, creating it from this token's email, phone, OU ID and OU handle on first sight, and use its ID as the user ID. A failure here is logged, and the request goes on without a user ID.

Any other failure in steps 1 to 5 is 401 `invalid authentication token`, and the reason is logged only at debug level: set `server.logLevel` to `debug` to see it. TNSW does not check which application a user token was issued to: the issuer, audience and scopes decide. `authn.insecureSkipTLSVerify` turns off TLS verification of the JWKS fetch, and the server refuses to start with it unless `APP_ENV=development`. [`core/authn/token_parser.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/authn/token_parser.go) [`core/authn/middleware.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/authn/middleware.go) [`core/platform/authn/principal.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/authn/principal.go)

ThunderID binds an access token to one resource server, named by the RFC 8707 `resource` parameter of the token request, and writes that server's `identifier` into `aud`. `authn.audience` must equal the identifier of the NSW API resource server in `idp/bootstrap/10-nsw-platform.yaml` (`https://api.nsw-srilanka.local` in the examples), and every caller must ask for it: the trader portal with `IDP_EXTRA_QUERY_PARAMS` (`resource=` the identifier), an agency backend with `endpointParams.resource` in its `tnsw` entry under `services`, and SLC Edge and GovPay+ in their own token requests. The bootstrap sets no default resource server, so a token request that asks for an API scope without `resource` is refused with `invalid_target` ([`idp/README.md`](../../idp/README.md)). Each agency backend has its own resource server and audience, so a token for one API is refused by the other. Setting up resource servers, roles and clients: [ThunderID](thunderid.md).

The figure follows a trader from sign-in to one API call.

```mermaid
sequenceDiagram
    accTitle: Trader sign-in and one API call
    accDescr: The portal signs the user in at ThunderID with the NSW API as resource, then calls TNSW with the access token, which TNSW checks against ThunderID signing keys before it serves the call.
    autonumber
    participant P as Trader portal
    participant I as ThunderID
    participant T as TNSW API
    participant DB as PostgreSQL
    P->>I: GET /oauth2/authorize, resource
    I-->>P: sign-in, then code
    P->>I: POST /oauth2/token
    I-->>P: access token (aud, scope)
    P->>T: GET /api/v1/... Bearer
    T->>I: GET /oauth2/jwks (5 min cache)
    I-->>T: signing keys
    T->>T: check signature, iss, aud, exp
    T->>DB: find or create user_records
    T->>T: check scope, run handler
    T-->>P: JSON, X-Trace-ID header
```

_A trader signs in and makes one API call; time runs down. TNSW fetches the ThunderID signing keys only when its five-minute cache is stale or a token names an unknown key, and calls nothing else at ThunderID._

The claims TNSW reads from a trader's access token look like this (values are placeholders):

```json
{
  "iss": "<authn.issuer>",
  "aud": "<NSW API identifier>",
  "exp": 1791460800,
  "sub": "<ThunderID user id>",
  "client_id": "TRADER_PORTAL_APP",
  "grant_type": "authorization_code",
  "scope": "openid profile email group role ou consignment:read consignment:write consignment:flow:write task:read task:write company:read storage:read storage:write profile:read",
  "roles": ["Trader"],
  "email": "<email>",
  "ouId": "<company OU id>",
  "ouHandle": "<company OU handle>"
}
```

A machine client gets its token with the client-credentials grant and HTTP Basic client authentication, which is how the bootstrap registers the M2M applications (`tokenEndpointAuthMethod: client_secret_basic`). An agency calling back on TNSW looks like this:

```http
POST /oauth2/token HTTP/1.1
Host: <idp-host>
Authorization: Basic <base64 of CDA_TO_NSW:client-secret>
Content-Type: application/x-www-form-urlencoded

grant_type=client_credentials&scope=task%3Awrite&resource=<NSW API identifier, URL-encoded>

POST /api/v1/callbacks/<callbackToken> HTTP/1.1
Host: <tnsw-api-host>
Authorization: Bearer <access token>
Content-Type: application/json

{"command": "<command the step declares>", "payload": {}}
```

## Authorization: the scope first, then the handler's own checks

A valid token is not enough. The figure shows the layers that can refuse a request, from the outermost middleware to the handler; the list below explains the checks after the token. The system log middleware (`core/platform/systemlog`), between telemetry and CORS, logs every request and refuses none.

```mermaid
flowchart TD
    accTitle: Request layers and their refusals
    accDescr: Every request passes the telemetry middleware, CORS and route matching; protected routes then check the token, one scope, and the handler and step rules, each able to refuse.
    tel["Telemetry (core/telemetry)"] --> cors["CORS (core/cors)"]
    cors --> route["Route match (ServeMux)"]
    route --> open["No token checked<br/>/health, /webhooks/slpa<br/>storage content routes"]
    route --> auth["withAuth: JWT (core/authn)"]
    auth --> scope["withScope (core/authz)"]
    scope --> gate["Task authz gate<br/>(task routes: caller and case roles)"]
    gate --> checks["Handler checks"]
    checks --> step["Step authz rule"]
    step --> runs["Handler runs"]
    cors -->|OPTIONS| pre["preflight: 204"]
    route -->|no match| noroute["no route: 404 or 405"]
    auth -->|token fails| e401["401 unauthorized"]
    scope -->|scope missing| e403["403 insufficient scope"]
    checks -->|refused| hrej["401, 403 or 404"]
    step -->|not allowed| srej["403, or 409 stale step"]
    pre ~~~ noroute ~~~ e401 ~~~ e403 ~~~ hrej ~~~ srej
```

_The layers a request passes, top to bottom, and the answer each one gives when it refuses. Only the routes on the left skip the token and scope checks; the task authz gate runs on the task routes only._

In order, after the token:

1. **Scope.** Every authenticated route requires exactly one scope (core/authz `RequireScope`); without it the answer is 403 `insufficient scope`. The [scope catalogue](#scope-catalogue) lists them.
2. **Kind of caller.** Some handlers take only users or only machine clients (table below).
3. **Role and OU.** The consignment routes map the token's `roles` to the logical roles `trader` and `cha` through `catalog.roles` (`trader: Trader`, `cha: CHA` in the examples; TNSW will not start without both). The list, detail and flow-start routes read consignments through core/platform/cases as the token's `ouHandle` in each of those roles the caller holds: a consignment is theirs when `case_parties` records that OU in one of them. They do not look up the caller's company, so a caller whose OU is a party to no consignment gets an empty list, and 404 for any ID. Creating a consignment looks the trader's company up through the OU handle on the user's record (`company_records.ou_handle`) and fails with 500 without one.
4. **Case ownership.** On the task routes, the task authz gate (core/platform/tasks/authzgate) works out which roles the caller's OU holds on the task's case, from `case_parties`. In TNSW the trader company's OU holds `trader` from the consignment's creation, and the CHA company's OU holds `cha` once the trader picks it; in an agency, the agency's own OU (`flows.clients.ouHandle`) holds the roles each flow's task reads. A caller may read a task when the task template's `read.roles` names a role they hold both in their token and on the case; a template without `read.roles` admits any catalog role held both ways.
5. **Step rule.** Whether a caller may submit, draft or call back on a step is decided by the active step template's `authz` extension, a map of state to command to logical principals: catalog role names for users, `catalog.clients` names for machine clients (`npqs: NPQS_TO_NSW`, for example), and `system` for TNSW's own payment and webhook handlers. A step without the extension is closed to everyone (403). Writing rules: [One Trade Artifacts](artifacts.md).

| Caller                                           | Refused by                                                             | Answer                           |
| ------------------------------------------------ | ---------------------------------------------------------------------- | -------------------------------- |
| Machine client                                   | Consignment routes, the admin consignment view, `GET /api/v1/users/me` | 401 `unauthorized`               |
| Machine client                                   | `GET /api/v1/tasks/{id}` (a client owns no case)                       | 404 `task not found`             |
| Machine client                                   | Claim and release                                                      | 403 `only users can claim tasks` |
| Machine client, or a user without a catalog role | Agency case list and detail                                            | 403 `catalog role required`      |
| User, or a client the agency does not list       | Agency client-flow start                                               | 404 `flow not found`             |
| User, or any client but `webhook_client_id`      | GovPay+ callbacks                                                      | 401 `unauthorized` (plain text)  |

[`core/platform/tasks/authzgate/middleware.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/authzgate/middleware.go) [`internal/consignment/router.go`](../../internal/consignment/router.go) [`core/platform/tasks/extensions/authz/README.md`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/extensions/authz/README.md)

## Who calls which routes

Four kinds of caller reach the API: people through a portal, with user tokens; other systems with client tokens; the SLPA CMS with a signed body; and probes with nothing. The tables after the figure list every route by area.

```mermaid
flowchart LR
    accTitle: Who calls which routes
    accDescr: Portal users call TNSW with user tokens, agencies, SLC Edge and GovPay+ with client tokens, SLPA with an HMAC signature, and an agency API takes officers and TNSW.
    subgraph agapi["Agency API (mode: agency)"]
        direction LR
        officers["Officers and admins"] -->|user token| offroutes["/api/v1/cases, /tasks, /storage,<br/>/admin/*, /users/me, /static-data"]
        tnsw["TNSW<br/>NSW_TO_#lt;AGENCY#gt;"] -->|client token| tnswroutes["/api/v1/internal/cases/{caseId}/flows,<br/>/api/v1/callbacks/{token}"]
    end
    subgraph none["TNSW API, no token"]
        direction LR
        slpa["SLPA CMS<br/>X-NSW-Signature header"] -->|HMAC signature| slparoutes["/webhooks/slpa"]
        probes["Probes and healthchecks"] -->|none| health["/health"]
    end
    subgraph client["TNSW API, client tokens"]
        direction LR
        agency["Agency backends<br/>#lt;AGENCY#gt;_TO_NSW"] -->|client token| agroutes["/api/v1/callbacks/{token}, /storage,<br/>/internal/storage"]
        slce["SLC Edge<br/>SLCE_TO_NSW"] -->|client token| slceroutes["/webhooks/slce"]
        govpay["GovPay+<br/>GOVPAY_TO_NSW"] -->|client token| gproutes["/api/v1/payments/govpay/validate,<br/>/api/v1/payments/govpay/webhook"]
    end
    subgraph user["TNSW API, user tokens (trader portal)"]
        direction LR
        traders["Traders and CHAs"] -->|user token| trroutes["/api/v1/consignments, /tasks, /storage,<br/>/companies, /users/me, /static-data"]
        admins["NSW Admins"] -->|user token| adroutes["/api/v1/admin/*, /users/me"]
    end
```

_Who calls which routes, and with what credential. The first three groups are the TNSW API, grouped by credential; the last is an agency API, the same binary run with `mode: agency`._

## Consignment routes (TNSW only)

Spec `consignment.openapi.yaml`; handler `internal/consignment/router.go`. Users only. A consignment is a case: every route here reads it through core/platform/cases, so `flow` is the case's `type`, `createdAt` and `updatedAt` are the case's, and each of `workflowNodes` is core's `cases.WorkflowNode`, whose `depends_on` is always empty. The admin consignment view builds its `workflowNodes` from the same type, so a core upgrade that changes `cases.WorkflowNode` needs an edit to the consignment and admin specs too. The portal shows a consignment's tasks from `workflowNodes` and opens each with the task routes.

| Method | Path                              | Scope                    | Typical caller               | Purpose                                                                                                                                                                                                                                                                                                                                                           |
| ------ | --------------------------------- | ------------------------ | ---------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/consignments`            | `consignment:write`      | Trader portal, trader        | Creates an export consignment for the caller's company, a case of type `EXPORT` with the company's OU as its `trader` party, and starts its `trade-export` workflow. Also needs the token role `catalog.roles.trader` names (403 without it). Reads no body. 201 with the consignment detail.                                                                     |
| GET    | `/api/v1/consignments`            | `consignment:read`       | Trader portal, trader or CHA | Pages the consignments the caller's OU is a party to: those it is the trader on for a caller with the trader role, those it is the CHA on for the `cha` role, both for both (403 with neither). Filters: `state` (`IN_PROGRESS`, `FINISHED`), `flow` (`IMPORT`, `EXPORT`, matched against the case's `type`), `q` (case-insensitive substring of the ID or name). |
| GET    | `/api/v1/consignments/{id}`       | `consignment:read`       | Trader portal                | One consignment: its tasks, other than system tasks, whose read roles include a role the caller holds on it (`workflowNodes`) and the flows the caller may start (`startableFlows`, empty without `consignment:flow:write`). 404 when the caller's OU does not own it in a role the caller holds.                                                                 |
| POST   | `/api/v1/consignments/{id}/flows` | `consignment:flow:write` | Trader portal, trader or CHA | Starts one of the consignment's `startableFlows` (configured in `flows.users`). The body is `{"templateId": "..."}` and nothing else. 201 with the flow. A finished consignment goes back to `IN_PROGRESS`.                                                                                                                                                       |

[`internal/consignment/router.go`](../../internal/consignment/router.go)

## Task routes (both modes)

Spec `tasks.openapi.yaml`; handler `core/platform/tasks`. Each route passes through the task authz gate after the scope check. A submission, draft or callback is checked for the task, its active step and the caller's right to act before the body is read, so a request refused for one of these (401, 403, 404, 409) is answered without reading it.

| Method | Path                                      | Scope        | Typical caller                                      | Purpose                                                                                                                                                                                                                                                                                                        |
| ------ | ----------------------------------------- | ------------ | --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/tasks/{id}`                      | `task:read`  | Trader portal; agency portal                        | The task's view: ordered `view` sections, each with its `handles` (the commands it offers), plus `step_id`, `version`, `state`, `title`, `manifest_version` and, where the task can be claimed, `claim`. File fields hold file references issued to the caller. A machine client owns no case, so it gets 404. |
| POST   | `/api/v1/tasks/{id}/steps/{stepId}`       | `task:write` | Portals                                             | Completes the active step with `{"command": "...", "payload": {...}}`. 204; refetch the task for its new state.                                                                                                                                                                                                |
| PUT    | `/api/v1/tasks/{id}/steps/{stepId}/draft` | `task:write` | Portals                                             | Saves `{"payload": {...}}` as a draft of the active step, when its template declares drafts (400 otherwise). Carries no `command`. 204.                                                                                                                                                                        |
| POST   | `/api/v1/callbacks/{token}`               | `task:write` | Agency backend calling TNSW; TNSW calling an agency | Completes the step the opaque callback token names, with the same envelope as a submission. 204; 400 `invalid callback token` for a token TNSW did not issue.                                                                                                                                                  |
| POST   | `/api/v1/tasks/{id}/claim`                | `task:write` | Agency portal, officer                              | Claims the task for the calling user, taking it over from any holder. 204. Users only. 404 unless the task template sets `claimable: true`; the TNSW artifacts set it nowhere, so in TNSW both claim routes answer 404.                                                                                        |
| POST   | `/api/v1/tasks/{id}/release`              | `task:write` | Agency portal, officer                              | Releases the caller's own claim. 204, also when nobody holds it; 403 when another user does.                                                                                                                                                                                                                   |

- `payload` must not set the reserved key `__command`, and a submission needs a non-empty `command`.
- Each field the task's render config declares under `files` must hold a file reference issued to the caller that can be submitted, from an upload or from the task's view. A raw storage key is 400, someone else's reference 403, an expired reference from the view 410.
- On a step whose template lists the `payload_schema` extension, a submission or callback that fails the form's JSON Schema, or any write that changes a value the form marks read-only, is 400 `submission does not match the form`; the failing fields go to the warn log, not into the answer. The schema check covers `x-search` fields, whose value must be one the field's search service offers: for `static-data`, the `const` of a row of the static data `params.id` names, as the task's manifest version lists it; for `cha` (the trade flow's `cha_company_id`), the ID of a company holding the `cha` company role. Drafts and read-only values are not checked against the service. A form whose search field names any other service fails every submission and draft on its step with 500, and a submission whose value the service cannot look up is 500 too.
- A handle in the view may carry `pre_confirm` (`skip`, `title`, `description`) from its render config, which words or skips the portal's confirmation dialog. The tasks spec's `HandleClaim` schema does not list it.

[`core/platform/tasks/http_handler.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/http_handler.go) [`core/platform/tasks/claim_handler.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/claim_handler.go) [`core/platform/payloadschema/README.md`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/payloadschema/README.md) [`internal/trade/cha_search.go`](../../internal/trade/cha_search.go)

## Profile, company and static data routes

Specs `profile.openapi.yaml` and `staticdata.openapi.yaml`.

| Method | Path                            | Scope          | Typical caller            | Purpose                                                                                                                                                                                                                                                                                                                                                                              |
| ------ | ------------------------------- | -------------- | ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| GET    | `/api/v1/users/me`              | `profile:read` | Portals                   | The caller's user record (`id`, `email`, `phoneNumber`, `data`, timestamps) and, when their OU handle matches a company, `company` (`id`, `name`, `roles`). Users only; 404 without a record. Both modes.                                                                                                                                                                            |
| GET    | `/api/v1/companies` (TNSW only) | `company:read` | Trader portal, CHA picker | Pages the company directory. `role` keeps companies that hold that role (the portal sends `cha`); `name` is a case-insensitive substring. Any authenticated caller with the scope.                                                                                                                                                                                                   |
| GET    | `/api/v1/static-data/{id}`      | `task:read`    | Forms in the task view    | The `static_data` artifact `id` as manifest version `manifestVersion` (required) lists it, raw. With `q`, `offset` or `limit` it searches the artifact's rows instead (`searchKeys`, default `title,const`; `parent`) and returns a page. Cached by the browser: `Cache-Control: private, max-age=31536000, immutable`. 404 when that manifest version does not list it. Both modes. |

`GET /api/v1/companies` filters by `role`, and each company in it and in `/api/v1/users/me` carries a `roles` array; v1.3.1 takes `has_cha` and returns a `hasCha` boolean instead.

[`core/platform/profile/handler.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/profile/handler.go) [`core/platform/profile/company/handler.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/profile/company/handler.go) [`core/staticdata/handler.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/staticdata/handler.go)

## Storage routes

Spec `storage.openapi.yaml`; handler `core/platform/storage`. File bytes never pass through the API: an upload reservation returns a presigned `upload_url`, and a download a presigned `download_url`, both on the storage backend. Callers hold **file references**, opaque strings issued to one caller, never storage keys. A user's reference from an upload can only be submitted in a form's file field and never expires; one from a task's view opens the file and expires after `storage.tokenTTLSeconds` (3600 when unset); a machine client's never expires.

| Method | Path                                   | Scope                   | Typical caller                                        | Purpose                                                                                                                                                                                                                                                                                                                                                             |
| ------ | -------------------------------------- | ----------------------- | ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/storage`                      | `storage:write`         | Portals; agency backends forwarding officers' uploads | Reserves an upload: `{"filename", "mime_type", "size"}` returns `key` (a file reference), `name`, `upload_url`, `size`, `mime_type`. The caller then PUTs exactly `size` bytes to `upload_url` with `mime_type` as the `Content-Type`. 415 for a type `storage.allowedUploadTypes` does not list; 400 for an oversized file or an extension the type does not have. |
| POST   | `/api/v1/internal/storage` (TNSW only) | `storage:internalwrite` | Agency backend (`NPQS_TO_NSW`)                        | The same reservation for files a machine client generates itself. Also allows the types `storage.allowedInternalUploadTypes` grants the calling client, and the reference returned opens the file too. Registered only when TNSW keeps its own files (`storage.type` is not `proxy`).                                                                               |
| GET    | `/api/v1/storage/{key}`                | `storage:read`          | Portals; agency backends                              | Turns a file reference issued to the caller into `download_url`, `expires_at`, `extension`, `mime_type` and `disposition` (`inline` or `attachment`, from `storage.inlineTypes`). 403 for someone else's reference, a raw key or a user's upload reference; 410 when expired; 404 when no file exists.                                                              |

The agency configs run with `storage.type: proxy`: the same two routes relay to TNSW's storage as the agency's `<AGENCY>_TO_NSW` client, pass on TNSW's refusals with their status and message, and answer 502 when TNSW fails or refuses the agency's credentials. [`core/platform/storage/routes.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/routes.go) [`core/platform/storage/file_handler.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/storage/file_handler.go)

## Admin routes

Spec `admin.openapi.yaml`. These routes check the admin scopes only, never ownership: an admin can read any consignment, case or workflow, including `global_variables`, which may hold personal and business data. The trader portal's admin screens (TNSW) and an agency portal's admin screens call them. A resolve or force-park needs a non-blank `reason`, which goes into the audit log; how to work a parked node is in [Deploy and operate](deploy-operate.md).

| Method | Path                                                     | Scope                    | Typical caller          | Purpose                                                                                                                                                                                                         |
| ------ | -------------------------------------------------------- | ------------------------ | ----------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/admin/consignments/{id}` (TNSW only)            | `consignment:adminread`  | NSW Admin               | Any consignment's detail, listing every task on it but system tasks whatever their read roles, with `traderId` (the user who created it) and its top-level `flows`. Users only. Handler `internal/consignment`. |
| GET    | `/api/v1/admin/cases/{id}`                               | `consignment:adminread`  | NSW Admin; agency Admin | Any case, with its `type` and `createdBy` when set: every task on it but system tasks whatever their read roles, with raw task-store state, and its flows.                                                      |
| GET    | `/api/v1/admin/workflows/{id}/engine-status`             | `consignment:adminread`  | Admins                  | Raw engine state of a flow or of a child workflow of one: per-node status (`RUNNING`, `COMPLETED`, `AWAITING_ADMIN`), `step_id`, `task_workflow_id`, `global_variables`, `audit_trail`.                         |
| GET    | `/api/v1/admin/task/{id}/engine-status`                  | `consignment:adminread`  | Admins                  | The same for a task workflow; `{id}` is a node's `task_workflow_id`, a separate ID space.                                                                                                                       |
| POST   | `/api/v1/admin/workflows/{id}/steps/{stepId}/resolve`    | `consignment:adminwrite` | Admins                  | Resolves a node parked in `AWAITING_ADMIN`: `{"action": "RETRY" \| "COMPLETE" \| "ABORT", "reason": "...", "global_variables_patch": {...}}`. `COMPLETE` is refused on a gateway node. 204.                     |
| POST   | `/api/v1/admin/task/{id}/steps/{stepId}/resolve`         | `consignment:adminwrite` | Admins                  | The same for a node parked inside a task workflow.                                                                                                                                                              |
| POST   | `/api/v1/admin/workflows/{id}/steps/{stepId}/force-park` | `consignment:adminwrite` | Admins                  | Closes a waiting task node's task (its record becomes `CANCELLED`) and parks the node so it can be resolved. `{"reason": "..."}`. 204.                                                                          |
| POST   | `/api/v1/admin/task/{id}/steps/{stepId}/force-park`      | `consignment:adminwrite` | Admins                  | Parks one step inside a task workflow, so the task carries on once the step is resolved.                                                                                                                        |

[`core/platform/workflowadmin/handler.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/workflowadmin/handler.go) [`internal/consignment/router.go`](../../internal/consignment/router.go)

## Agency routes and the M2M calls between TNSW and agencies

An agency backend serves the task, admin (except the consignment view), static data, profile and storage routes above, plus three of its own: the client-flow start, which no spec covers, and the case list and detail in `cases.openapi.yaml`. [`core/platform/caseflow/client_handler.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/client_handler.go) [`core/platform/cases/cases.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/cases/cases.go) [`internal/bootstrap/agency.go`](../../internal/bootstrap/agency.go)

| Method | Path                                                            | Scope              | Typical caller                                           | Purpose                                                                                                                                                                                                                                                                                                                          |
| ------ | --------------------------------------------------------------- | ------------------ | -------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/internal/cases/{caseId}/flows` (agency only) (no spec) | `workflow:inject`  | TNSW (`NSW_TO_<AGENCY>`), from an `EXTERNAL_REVIEW` step | Starts a listed workflow on the case, creating the case if it is new and recording the agency's OU as its owner. Body `{"workflowId", "flowId", "input", "callbackToken", "attributes"}`; 200 with the flow. Machine clients only, and only a client in `catalog.clients` for a workflow `flows.clients.workflows` lists for it. |
| GET    | `/api/v1/cases` (agency only)                                   | `consignment:read` | Agency portal, officer                                   | Pages the cases the officer's OU owns in a catalog role their token holds. Filters: `state` (`IN_PROGRESS`, `FINISHED`), `q` (case-insensitive substring of the ID or name); the agency portal's search box and state filter send them.                                                                                          |
| GET    | `/api/v1/cases/{id}` (agency only)                              | `consignment:read` | Agency portal, officer                                   | One owned case with its tasks, other than system tasks, whose `read.roles` name a catalog role the officer holds and their OU holds on the case (`workflowNodes`, each with an always-empty `depends_on`); 404 otherwise.                                                                                                        |

TNSW and each agency call each other with client-credentials tokens, each for the other's audience:

| Client            | Calls  | Route                                               | Scope                           | Why                                                                                   |
| ----------------- | ------ | --------------------------------------------------- | ------------------------------- | ------------------------------------------------------------------------------------- |
| `NSW_TO_<AGENCY>` | Agency | `POST /api/v1/internal/cases/{caseId}/flows`        | `workflow:inject`               | A TNSW `EXTERNAL_REVIEW` step starts the agency's review flow                         |
| `NSW_TO_<AGENCY>` | Agency | `POST /api/v1/callbacks/{token}`                    | `task:write`                    | TNSW replies on the agency's waiting step, in the rounds after the first              |
| `<AGENCY>_TO_NSW` | TNSW   | `POST /api/v1/callbacks/{token}`                    | `task:write`                    | The agency's decision, or its request for more information, on TNSW's waiting step    |
| `<AGENCY>_TO_NSW` | TNSW   | `POST /api/v1/storage`, `GET /api/v1/storage/{key}` | `storage:write`, `storage:read` | The agency's storage proxy: officers' uploads, and opening the files traders uploaded |
| `NPQS_TO_NSW`     | TNSW   | `POST /api/v1/internal/storage`                     | `storage:internalwrite`         | Files the agency generates itself; only NPQS holds this scope in the bootstrap        |

The agency configs request `task:write`, `storage:read` and `storage:write` from TNSW (NPQS adds `storage:internalwrite`), and TNSW requests `workflow:inject` and `task:write` from each agency. The message flow is in [Integrations](integrations.md) and the flows that use it in [Business flows](flows.md).

## Payment and webhook callbacks (TNSW only)

External systems call these four routes. Their payloads, event lists, status codes and retry contracts belong to [Integrations](integrations.md); this table covers how each is reached and authenticated.

| Method | Path                                    | Scope                       | Typical caller            | Purpose                                                                            |
| ------ | --------------------------------------- | --------------------------- | ------------------------- | ---------------------------------------------------------------------------------- |
| POST   | `/api/v1/payments/{gatewayId}/validate` | `payment-webhooks:validate` | GovPay+ (`GOVPAY_TO_NSW`) | Asks whether a payment reference is valid and payable, and what to show the payer. |
| POST   | `/api/v1/payments/{gatewayId}/webhook`  | `payment-webhooks:process`  | GovPay+ (`GOVPAY_TO_NSW`) | Reports a completed payment against a reference.                                   |
| POST   | `/webhooks/slce`                        | `slce-webhooks:write`       | SLC Edge (`SLCE_TO_NSW`)  | One route for every ASYCUDA World event, routed by `eventType`.                    |
| POST   | `/webhooks/slpa`                        | None: HMAC signature        | SLPA CMS                  | Service-order approval and invoice events, routed by the prefix of `event`.        |

- **Payments.** `{gatewayId}` is `govpay`, the only gateway the deployment registers; another value fails with 500. After the scope check the GovPay+ gateway refuses any caller that is not a machine client whose `client_id` equals `webhook_client_id` in the `govpay` payment method's config (`GOVPAY_TO_NSW` in the examples), before it reads the reference.
- **SLC Edge.** The scope is the whole check; only the `SLCE Webhook` role, assigned to the `SLCE_TO_NSW` application, grants it.
- **SLPA.** No bearer token. The CMS sends `X-NSW-Signature: sha256=<hex HMAC-SHA256 of the raw body>`, keyed with the secret in `integrations.slpaWebhookSecret` and compared in constant time; a missing or wrong signature is 401 `signature verification failed`. TNSW refuses to start without the secret.

[`core/payment/handler.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/payment/handler.go) [`external-integration/payment/govpay/identity.go`](../../external-integration/payment/govpay/identity.go) [`external-integration/customs/asycuda/handler.go`](../../external-integration/customs/asycuda/handler.go) [`external-integration/slpa/webhook/signature.go`](../../external-integration/slpa/webhook/signature.go)

## Health and local storage content routes

| Method | Path                                      | Auth       | Typical caller                                              | Purpose                                                                                                                                                                                              |
| ------ | ----------------------------------------- | ---------- | ----------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/health` (no spec)                       | None       | The chart's readiness probe; the image's Docker healthcheck | 200 `{"status": "ok", "service": "tnsw-api", "version": "<version>"}`; 503 with `"status": "error"` and `unhealthy_components` (`database`, `authn`). Both modes; an agency also reports `tnsw-api`. |
| PUT    | `/api/v1/storage/{key}/content` (no spec) | Signed URL | Browser, following `upload_url`                             | Only with `storage.type: local`: stands in for an S3 presigned upload. The query carries an HMAC `token`, `expiresAt`, `contentType` and `maxSizeBytes`. 204.                                        |
| GET    | `/api/v1/storage/{key}/content` (no spec) | Signed URL | Browser, following `download_url`                           | Only with local storage: serves the file for a signed download URL (`token`, `expiresAt`, `disposition`).                                                                                            |

The `authn` health check confirms only that the token validator was built; it does not reach ThunderID, so a healthy API can still refuse every token if the JWKS URL is wrong. The local content routes answer errors as `{"error": "..."}`. [`internal/bootstrap/app.go`](../../internal/bootstrap/app.go) [`core/storage/local_content_handler.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/storage/local_content_handler.go)

## Where the specs and the code disagree

Each item was checked against the code at this commit, and the code is what runs. Fix the spec, or the code, in a PR of its own.

- `GET /api/v1/consignments`: the spec documents a `role` query parameter (`trader` or `cha`, default `trader`). The handler ignores it and lists by the token's roles, both views together for a caller holding both. The portal does not send it.
- `POST /api/v1/consignments`: the spec documents an optional body whose `template_id` a dev mode honours. The handler reads no body and always starts `trade-export`.
- `POST /webhooks/slce`: the spec names no scope, and its `eventType` discriminator lacks `CUSDEC_AMENDED` and `CUSDEC_CANCELLED`, which the handler accepts (see [Integrations](integrations.md)).
- The task view's `pre_confirm` on a handle is missing from the tasks spec.
- The tasks spec's 400 answers for a submission, draft or callback leave out `submission does not match the form`, the answer of a step whose `payload_schema` check fails.
- The admin spec's descriptions say the consignment view carries the trader and CHA company names; it carries `traderId` and no company. The spec's `AdminCaseDetail` lacks the `type` and `createdBy` that `GET /api/v1/admin/cases/{id}` returns.
- The cases spec does not say that `GET /api/v1/cases/{id}` leaves system tasks out of `workflowNodes`; the consignment spec says it for a consignment.
- The specs say every error uses `{"error", "correlationId"}`; the 401 and 403 answers of the authentication and scope middleware use `{"error", "message"}`, and the payment callbacks answer in plain text.
- No spec covers `GET /health`, the agency client-flow start route or the local storage content routes.
- The trader portal defines client functions for `/api/v1/hscodes`, `/api/v1/workflows/templates` and `/api/v1/workflows/{id}` that nothing calls; the backend serves none of these paths.
- A proxy storage config must set `storage.proxy.deletePath` (the agency configs give `/api/v1/storage/{key}`), but no route in either mode deletes a file, and TNSW answers that path for GET only.
- `idp/README.md` lists a `cha:read` scope for the NSW API that neither `internal/scopes/scopes.go` nor the bootstrap defines.

## Scope catalogue

`internal/scopes/scopes.go` defines 16 scopes, each named `<resource>:<action>` after a resource and action of the resource server (delimiter `:`; `consignment:flow:write` is the `write` action of `flow`, a child resource of `consignment`). The names carry no namespace: each agency's resource server reuses them, which is safe because a token is bound to one audience, so an agency's `task:write` means nothing to TNSW. ThunderID puts a scope into a token through a role assigned to the user's group or to the application, not through the application's own `scopes` list (see [ThunderID](thunderid.md)). [`internal/scopes/scopes.go`](../../internal/scopes/scopes.go)

| Scope                       | Grants                                                                  | Routes                                                                                                            | Granted by (bootstrap role)                                                                           | Portal                                         |
| --------------------------- | ----------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- | ---------------------------------------------- |
| `consignment:read`          | Read the caller's own consignments; in an agency, the cases its OU owns | `GET /api/v1/consignments`, `GET /api/v1/consignments/{id}`; agency `GET /api/v1/cases`, `GET /api/v1/cases/{id}` | `Trader`, `CHA`, `AGENCY_TO_TNSW`; agency officer roles                                               | `CONSIGNMENT_READ`, ability `consignment.view` |
| `consignment:write`         | Create a consignment (with the trader role)                             | `POST /api/v1/consignments`                                                                                       | `Trader`                                                                                              | `CONSIGNMENT_WRITE`, `consignment.create`      |
| `consignment:flow:write`    | Start a configured flow on an owned consignment; fills `startableFlows` | `POST /api/v1/consignments/{id}/flows`                                                                            | `Trader`, `CHA`                                                                                       | Not gated                                      |
| `consignment:adminread`     | Read any consignment, case or workflow engine state                     | `GET /api/v1/admin/consignments/{id}`, `GET /api/v1/admin/cases/{id}`, both engine-status routes                  | `NSW Admin`; each agency's Admin role                                                                 | `CONSIGNMENT_ADMIN_READ`, `admin.view`         |
| `consignment:adminwrite`    | Resolve or force-park any node                                          | The four admin POST routes                                                                                        | `NSW Admin`; each agency's Admin role                                                                 | `CONSIGNMENT_ADMIN_WRITE`, `admin.intervene`   |
| `task:read`                 | Read a task's view; read static data                                    | `GET /api/v1/tasks/{id}`, `GET /api/v1/static-data/{id}`                                                          | `Trader`, `CHA`; agency officer roles                                                                 | `TASK_READ`, `task.view`                       |
| `task:write`                | Act on tasks                                                            | Submit, draft, callback, claim, release                                                                           | `Trader`, `CHA`, `AGENCY_TO_TNSW`; agency officer roles; `NswTo<Agency>M2M`                           | `TASK_WRITE`, `task.act`                       |
| `workflow:inject`           | Start a client flow on an agency case, creating the case                | Agency `POST /api/v1/internal/cases/{caseId}/flows`                                                               | `NswToCdaM2M`, `NswToEfcM2M`, `NswToFcauM2M`, `NswToNpqsM2M`, `NswToSltbM2M`, on the agency APIs only | Not gated                                      |
| `company:read`              | List companies                                                          | `GET /api/v1/companies`                                                                                           | `Trader`, `CHA`                                                                                       | Not gated                                      |
| `profile:read`              | Read one's own profile                                                  | `GET /api/v1/users/me`                                                                                            | `Trader`, `CHA`, `NSW Admin`; agency officer and Admin roles                                          | `PROFILE_READ`, `profile.view`                 |
| `storage:read`              | Get a download URL for a file reference                                 | `GET /api/v1/storage/{key}`                                                                                       | `Trader`, `CHA`, `AGENCY_TO_TNSW`; agency officer roles                                               | Not gated                                      |
| `storage:write`             | Reserve an upload                                                       | `POST /api/v1/storage`                                                                                            | `Trader`, `CHA`, `AGENCY_TO_TNSW`; agency officer roles                                               | Not gated                                      |
| `storage:internalwrite`     | Reserve a machine upload, with the extra types granted to the client    | `POST /api/v1/internal/storage`                                                                                   | `AGENCY_TO_TNSW_PRIVILEGED` (assigned to `NPQS_TO_NSW`)                                               | Not gated                                      |
| `slce-webhooks:write`       | Deliver SLC Edge callbacks                                              | `POST /webhooks/slce`                                                                                             | `SLCE Webhook` (assigned to `SLCE_TO_NSW`)                                                            | Not gated                                      |
| `payment-webhooks:validate` | GovPay+ presentment                                                     | `POST /api/v1/payments/{gatewayId}/validate`                                                                      | `Payment Webhook` (assigned to `GOVPAY_TO_NSW`)                                                       | Not gated                                      |
| `payment-webhooks:process`  | GovPay+ payment update                                                  | `POST /api/v1/payments/{gatewayId}/webhook`                                                                       | `Payment Webhook`                                                                                     | Not gated                                      |

The bootstrap's agency officer roles each grant `consignment:read`, `profile:read`, `storage:read`, `storage:write`, `task:read` and `task:write` on their agency's API: `CDA Officer` and the ten CDA staff roles, `EFC Officer`, `FCAU Officer` with `FCAU Director`, `FCAU Assistant Director` and `FCAU Food and Drugs Inspector`, `NPQS Officer` with `NPPO Officer`, `NPPO Assistant` and `NPPO Inspector`, and `SLTB Officer`. The Admin roles (`CDA Admin`, `EFC Admin`, `FCAU Admin`, `NPQS Admin`, `SLTB Admin`) grant `consignment:adminread`, `consignment:adminwrite` and `profile:read`. `AGENCY_TO_TNSW`, assigned to the five `<AGENCY>_TO_NSW` applications, grants `consignment:read`, but every route that needs it refuses a machine client, and the agency configs do not request it. [`idp/bootstrap/10-nsw-platform.yaml`](../../idp/bootstrap/10-nsw-platform.yaml) [`idp/bootstrap/15-tnsw-agency-clients.yaml`](../../idp/bootstrap/15-tnsw-agency-clients.yaml)

The portal gates its screens on the token response's `scope`, through seven abilities in `src/hooks/useCan.ts`, each mapped to one constant in `src/constants/scopes.ts`. A route the user lacks the ability for drops out of the navigation and shows the access-restricted screen if opened directly; a button they lack it for is not drawn. When ThunderID leaves `scope` out of the token response, oidc-client-ts assumes every requested scope was granted, and the portal shows everything. [`portals/apps/trader-app/src/hooks/useCan.ts`](../../portals/apps/trader-app/src/hooks/useCan.ts) [`portals/apps/trader-app/src/constants/scopes.ts`](../../portals/apps/trader-app/src/constants/scopes.ts)

## Every place a scope name must match

The `AGENTS.md` section "API Contracts" makes scopes part of the API contract: `internal/scopes/scopes.go` names the scope each route requires, and the portal shows screens and buttons by the same names in `scopes.ts`. Nothing checks that the two, or any of the places below, agree. A mismatch fails quietly:

- The portal names a scope the IdP never grants, or one the IdP renamed: screens and buttons disappear for every user, with no error anywhere.
- The backend requires a scope the IdP does not grant, or that the portal's `IDP_SCOPES` does not request: every call to that route answers 403 `insufficient scope`.
- A machine client's `services` entry does not request a scope its step needs: the token lacks it, the call is refused, and the task step that made it fails.

The figure shows why: the name travels from the IdP and the request into the token, then to two checks that never compare notes.

```mermaid
flowchart TD
    accTitle: Every place a scope name must match
    accDescr: A scope reaches a token only if a ThunderID role grants it and the caller asks for it; the portal and the backend then each look for the same name.
    grant["Role grant in ThunderID<br/>idp/bootstrap/*.yaml"] -->|grants| claim["Token scope claim"]
    req["Requested scopes<br/>IDP_SCOPES, services scopes"] -->|asks for| claim
    claim -->|read by| portal["Portal shows a screen<br/>src/constants/scopes.ts"]
    claim -->|checked by| backend["Backend admits a route<br/>internal/scopes/scopes.go"]
    portal -->|name differs| hidden["missing: screen hidden, no error"]
    backend -->|name differs| e403["missing: 403 insufficient scope"]
    subgraph zone["Also named here, with no effect at run time"]
        docs["api/*.openapi.yaml (Requires scope), test/e2e/replay/configs/,<br/>idp/README.md, docs/"]
    end
    hidden ~~~ docs
    e403 ~~~ docs
```

_One scope name travels from the IdP grant and the request into the token, and from there to two independent checks. Nothing compares the names, so a mismatch shows up only in the result._

| Place                                                                                                                    | What names the scope                                                                                                                                                    |
| ------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `internal/scopes/scopes.go`                                                                                              | The constants; the route registrations in `internal/bootstrap/app.go`, `tnsw.go` and `agency.go` use them                                                               |
| `api/*.openapi.yaml`                                                                                                     | The "Requires scope" text and the 403 descriptions of each operation                                                                                                    |
| `portals/apps/trader-app/src/constants/scopes.ts`                                                                        | The seven scopes the portal gates on (abilities in `src/hooks/useCan.ts`)                                                                                               |
| `idp/bootstrap/10-nsw-platform.yaml`                                                                                     | The NSW API resource server's resources and actions, the `Trader`, `CHA`, `NSW Admin`, `SLCE Webhook` and `Payment Webhook` roles, and each application's `scopes` list |
| `idp/bootstrap/15-tnsw-agency-clients.yaml`                                                                              | `AGENCY_TO_TNSW`, `AGENCY_TO_TNSW_PRIVILEGED` and the `<AGENCY>_TO_NSW` applications                                                                                    |
| `idp/bootstrap/20-agency-*.yaml`                                                                                         | Each agency API's resource server, officer and Admin roles, portal application and `NSW_TO_<AGENCY>` application                                                        |
| `idp/README.md`                                                                                                          | The resource-server and grant tables                                                                                                                                    |
| `portals/apps/trader-app/public/config.example.js`                                                                       | `IDP_SCOPES` for local development                                                                                                                                      |
| `configs/agency/*/portal-config.js`                                                                                      | Each agency portal's `IDP_SCOPES`                                                                                                                                       |
| `deployments/helm/values-example.yaml`                                                                                   | `frontend.config.IDP_SCOPES`, and the scopes TNSW requests from each agency under `backend.config.services`                                                             |
| `configs/config.example.yaml`, `configs/config.docker.example.yaml`                                                      | The scopes TNSW requests from each agency (`services[].auth.oauth2.scopes`)                                                                                             |
| `configs/agency/*/config.yaml`, `config.docker.yaml`                                                                     | The scopes each agency requests from TNSW (its `tnsw` service)                                                                                                          |
| `test/e2e/replay/configs/` (`members/*.json`, `agencies/fcau.json`, `payments/govpay.json`), `test/e2e/replay/README.md` | The scopes the replay tests sign into their tokens                                                                                                                      |
| `docs/agency.md`, `docs/guides/*.md`, `configs/agency/*/README.md`                                                       | Prose for onboarding and agency setup                                                                                                                                   |

## Changing the API safely

1. Change the handler and its spec in the same PR. The rule in `AGENTS.md` covers any change to a path, parameter, request or response field, or status code. If the handler is in an OpenNSW core module, the spec edit goes in the TNSW PR that bumps the module.
2. Grep every spec for a changed field, since one field can appear in several schemas and specs (the consignment detail is in both `consignment.openapi.yaml` and `admin.openapi.yaml`, for example).
3. For a scope, change `scopes.go` and `scopes.ts` together, then every other place in the table above, and grant it through a role in the IdP ([ThunderID](thunderid.md)).
4. Mark a removed or renamed field, route or scope as breaking: a `!` in the Conventional Commit and PR title (for example `refactor(profile)!:`), which also gets the PR the `breaking change` label, and a line in the PR's Deployment Notes, which the release notes are drafted from. A breaking change ships in a minor or major release, never a patch release.
5. Prefer additions. The portal ships with each TNSW release, but SLC Edge, GovPay+ and the SLPA CMS are external integrations, and `CONTRIBUTING.md` requires their contracts to stay backward compatible, as it does for the workflow artifacts already released. Test, review and release rules are in [Build and release](build-release.md).

```bash
# every spec and schema that names a field
grep -rn "startableFlows" api/
# every file that names a scope (the CHANGELOG is history; leave it)
git grep -n "consignment:flow:write" -- . ':!CHANGELOG.md'
```
