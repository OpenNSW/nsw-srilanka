# Integrations

Outbound calls are workflow steps; callbacks resume waiting steps. This page covers every system TNSW exchanges data with apart from its own portal: Sri Lanka Customs through SLC Edge, SLPA's Cargo Management System, GovPay+, the IPPC ePhyto hub, the five agency instances, and email. The one thing to know: TNSW calls other systems only from workflow steps, with endpoints and credentials from `config.yaml`, and an inbound callback either completes the step waiting for it or starts a new flow on the case, so a failure shows up as a step that is retried, parked for an admin, or still waiting.

## Every integration at a glance

TNSW's own routes are in [API](api.md); the full key lists and the secrets inventory are in [Configuration](configuration.md); where each call happens in a business flow is in [Flows](flows.md).

| System                                            | Purpose in the trade process                                                                                                           | Direction | Transport and authentication                                                                                                                | Code                                                                                                                                                                                                                                                                                            | Config keys                                                                                                      | Spec or schema                                                                                                                                                               |
| ------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Sri Lanka Customs: ASYCUDA World through SLC Edge | Customs declarations (CusDec), one Cargo Dispatch Note (CDN) per container, and Customs' events on both                                | Both      | Out: HTTPS, JSON or multipart, OAuth2 client credentials. In: HTTPS JSON with a ThunderID bearer token carrying `slce-webhooks:write`       | [`external-integration/customs/asycuda`](../../external-integration/customs/asycuda/handler.go)                                                                                                                                                                                                 | `services` entry `customs-asycuda`                                                                               | In: [`api/webhooks.slce.openapi.yaml`](../../api/webhooks.slce.openapi.yaml). Out: Annex A and B of the ASYCUDA ↔ NSW Interface Specification (not in the repository)        |
| SLPA Cargo Management System (CMS)                | The electronic cargo declaration note (eCDN), service orders, invoices, container pairing and gate passes; approval and payment events | Both      | Out: HTTPS JSON, OAuth2 against SLPA's own token server plus a per-company `slpacmsuser-key` header. In: HTTPS JSON signed with HMAC-SHA256 | [`external-integration/slpa`](../../external-integration/slpa/webhook/handler.go)                                                                                                                                                                                                               | `services` entry `slpa`; `integrations.slpaWebhookSecret`                                                        | In: [`api/webhooks.slpa.openapi.yaml`](../../api/webhooks.slpa.openapi.yaml). Out: none in the repository                                                                    |
| GovPay+                                           | Collects agency fees that payers pay by reference number through their bank                                                            | In only   | HTTPS JSON, bearer token as `GOVPAY_TO_NSW`; every field AES-256-CBC encrypted under a key wrapped with TNSW's RSA public key               | [`external-integration/payment/govpay`](../../external-integration/payment/govpay/gateway.go), [`core/payment`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/payment/service.go)                                                                               | `payment.methods` entry `govpay`                                                                                 | [`api/payment.openapi.yaml`](../../api/payment.openapi.yaml)                                                                                                                 |
| IPPC ePhyto hub                                   | Delivers NPQS phytosanitary certificates to the importing country, tracks delivery, withdraws them                                     | Out only  | SOAP 1.1 over HTTPS with an mTLS client certificate                                                                                         | [`external-integration/ephyto`](../../external-integration/ephyto/interpreter.go)                                                                                                                                                                                                               | `services` entry `ippc-hub`                                                                                      | IPPC HUB Web Service API; UN/CEFACT SPSCertificate 17A                                                                                                                       |
| Agency instances: CDA, EFC, FCAU, NPQS, SLTB      | Officer reviews, inspections, payment checks and certificates, on each agency's own backend                                            | Both      | HTTPS JSON, OAuth2 client credentials from the same ThunderID, one client in each direction                                                 | [`core/platform/tasktypes`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasktypes/external_review.go), [`core/platform/caseflow`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/client_handler.go) | `services` entries `cda`, `efc`, `fcau`, `npqs`, `sltb`; `catalog.clients`; `storage.allowedInternalUploadTypes` | [`api/tasks.openapi.yaml`](../../api/tasks.openapi.yaml) (callbacks), [`api/storage.openapi.yaml`](../../api/storage.openapi.yaml), [`docs/agency.md`](../../docs/agency.md) |
| Email and SMS                                     | Mail to the trader when a step completes                                                                                               | Out only  | PingMailer's HTTPS API with OAuth2, or SMTP; SMS through GovSMS                                                                             | [`core/notification`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/notification/README.md), [notify extension](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/extensions/notify/README.md)                       | `notification.providers`                                                                                         | [`core/notification/README.md`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/notification/README.md)                                        |

ThunderID, Temporal, object storage, the OTLP endpoints and GitHub (the artifact loader) are platform services rather than trade integrations; see [ThunderID](thunderid.md), [Deploy and operate](deploy-operate.md) and [Artifacts](artifacts.md). Reference IDs and payment references are generated locally from the `refid` section and call nothing outside TNSW.

```mermaid
flowchart LR
  accTitle: TNSW integrations at a glance
  accDescr: TNSW calls SLC Edge, the SLPA CMS, the IPPC hub, the agency instances and the mail and SMS services; SLC Edge, the SLPA CMS, GovPay+ and the agencies call back into TNSW.
  tnsw["TNSW API<br/>mode: tnsw"]
  subgraph side["Agencies and notifications"]
    agency["Agency instances<br/>CDA EFC FCAU NPQS SLTB"]
    idp["ThunderID<br/>tokens for both sides"]
    email["Email<br/>PingMailer or SMTP"]
    sms["SMS<br/>GovSMS"]
  end
  subgraph trade["Trade systems"]
    slce["SLC Edge<br/>ASYCUDA World"]
    slpa["SLPA CMS<br/>Cargo Management System"]
    govpay["GovPay+<br/>fee payments"]
    ippc["IPPC hub<br/>ePhyto exchange"]
  end
  tnsw -- "REST, OAuth2" --> slce
  slce -. "POST /webhooks/slce" .-> tnsw
  tnsw -- "REST, OAuth2 + key" --> slpa
  slpa -. "POST /webhooks/slpa" .-> tnsw
  tnsw ~~~ govpay
  govpay -. "…/govpay/validate" .-> tnsw
  govpay -. "…/govpay/webhook" .-> tnsw
  tnsw -- "SOAP, mTLS" --> ippc
  tnsw -- "flow starts, replies" --> agency
  agency -. "callbacks, storage" .-> tnsw
  tnsw -- "JWKS, M2M tokens" --> idp
  tnsw -- "notification" --> email
  tnsw -- "notification" --> sms
```

_Solid arrows are calls TNSW makes; dashed arrows are callbacks into TNSW. GovPay+ only calls in, and the IPPC hub and the mail and SMS services only answer. ThunderID issues the tokens both directions use and is covered in its own section._

## Outbound calls go through the services registry

Every call to Customs, SLPA, the IPPC hub or an agency goes through one registry: the `services` list in `config.yaml`, loaded into [`core/remote`](https://github.com/OpenNSW/core/blob/f8364bdf1042372554bf91bb6db5ee66f317dec2/remote/README.md) at startup ([`internal/bootstrap/app.go`](../../internal/bootstrap/app.go)). A step names a service by `service_id` and gives a `path`; the entry supplies the base URL, timeout and credentials. An unsupported `auth.type`, an `auth` block without the settings its type names, an incomplete `tls` block, or a `{{env:NAME}}` placeholder whose variable is unset stops startup. A `timeout` that is not a Go duration is not checked when the services load: every call to that service fails instead.

```yaml
services:
  - id: fcau
    url: http://localhost:8082
    timeout: 30s
    auth:
      type: oauth2
      oauth2:
        tokenURL: http://localhost:8090/oauth2/token
        clientID: NSW_TO_FCAU
        clientSecret: "{{env:M2M_NSW_TO_FCAU_SECRET}}"
        scopes:
          - workflow:inject
          - task:write
        endpointParams:
          resource: <the FCAU API's identifier>
  - id: ippc-hub
    url: https://uat-hub.ephytoexchange.org/hub
    timeout: 60s
    tls:
      clientCertFile: certs/ippc/nppo.crt
      clientKeyFile: certs/ippc/nppo.key
```

| Key           | Meaning                                                                                                                                                                                                                                                                                                                                          |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `id`          | The name steps use as `service_id`. An agency's entry uses the agency's handle, which must also be its key under `catalog.clients`: files sent to the agency are tokens for the client that key maps, and a dispatch with files parks without it.                                                                                                |
| `url`         | Base URL; a step's path is appended to it. A request for an absolute URL, such as a document link, must use this URL's scheme and host, or it is refused.                                                                                                                                                                                        |
| `timeout`     | Per-request timeout as a Go duration. 30 seconds when unset.                                                                                                                                                                                                                                                                                     |
| `auth.type`   | `oauth2`, `apiKey` or `bearer`, with only the block of that name set (`apiKey.key` and `value`; `bearer.token`).                                                                                                                                                                                                                                 |
| `auth.oauth2` | Client credentials: `tokenURL`, `clientID`, `clientSecret`, `scopes`, and `endpointParams`, whose `resource` names the API the token is for and must equal that API's `authn.audience`. Tokens are cached until a minute before they expire. `insecureSkipTLSVerify` affects the token request only and is refused unless `APP_ENV=development`. |
| `tls`         | An mTLS client certificate: `clientCertFile` and `clientKeyFile`, both or neither, read on each handshake.                                                                                                                                                                                                                                       |

The example configs ([`configs/config.example.yaml`](../../configs/config.example.yaml), [`config.docker.example.yaml`](../../configs/config.docker.example.yaml), [`values-example.yaml`](../../deployments/helm/values-example.yaml)) define these services. The Customs and SLPA entries point at placeholder hosts.

| id                                   | System                       | Authentication in the examples                                                                                                                      | Used by                                                     | Secret                              |
| ------------------------------------ | ---------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------- | ----------------------------------- |
| `customs-asycuda`                    | SLC Edge                     | OAuth2, client `NSW_TO_ASYCUDA_CLIENT_ID` at a placeholder token URL; no scopes                                                                     | The `CUSTOMS_*` task types that call out                    | `M2M_NSW_TO_ASYCUDA_SECRET`         |
| `slpa`                               | SLPA CMS                     | OAuth2, client `NSW_TO_SLPA_CLIENT_ID` at the CMS's `/api/nsw/v1/token`                                                                             | The `SLPA_*` task types, `REMOTE_FILE_ARCHIVER`             | `M2M_NSW_TO_SLPA_SECRET`            |
| `ippc-hub`                           | IPPC ePhyto hub, UAT         | mTLS with `nppo.crt` and `nppo.key`                                                                                                                 | `NPQS_EPHYTO_HUB`                                           | The key file                        |
| `cda`, `efc`, `fcau`, `npqs`, `sltb` | Agency instances             | OAuth2 at ThunderID as `NSW_TO_CDA` (and so on), scopes `workflow:inject` and `task:write`, `resource` the agency API                               | `EXTERNAL_REVIEW`, `AUTH_API_CALL`                          | `M2M_NSW_TO_CDA_SECRET` (and so on) |
| `tnsw` (agency configs only)         | The TNSW API, from an agency | OAuth2 as `CDA_TO_NSW` (and so on), scopes `task:write`, `storage:read`, `storage:write`; NPQS also `storage:internalwrite`; `resource` the NSW API | `AUTH_API_CALL`, `EXTERNAL_REVIEW`, `storage.proxy.service` | `M2M_CDA_TO_NSW_SECRET` (and so on) |

### What a failed call does to its step

A step that fails is retried by Temporal from 1 second, doubling to an hour, for 36 attempts (about 24 hours), then parks in `AWAITING_ADMIN`; a permanent error parks it at once ([`core/workflow/workflow.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/workflow.go)). The HTTP client itself never retries.

| Task type                                                               | Used for                                                        | On failure                                                                                                                                                                                                                                                                                                                    |
| ----------------------------------------------------------------------- | --------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `AUTH_API_CALL` with an integration interpreter (`CUSTOMS_*`, `SLPA_*`) | Customs and SLPA calls                                          | A refusal or a transport error never fails the step. It completes with an accepted flag (the step's `result_field`) and a message for the trader built from the other side's errors; the workflow routes on the flag.                                                                                                         |
| `AUTH_API_CALL` without one                                             | Callbacks on another side's token, such as an agency's decision | 2xx and 409 complete the step. No answer, 408, 429 or 5xx: retried about 24 hours, then parked. Any other status, 401 and 403 included: parked at once, logged as `api_call: call refused` ([`statusOutcome`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasktypes/api_call.go)). |
| `EXTERNAL_REVIEW`                                                       | Starting an agency flow, or replying on a parked step           | No answer, 408, 429 or 5xx: retried, then parked. Any other 4xx: parked at once. Success leaves the step waiting in `QUEUED_EXTERNALLY`.                                                                                                                                                                                      |
| `NPQS_EPHYTO_HUB`                                                       | IPPC hub SOAP calls                                             | The hub's answer, or no answer, never fails the step; flags in the output drive the workflow.                                                                                                                                                                                                                                 |
| `CUSTOMS_BOAT_NOTE_PREFILL`                                             | CDN retrieve for the boat note                                  | Never fails the step; what cannot be retrieved is left for the trader to fill.                                                                                                                                                                                                                                                |
| `REMOTE_FILE_ARCHIVER`                                                  | Copying a linked document into TNSW storage                     | A 4xx, an empty answer or a bad `data:` URI records `{error}` and the step goes on. A transport error or 5xx fails the step, which is retried, then parked.                                                                                                                                                                   |

### Logs and metrics of outbound calls

`core/remote` logs each call through the registry at Debug only, so the lines show with `server.logLevel: debug`: `remote: request started`, then `remote: request completed` or `remote: request failed`. `remote` returns a failure to the step rather than logging it as an error, and the step logs it in its own terms, such as `AUTH_API_CALL`'s `api_call: request not accepted`, `api_call: call failed; the step will be retried` and `api_call: call refused`. A failed OAuth2 token request is logged at Warn as `remote/auth: oauth2 token fetch failed`. Each line `remote` writes names the service in `remote.service`, and its HTTP fields carry their OpenTelemetry names (`http.request.method`, `server.address`, `server.port`, `url.path`, `http.response.status_code`); the `api_call` lines name it in `serviceId`. `remote` logs no headers and no bodies, apart from a failed token response's `error` and `error_description`, and leaves the query string out of its logs and of the errors it returns.

When metrics are exported (`otel.endpoint` or `otel.metrics.endpoint`), every request a service's client sends, OAuth2 token requests included, counts in `nsw.remote.requests` and `nsw.remote.request.duration` (seconds) by `remote.service`, `http.request.method`, `http.response.status_code` and `outcome` (`ok`, `client_error`, `server_error` or `transport_error`); each failed token request also counts in `nsw.remote.auth.errors` ([`platform/metrics/remote.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/metrics/remote.go), wired in [`internal/bootstrap/app.go`](../../internal/bootstrap/app.go)). Whether or not anything is exported, each request gets an OpenTelemetry client span and sends a W3C `traceparent` header.

## Sri Lanka Customs: ASYCUDA World through SLC Edge

TNSW exchanges declarations and dispatch notes with ASYCUDA World, Customs' system, through SLC Edge, the API Customs puts in front of it. SLC Edge answers each call at once; ASYCUDA's decisions on a submission come later as callbacks on `POST /webhooks/slce`. A submission is correlated by the `edgeId` SLC Edge returns, and later events by the registered reference, `{office, year, serial, number}`, shown as `office/year/serial/number`.

```mermaid
sequenceDiagram
  accTitle: SLC Edge declaration exchange
  accDescr: TNSW submits a declaration to SLC Edge, records its edgeId, and the CUSDEC_INTEGRATED and later callbacks complete the waiting steps.
  autonumber
  participant W as Customs steps<br/>TNSW workflow
  participant E as SLC Edge<br/>ASYCUDA World
  participant H as Webhook handler<br/>POST /webhooks/slce
  participant D as cusdec_declarations<br/>Postgres
  participant S as Wait steps<br/>QUEUED_EXTERNALLY
  W->>E: POST<br/>/api/declaration/v1
  E-->>W: RECEIVED, edgeId
  W->>D: edgeId, case, workflow: SUBMITTED
  W->>S: review step waits
  E->>H: CUSDEC_INTEGRATED
  H->>D: find by edgeId
  H->>S: complete: approve
  H->>D: INTEGRATED,<br/>reference
  H-->>E: 200
  E->>H: PAYMENT_CONFIRMED
  H->>S: complete payment wait
  H-->>E: 200
```

_Time runs down. The dispatch step records the `edgeId` SLC Edge returns; the callback that carries it completes the waiting review step, and later events find the declaration by its registered reference. A dispatch note (CDN) follows the same pattern with `dispatch_notes`._

### Calls TNSW makes

All go through the `customs-asycuda` service; the paths are in the artifacts under [`tnsw/customs`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/customs/1-cusdec_submission/dispatch.json), and the task types are wired in [`internal/tasks/plugins/wiring.go`](../../internal/tasks/plugins/wiring.go).

| Task type                   | Request                                                                                                                                                                                                            | Answer, and what TNSW keeps                                                                                                                                                                         |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `CUSTOMS_CUSDEC_VERIFY`     | `POST /api/declaration/v1/verify`, JSON: the declaration as Annex A, supporting documents listed without files                                                                                                     | Whether it verified, with the duties or the field errors. Nothing is registered; the trader can verify again.                                                                                       |
| `CUSTOMS_CUSDEC_DISPATCH`   | `POST /api/declaration/v1`, `multipart/form-data`: a `payload` part (Annex A JSON), a `fileinfo` part (the number of files) and `file1` to `fileN` (scanned documents read from TNSW storage, 300 KB at most each) | Accepted when `status` is `RECEIVED` (`ACCEPTED` and `QUEUED` also count) and there are no errors. The `edgeId` is written to `cusdec_declarations` with the case and workflow, status `SUBMITTED`. |
| `CUSTOMS_CUSDEC_RETRIEVE`   | `POST /api/declaration/v1/retrieve`, JSON: `cusDecRef`, `declarantCode`, `companyCode`                                                                                                                             | The declaration as ASYCUDA holds it, after any amendment: its container count and the dispatch notes against it. Read-only.                                                                         |
| `CUSTOMS_CDN_DISPATCH`      | `POST /api/cdn/v1`, JSON: one container per note (Annex B), naming the declaration in `cusDecRefs`                                                                                                                 | As for the declaration; the `edgeId` goes to `dispatch_notes`.                                                                                                                                      |
| `CUSTOMS_BOAT_NOTE_PREFILL` | `POST /api/cdn/v1/retrieve` for each active dispatch note                                                                                                                                                          | The notes as Customs holds them, mapped onto the boat note form.                                                                                                                                    |

The boat note itself is not sent to Customs: EFC approves it through an agency flow. `CUSTOMS_CASE_DECLARATION` and `CUSTOMS_CDN_CANCEL` are local steps that read or update the two tables and call nothing.

The bodies follow Annex A (declaration) and Annex B (dispatch note) of the ASYCUDA ↔ NSW Interface Specification. The specification is not in the repository; the Go types in [`cusdec/submission_payload.go`](../../external-integration/customs/asycuda/cusdec/submission_payload.go) and [`cdn/submission_payload.go`](../../external-integration/customs/asycuda/cdn/submission_payload.go) are the working contract, and their comments cite its sections (the latest version cited is v1.9).

Each submission carries `properties.nswId`: the hex SHA-256 of the payload and the `edgeId` of the task's previous attempt ([`nswid.For`](../../external-integration/customs/asycuda/nswid/nswid.go)). A resend of the same attempt gets the same value, so ASYCUDA does not register a second declaration when SLC Edge's acknowledgement was lost; a resubmission after a rejection gets a new one.

These steps never park: a refused or failed call completes the step with the flag false and a message for the trader. Each call is bounded by the service's `timeout` (30 seconds in the examples). An attachment over 300 KB is refused before sending. If writing an accepted `edgeId` still fails after three retries, the step completes anyway and that submission's callbacks find no record.

### Authentication

- **Outbound:** OAuth2 client credentials through the `customs-asycuda` entry. The token URL, client ID and secret are the ones SLC Edge accepts; the repository holds only placeholders.
- **Inbound:** SLC Edge presents a bearer token that TNSW's ThunderID issues to the client `SLCE_TO_NSW`. Its audience must be the NSW API's identifier (`authn.audience`), and it must carry `slce-webhooks:write`, which the `SLCE Webhook` role grants. The route checks the scope, not the client ID ([`internal/bootstrap/tnsw.go`](../../internal/bootstrap/tnsw.go)).

### Callbacks on `POST /webhooks/slce`

One route takes every event; `eventType` selects the handler ([`handler.go`](../../external-integration/customs/asycuda/handler.go)). The body limit is 1 MiB. A callback completes only the step it was matched to, as the system principal, so the waiting steps' `authz` names `system`.

| `eventType`            | Matched by                           | What TNSW does                                                                                                                                                                                                                                                                                                                                      | A repeat            |
| ---------------------- | ------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------- |
| `CUSDEC_INTEGRATED`    | `payload.edgeId`                     | Completes `customs-cusdec--external-review`: approve with `cusdec_number`, `amount_to_pay`, `total_assessed_amount`, `amount_paid` and `duties`, or `needs_more_info` with the errors. Records `INTEGRATED` and the reference, or `FAILED`. A success without a complete `cusDecRef`, `totalAssessedAmount` or `amountPayable` is refused with 400. | 202, nothing re-run |
| `PAYMENT_CONFIRMED`    | `payload.cusDecRef` (or `cusdecRef`) | Completes `customs-wait-payment` with `amount_paid`, `currency`, `bank_reference`; records `PAID`.                                                                                                                                                                                                                                                  | 200                 |
| `WARRANTING_COMPLETED` | Same                                 | Completes `customs-wait-warranting` with `release_order_no`; records `WARRANTED`.                                                                                                                                                                                                                                                                   | 200                 |
| `EXPORT_RELEASED`      | Same                                 | Completes `customs-wait-export-release` with `vessel_name`, `voyage_no`, `port_of_loading`; records `RELEASED`.                                                                                                                                                                                                                                     | 200                 |
| `CUSDEC_AMENDED`       | `payload.cusDecRef`                  | Starts the flow `customs-cusdec-amended` with the amended declaration (`cusDec`), its `duties` and `operationTime`. The declaration's own workflow is untouched.                                                                                                                                                                                    | Starts nothing      |
| `CUSDEC_CANCELLED`     | `payload.cusdecRef`                  | Starts the notice flow `customs-cusdec-cancelled`. Nothing in TNSW is cancelled.                                                                                                                                                                                                                                                                    | Starts nothing      |
| `CDN_INTEGRATED`       | `payload.edgeId`                     | Completes `customs-cdn--integration-wait` with `cdn_number` or the error; records `INTEGRATED` or `FAILED`.                                                                                                                                                                                                                                         | 200                 |
| `CDN_ACKNOWLEDGED`     | `payload.cdnRef`                     | Completes `customs-wait-cdn-ack` with `ack_status` `ACKNOWLEDGED`; nothing for a cancelled note.                                                                                                                                                                                                                                                    | 200                 |
| `CDN_AMENDED`          | `payload.cdnRef`                     | Starts the flow `customs-cdn-amended` with the amended note (`cdn`).                                                                                                                                                                                                                                                                                | Starts nothing      |
| `CDN_CANCELLED`        | `payload.cdnRef`                     | Completes `customs-wait-cdn-ack` with `ack_status` `CANCELLED`: that container's branch ends and its note is left off the boat note.                                                                                                                                                                                                                | 200                 |

The integration results find the waiting task by the case and workflow the dispatch recorded; the payment, warranting and release events search the whole case, since a wait can run in a child workflow, and still record the status when no step waits. Amendment and cancellation flows are named from the reference (and the operation time), so a redelivery starts nothing twice.

| Status   | When                                                              |
| -------- | ----------------------------------------------------------------- |
| 200      | Applied, or a repeat with nothing left to do                      |
| 202      | A repeat `CUSDEC_INTEGRATED`, or an early callback held for retry |
| 400      | Unreadable JSON, a missing field, an unknown `eventType`          |
| 401, 403 | No valid token, or no `slce-webhooks:write`                       |
| 404      | The document has no workflow or case recorded; permanent          |
| 500      | Any other failure, such as a database error                       |

### Early callbacks are held in memory for 24 hours

A callback can arrive before what it answers exists: before the dispatch step recorded the `edgeId`, before the integration result that records a reference, or before the waiting step parked. TNSW answers 202, so SLC Edge stops retrying, and retries the callback itself: after 5 seconds, doubling to every 10 minutes, until 24 hours have passed ([`retry.go`](../../external-integration/customs/asycuda/retry.go)). An identical redelivery joins the pending retry. A retry stops early when it can never succeed: an undecodable body, or no workflow or case recorded. TNSW never answers 503, which the spec keeps for a server that does not hold callbacks.

```mermaid
flowchart TD
  accTitle: Early SLC Edge callbacks
  accDescr: An SLC Edge callback that arrives before what it answers is answered 202 and retried in memory for up to 24 hours.
  arrive["Callback arrives<br/>POST /webhooks/slce"] --> check["Recorded and waiting?"]
  check -- "yes" --> apply["Apply now<br/>200, or 202 for a repeat"]
  check -- "no: early" --> hold
  subgraph mem["API process memory: lost on restart"]
    hold["Answer 202, hold<br/>key: event + body hash"] --> retry["Retry<br/>5 s, doubling to 10 min"]
    retry -. "still early" .-> retry
    retry --> applied["applied"]
    retry --> refused["refused: cannot apply"]
    retry --> gaveup["gave_up: 24 h passed"]
  end
```

_A callback is applied at once when its document is recorded and its step is waiting. Otherwise TNSW answers 202 and retries it in the API process; each held callback ends as applied, refused or given up, and a restart drops it._

> [!WARNING]
> Held callbacks live in the API process. A restart or deploy drops them, and SLC Edge does not resend a callback it was answered 202 for. Deploy when none is pending: a held callback logs `slce: callback arrived early; accepted and held for retry`, then `slce: held callback applied`. Alert on `slce: held callback cannot be applied; giving up` and `slce: held callback still not applied; giving up`. Keeping them across restarts is tracked in issue #1335.

### Audit and tracing

With audit export on, each authenticated delivery writes one `CUSTOMS_EVENT` record with the event type, `edgeId`, document reference, case, HTTP status and `heldForRetry`; a held callback gets a second record when its retries end, with `retryOutcome` `applied`, `failed`, `refused` or `gave_up` ([`audit.go`](../../external-integration/customs/asycuda/audit.go)). No payload content is written.

Setting `server.logLevel: debug` logs every request to SLC Edge, its answer and every callback body in full (`slce: request`, `slce: response`, `slce: webhook received`; [`edgetrace`](../../external-integration/customs/asycuda/edgetrace/edgetrace.go)). These are whole declarations with personal data: turn it on only while investigating. `configs/config.example.yaml` sets `debug` for local runs; the Docker and Helm examples set `info`.

### Recovering a step that waits on Customs

1. Open the consignment from `/admin` in the portal (see [Deploy and operate](deploy-operate.md)). A step waiting on Customs is in `QUEUED_EXTERNALLY`.
2. Find the document's `edgeId` or reference in the audit records and logs: was the callback received, held, refused or never sent?
3. Ask SLC Edge to send the callback again. A repeat is safe, and it records the reference and status in `cusdec_declarations` or `dispatch_notes` as well as completing the step.
4. If it cannot be resent, force-park the waiting step and resolve it `COMPLETE` with a `global_variables_patch` holding what the callback would have sent (see [API](api.md)). Completing an integration wait this way records no reference, so Customs' later events for that document match nothing and are dropped after 24 hours.

> [!WARNING]
> The callback spec lags the handler. It has no request schemas for `CUSDEC_AMENDED` (the handler reads `payload.cusDecRef`, `cusDec`, `duties` and `operationTime`) and `CUSDEC_CANCELLED` (`payload.cusdecRef` and `processedAt`). Its `CDN_INTEGRATED` schema puts `edgeId`, `integrated` and `errors` at the top level, but the handler reads them only from `payload`, so a body shaped like the spec's example gets 400. Treat the handler as the contract.

Cancelling a container's CDN in TNSW marks it cancelled in `dispatch_notes` only: TNSW has no call to cancel a registered note in ASYCUDA World.

## SLPA: the Cargo Management System

SLPA's Cargo Management System is the system of record for what TNSW sends it: it validates and keeps the declarations and orders. TNSW sends it the eCDN, raises service orders, asks for invoices, pairs containers and issues gate passes. The CMS reports approvals and payments on `POST /webhooks/slpa`.

```mermaid
sequenceDiagram
  accTitle: SLPA CMS exchange
  accDescr: TNSW sends the SLPA CMS the eCDN, a service order, invoice, consolidation and gate pass requests, and the CMS reports approvals and payment on HMAC-signed webhooks.
  autonumber
  participant S as SLPA steps<br/>TNSW workflow
  participant C as SLPA CMS<br/>Cargo Management System
  participant H as Webhook handler<br/>POST /webhooks/slpa
  participant T as Wait steps<br/>taskflow_tasks
  S->>C: POST …/export/ecdn/upload
  C-->>S: data.status ACCEPTED
  S->>C: POST …/export/service-orders
  C-->>S: service_order_no, slug
  C->>H: service_order.* (signed)
  H->>T: complete slpa-approval--wait
  S->>C: POST …/generate-invoice
  C->>H: invoice.paid (signed)
  H->>T: complete slpa-invoice--wait
  S->>C: …/container-consolidation
  S->>C: POST …/generate-gatepass
  S->>C: GET slip, receipt, pass
```

_Time runs down. Every call the SLPA steps make goes through the `slpa` service with SLPA's OAuth2 token and the company's `slpacmsuser-key`; the CMS's webhooks carry `X-NSW-Signature` and resume the wait steps by the order's `slug`. A pending approval event reopens the same wait._

### Calls TNSW makes

All go through the `slpa` service; the paths are in the artifacts under [`tnsw/slpa`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/slpa/slpa_workflow.json), and `{name}` in a path is filled from the step's input.

| Task type                   | Method and path                                                              | What it sends and keeps                                                                                                                                                               |
| --------------------------- | ---------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `SLPA_ECDN_UPLOAD`          | `POST /api/nsw/v1/export/ecdn/upload`                                        | `{"xml_payload": "<CusDecNote>…"}`: the eCDN as XML, every element present, no DOCTYPE. Accepted when `data.status` is `ACCEPTED`.                                                    |
| `SLPA_SERVICE_ORDER`        | `POST /api/nsw/v1/export/service-orders`                                     | `cusdec_no` and, per FCL container, the service and volume. Raised when the answer has `service_order_no`; keeps it and the `slug` the webhook matches on. LCL orders are not raised. |
| `SLPA_SUNDRY_SERVICES`      | `GET /api/nsw/v1/export/services/fcl/sundry`                                 | The sundry services on offer.                                                                                                                                                         |
| `SLPA_SUNDRY_ORDER`         | `POST /api/nsw/v1/export/service-orders`                                     | An add-on order against `parent_invoice_no`, in the `slpa-sundry-payment` flow a trader starts when `flows.users` lists it.                                                           |
| `SLPA_INVOICE_GENERATE`     | `POST /api/nsw/v1/export/service-orders/{service_order_no}/generate-invoice` | No body. Keeps the invoice, LKR amount payable, exchange rate and payment slip link.                                                                                                  |
| `SLPA_CONSOLIDATION_FETCH`  | `GET /api/nsw/v1/export/container-consolidation/fcl?cusdecno=…`              | Pairs the pre-advised containers with the service order's.                                                                                                                            |
| `SLPA_CONSOLIDATION_SAVE`   | `POST /api/nsw/v1/export/container-consolidation/fcl`                        | Saves the pairs.                                                                                                                                                                      |
| `SLPA_CONSOLIDATION_DELETE` | `DELETE /api/nsw/v1/export/container-consolidation/{cap_id}`                 | Undoes a pairing; offered only before a gate pass exists.                                                                                                                             |
| `SLPA_GATE_PASS`            | `POST /api/nsw/v1/export/service-orders/{slug}/generate-gatepass`            | Container, truck, trailer, driver, agent pass and seal. Issued when the answer has `gate_pass_no`.                                                                                    |
| `REMOTE_FILE_ARCHIVER`      | `GET` on the CMS's links                                                     | Stores copies of the payment slip, receipt and gate pass, and the barcode from its `data:` URI.                                                                                       |

The CMS answers in one envelope: the outcome under `data`, and a top-level `status` of 1 or 0. A refusal carries `error` with `code`, `message` and per-field `details`, which the trader is shown ([`slpa/cms`](../../external-integration/slpa/cms/response.go)). No `SLPA_*` step parks: a refusal or transport error completes the step with the outcome, and the workflow routes on it.

### Authentication

- **Outbound:** OAuth2 client credentials against SLPA's own token server; ThunderID has no part in it. SLPA issues the client ID and secret.
- **Per company:** every call carries the `slpacmsuser-key` header, the key SLPA issues to each registered company. It is stored on the company profile as `data.slpacmsuser_key`, and the artifacts map it into the step input `client_key` ([`ClientKeyHeaders`](../../external-integration/slpa/cms/response.go)). Without it no header is sent and the CMS refuses the call; see [Onboarding](onboarding.md).
- **Inbound:** no token. The CMS signs each webhook with HMAC-SHA256 over the raw body, keyed with a secret agreed with SLPA, in `X-NSW-Signature: sha256=<hex>`; TNSW compares in constant time ([`signature.go`](../../external-integration/slpa/webhook/signature.go)). The secret is `integrations.slpaWebhookSecret`, read from `SLPA_WEBHOOK_SECRET`, and a TNSW-mode server refuses to start without it.

### Events on `POST /webhooks/slpa`

| event                                                                                  | Effect                                                                                                                                                                                                            |
| -------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `service_order.approved_by_accounts_clerk`, `service_order.rejected_to_accounts_clerk` | Completes `slpa-approval--wait` with `decision` `PENDING` and `final` false; the workflow returns to the same wait, so the trader sees the stage.                                                                 |
| `service_order.approved_by_accountant`                                                 | Completes it with `APPROVED`, final.                                                                                                                                                                              |
| `service_order.rejected_by_accounts_clerk`, `service_order.rejected_by_accountant`     | Completes it with `REJECTED`, final.                                                                                                                                                                              |
| `invoice.paid`                                                                         | Completes `slpa-invoice--wait` with `paid`, the receipt number and link, `paid_at`, the amount from `payment_receipt.paid_amount` (the envelope's `total_amount` is ignored), `cusdec_no`, shipper and consignee. |

Every `service_order.*` event also passes `stage`, `cms_status`, `service_order_no` and `decided_at`, and `invoice_no` and `total_amount` when the CMS sends them. Any other event, `invoice.generated` included, gets 400. The handler finds the waiting task in core's task table, `taskflow_tasks`, by the order's `slug` in the task data (`invoice.paid` also matches `service_order_no`), the wait template and state `QUEUED_EXTERNALLY` ([`tasks.go`](../../external-integration/slpa/webhook/tasks.go)). Moving that lookup onto the order's case is tracked in issue #1078.

| Status                   | When                                                        | CMS should     |
| ------------------------ | ----------------------------------------------------------- | -------------- |
| 200 `{"received": true}` | Applied, or a repeat for a wait that finished               | Stop           |
| 400                      | Unreadable JSON or an event not handled here                | Stop           |
| 401                      | Missing or wrong signature, logged as `webhook_auth_failed` | Fix the secret |
| 404                      | No task holds the order                                     | Retry          |
| 409                      | The order is between steps                                  | Retry shortly  |
| 500                      | Any other failure                                           | Not specified  |

TNSW does not retry SLPA webhooks itself; redelivery is the CMS's. They are not on the audit stream, only in the system log (tracked in issue #1203).

> [!WARNING]
> The archiver downloads through the `slpa` service's client, which sends SLPA's token and refuses a link on any scheme or host but the service URL's. Such a step is retried for about a day and then parks, so keep the `slpa` URL on the host the CMS's document links use. The webhook spec also describes a nested invoice shape (`details.invoice_details`) that the handler does not read.

## GovPay+: fees paid by reference number

GovPay+ is an instruction flow. TNSW never calls GovPay+ and there is no redirect or return URL: the payer takes a reference number to their bank's GovPay option, and GovPay+ calls TNSW twice, once to look the reference up and once to report the payment. The gateway is [`external-integration/payment/govpay`](../../external-integration/payment/govpay/README.md), plugged into [`core/payment`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/payment/README.md).

1. A `PAYMENT` step opens a checkout: a `payment_transactions` row with a reference from a `refid` format (the fee's own, or the default `payment_ref` of the issuer `payment.referenceIssuer` names, `TNSW` unless set), payable for 365 days. The step waits in `PENDING_PAYMENT` and shows the instructions.
2. Presentment: GovPay+ calls `POST /api/v1/payments/govpay/validate` (scope `payment-webhooks:validate`). TNSW answers with the fields to show: the reference, the amount and the currency.
3. Update: once paid, GovPay+ calls `POST /api/v1/payments/govpay/webhook` (scope `payment-webhooks:process`). TNSW checks the amount and currency against the checkout, marks it `SUCCESS`, completes the step as the system principal with `payment_status` `success`, and answers with a `paymentData` receipt.

```mermaid
sequenceDiagram
  accTitle: GovPay+ validate and webhook calls
  accDescr: GovPay+ looks a payment reference up on the validate route, then reports the payment on the webhook route, which settles the checkout and completes the PAYMENT step.
  autonumber
  participant Py as Payer<br/>bank, GovPay option
  participant G as GovPay+
  participant A as Payment API<br/>TNSW
  participant T as payment_transactions<br/>Postgres
  participant S as PAYMENT step<br/>PENDING_PAYMENT
  S->>T: PENDING row,<br/>reference
  S->>Py: instructions with the reference
  Py->>G: pays the reference
  G->>A: POST<br/>…/govpay/validate
  A->>T: look up: payable?
  A-->>G: fields to show
  G->>A: POST<br/>…/govpay/webhook
  A->>T: check amount:<br/>SUCCESS
  A->>S: complete: success
  A-->>G: 200, paymentData
```

_Time runs down. TNSW never calls GovPay+. Both GovPay+ calls carry a `GOVPAY_TO_NSW` token and an RSA-wrapped `TransactionKey`, and TNSW encrypts its answers with the same key._

### How a callback is verified

- The route needs a ThunderID token with the scope, and the gateway accepts only the client named in `config.webhook_client_id` (`GOVPAY_TO_NSW`) ([`VerifyWebhook`](../../external-integration/payment/govpay/identity.go)).
- Each call has a fresh 32-character transaction key, RSA-OAEP (SHA-256) encrypted to TNSW's public key in the `TransactionKey` header. Every `data[]` field is AES-256-CBC encrypted with the SHA-256 of that key, the IV being its first 16 bytes ([`crypto.go`](../../external-integration/payment/govpay/crypto.go)). TNSW decrypts the request and encrypts its answer the same way.
- The `subinstId` and `serviceid` GovPay+ posts must match the payee mapping of the fee the reference was issued for, ignoring case.

```http
POST /api/v1/payments/govpay/webhook
Authorization: Bearer <GOVPAY_TO_NSW token>
TransactionKey: <RSA-OAEP, base64>
Content-Type: application/json

{"transactionID": "<id>", "subinstId": "<subinst_id>", "serviceid": "<service_id>",
 "serviceName": "<name>", "data": [{"seq": "<aes>", "paramName": "<aes>", "value": "<aes>"}]}
```

TNSW holds the private key, 2048 bits or more, as `config.private_key`: a `file:` or `env:` reference, never the PEM itself. Without it every callback answers 500; a key that is set but unreadable stops startup. Generate one pair per environment and give GovPay+ the public half; the Helm example mounts the private half from the Secret `govpay-go-private-key` at `/certs/govpay/go_private.pem`.

### Payee mapping

A `PAYMENT` step names its payee as `org_id` and `service_id`, which are the same everywhere. The `govpay` method maps each to the sub-institution and service ids GovPay+ issued for that environment, under `payees.<org_id>.services.<service_id>`, merged over the org's `defaults`; every mapping needs both `subinst_id` and `service_id`, quoted, or startup fails. The examples map `fcau` (`app_fee`), `npqs` (`certificate_fee`, `treatment_fee`), `sltb` (`levy_fee`, `lab_fee`) and `cda` (`app_fee`, `kcfn_fee`) with placeholder ids ([`config.example.yaml`](../../configs/config.example.yaml)).

| Situation                                                                                                                                     | Presentment                 | Update                                                                                                             |
| --------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| No valid token (403 without the route's scope), a client other than `GOVPAY_TO_NSW`, or a transaction key that is missing or does not decrypt | 401                         | 401                                                                                                                |
| Unknown reference                                                                                                                             | 404 `invalid_reference`     | 404                                                                                                                |
| Ids do not match the payee                                                                                                                    | 404 `invalid_reference`     | 500, not settled                                                                                                   |
| The payee's mapping lacks an id, or no private key                                                                                            | 500                         | 500                                                                                                                |
| Already settled, cancelled or past expiry                                                                                                     | 409 `not_payable`           | Settled: 200, ignored. Cancelled: see below. Past expiry: settled as usual, since the update does not check expiry |
| Amount or currency differ from the checkout                                                                                                   | Not checked                 | 422, not settled                                                                                                   |
| Payable, or a valid payment                                                                                                                   | 200 with the fields to show | 200 with the receipt; the step completes                                                                           |

### Cancelling, late payments and reconciliation

A payment step whose `authz` allows it can be left with the `cancel` command, so the payer can pick another method. No payment step in one-trade-artifacts allows it: their `authz` allows only `system`'s `submit` in `PENDING_PAYMENT`, so a checkout stays payable until it is paid or expires. On a step that allows it, the checkout becomes `CANCELLED` and stops being payable, and the step completes with `payment_status` `cancelled`; a cancel after settlement gets 409. If the payer pays the cancelled reference anyway, the row becomes `PAID_AFTER_CANCEL`, completes no step, logs `payment: paid after cancel, refund needed` and is acknowledged.

```mermaid
stateDiagram-v2
  accTitle: GovPay+ checkout states
  accDescr: A checkout moves from PENDING to SUCCESS when paid, to CANCELLED when the payer leaves the step, and from CANCELLED to PAID_AFTER_CANCEL when the cancelled reference is paid anyway.
  direction LR
  state "PAYMENT step" as Step
  Step : opens a checkout
  state "PENDING" as Pending
  Pending : payable 365 days
  state "SUCCESS" as Success
  Success : step completes
  state "CANCELLED" as Cancelled
  Cancelled : step completes
  state "PAID_AFTER_CANCEL" as PaidAfter
  PaidAfter : refund by staff
  Step --> Pending
  Pending --> Success : paid (webhook)
  Pending --> Cancelled : cancel command
  Cancelled --> PaidAfter : paid
```

_The states a GovPay+ checkout can reach in `payment_transactions.status`. Only a PENDING checkout within its expiry is payable on presentment; PAID_AFTER_CANCEL completes no step and needs a refund. The artifacts' payment steps allow no `cancel`, so their checkouts go only from PENDING to SUCCESS._

Staff refund these by the gateway's transaction id:

```sql
SELECT reference_number, org_id, service_id, amount, currency,
       gateway_metadata->>'gateway_transaction_id' AS gateway_transaction_id
FROM payment_transactions
WHERE status = 'PAID_AFTER_CANCEL';
```

There is no reconciliation job. If completing the step fails after a payment is saved as `SUCCESS`, TNSW answers 500 and logs `payment: failed to advance task step`, but GovPay+'s retry finds the row settled and is acknowledged without completing the step, so the step stays in `PENDING_PAYMENT` (tracked in issue #1094). This query lists such payments, with the consignment (`case_id`) and the payment step template of each:

```sql
SELECT p.reference_number, p.amount, p.updated_at,
       t.case_id, t.task_workflow_id, t.active_task_template_id
FROM (SELECT reference_number, amount, updated_at,
             gateway_metadata->>'task_id' AS task_id
      FROM payment_transactions WHERE status = 'SUCCESS') p
JOIN taskflow_tasks t ON t.task_id = p.task_id
WHERE t.state = 'PENDING_PAYMENT';
```

An admin with `consignment:adminwrite` completes each step by hand, giving it the outcome a settled payment produces:

1. Search the `case_id`, which is the consignment ID, at `/admin` and open the consignment's debugger.
2. Expand the fee's task node to show its task workflow (the query's `task_workflow_id`), and find the payment node: the one running the `active_task_template_id` step, still `RUNNING`.
3. Force-park that node with a reason that names the reference. Inside a task workflow this parks only that step, through `POST /api/v1/admin/task/{id}/steps/{stepId}/force-park`.
4. Resolve it `COMPLETE` with a `global_variables_patch` that sets the key in the table below to `"success"`, for example `{"payment.payment_status": "success"}` for the SLTB levy. The patch stands in for the step's output, which a later gateway in the task's workflow or in the flow may read, so a wrong key or value can park a later node or send the payer back to pay again.

| Payment step template                                                                                                                                                                                                            | Patch key                |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ |
| `cda-pay-app-fee--payment`, `cda-lot-adjustment--payment`, `fcau-pay-app-fee--payment`, `npqs-pay-for-treatment--payment`, `npqs-pay-certificate-fee--payment`, `npqs-pay-replacement-fee--payment`, `sltb-pay-lab-fee--payment` | `payment_status`         |
| `cda-kcfn-payment--payment`, `sltb-pay-levy--payment`                                                                                                                                                                            | `payment.payment_status` |

The keys are the targets of `payment_status` in each payment node's `output_mapping`, for example in [`tnsw/sltb/2-levy_payment/workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/sltb/2-levy_payment/workflow.json); check the deployed artifacts before patching. What each resolve action does is in [Deploy and operate](deploy-operate.md), under "Parked workflows and the admin debugger".

Payments are not on the audit stream (tracked in issue #1308). A reference stays payable for a year and does not follow a fee change (tracked in issue #899).

## IPPC ePhyto hub: NPQS certificates

The NPQS flow sends phytosanitary certificates to the importing country's plant protection organisation through the IPPC hub. After the NPQS officer approves transmission in the NPQS instance, TNSW submits the certificate; later steps check delivery and can withdraw it. The task type is `NPQS_EPHYTO_HUB`, core's generic SOAP plugin with TNSW's hub interpreter ([`ephyto/interpreter.go`](../../external-integration/ephyto/interpreter.go)). Each call is a `POST` to the `ippc-hub` URL plus `/DeliveryService`, as `text/xml` with an empty `SOAPAction`.

```mermaid
sequenceDiagram
  accTitle: NPQS certificate delivery through the IPPC hub
  accDescr: After the NPQS officer approves transmission, TNSW delivers the certificate to the IPPC hub over mutual TLS, polls its tracking, and can withdraw it.
  autonumber
  participant N as NPQS instance<br/>officer
  participant E as NPQS_EPHYTO_HUB<br/>TNSW step
  participant H as IPPC hub<br/>ePhyto exchange
  participant I as Importing NPPO<br/>country in To
  N->>E: approve transmit
  E->>H: ValidateAndDeliverEnvelope (70)
  H-->>E: hubDeliveryNumber
  E->>N: notify: submitted
  H-->>I: delivers the envelope
  E->>H: GetEnvelopeTrackingInfo
  H-->>E: HUBTrackingInfo
  E->>H: ValidateAndDeliverEnvelope (40)
```

_Time runs down. Every hub call is a SOAP 1.1 `POST` to `DeliveryService` with the `ippc-hub` client certificate. Calls 6 and 7 run in the certificate status flow, and call 8 only when the certificate is withdrawn._

| operation  | Hub operation                                                                 | Records (output namespace)                                                                               |
| ---------- | ----------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| `submit`   | `ValidateAndDeliverEnvelope`, certificate status 70 (issued)                  | `submitted`, `tracking_number`, `tracking_info`, `error`, `retryable` (true when the hub never answered) |
| `poll`     | `GetEnvelopeTrackingInfo` for the tracking number                             | `delivered` (the tracking info says delivered), `tracking_info`, `error`                                 |
| `withdraw` | `ValidateAndDeliverEnvelope` with the same certificate, status 40 (withdrawn) | `withdrawn`, `tracking_number`, `tracking_info`, `error`                                                 |

The envelope routes from `LK` to the importing country's ISO code, with certificate type 851 (657 for a re-export) and TNSW's certificate number. Its content is the certificate as UN/CEFACT SPSCertificate 17A XML ([`ephyto/spscert`](../../external-integration/ephyto/spscert/certificate.go)). Documents the trader chose to send travel inside it in base64: JPG, GIF, PNG or PDF, at most 3 MB each and 104 MB in all. The hub's `hubDeliveryNumber`, `HUBTrackingInfo`, error message and validation results become the outputs and the trader's message.

Authentication is the mTLS client certificate in the service's `tls` block; a certificate the hub rejects shows as a non-2xx status such as 403. The step never fails: a certificate the hub refuses, or never answered for, sends the flow back to the officer's transmit step, and a failed poll leaves `delivered` false. TNSW only exports: it does not pull envelopes addressed to Sri Lanka.

> [!NOTE]
> The examples point at the IPPC UAT hub; the production hub URL is not in the repository. The certificate is registered with the hub for the NPPO's connection. The Helm example names `/certs/ippc/nppo.crt` and `nppo.key` but mounts no Secret there, so add a volume for them.

## Agency instances: flows out, decisions back

CDA, EFC, FCAU, NPQS and SLTB each run the same backend with `mode: agency` (see [Architecture](architecture.md); [`docs/agency.md`](../../docs/agency.md)). TNSW hands work to an agency by starting one of its flows, and the agency's workflow sends the decision back on a token that names TNSW's waiting step. Both sides use the same ThunderID, each with its own API audience.

```mermaid
sequenceDiagram
  accTitle: Agency flow and decision callback
  accDescr: A TNSW EXTERNAL_REVIEW step starts a flow on the agency with a callback token, and the agency posts its decision back on that token.
  autonumber
  participant R as EXTERNAL_REVIEW<br/>TNSW step
  participant I as ThunderID<br/>shared IdP
  participant A as Agency API<br/>mode: agency
  participant W as Agency workflow<br/>officer task
  participant T as TNSW API<br/>callbacks
  R->>I: token: NSW_TO_FCAU
  R->>A: POST /api/v1/internal/cases/{caseId}/flows
  A-->>R: 200, the flow
  A->>W: start: notification
  W->>W: officer decides
  W->>I: token: FCAU_TO_NSW
  W->>T: POST …/callbacks/{token}
  T->>R: complete the step: approve
  T-->>W: 204
```

_Time runs down, with FCAU as the example. Each side takes a client-credentials token from ThunderID for the other side's API. The callback token names TNSW's waiting step, so a decision can complete only that step._

### Starting an agency flow

A TNSW `EXTERNAL_REVIEW` step posts to the agency's `POST /api/v1/internal/cases/{caseId}/flows` (scope `workflow:inject`), with the consignment's ID as the case, then waits in `QUEUED_EXTERNALLY` ([`external_review.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasktypes/external_review.go)):

```json
{
  "workflowId": "fcau_application_review",
  "flowId": "<taskId>-fcau_application_review",
  "input": { "<field>": "<value>" },
  "callbackToken": "<token naming TNSW's waiting step>",
  "attributes": { "traderCompany": { "name": "<trader company>" } }
}
```

- `workflowId` is the step's `service_workflow_id`; the agency's `flows.clients` must list it for TNSW's client, or the answer is 404 `flow not found`.
- `flowId` is `<taskId>-<workflowId>`, so one TNSW task can start several agency workflows and a retried start names the same flow. A repeat returns the flow already started; the same `flowId` with another case or workflow gets 409.
- `input` is the step's submission. Its declared file fields are sent as read-only file tokens issued to the agency's client, which never expire and which the agency opens through TNSW's storage. The agency's workflow receives it as `notification`, with `taskId` (the flow ID), `consignmentId` and `callbackToken`.

No OpenAPI spec in `api/` covers this route; its contract is [core's caseflow client handler](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/client_handler.go) and `docs/agency.md`.

### Decisions, replies and files back to TNSW

- **Decision:** the agency's `notify_decision` step (`AUTH_API_CALL` on service `tnsw`) posts `{"command": "approve", "payload": {…}}` to TNSW's `POST /api/v1/callbacks/{token}` (scope `task:write`), where `{token}` is the `callbackToken` it was sent. TNSW answers 204, or 409 if that step has moved on, which the agency takes as done. TNSW's step accepts only the commands its `authz` grants the agency's catalog name, such as `"QUEUED_EXTERNALLY": {"approve": ["fcau"]}`, so TNSW's `catalog.clients` must map `fcau` to `FCAU_TO_NSW`.
- **More information:** an agency `EXTERNAL_REVIEW` step replies on TNSW's token with `needs_more_info` and its own token, and TNSW sends the trader's resubmission back on that token. TNSW also calls agency tokens with `AUTH_API_CALL`, for example to close an FCAU review or tell NPQS a certificate was submitted.
- **Files:** an agency keeps no files; its storage proxies TNSW's `/api/v1/storage` routes as the agency's client. Documents an agency generates go to `POST /api/v1/internal/storage` (scope `storage:internalwrite`), which accepts only the types `storage.allowedInternalUploadTypes` grants that client (NPQS: `text/html`).

| Client                                                                  | Held by                           | Calls                                 | Scopes (ThunderID role)                                                                                                                                                       |
| ----------------------------------------------------------------------- | --------------------------------- | ------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `NSW_TO_CDA`, `NSW_TO_EFC`, `NSW_TO_FCAU`, `NSW_TO_NPQS`, `NSW_TO_SLTB` | TNSW, in its `services` entries   | The agency's flow start and callbacks | `workflow:inject`, `task:write` on the agency API (`NswToCdaM2M` and so on)                                                                                                   |
| `CDA_TO_NSW`, `EFC_TO_NSW`, `FCAU_TO_NSW`, `NPQS_TO_NSW`, `SLTB_TO_NSW` | The agency, in its `tnsw` service | TNSW's callbacks and storage          | `consignment:read`, `storage:read`, `storage:write`, `task:write` on the NSW API (`AGENCY_TO_TNSW`); `NPQS_TO_NSW` also `storage:internalwrite` (`AGENCY_TO_TNSW_PRIVILEGED`) |

The agency maps TNSW's client under its own `catalog.clients` as `tnsw`, and its steps that wait for TNSW name `tnsw` in their `authz`. Setting up a new agency end to end is in [Onboarding](onboarding.md).

### When a call between TNSW and an agency fails

A call with no answer, 408, 429 or 5xx is retried for about 24 hours (see [What a failed call does to its step](#what-a-failed-call-does-to-its-step)) and then parks in `AWAITING_ADMIN`. A refusal parks at once: any other 4xx for a flow start or a reply (409 included, since the step it addressed has stopped waiting), and any status but 2xx and 409 for a callback on a token. Parked steps show in the admin debugger with their last error, and `AUTH_API_CALL` logs `api_call: call refused` ([`statusOutcome`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasktypes/api_call.go)). What each status means and how to resolve the step are in [Deploy and operate](deploy-operate.md), under "Parked workflows and the admin debugger".

## Email notifications

Mail is sent by the `notification` step extension, through the providers in `notification.providers` ([`cmd/server/config/notification.go`](../../cmd/server/config/notification.go)). TNSW does not register core's `NOTIFICATION` task type.

| Provider | Sends through                                                     | Keys                                                                                                                                                    |
| -------- | ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `email`  | PingMailer's HTTPS API, which relays to SMTP with an OAuth2 token | `baseURL`, `path` (default `/notify`), `allowInsecureHTTP`, `auth` (an `oauth2` block like a service's), `smtpHost`, `smtpPort`, `sender`, `senderName` |
| `smtp`   | An SMTP server directly, one connection per message               | `host`, `port` (587, 465 or 25), `tlsMode` (`starttls`, `tls`, `none`), `username`, `password`, `sender`, `senderName`                                  |
| `sms`    | The GovSMS V1 API                                                 | `baseURL`, `userName`, `password`, `sidCode`                                                                                                            |

Set `email` or `smtp`, not both. With no provider the server logs `notifications disabled` and sends nothing; the examples leave the section commented out, while the Helm example sets `email` and `sms`.

A step sends mail when its template declares the extension, normally in the `POST_RESUME` phase, with `channel` and either inline `subject`, `body` and `html_body` or a `template_id` naming a `generic_template` artifact with Go-template fields. The recipient is the completing step's form field `notifyRecipient`; without one nothing is sent. A failed send is logged and not retried, and never stops the step.

In one-trade-artifacts one step sends mail: when a trader submits the CHA selection, `trade-cha-selection--notification` goes to the trader company's `contact_email`, which the trade workflow maps into `notifyRecipient` ([`tnsw/trade/1-cha_selection`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/1-cha_selection/userinput.json)). No artifact sends SMS.

## Credentials each integration needs

Names only; the values live in Kubernetes Secrets. The full inventory, with the Secret keys and Helm wiring, is in [Configuration](configuration.md).

| Integration              | Credential                                             | Issued by                                                        | Where TNSW reads it                                                                                                   |
| ------------------------ | ------------------------------------------------------ | ---------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| SLC Edge, outbound       | OAuth2 client ID and secret                            | The SLC Edge side                                                | `customs-asycuda` entry; `M2M_NSW_TO_ASYCUDA_SECRET`                                                                  |
| SLC Edge, inbound        | Client `SLCE_TO_NSW` and its secret                    | TNSW's ThunderID, handed to SLC Edge                             | No secret in TNSW's config. `catalog.clients` names the client as `slce`; the route checks only `slce-webhooks:write` |
| SLPA, outbound           | OAuth2 client ID and secret                            | SLPA's token server                                              | `slpa` entry; `M2M_NSW_TO_SLPA_SECRET`                                                                                |
| SLPA, per company        | `slpacmsuser-key`                                      | SLPA, one per registered company                                 | Company profile `data.slpacmsuser_key`                                                                                |
| SLPA, inbound            | HMAC signing secret                                    | Agreed with SLPA                                                 | `integrations.slpaWebhookSecret`; `SLPA_WEBHOOK_SECRET`                                                               |
| GovPay+                  | Client `GOVPAY_TO_NSW` and its secret; an RSA key pair | TNSW's ThunderID; the operator, who gives GovPay+ the public key | `config.webhook_client_id`; `config.private_key` from the Secret `govpay-go-private-key`                              |
| GovPay+                  | Sub-institution and service ids per fee                | GovPay+, per environment                                         | `payees` of the `govpay` method                                                                                       |
| IPPC hub                 | Client certificate and key                             | The operator; registered with the hub                            | `ippc-hub` entry, `tls`                                                                                               |
| Agencies, TNSW to agency | `NSW_TO_<AGENCY>` secret                               | ThunderID                                                        | `M2M_NSW_TO_<AGENCY>_SECRET`                                                                                          |
| Agencies, agency to TNSW | `<AGENCY>_TO_NSW` secret                               | ThunderID                                                        | The agency's config, `M2M_<AGENCY>_TO_NSW_SECRET`; TNSW maps the client ID in `catalog.clients`                       |
| Email and SMS            | PingMailer OAuth2 secret, SMTP or GovSMS password      | The mail and SMS services                                        | `NOTIFICATION_EMAIL_CLIENT_SECRET`, `NOTIFICATION_SMTP_PASSWORD`, `NOTIFICATION_SMS_PASSWORD`                         |

## Test doubles and how to run them

### Replay tests

The replay harness in [`test/e2e/replay`](../../test/e2e/replay/README.md) runs the whole app in process, with tokens minted by a local JWKS server, and stands in for two integrations:

- **Mock agency** (`mockagency_test.go`, configured by `configs/agencies/fcau.json`): receives TNSW's `POST /api/v1/internal/cases/{caseId}/flows` and, at a flow's `callback` step, posts the decision to `/api/v1/callbacks/{token}` on the token it was sent, as `FCAU_TO_NSW`.
- **Mock gateway** (`mockgateway_test.go`, `configs/payments/govpay.json`): finds the checkout in the database, encrypts an update with the GovPay+ scheme to a key pair minted for the run, and posts it as `GOVPAY_TO_NSW`.

The flows are `consignment_flows.json`, `fcau_application_approve.json` and `trade_up_to_hscode.json`. There is no stand-in for SLC Edge, SLPA or the IPPC hub. Run `make deps`, then `make test-e2e`, which stops the `api` container; see [Build and release](build-release.md).

### The local stack

`make dev` runs the five agencies as real agency-mode instances, so the agency integration needs no mock locally. The `customs-asycuda` and `slpa` services point at placeholder hosts, so their calls fail. `ippc-hub` points at the UAT hub and needs a certificate registered there, in `certs/ippc`. Callbacks can be posted by hand. An SLPA one needs only the shared secret:

```bash
BODY='{"event":"invoice.paid","slug":"<slug>","payment_receipt":{"paid_amount":15000,"payment_receipt":"<receipt-no>"}}'
SIG=$(printf '%s' "$BODY" | openssl dgst -sha256 -hmac "$SLPA_WEBHOOK_SECRET" | sed 's/^.* //')
curl -X POST http://localhost:8080/webhooks/slpa \
  -H 'Content-Type: application/json' -H "X-NSW-Signature: sha256=$SIG" -d "$BODY"
```

An SLC Edge callback needs a token for `SLCE_TO_NSW` (see [ThunderID](thunderid.md)) and a body like the spec's examples.

> [!WARNING]
> The plain `curl` under "Simulating a payment webhook" in `README.md` is refused: the route needs a `GOVPAY_TO_NSW` token and an encrypted body. Use the replay mock gateway or the GovPay+ mock below.

### Mock services for manual tests

The private repository `OpenNSW/external-integrations-sandbox` holds stand-ins and clients for manual tests; ask the OpenNSW maintainers for access.

| Directory        | What it is                                                                                                    | Use with TNSW                                                                                                                                                     | Run                                                                                                          |
| ---------------- | ------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `govpay/server`  | A GovPay+ mock with a web UI on port 9091: enter a reference, see the presentment fields, confirm the payment | Calls TNSW's validate and webhook routes, encrypted, as `GOVPAY_TO_NSW`. Copy TNSW's `certs/govpay/go_public.pem` (from `make setup`) to its `keys/go_public.pem` | `docker compose up --build`; set TNSW's URL in the Settings tab                                              |
| `customs/server` | An in-memory SLC Edge mock that emits lifecycle callbacks                                                     | Not usable as is: its paths (`/customs-declarations/v1`, `/cargo-dispatch-notes/v1`) are not the ones TNSW calls                                                  | `go run . -no-auth -tick 1s -webhook-url <url>`                                                              |
| `ippc`           | A command-line client for the IPPC UAT hub                                                                    | Checks a certificate and the hub connection outside TNSW                                                                                                          | `./scripts/generate-cert.sh`, register it, then `go run ./cmd/exporter -in testdata/sample_input.json -send` |

## Known gaps in the integrations

| Gap                                                                                   | Tracked in                    |
| ------------------------------------------------------------------------------------- | ----------------------------- |
| Held SLC Edge callbacks are lost on a restart                                         | Issue #1335                   |
| A GovPay+ settlement whose step completion fails leaves the step in `PENDING_PAYMENT` | Issue #1094                   |
| Payments and SLPA webhooks are not on the audit stream                                | Issues #1308, #1203           |
| A CDN cancelled in TNSW stays registered in ASYCUDA World                             | Known issue in `CHANGELOG.md` |
| CusDec scanned documents are not checked to be PDFs                                   | Issue #816                    |
| A payment reference does not follow a fee change for its year of validity             | Issue #899                    |
| The SLPA webhook reads core's task table directly                                     | Issue #1078                   |
| There is no written SLC Edge connection guide                                         | Issue #692                    |
| The SLC Edge and SLPA callback specs lag their handlers                               | The warnings above            |
