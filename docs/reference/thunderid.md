# ThunderID

ThunderID signs everyone in; keep its resources in Git. ThunderID 1.1.0 signs people in to the trader and agency portals and issues every access token that the TNSW and agency APIs accept. This page covers TNSW's identity model, the token claims TNSW reads, how ThunderID runs, and how to keep every ThunderID resource as YAML in Git and apply it through the import API, without the Console. Two rules shape all of it: token scopes come only from role grants, and an import creates and updates but never deletes.

## What ThunderID does for TNSW

ThunderID has three jobs. It is the OpenID Connect provider the portals sign in with. It is the OAuth 2.0 authorization server for the NSW API and for each agency API, each registered as a resource server. It also issues client-credentials tokens to machine clients. The backends check its tokens against its published keys (JWKS) and get their own outbound tokens from its token endpoint, `/oauth2/token`.

| Caller                                 | Client ID            | Grant                                                | Token is for (`resource`)                          | Configured in                              |
| -------------------------------------- | -------------------- | ---------------------------------------------------- | -------------------------------------------------- | ------------------------------------------ |
| People in the trader portal            | `TRADER_PORTAL_APP`  | `authorization_code` with PKCE, then `refresh_token` | NSW API, `https://api.nsw-srilanka.local`          | The portal's runtime config (`IDP_*` keys) |
| Officers in an agency portal           | `OGA_PORTAL_APP_<A>` | Same                                                 | The agency API, `https://api.<a>.nsw-agency.local` | `configs/agency/<a>/portal-config.js`      |
| An agency backend calling TNSW         | `<A>_TO_NSW`         | `client_credentials`                                 | NSW API                                            | The agency's `services` entry `tnsw`       |
| TNSW calling an agency                 | `NSW_TO_<A>`         | `client_credentials`                                 | The agency API                                     | TNSW's `services[].auth.oauth2`            |
| SLC Edge calling `POST /webhooks/slce` | `SLCE_TO_NSW`        | `client_credentials`                                 | NSW API                                            | The SLC Edge side                          |
| GovPay calling the payment webhooks    | `GOVPAY_TO_NSW`      | `client_credentials`                                 | NSW API                                            | The GovPay side                            |

`<A>` stands for CDA, EFC, FCAU, NPQS or SLTB throughout this page, and `<a>` for its lower-case handle. Some integrations sit outside this model: SLPA signs its webhooks with a shared secret and issues TNSW's outbound SLPA token from its own OAuth 2.0 server, the IPPC hub authenticates TNSW by client certificate, and no bootstrap document declares a client for the outbound `customs-asycuda` service, whose token URL and client the deployment configures. [Integrations](integrations.md) covers all three.

People get their tokens through a portal with the authorization code grant and PKCE; machine clients use the client credentials grant. Both tokens are checked the same way by the API that receives them.

```mermaid
sequenceDiagram
  accTitle: Portal sign-in with PKCE and an API call
  accDescr: The portal gets an authorization code with PKCE from ThunderID, swaps it for tokens, and calls the TNSW API, which checks the token against ThunderID keys.
  autonumber
  participant P as Portal in the browser
  participant I as ThunderID
  participant A as TNSW API
  P->>I: GET /oauth2/authorize<br/>client_id, PKCE, scope, resource
  I->>I: person signs in
  I-->>P: redirect to APP_URL with code
  P->>I: POST /oauth2/token<br/>code, code_verifier
  I-->>P: access, ID and refresh tokens<br/>aud, scope, roles, ouHandle
  P->>A: API call, Bearer access token
  A->>I: GET /oauth2/jwks<br/>cached for 5 minutes
  I-->>A: signing keys
  A->>A: check iss, aud, exp, scope
  A-->>P: response for the ouHandle company
```

_The trader portal signing a person in with the authorization code grant and PKCE, then calling TNSW. Time runs down; dashed arrows are replies. An agency portal does the same against its agency API._

```mermaid
sequenceDiagram
  accTitle: Machine client token and API call
  accDescr: A machine client gets a client-credentials token for one API from ThunderID and calls that API with it.
  autonumber
  participant M as Machine client<br/>e.g. CDA_TO_NSW, NSW_TO_CDA
  participant I as ThunderID
  participant A as Called API<br/>TNSW or an agency
  M->>I: POST /oauth2/token<br/>client_credentials, Basic auth<br/>scope, resource
  I->>I: keep the scopes that<br/>the client's roles grant
  I-->>M: access token<br/>aud = identifier, 3600 s
  M->>A: API call, Bearer access token
  A->>A: check iss, aud, scope<br/>and client_id
  A-->>M: response
```

_A machine client calling TNSW or an agency API. It names the API with `resource`, and the token carries only the scopes its roles grant there. The API checks the token as in the portal sequence._

- **Pinned version:** `ghcr.io/thunder-id/thunderid:1.1.0`. The image tag has no `v`; the upstream Git tag is `v1.1.0`.
- **Where it is pinned:** Only in [`compose.yml`](../../compose.yml), on all three IdP services: `thunderid-db-init`, `thunderid-setup` and `thunderid`. The Helm chart does not deploy ThunderID, so a deployment runs it separately and pins its own tag.
- **Files:** [`idp/README.md`](../../idp/README.md), [`idp/bootstrap/`](../../idp/bootstrap), [`idp/deployment.yaml`](../../idp/deployment.yaml), [`idp/.env.example`](../../idp/.env.example)

## The TNSW identity model

The model is a set of ThunderID documents in [`idp/bootstrap/`](../../idp/bootstrap), which compose applies to the local IdP. Their values are for local development: fixed client IDs, one shared client secret, sample users and localhost URIs. A shared environment needs the same resources with its own URLs and secrets; [the sync pipeline](#a-sync-pipeline) shows how.

| File                                                                             | Declares                                                                                                                                                                                                                                                                                                 | Needs             |
| -------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------- |
| [`10-nsw-platform.yaml`](../../idp/bootstrap/10-nsw-platform.yaml)               | OUs `tnsw`, `government-organization` and `private-sector`; the three user types; the NSW API; roles `Trader`, `CHA`, `NSW Admin`, `SLCE Webhook` and `Payment Webhook`; groups `Traders`, `CHA` and `NSW Admins`; applications `TraderApp`, `SLCE to NSW` and `GOVPAY to NSW`; the `cors` server config | Nothing of TNSW's |
| [`15-tnsw-agency-clients.yaml`](../../idp/bootstrap/15-tnsw-agency-clients.yaml) | The five `<A>_TO_NSW` clients and the roles `AGENCY_TO_TNSW` and `AGENCY_TO_TNSW_PRIVILEGED`                                                                                                                                                                                                             | The platform file |
| [`20-agency-<a>.yaml`](../../idp/bootstrap/20-agency-cda.yaml), one per agency   | The agency's OU and API; its officer, admin and staff roles with their groups; its portal application; the `NSW_TO_<A>` client and its role                                                                                                                                                              | The platform file |
| [`90-sample-data.yaml`](../../idp/bootstrap/90-sample-data.yaml)                 | Two sample company OUs, 31 users, and the members of all 29 groups                                                                                                                                                                                                                                       | Every other file  |

In total: 10 OUs (two of them sample companies), 3 user types, 6 resource servers, 38 roles, 29 groups, 18 applications, one server config and 31 sample users.

```mermaid
flowchart LR
  accTitle: TNSW identity model, private-sector and tnsw OUs
  accDescr: People reach roles through groups, machine clients hold roles directly, and each role grants scopes on one resource server, across organization units.
  subgraph priv["private-sector OU"]
    subgraph comp["company OUs"]
      CU["Company<br/>users"]
    end
    TG["Traders group"]
    CG["CHA group"]
  end
  subgraph tnsw["tnsw OU"]
    TA["TraderApp"]
    AG["NSW Admins<br/>group"]
    IM["Inbound<br/>M2M clients"]
    TR["Trader role"]
    CR["CHA role"]
    AR["NSW Admin<br/>role"]
    KR["Client roles"]
    NA["NSW API<br/>15 scopes"]
  end
  CU -->|member of| TG
  CU --> CG
  TG -->|holds role| TR
  CG --> CR
  AG --> AR
  IM --> KR
  TR -->|grants| NA
  CR --> NA
  AR --> NA
  KR --> NA
  TA -.->|requests scopes| NA
```

```mermaid
flowchart TD
  accTitle: TNSW identity model, an agency OU
  accDescr: People reach roles through groups, machine clients hold roles directly, and each role grants scopes on one resource server, across organization units.
  subgraph gov["government-organization OU"]
    subgraph cda["agency OU cda; every agency OU has the same shape"]
      CP["CDAPortalApp"]
      OU["Officer users"]
      OG["CDA Officers group"]
      OR["CDA Officer role"]
      NC["NSW_TO_CDA"]
      MR["NswToCdaM2M role"]
      CA["CDA API<br/>9 scopes"]
    end
  end
  CP -.->|requests scopes| CA
  OU --> OG
  OG --> OR
  OR --> CA
  NC --> MR
  MR --> CA
```

_Users reach roles through groups, machine clients hold roles directly, and each role grants scopes on one resource server, across OUs. The first part shows the private-sector and tnsw OUs, the second the government-organization OU. Dashed arrows show which API each portal asks for; the CDA OU stands for every agency OU._

### Organization units

| OU                         | Handle                               | Parent                    | Holds                                                                                                                                                      |
| -------------------------- | ------------------------------------ | ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| TNSW                       | `tnsw`                               | Root                      | The NSW API and its roles, every client that calls it, the `NSW Admins` group and the `Admin_User` type                                                    |
| Government Organization    | `government-organization`            | Root                      | The `Government_User` type and the agency OUs                                                                                                              |
| CDA, EFC, FCAU, NPQS, SLTB | `cda`, `efc`, `fcau`, `npqs`, `sltb` | `government-organization` | Each agency's API, roles, groups, officers, portal application and `NSW_TO_<A>` client                                                                     |
| Private Sector             | `private-sector`                     | Root                      | The `Private_User` type and the `Traders` and `CHA` groups                                                                                                 |
| One per company            | For example `adam-pvt-ltd`           | `private-sector`          | The company's users. The handle becomes the token's `ouHandle`, which TNSW matches to the company record                                                   |
| Default                    | `default`                            | Root                      | The image's own resources: the admin user, the `Administrators` group and `Administrator` role, the `System` resource server and the `Console` application |

A role sits in the OU of the API it grants on, not with the people who hold it: `Trader` and `CHA` are in `tnsw`, their groups in `private-sector`. ThunderID does not require a role, its assignees and its resource server to share an OU.

### User types

`Admin_User` (in `tnsw`), `Government_User` (in `government-organization`) and `Private_User` (in `private-sector`) share one schema, with category `user` and `username` as the display attribute.

| Attribute                   | Rules                                                                                                   |
| --------------------------- | ------------------------------------------------------------------------------------------------------- |
| `username`                  | Required, unique                                                                                        |
| `password`                  | A credential; `required: false`, because a password set under `credentials` does not satisfy `required` |
| `email`                     | Required, unique, must match an email pattern                                                           |
| `phone_number`              | Optional; a Sri Lankan number matching `^(?:0\|\+94\|94)?[1-9]\d{8}$`                                   |
| `given_name`, `family_name` | Optional                                                                                                |

### Resource servers and scopes

Each API is a resource server with the delimiter `:`. A scope is `resource:action`, and a child resource adds its parent's handle: `flow` under `consignment` gives `consignment:flow:write`.

| Resource server                                | Identifier (token `aud`)           | OU           | Scopes                                                                                                                                                                                                                                                                                                                    |
| ---------------------------------------------- | ---------------------------------- | ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| NSW API                                        | `https://api.nsw-srilanka.local`   | `tnsw`       | `consignment:read`, `consignment:write`, `consignment:adminread`, `consignment:adminwrite`, `consignment:flow:write`, `task:read`, `task:write`, `company:read`, `profile:read`, `storage:read`, `storage:write`, `storage:internalwrite`, `slce-webhooks:write`, `payment-webhooks:validate`, `payment-webhooks:process` |
| CDA API, EFC API, FCAU API, NPQS API, SLTB API | `https://api.<a>.nsw-agency.local` | The agency's | `consignment:read`, `consignment:adminread`, `consignment:adminwrite`, `task:read`, `task:write`, `profile:read`, `storage:read`, `storage:write`, `workflow:inject`                                                                                                                                                      |

The agency APIs reuse the NSW API's scope names. They cannot collide, because a token is bound to one resource server and narrowed to its scopes. Identifiers are opaque absolute URIs that nothing dereferences, and each must equal its backend's `authn.audience`. The backend's scope names are in [`internal/scopes/scopes.go`](../../internal/scopes/scopes.go); [API](api.md) maps every route to its scope.

### Roles and groups

| Role                                                                         | OU           | Grants                                                                                                                                                                 | Assigned to                        |
| ---------------------------------------------------------------------------- | ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------- |
| `Trader`                                                                     | `tnsw`       | NSW API: `company:read`, `consignment:read`, `consignment:write`, `consignment:flow:write`, `profile:read`, `storage:read`, `storage:write`, `task:read`, `task:write` | Group `Traders`                    |
| `CHA`                                                                        | `tnsw`       | The same as `Trader` without `consignment:write`                                                                                                                       | Group `CHA`                        |
| `NSW Admin`                                                                  | `tnsw`       | NSW API: `consignment:adminread`, `consignment:adminwrite`, `profile:read`                                                                                             | Group `NSW Admins`                 |
| `AGENCY_TO_TNSW`                                                             | `tnsw`       | NSW API: `consignment:read`, `storage:read`, `storage:write`, `task:write`                                                                                             | The five `<A>_TO_NSW` applications |
| `AGENCY_TO_TNSW_PRIVILEGED`                                                  | `tnsw`       | NSW API: `storage:internalwrite`                                                                                                                                       | `NPQS_TO_NSW`                      |
| `SLCE Webhook`                                                               | `tnsw`       | NSW API: `slce-webhooks:write`                                                                                                                                         | `SLCE_TO_NSW`                      |
| `Payment Webhook`                                                            | `tnsw`       | NSW API: `payment-webhooks:process`, `payment-webhooks:validate`                                                                                                       | `GOVPAY_TO_NSW`                    |
| `<A> Officer`                                                                | The agency's | Agency API: `consignment:read`, `profile:read`, `storage:read`, `storage:write`, `task:read`, `task:write`                                                             | Group `<A> Officers`               |
| `<A> Admin`                                                                  | The agency's | Agency API: `consignment:adminread`, `consignment:adminwrite`, `profile:read`                                                                                          | Group `<A> Admins`                 |
| `NswToCdaM2M`, `NswToEfcM2M`, `NswToFcauM2M`, `NswToNpqsM2M`, `NswToSltbM2M` | The agency's | Agency API: `task:write`, `workflow:inject`                                                                                                                            | That agency's `NSW_TO_<A>`         |

Staff roles grant the officer role's scopes, each through a group named in the plural. CDA has ten, all prefixed `CDA`: Application Reviewing Officer, Payment Confirming Officer, Technical Support Officer, Quality Certificate Authorizing Officer, Processing Division Senior Officer, Marketing Division Senior Officer, ASYCUDA Green Check Officer, and In Lieu versions of the first, fourth and seventh. FCAU has Director, Assistant Director and Food and Drugs Inspector (prefixed `FCAU`); NPQS has `NPPO Assistant`, `NPPO Inspector` and `NPPO Officer`. People get roles only through groups.

### Applications

| Application                                                                       | Client ID                      | OU           | Type    | Local redirect URI                               | Allowed user types           |
| --------------------------------------------------------------------------------- | ------------------------------ | ------------ | ------- | ------------------------------------------------ | ---------------------------- |
| `TraderApp`                                                                       | `TRADER_PORTAL_APP`            | `tnsw`       | Browser | http and https on `localhost:5173`               | `Private_User`, `Admin_User` |
| `NPQSPortalApp`, `FCAUPortalApp`, `CDAPortalApp`, `EfcPortalApp`, `SLTBPortalApp` | `OGA_PORTAL_APP_<A>`           | The agency's | Browser | Ports 5174, 5175, 5176, 5178, 5179 in that order | `Government_User`            |
| `SLCE to NSW`, `GOVPAY to NSW`                                                    | `SLCE_TO_NSW`, `GOVPAY_TO_NSW` | `tnsw`       | M2M     | None                                             | None                         |
| `<A>_TO_NSW_M2M`, five                                                            | `<A>_TO_NSW`                   | `tnsw`       | M2M     | None                                             | None                         |
| `NSW_TO_<A>_M2M`, five                                                            | `NSW_TO_<A>`                   | The agency's | M2M     | None                                             | None                         |

The browser applications are public clients: `authorization_code` and `refresh_token`, response type `code`, PKCE required, auth method `none`. Access and ID tokens last 3600 seconds, refresh tokens 86400. Access tokens carry `email`, `phone_number`, `family_name`, `given_name`, `groups`, `roles`, `ouHandle`, `ouId`, `ouName` and `username`; the ID token carries the same without `phone_number`. Their scope claims map `ou` to `ouId` and `ouHandle`, `role` to `roles`, `group` to `groups`, `profile` to `given_name` and `family_name`, `email` to `email` and `phone` to `phone_number`.

The M2M applications use `client_credentials` with `client_secret_basic` and get 3600-second tokens; each lists the scopes its role grants. Every application points at the image's flows by ID: authentication `01900000-0000-7000-8000-000000000061` (handle `default-flow`), registration `…064` and recovery `…067` (both disabled) and sign-out `…06a`. The browser applications use the `classic` theme, `…073`. TNSW declares no flows of its own.

### Sample data

`90-sample-data.yaml` adds two companies under `private-sector`, ADAM PVT LTD (`adam-pvt-ltd`) and EDWARD PVT LTD (`edward-pvt-ltd`), and 31 users whose password is `SAMPLE_USER_PASSWORD`. It sets memberships by re-declaring each group with `members`.

| Users                                                                                 | Type and OU                                                      | Groups                                                                                 |
| ------------------------------------------------------------------------------------- | ---------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| `nswadmin`                                                                            | `Admin_User`, `tnsw`                                             | `NSW Admins`                                                                           |
| Four trader users                                                                     | `Private_User`: three in `adam-pvt-ltd`, one in `edward-pvt-ltd` | ADAM: one in `Traders` and `CHA`, one in `CHA`, one in `Traders`. EDWARD: one in `CHA` |
| `cda_officer`, `efc_officer`, `fcau_officer`, `npqs_officer`, `sltb_officer`          | `Government_User`, the agency's OU                               | `<A> Officers`; `cda_officer` is also in all ten CDA staff groups                      |
| `cda_admin`, `efc_admin`, `fcau_admin`, `npqs_admin`, `sltb_admin`                    | `Government_User`, the agency's OU                               | `<A> Admins`                                                                           |
| Ten CDA staff users, from `cda_application_reviewer` to `cda_asycuda_officer_in_lieu` | `Government_User`, `cda`                                         | One CDA staff group each                                                               |
| `nppo_assistant`, `nppo_inspector`, `nppo_officer`                                    | `Government_User`, `npqs`                                        | `NPPO Assistants`, `NPPO Inspectors`, `NPPO Officers`                                  |
| `fcau_director`, `fcau_assistant_director`, `fcau_food_drugs_inspector`               | `Government_User`, `fcau`                                        | `FCAU Directors`, `FCAU Assistant Directors`, `FCAU Food and Drugs Inspectors`         |

## What TNSW reads from tokens

The backend checks bearer tokens in [`core/platform/authn`](https://github.com/OpenNSW/core/blob/ae68af6d5868ce16dfe5078adc9b2ac0b3cbe087/platform/authn/principal.go), the only package allowed to import the token library [`core/authn`](https://github.com/OpenNSW/core/blob/ae68af6d5868ce16dfe5078adc9b2ac0b3cbe087/authn/token_parser.go) (v0.4.0). An agency backend applies the same checks with its own audience.

ThunderID binds every access token to one resource server and keeps only the requested scopes that a role grants there. The application's own `scopes` list plays no part ([Behaviours that surprise people](#behaviours-that-surprise-people)).

```mermaid
flowchart TD
  accTitle: Access token audience and scopes
  accDescr: ThunderID binds a token to one resource server, narrows the requested scopes to that server, and keeps only those a role grants to the user or client.
  App["application scopes<br/>list: not consulted"]
  Req["Token request<br/>scope and resource"] --> Bind["Bind one resource server<br/>resource = its identifier"]
  Bind --> Narrow["Narrow to its permissions<br/>other scopes dropped"]
  Narrow --> Keep["Keep what roles grant<br/>roles of the user or client"]
  Keep --> Tok["Access token<br/>aud = identifier"]
  Bind -->|no match| Inv["invalid_target<br/>token refused"]
  subgraph assigned["role assigned to"]
    User["User"]
    Group["Group"]
    M2M["M2M client"]
  end
  User -->|member of| Group
  User --> Role
  Group --> Role
  M2M --> Role
  Role["Role<br/>permissions on<br/>resource servers"] -->|grants| Keep
```

_How ThunderID decides an access token's audience and scopes. Read the left column top to bottom; the right side shows where role grants come from. A request with no API scope is not bound to a server and gets no API scopes; a person's token also keeps its OIDC scopes._

The backend then checks these claims:

| Claim or check              | Rule                                                                                                                                                                            | Set by                                                                              |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| Signature                   | RS256, RS384 or RS512, with a `kid` header. Keys come from the JWKS, cached for 5 minutes and fetched again once when a `kid` is unknown, so a new signing key needs no restart | `authn.jwksURL`                                                                     |
| `iss`                       | Exact match                                                                                                                                                                     | `authn.issuer`, equal to ThunderID's `server.public_url` (or `jwt.issuer` when set) |
| `aud`                       | Must contain the API's identifier                                                                                                                                               | `authn.audience`                                                                    |
| `exp`                       | Required; 30 seconds of leeway                                                                                                                                                  | Fixed                                                                               |
| `client_id`                 | Required on every token; identifies a machine caller                                                                                                                            | `catalog.clients` maps logical names to these IDs                                   |
| `grant_type`                | `authorization_code` makes a person, `client_credentials` a machine; any other value is refused with 401. A refreshed token keeps `authorization_code`                          | Fixed                                                                               |
| `sub`                       | Required for a person; kept as the IdP's user ID                                                                                                                                | Fixed                                                                               |
| `scope`                     | Space-separated; each route requires one scope ([API](api.md))                                                                                                                  | Role grants in ThunderID                                                            |
| `roles`                     | An array of role names; absent means no roles, and any other shape is refused. The claim name is always `roles`                                                                 | Role names in `catalog.roles` and in agency task rules                              |
| `email`, `ouId`, `ouHandle` | Required on a person's token, which is refused with 401 without them. `ouHandle` selects the person's company                                                                   | The application's access-token attributes                                           |
| `phone_number`              | Read when present                                                                                                                                                               | Same                                                                                |
| Any other claim             | Read only when listed                                                                                                                                                           | `authn.extraUserClaims`, `authn.extraClientClaims`                                  |

The portals sign in with `@opennsw/auth` 0.1.1 on `oidc-client-ts` 3.5.0 ([`oidcUserManager`.ts](../../portals/apps/trader-app/src/oidcUserManager.ts)). `IDP_BASE_URL` is the OIDC authority, `IDP_CLIENT_ID` the client, `APP_URL` the redirect and post-logout URI, `IDP_SCOPES` the scopes requested, and `IDP_EXTRA_QUERY_PARAMS` carries `resource=<API identifier>` on `/authorize`. The portal shows a screen only when the token response's `scope` holds that screen's scope. `IDP_ROLE_CLAIM_NAME` (default `roles`) names the ID-token claim the user menu reads, and `IDP_ROLE_LABELS` lists the roles it shows. The backend always reads `roles` from the access token and ignores both. Their values per deployment are in [Configuration](configuration.md).

> [!WARNING]
> TNSW sets no default resource server, on purpose: a caller that omits `resource` gets `invalid_target` instead of a token with its scopes silently removed. Every caller sends `resource`, the sync client below included. The Console's resource-server wizard pre-ticks "Make this the default resource server" when none is set; leave it unticked ([`idp/README.md`](../../idp/README.md)).

## Running ThunderID

### How compose starts it

1. `thunderid-db-init` copies the image's SQLite files into the `thunderid-db` volume, only when `configdb.db` is missing.
2. `thunderid-setup` runs `./setup.sh` with `idp/.env`. It creates any missing key material in the `thunderid-certs` and `thunderid-secrets` volumes, then runs the in-process bootstrap over `/opt/thunderid/bootstrap`: the image's `01-default-resources.yaml` and `02-server-configurations.yaml`, plus `idp/bootstrap` mounted read-only as `bootstrap/nsw/`. It exits non-zero if any document fails.
3. `thunderid` starts (the image's `./start.sh`) once setup has succeeded. It mounts the keys read-only, listens on 8090, publishes `127.0.0.1:${IDP_PORT:-8090}`, and is healthy when `GET /health/readiness` answers.

Setup runs on every `docker compose up` and applies every document again as an upsert. To start from scratch, remove the three volumes as `idp/README.md` shows.

### deployment.yaml

[`idp/deployment.yaml`](../../idp/deployment.yaml) overrides only what TNSW needs; the rest comes from the image's [`config/default.json`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/cmd/server/config/default.json). ThunderID decodes it strictly and fills `{{.NAME}}` from the environment: an unknown key or an unset variable stops startup. A `file://` value is read from that file.

| Key                                  | Value                                             | Why                                                                                                                                                   |
| ------------------------------------ | ------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `server.public_url`                  | `http://localhost:8090`                           | The browser-facing URL and the tokens' `iss`. `setup.sh` reads it with `grep` to build the Console's URLs, so it must be a literal, not a placeholder |
| `server.hostname`, `server.port`     | `0.0.0.0`, `8090`                                 | Bind address                                                                                                                                          |
| `server.http_only`                   | `true`                                            | Plain HTTP, for local development only                                                                                                                |
| `server.security.direct_auth_secret` | `file://config/secrets/direct_auth_secret`        | Generated by `setup.sh`; gates ThunderID's Direct API, which TNSW does not use                                                                        |
| `email.smtp.*`                       | `{{.SMTP_HOST}}` and the other `SMTP_*` variables | ThunderID's own email                                                                                                                                 |
| `passkey.allowed_origins`            | `http://localhost:8090`                           | Passkey origins                                                                                                                                       |

From the defaults come four SQLite databases under `database/` (`configdb.db`, `runtime_transient.db`, `entitydb.db`, `runtime_persistent.db`), `jwt.preferred_key_id: default-key` (the RSA key), an in-memory cache, and the store mode `composite` for every resource type (see [read-only mode](#read-only-declarative-mode)).

### Environment

| Variable (`idp/.env`)                                                                                                 | Purpose                                                                                                                                  |
| --------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| `ADMIN_USERNAME`                                                                                                      | The Console admin's username, from the image's admin user document; default `admin`                                                      |
| `ADMIN_PASSWORD` (secret)                                                                                             | The Console admin's password. If it is unset, `setup.sh` generates one, prints it once, and sets a new one on every run                  |
| `SAMPLE_USER_PASSWORD` (secret)                                                                                       | Every sample user's password                                                                                                             |
| `M2M_CLIENT_SECRET` (secret)                                                                                          | Every M2M client's secret in the local bootstrap. TNSW's `M2M_NSW_TO_<A>_SECRET` and each agency's `M2M_<A>_TO_NSW_SECRET` must equal it |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_FROM_ADDRESS`, `SMTP_ENABLE_START_TLS`, `SMTP_ENABLE_AUTHENTICATION` | ThunderID's mail settings; all must be set because `deployment.yaml` has placeholders for them                                           |
| `SMTP_PASSWORD` (secret)                                                                                              | The SMTP password                                                                                                                        |
| `IDP_PORT` (compose, not `idp/.env`)                                                                                  | The host port; default 8090                                                                                                              |

The full secrets inventory, TNSW's included, is in [Configuration](configuration.md).

### Keys and certificates

| File under `/opt/thunderid`                            | Made by `setup.sh` when missing | Used for                                                                       |
| ------------------------------------------------------ | ------------------------------- | ------------------------------------------------------------------------------ |
| `config/certs/server.cert`, `server.key`               | Self-signed RSA certificate     | TLS, when `http_only` is false                                                 |
| `config/certs/signing.cert`, `signing.key`             | RSA                             | The JWT signing key `default-key`, the preferred key                           |
| `config/certs/ecdsa-signing.cert`, `ecdsa-signing.key` | ECDSA                           | A second key, `ecdsa-key`. TNSW refuses tokens signed with it                  |
| `config/certs/crypto.key`                              | 32 random bytes, hex            | `crypto.encryption.key`: encrypts data at rest, stored client secrets included |
| `config/secrets/direct_auth_secret`                    | Random                          | The Direct API gate                                                            |

Keep `config/certs` and `config/secrets` for the life of the instance and back them up with its databases. With a new `crypto.key` the server cannot decrypt the client secrets it stored, and replacing a signing key outright stops earlier tokens validating; [Rotating ThunderID's own keys and passwords](#rotating-thunderids-own-keys-and-passwords) shows the safe order. Keep `jwt.preferred_key_id` on an RSA key. `setup.sh` prints a password or Direct Auth Secret it generated once, in its log (`docker compose logs thunderid-setup`), so treat that log as secret.

### Public URL and CORS

`server.public_url` is the tokens' `iss`, so it must equal TNSW's and every agency backend's `authn.issuer`; the portals use it as `IDP_BASE_URL`. The backends may fetch keys over an internal URL: compose uses `http://thunderid:8090/oauth2/jwks` with the issuer `http://localhost:8090`. Browsers call ThunderID from each portal's origin, so the `cors` server config lists every portal origin; locally that is http and https on ports 5173 to 5179, without 5177.

### A shared environment

- Do not mount `idp/bootstrap`: it carries sample users and one shared secret. Run the image's bootstrap with a strong `ADMIN_PASSWORD`, then apply TNSW's resources through the import API as below. A generator for agency resources is tracked in issue #679.
- Use PostgreSQL for all four databases (`database.config`, `database.runtime_transient`, `database.entity`, `database.runtime_persistent`); ThunderID's [production guidelines](https://github.com/thunder-id/thunderid/blob/v1.1.0/docs/content/deployment/production-guidelines.mdx) rule out SQLite because it does not support concurrent writes from several processes. Put passwords in `{{.NAME}}` placeholders, never in the file.
- Serve TLS with a CA-issued certificate, or terminate it at the ingress ([replacing it](#rotating-thunderids-own-keys-and-passwords)).
- More than one replica needs the Redis cache; the in-memory cache is per pod.
- Persist and back up the keys with the databases. Backups and monitoring are in [Deploy and operate](deploy-operate.md).

## Installing with ThunderID's Helm chart

On Kubernetes, ThunderID's own chart ([`install/helm/values.yaml`](https://github.com/thunder-id/thunderid/blob/v1.1.0/install/helm/values.yaml), chart and app version 1.1.0) replaces compose. It renders its own `deployment.yaml` from `configuration.*` values and never reads TNSW's `idp/deployment.yaml`, so set the equivalent chart keys instead, for example `configuration.server.publicUrl` and `configuration.email.smtp`. Its setup job is a Helm `pre-install` hook: it runs `setup.sh` once, on the first `helm install`, and never on `helm upgrade`.

| Value                                                                                                                      | Set it to                                                                                                      | Why                                                                                                                                                                                                                                                                                                                                     |
| -------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `deployment.image.tag`                                                                                                     | `"1.1.0"`                                                                                                      | The chart's default is `latest` with `pullPolicy: Always`; TNSW is tested against 1.1.0                                                                                                                                                                                                                                                 |
| `configuration.server.publicUrl`                                                                                           | ThunderID's browser-facing URL                                                                                 | The tokens' `iss`; it must equal every backend's `authn.issuer`                                                                                                                                                                                                                                                                         |
| `configuration.database.<db>.type` and `.postgres.*`, for `config`, `runtime_transient`, `entity` and `runtime_persistent` | `postgres` (the chart's default), with `hostname`, `name`, `username` and `passwordRef.name`/`passwordRef.key` | The four databases `configdb`, `runtime_transient`, `entitydb` and `runtime_persistent`. Create them and apply each `backend/dbscripts/<db>/postgres.sql` before installing (ThunderID's [Kubernetes guide](https://github.com/thunder-id/thunderid/blob/v1.1.0/docs/content/deployment/deployment-paths/kubernetes.mdx), "PostgreSQL") |
| `setup.admin.passwordRef.name`, `.key`                                                                                     | A Kubernetes Secret holding the admin password                                                                 | Left unset, the chart generates one into the Secret `<release>-admin-credentials`                                                                                                                                                                                                                                                       |
| `setup.secretEnv`                                                                                                          | `IDP_SYNC_CLIENT_SECRET` from a Secret                                                                         | Fills the sync client document's placeholder during the setup run                                                                                                                                                                                                                                                                       |
| `bootstrap.configMap.name` and `.files`                                                                                    | A ConfigMap holding `00-sync-client.yaml`, with that file listed                                               | Mounts the file under `/opt/thunderid/bootstrap/` beside the image's own documents                                                                                                                                                                                                                                                      |
| `configuration.consoleClient.resourceIdentifier`                                                                           | `https://localhost:8090/mcp`                                                                                   | It must equal the System resource server's identifier, which the image's bootstrap sets to that literal; left empty, the chart sends `<publicUrl>/mcp`                                                                                                                                                                                  |

```yaml
# values for oci://ghcr.io/thunder-id/helm-charts/thunderid, version 1.1.0
deployment:
  image:
    tag: "1.1.0"
configuration:
  server:
    publicUrl: "https://<idp-host>"
  consoleClient:
    resourceIdentifier: "https://localhost:8090/mcp"
  database:
    config:
      type: postgres
      postgres:
        hostname: "<db-host>"
        name: configdb
        username: "<db-user>"
        passwordRef:
          name: thunderid-db
          key: configdb-password
    # runtime_transient, entity and runtime_persistent take the same block
setup:
  admin:
    passwordRef:
      name: thunderid-admin
      key: admin-password
  secretEnv:
    - name: IDP_SYNC_CLIENT_SECRET
      secretName: thunderid-sync-client
      secretKey: client-secret
bootstrap:
  configMap:
    name: tnsw-idp-install
    files:
      - 00-sync-client.yaml
```

1. Create the four PostgreSQL databases and their schemas.
2. Create the Secrets the values name: the database passwords, the admin password and the sync client's secret (`thunderid-db`, `thunderid-admin` and `thunderid-sync-client` above).
3. Write `idp/install/00-sync-client.yaml` from [A token for the import API](#a-token-for-the-import-api) and load it: `kubectl create configmap tnsw-idp-install --from-file=00-sync-client.yaml=idp/install/00-sync-client.yaml`.
4. Install: `helm install <release> oci://ghcr.io/thunder-id/helm-charts/thunderid --version 1.1.0 -f <values-file>`. Helm runs the setup job before the server starts; a document that fails to import fails the job, and the install with it.
5. Apply TNSW's resources with [the sync pipeline](#a-sync-pipeline).

> [!WARNING]
> Keep the `files` list. A `bootstrap.configMap` without it is mounted over the whole bootstrap directory and replaces the image's documents, which create the admin user, the `System` resource server and the Console. `bootstrap.scripts` and `bootstrap.configMap` cannot be used together.

- Because setup runs only on the first install, a sync client for an instance that is already installed takes the running-instance route in [A token for the import API](#a-token-for-the-import-api). For the same reason `helm upgrade` never resets the admin password.
- The setup job writes the key material to the `certs` and `secrets` PersistentVolumeClaims, which default to `ReadWriteOnce`. The chart's default is two replicas; when they can run on different nodes, set `certs.persistence.accessMode` and `secrets.persistence.accessMode` to `ReadWriteMany`, as its values file advises.

## Managing ThunderID from Git

The Console works, but changes made there leave no review trail and drift between environments. The working model below keeps every TNSW resource in Git and lets a pipeline apply it.

- Every TNSW resource in ThunderID is a YAML document in Git: OUs, user types, resource servers, applications, roles, groups and the `cors` config. `idp/bootstrap` is the starting point.
- A change is a pull request that edits documents. The reviewer sees the exact resource that will be applied.
- A pipeline sends the documents to `POST /import`: a dry run on each pull request, the import after merge.
- Nobody changes these resources in the Console. A scheduled drift report lists anything in the IdP that Git does not declare.
- Deleting is its own reviewed step, because an import never deletes: remove the document, then call the REST delete.

```mermaid
flowchart TD
  accTitle: Proposed ThunderID sync pipeline
  accDescr: Changes go from Git through a reviewed pull request to a CI dry run, then an apply after merge; a nightly job exports the live resources to report drift.
  subgraph git["Git: reviewed"]
    Docs["Documents<br/>and variables files"]
    PR["Pull request<br/>review the diff"]
    Merge["Merge to main<br/>protected branch"]
    Night["Nightly schedule<br/>cron"]
  end
  subgraph ci["CI: GitHub Actions"]
    Sec["Secret store<br/>client secrets"]
    Dry["Dry run<br/>idp-sync.sh"]
    Apply["Apply<br/>idp-sync.sh --apply"]
    Drift["Drift report<br/>idp-drift.sh"]
  end
  subgraph tid["ThunderID: per environment"]
    Tok["POST /oauth2/token<br/>sync client token"]
    ImpD["POST /import<br/>dryRun: true"]
    ImpA["POST /import<br/>dryRun: false"]
    Exp["POST /export<br/>live documents"]
  end
  Docs --> PR
  PR --> Merge
  PR ----> Dry
  Merge ---> Apply
  Night ---> Drift
  Sec --> Dry
  Dry -->|token| Tok
  Dry --> ImpD
  ImpD -.->|results| Dry
  Apply --> ImpA
  ImpA -.->|results| Apply
  Drift --> Exp
  Exp -.->|YAML| Drift
```

_The proposed sync pipeline. Every job first gets the sync client's token, and the dry run and apply also read the secret store. The drift job diffs the export against Git._

Values stay out of the documents. Client secrets, the sync client's secret, user passwords and the admin password come from the CI secret store; environment URLs such as redirect URIs and origins come from a per-environment variables file. The documents hold only placeholders, and the pipeline passes the values at import time.

People are data, not configuration. User accounts and group memberships change during onboarding ([Onboarding](onboarding.md)), so keep them out of the synced set: re-importing a user resets its password, and an import only ever adds group members.

## How a document is written

- **Shape.** One resource per document, any number of documents per file, `---` between them. The `resource_type` key sets the type; a document without a known type fails the whole request with IMP-1002. Empty documents are skipped.
- **Types.** The 1.1.0 importer ([`parser.go`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/importer/parser.go)) accepts `organization_unit`, `user_type`, `agent_type`, `resource_server`, `role`, `group`, `connection`, `flow`, `theme`, `layout`, `application`, `user`, `translation`, `agent`, `presentation_definition`, `credential_configuration` and `server_config`. TNSW uses the six types of its model plus `user` and `server_config`.
- **Names.** Keys are `camelCase`, as in the REST API: `ouId`, `authFlowId`, `clientId`, `redirectUris`, `tokenEndpointAuthMethod`. `snake_case` appears only in the `resource_type` key and its values, in user attribute names (`phone_number`, `given_name`) wherever they appear, and in OAuth values such as `client_credentials` and `client_secret_basic`. Unknown keys are ignored without an error, so a misspelled key silently drops its setting.
- **IDs.** Give every document a fixed `id` (a UUID) and use the same ids in every environment. The upsert path runs only for documents with an id; a document without one is always created, which makes a duplicate or fails on a name conflict the second time.
- **Order.** The importer sorts documents by type: `organization_unit`, `user_type`, `agent_type`, `resource_server`, `connection`, `flow`, `theme`, `layout`, `application`, `agent`, `user`, `group`, `role`, `translation`, `presentation_definition`, `credential_configuration`, then anything else, `server_config` included ([`service.go`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/importer/service.go)). Within a type it keeps document order, so a parent OU must come before its children. Inside a resource server, list a parent resource before its children, or roles granting a child's scope fail with ROL-1012.
- **Templates.** `{{ .NAME }}` is replaced across the whole text before the YAML is parsed, comments included, so never write placeholder syntax in a comment. `{{- range .NAME }}` … `{{- end }}` repeats a block for each item of a list. A name with no value fails the import. Other `{{ … }}` forms, such as `{{ t(…) }}` in flows, are left as they are.

| Reference                                                                                    | Where                                                      | Takes                                                                                                                                                                   |
| -------------------------------------------------------------------------------------------- | ---------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `parent`                                                                                     | Organization unit                                          | The parent OU's id. There is no handle form; a `parentHandle` key is ignored and the OU lands at the root                                                               |
| `ouId` or `ouHandle`                                                                         | Application, user type, role, group, resource server, user | `ouHandle` is a path from the root, such as `private-sector/adam-pvt-ltd` or `government-organization/cda`; a bare `cda` is not found. When both are given, `ouId` wins |
| `authFlowId` or `authFlowHandle`, and the same pairs for registration, recovery and sign-out | Application                                                | A flow id, or the flow's handle                                                                                                                                         |
| `permissions[].resourceServerId`                                                             | Role                                                       | A resource server's id                                                                                                                                                  |
| `assignments[]`, `members[]`                                                                 | Role, group                                                | `id` plus `type`: `user`, `app`, `agent` or `group`                                                                                                                     |
| `resources[].parent`                                                                         | Resource server                                            | The parent resource's handle                                                                                                                                            |

A list variable fits redirect URIs and origins, as the image's own Console application does:

```yaml
      redirectUris:
        {{- range .TRADER_PORTAL_URLS }}
        - "{{ . }}"
        {{- end }}
```

## Startup import and the import API

The same documents can reach ThunderID two ways. Both go through one import service ([`ImportResources`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/importer/service.go)).

|                   | Startup bootstrap                                                                                                                                                                                                                                            | Runtime `POST /import`                                                                                    |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------- |
| Runs              | `setup.sh` calls `start.sh --bootstrap`, which runs the binary's `bootstrap` subcommand once and exits without serving requests ([`orchestrator.go`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/bootstrap/orchestrator.go)) | Against the running server                                                                                |
| Reads             | Every `.yaml`, `.yml` and `.json` file under `/opt/thunderid/bootstrap`, recursively, sorted by path and joined with `---`. A `.sh` file is skipped silently                                                                                                 | The request's `content`                                                                                   |
| Values            | Environment variables. `{{- range .NAME }}` reads `NAME_0`, `NAME_1` and so on. An unset name fails the run                                                                                                                                                  | The request's `variables`: strings, or arrays for `range`. A missing name fails the request with IMP-1003 |
| Authentication    | None; it runs under an internal context                                                                                                                                                                                                                      | A bearer token with the `system` scope                                                                    |
| Options           | Fixed: upsert on, stop at the first failed document                                                                                                                                                                                                          | Per request, with a dry run                                                                               |
| Image documents   | Applied again on every run                                                                                                                                                                                                                                   | Only what you send                                                                                        |
| A failed document | Setup exits non-zero, and compose does not start `thunderid`                                                                                                                                                                                                 | HTTP 200, with the failure in `results`                                                                   |

Both paths process a request the same way:

```mermaid
flowchart TD
  accTitle: What one import does
  accDescr: An import fills placeholders, splits and sorts the documents, then updates or creates each one and reports a result per document; it never deletes.
  Req["Request<br/>content, variables"] --> Fill["Fill placeholders<br/>missing: IMP-1003"]
  Fill --> Split["Split documents<br/>unknown type: IMP-1002"]
  Split --> Sort["Sort by resource_type<br/>OUs first, server_config last"]
  Sort --> Q1
  subgraph each["each document, in sorted order"]
    Q1["id set, upsert on?"] -->|yes| Q2["id exists?"]
    Q2 -->|yes| Upd["Update<br/>in place"]
    Q2 -->|no| Cre["Create<br/>new resource"]
    Q1 -->|no| Cre
    Upd --> Res["Result<br/>success or failed"]
    Cre --> Res
    Res -->|"failed, continueOnError false"| Stop["Stop: rest not tried"]
    Note["Nothing is deleted: resources no document declares stay.<br/>A dry run reports create or update and writes nothing."]
  end
```

_What one `POST /import` or startup bootstrap does. A request-level failure, in the steps before any document is applied, returns 400 and applies nothing; a document-level failure is reported in `results` and keeps what was applied before it._

### `POST /import`

```json
{
  "content": "resource_type: server_config\nname: cors\nvalue:\n  allowedOrigins:\n    {{- range .PORTAL_ORIGINS }}\n    - \"{{ . }}\"\n    {{- end }}\n",
  "variables": {"PORTAL_ORIGINS": ["https://trader.example.com"]},
  "dryRun": true,
  "options": {"upsert": true, "continueOnError": false, "target": "runtime"}
}
```

| Field                     | Default   | Meaning                                                                                |
| ------------------------- | --------- | -------------------------------------------------------------------------------------- |
| `content`                 | Required  | One or more documents. Empty content fails with IMP-1001                               |
| `variables`               | Empty     | Values for the placeholders                                                            |
| `dryRun`                  | `false`   | Decode each document and report whether it would be created or updated; change nothing |
| `options.upsert`          | `true`    | Update a document whose id exists; `false` only creates                                |
| `options.continueOnError` | `true`    | `false` stops at the first failed document                                             |
| `options.target`          | `runtime` | Send `runtime`. `file` fails with IMP-1001; the importer does not check other values   |

```json
{
  "summary": {"totalDocuments": 1, "imported": 1, "failed": 0, "importedAt": "2026-12-09T10:00:00Z"},
  "results": [
    {"resourceType": "server_config", "resourceId": "cors", "resourceName": "cors",
     "operation": "update", "status": "success"}
  ]
}
```

Each result has `resourceType`, `resourceId`, `resourceName`, `operation` (`create` or `update`) and `status` (`success` or `failed`), plus `code` and `message` on failure. Results come in processing order, not file order. The status is 200 even when documents fail, so check `summary.failed`. Nothing is rolled back: documents processed before a failure stay applied, and with `continueOnError: false` the ones after it are not attempted.

| HTTP | Code        | When                                                                                  |
| ---- | ----------- | ------------------------------------------------------------------------------------- |
| 400  | `IMP-1001`  | The body is not valid JSON, `content` is empty, or the target is `file`               |
| 400  | `IMP-1002`  | The YAML does not parse, a document is not a mapping, or a `resource_type` is unknown |
| 400  | `IMP-1003`  | A placeholder has no value, or the template does not parse                            |
| 401  | `AUTH-4010` | No valid token                                                                        |
| 403  | `AUTH-4030` | The token lacks `system`                                                              |
| 500  | `SSE-5000`  | Server error                                                                          |

Error bodies are `{"code", "message", "description"}`, and `description.defaultValue` carries the detail, such as the missing variable's name. A failed document reports its service's code in `results[].code`, for example `ROL-1012` for a permission its resource server does not define, `USR-1028` for a password under `attributes` on an update, or `APP-1041` for a changed application type.

> [!WARNING]
> A dry run checks little. It decodes each document and asks whether its id exists; it does not validate references, permissions, schemas or OAuth settings. It catches YAML, template and type errors and shows what would be created. One lookup does run: an `ouHandle` on a role, group, resource server or user is resolved, so a dry run fails when that OU is created by the same bundle, even though the real import would succeed. Use `ouId` in synced documents, and try real changes on staging or a throwaway instance first.

### `POST /import/delete`

This call deletes a file, not a resource. Given `{"resourceType", "resourceKey"}`, it looks in `config/resources/<type directory>/` under the server home for a YAML document whose `id`, `name`, `handle`, `identifier` or `language` equals the key, and removes that file. It only matters in [read-only mode](#read-only-declarative-mode); TNSW's instances keep no such files, so use the REST deletes in [What an import does not do](#what-an-import-does-not-do).

### `POST /export`

The request lists ids per type, or `["*"]` for every resource of a type, under `applications`, `organizationUnits`, `userTypes`, `resourceServers`, `roles`, `groups`, `users`, `serverConfigs`, `flows`, `themes`, `layouts`, `translations`, `connections`, `agents` or `agentTypes`. The response is `{"resources": "…", "environment_variables": "…"}`. `resources` holds every document, each after a `# File: <name>.yaml` line, separated by `---`, which is where the bootstrap files' `# File:` lines come from. Applications' client IDs, client secrets and redirect URIs become template variables, which `environment_variables` lists as `NAME=value` lines with the values the server could read. `"*"` includes the image's own resources (ids starting `01900000-`); users come without passwords.

File names come from resource names, so the role `CHA` and the group `CHA` collide unless the naming pattern includes the type. To split an export into files:

```bash
mkdir -p exported
jq -n '{roles: ["*"], groups: ["*"], options: {folderStructure: {fileNamingPattern: "${type}-${name}"}}}' |
  curl -sS -H @<(printf 'Authorization: Bearer %s\n' "$token") \
    -H 'Content-Type: application/json' -d @- "$IDP_URL/export" |
  jq -r .resources | awk '/^---$/ {next} /^# File: / {f = "exported/" $3; next} {print > f}'
```

Treat an export as sensitive and never commit its `environment_variables`.

## A token for the import API

`POST /import`, `POST /import/delete` and `POST /export` require the root permission `system` ([`permissions.go`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/security/permissions.go)), as does every management route the permission map does not list. ThunderID's API gate accepts any token it issued, whatever its audience, when the token's `scope` covers the route, and `system` covers all of them. Whoever holds the token can change anything in ThunderID.

The image's bootstrap creates the `System` resource server (id `01900000-0000-7000-8000-000000000020`) with the single permission `system`. Its identifier is the literal `https://localhost:8090/mcp` whatever the public URL, and the Console requests that resource too. The `Administrator` role grants `system` to the `Administrators` group, whose only member is the admin user.

### A dedicated sync client

A machine client with its own role is the least exposed way to get that token without the Console. These documents are a proposal, shaped like `SLCE to NSW` in `10-nsw-platform.yaml`; replace the two `<…-uuid>` values with new UUIDs.

```yaml
# idp/install/00-sync-client.yaml
resource_type: application
id: <sync-app-uuid>
ouId: 01900000-0000-7000-8000-000000000001   # default OU
name: TNSW IdP Sync
description: Applies the TNSW identity documents through the import API
type: m2m
authFlowId: 01900000-0000-7000-8000-000000000061
registrationFlowId: 01900000-0000-7000-8000-000000000064
isRegistrationFlowEnabled: false
recoveryFlowId: 01900000-0000-7000-8000-000000000067
isRecoveryFlowEnabled: false
signOutFlowId: 01900000-0000-7000-8000-00000000006a
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: TNSW_IDP_SYNC
      clientSecret: "{{ .IDP_SYNC_CLIENT_SECRET }}"
      grantTypes:
        - client_credentials
      tokenEndpointAuthMethod: client_secret_basic
      pkceRequired: false
      publicClient: false
      token:
        accessToken:
          userConfig:
            validityPeriod: 3600
          clientConfig:
            validityPeriod: 300
      scopes:
        - system
---
resource_type: role
id: <sync-role-uuid>
name: TNSW IdP Sync
description: Grants the sync client the system permission
ouId: 01900000-0000-7000-8000-000000000001
permissions:
  - resourceServerId: 01900000-0000-7000-8000-000000000020   # System
    permissions:
      - system
assignments:
  - id: <sync-app-uuid>
    type: app
```

Both sit in the `default` OU beside ThunderID's own administration resources. The role is what grants `system`; the application's `scopes` list only documents it. Create the two documents without the Console in one of two ways:

1. **At install.** Mount a directory holding them under `/opt/thunderid/bootstrap/` for the setup run, with `IDP_SYNC_CLIENT_SECRET` in its environment. In compose that is one more volume on `thunderid-setup`, such as `./idp/install:/opt/thunderid/bootstrap/install:ro`. With ThunderID's chart it is `bootstrap.configMap` plus `setup.secretEnv` ([Installing with ThunderID's Helm chart](#installing-with-thunderids-helm-chart)). The bootstrap needs no token.
2. **On a running instance.** Get one admin token by scripting the Console's PKCE sign-in, as ThunderID's own end-to-end script does (`mint_admin_token` in [`tests/e2e/run-e2e.sh`](https://github.com/thunder-id/thunderid/blob/v1.1.0/tests/e2e/run-e2e.sh): `/oauth2/authorize` with client `CONSOLE`, scope `system` and the System resource; two `POST /flow/execute` calls; `POST /oauth2/auth/callback`; then the token request). Import the two documents once with it and discard it.

> [!WARNING]
> Running `setup.sh` again on an existing instance also re-applies the image's documents: it resets the admin password to `ADMIN_PASSWORD`, or to a new random one when that is unset. Run it only before the server starts, as compose does.

The pipeline then gets its token like any M2M client, sending `resource` because no default resource server is set:

```bash
printf 'user = "%s:%s"\n' "$IDP_SYNC_CLIENT_ID" "$IDP_SYNC_CLIENT_SECRET" |
  curl -sS --config - "$IDP_URL/oauth2/token" -d grant_type=client_credentials \
    -d scope=system --data-urlencode resource=https://localhost:8090/mcp
# {"access_token": "…", "token_type": "Bearer", "expires_in": 300, "scope": "system"}
```

Keep exposure low:

- One sync client per environment, used by nothing but the pipeline. Its secret lives only in that environment's CI secret store, never in Git or on a laptop. Generate secrets without quotes or backslashes, for example with `openssl rand -hex 32`, because they land inside quoted YAML.
- Short tokens: the document above sets 300 seconds.
- Rotate on a schedule and whenever someone with access leaves: import the sync client's document once with the new secret, authenticated with the old one, then replace the CI secret.
- Gate the production job behind a protected CI environment that only `main` can use and that needs a reviewer.
- Keep the admin account for emergencies, with its password in the secret store. ThunderID serves the management API on the same port as `/oauth2/*`; where the network allows, admit paths such as `/import` and `/export` only from the CI runners at the ingress.

## A sync pipeline

Nothing in the repository runs this pipeline. The layout, names and scripts below are a proposal built on the 1.1.0 behaviour this page describes.

```text
idp/
  bootstrap/              local development, applied by compose (unchanged)
  install/
    00-sync-client.yaml   applied once, at install
  resources/              what the pipeline applies to shared environments
    10-nsw-platform.yaml
    15-tnsw-agency-clients.yaml
    20-agency-cda.yaml    one file per agency
    30-companies.yaml     company OUs
  environments/
    staging.json          non-secret values: redirect URIs, origins
    production.json
  scripts/
    idp-sync.sh
    idp-drift.sh
```

Write `idp/resources/` from `idp/bootstrap/`: the same ids, each client secret its own variable, URLs and origins as list variables, and no sample data. Alternatively make `idp/bootstrap` the single set and give local development its values in `idp/.env` (lists as `NAME_0`, `NAME_1`); either way, a change updates both or review rejects it.

```yaml
# idp/resources/15-tnsw-agency-clients.yaml (excerpt)
      clientId: CDA_TO_NSW
      clientSecret: "{{ .CDA_TO_NSW_SECRET }}"
```

A variables file, `idp/environments/staging.json`:

```json
{
  "TRADER_PORTAL_URLS": ["https://trader.example.com"],
  "CDA_PORTAL_URLS": ["https://cda.example.com"],
  "PORTAL_ORIGINS": ["https://trader.example.com", "https://cda.example.com"]
}
```

The secrets travel as one JSON object in the CI secret `IDP_SECRET_VARIABLES`, such as `{"SLCE_TO_NSW_SECRET": "<secret>", "CDA_TO_NSW_SECRET": "<secret>"}`. The script sends every document as one payload, as the startup bootstrap does, runs a dry run, prints one line per document, and fails on any failure:

```bash
#!/usr/bin/env bash
# idp-sync.sh <environment> [--apply], run from the repository root.
# Needs IDP_URL, IDP_SYNC_CLIENT_ID, IDP_SYNC_CLIENT_SECRET and IDP_SECRET_VARIABLES.
set -euo pipefail
env_name=$1 mode=${2:-}
: "${IDP_URL:?}" "${IDP_SYNC_CLIENT_ID:?}" "${IDP_SYNC_CLIENT_SECRET:?}" "${IDP_SECRET_VARIABLES:?}"
system_rs=${IDP_SYSTEM_RESOURCE:-https://localhost:8090/mcp}

# One payload, files in name order, joined as the startup bootstrap joins them.
bundle=$(mktemp); trap 'rm -f "$bundle"' EXIT
sep=''
for f in idp/resources/*.yaml; do printf '%s' "$sep" >>"$bundle"; cat "$f" >>"$bundle"; sep=$'\n---\n'; done

# The environment's values, then the secrets. No secret reaches a command line.
vars=$(jq -s '.[0] * .[1]' "idp/environments/$env_name.json" <(printf '%s' "$IDP_SECRET_VARIABLES"))

resp=$(printf 'user = "%s:%s"\n' "$IDP_SYNC_CLIENT_ID" "$IDP_SYNC_CLIENT_SECRET" |
  curl -sS --config - "$IDP_URL/oauth2/token" -d grant_type=client_credentials \
    -d scope=system --data-urlencode "resource=$system_rs")
token=$(jq -er .access_token <<<"$resp") || { echo "token request failed: $resp" >&2; exit 1; }

post_import() {  # $1: true for a dry run
  jq --rawfile content "$bundle" --argjson dry "$1" \
    '{content: $content, variables: ., dryRun: $dry,
      options: {upsert: true, continueOnError: false, target: "runtime"}}' <<<"$vars" |
  curl -sS -H @<(printf 'Authorization: Bearer %s\n' "$token") \
    -H 'Content-Type: application/json' -d @- "$IDP_URL/import"
}

report() {  # one line per document; fails unless every document succeeded
  jq -e .summary <<<"$1" >/dev/null || { echo "$1" >&2; return 1; }
  jq -r '.results[] | [.status, (.operation // "-"), .resourceType,
    (.resourceName // .resourceId // "-"), (.code // ""), (.message // "")] | @tsv' <<<"$1"
  jq -r '.summary | "\(.imported) imported, \(.failed) failed, \(.totalDocuments) documents"' <<<"$1"
  jq -e '.summary.failed == 0' <<<"$1" >/dev/null
}

echo '== dry run'; report "$(post_import true)"
[ "$mode" = --apply ] || exit 0
echo '== apply'; report "$(post_import false)"
```

Once an environment is in step, the dry run reports `update` for every document. A `create` marks either a new document or an id that differs from the instance's; check which before applying.

### CI job

```yaml
name: idp-sync
on:
  pull_request:
    paths: ['idp/resources/**', 'idp/environments/**']
  push:
    branches: [main]
    paths: ['idp/resources/**', 'idp/environments/**']
  schedule:
    - cron: '0 1 * * *'
concurrency: idp-sync
jobs:
  staging:
    if: github.event_name != 'schedule'
    runs-on: ubuntu-latest
    environment: staging
    steps:
      - uses: actions/checkout@v4
      - run: bash idp/scripts/idp-sync.sh staging ${{ github.event_name == 'push' && '--apply' || '' }}
        env:
          IDP_URL: ${{ vars.IDP_URL }}
          IDP_SYNC_CLIENT_ID: ${{ vars.IDP_SYNC_CLIENT_ID }}
          IDP_SYNC_CLIENT_SECRET: ${{ secrets.IDP_SYNC_CLIENT_SECRET }}
          IDP_SECRET_VARIABLES: ${{ secrets.IDP_SECRET_VARIABLES }}
  production:
    if: github.event_name == 'push'
    needs: staging
    runs-on: ubuntu-latest
    environment: production   # main only, with a required reviewer
    steps:
      - uses: actions/checkout@v4
      - run: bash idp/scripts/idp-sync.sh production --apply
        env:
          IDP_URL: ${{ vars.IDP_URL }}
          IDP_SYNC_CLIENT_ID: ${{ vars.IDP_SYNC_CLIENT_ID }}
          IDP_SYNC_CLIENT_SECRET: ${{ secrets.IDP_SYNC_CLIENT_SECRET }}
          IDP_SECRET_VARIABLES: ${{ secrets.IDP_SECRET_VARIABLES }}
  drift:
    if: github.event_name == 'schedule'
    strategy:
      matrix:
        target: [staging, production]
    runs-on: ubuntu-latest
    environment: ${{ matrix.target }}
    steps:
      - uses: actions/checkout@v4
      - run: bash idp/scripts/idp-drift.sh
        env:
          IDP_URL: ${{ vars.IDP_URL }}
          IDP_SYNC_CLIENT_ID: ${{ vars.IDP_SYNC_CLIENT_ID }}
          IDP_SYNC_CLIENT_SECRET: ${{ secrets.IDP_SYNC_CLIENT_SECRET }}
```

Pull requests dry-run against staging only. Pull requests from forks get no secrets, so their dry run fails. Anyone who can push a branch can edit a workflow, so give the staging environment staging-only secrets and limit the production environment to `main`.

### Drift

The sync re-asserts every field it declares on each run, but it cannot see what Git does not declare. The drift script exports the live resources and compares resource ids and role assignments with Git, ignoring the image's own resources:

```bash
#!/usr/bin/env bash
# idp-drift.sh: "<" lines are only in Git, ">" lines only in the IdP.
# Needs IDP_URL, IDP_SYNC_CLIENT_ID and IDP_SYNC_CLIENT_SECRET.
set -euo pipefail
system_rs=${IDP_SYSTEM_RESOURCE:-https://localhost:8090/mcp}
resp=$(printf 'user = "%s:%s"\n' "$IDP_SYNC_CLIENT_ID" "$IDP_SYNC_CLIENT_SECRET" |
  curl -sS --config - "$IDP_URL/oauth2/token" -d grant_type=client_credentials \
    -d scope=system --data-urlencode "resource=$system_rs")
token=$(jq -er .access_token <<<"$resp") || { echo "token request failed: $resp" >&2; exit 1; }

pairs() {  # "<type> <id>" per document, "assignment <role id> <assignee id>" per role assignment
  awk '/^resource_type:/ {t = $2}
       /^id:/ {id = $2; gsub(/["\047]/, "", id); print t, id}
       t == "role" && /^ +- id:/ {a = $3; gsub(/["\047]/, "", a); print "assignment", id, a}' "$@" |
    grep -v ' 01900000-0000-7000-8000-' | sort -u
}
live=$(mktemp); trap 'rm -f "$live"' EXIT
jq -n '{organizationUnits: ["*"], userTypes: ["*"], resourceServers: ["*"],
        applications: ["*"], roles: ["*"], groups: ["*"]}' |
  curl -sS -H @<(printf 'Authorization: Bearer %s\n' "$token") \
    -H 'Content-Type: application/json' -d @- "$IDP_URL/export" | jq -er .resources >"$live"
diff <(pairs idp/install/*.yaml idp/resources/*.yaml) <(pairs "$live") && echo 'No drift.'
```

A `>` line is a resource made in the Console or a document removed without its delete; a `<` line is a document never applied. Group members are not compared, because onboarding changes them.

### Adopting an instance built by hand

1. Export every type the model uses with `["*"]` and the `${type}-${name}` file pattern.
2. Drop the image's documents (ids starting `01900000-`) and any users.
3. Keep each resource's live id. Replace secrets and environment URLs with variables, and put the values in the environment's file and secret.
4. Commit, and run the dry run: every document must report `update` before the first apply.

## What an import does not do

An import updates the resources its documents declare and touches nothing else. On an existing resource, the upsert does this:

| Type                | Replaced from the document                                                                                                                                                                 | Added, never removed  | Left as it was                                                                                                   |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `application`       | Name, description, flows, allowed user types, the OAuth settings (redirect URIs, grant types, scopes list, token and claim settings), and the client secret when the document supplies one | Nothing               | The OU. The type: a different `type` fails with APP-1041. The client secret when the document has none           |
| `role`              | Name, description, OU, the whole permission list                                                                                                                                           | Assignments           | Nothing                                                                                                          |
| `group`             | Name, description, OU                                                                                                                                                                      | Members               | Nothing                                                                                                          |
| `organization_unit` | Handle, name, description, parent, and the flow, theme and link settings                                                                                                                   | Nothing               | Nothing                                                                                                          |
| `resource_server`   | Name, description, OU, and the identifier when the document gives one                                                                                                                      | Resources and actions | The type and delimiter, which never change after creation. Existing resources and actions, which are not updated |
| `user_type`         | Name, OU, schema, system attributes, self-registration                                                                                                                                     | Nothing               | Nothing                                                                                                          |
| `user`              | Type, OU, all attributes, and the password when `credentials` is present                                                                                                                   | Nothing               | The password when `credentials` is absent                                                                        |
| `server_config`     | The whole value of the named section                                                                                                                                                       | Nothing               | Nothing                                                                                                          |

So a role document must always carry its full permission list; one without `permissions` loses them all. A confidential client created without `clientSecret` gets a random secret that the import does not return, so always template it. Sources: [`importRole`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/importer/service_adapters.go), [`importGroup`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/importer/service_adapters.go), [`importUser`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/importer/service_adapters.go), [`importResourceServerChildren`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/importer/service_adapters.go), [`UpdateApplication`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/application/service.go), [`UpdateResourceServer`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/resource/service.go).

To remove something, delete it through the REST API with the sync client's token, in the same reviewed change that removes the document. Note the type and id in the pull request so every environment gets the same delete; the drift report shows any environment that missed it.

| To remove                             | Call                                                                                                                                                     |
| ------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| An application                        | `DELETE /applications/{id}`                                                                                                                              |
| A role                                | `DELETE /roles/{id}`                                                                                                                                     |
| A role assignment                     | `POST /roles/{id}/assignments/remove` with `{"assignments": [{"id": "…", "type": "app"}]}`                                                               |
| A group                               | `DELETE /groups/{id}`                                                                                                                                    |
| A group member                        | `POST /groups/{id}/members/remove` with `{"members": [{"id": "…", "type": "user"}]}`                                                                     |
| A user                                | `DELETE /users/{id}`                                                                                                                                     |
| An OU                                 | `DELETE /organization-units/{id}`                                                                                                                        |
| A resource server, resource or action | `DELETE /resource-servers/{id}`, `DELETE /resource-servers/{rsId}/resources/{id}`, `DELETE /resource-servers/{rsId}/resources/{resourceId}/actions/{id}` |
| A user type                           | `DELETE /user-types/{id}`                                                                                                                                |

Passwords: a password under `credentials` is set on create and set again on every update, so a re-synced user document resets that user's password each run. A password under `attributes` works on create and fails every later run with USR-1028. Import users once, in a bundle that is not re-synced, and let people change their own passwords.

## Read-only declarative mode

ThunderID can also serve resources from files, read-only. Each type's store key, such as `application.store`, `role.store`, `group.store`, `user.store` or `resource.store` (resource servers), takes `mutable` (database only), `declarative` (files only; nothing is written to the database, memberships included) or `composite` (files read-only beside database resources). The 1.1.0 defaults set every type to `composite`; `declarative_resources.enabled` only decides a type whose store is unset. Files come from the `-resources` flag (`./start.sh <file>`), otherwise from YAML files directly in `config/resources/`, otherwise from its per-type subdirectories; the sources never merge. They take the same documents, with placeholders filled from the environment (ThunderID's [configuration guide](https://github.com/thunder-id/thunderid/blob/v1.1.0/docs/content/deployment/configuration.mdx), "Declarative Resources").

|                        | Import API (this page's pipeline)    | Files, read-only                                                                                   |
| ---------------------- | ------------------------------------ | -------------------------------------------------------------------------------------------------- |
| Applying a change      | An API call; live at once            | Change the mounted files and restart ThunderID                                                     |
| Console and API edits  | Allowed; the drift report finds them | Refused for file-backed resources, for example APP-1030 for an application and ROL-1013 for a role |
| Deleting               | A REST call                          | Remove the file and restart                                                                        |
| Onboarding at run time | Works                                | Users, company OUs and group memberships must stay in a mutable or composite store                 |
| Needs                  | A privileged sync client             | The files mounted on every replica                                                                 |

TNSW's onboarding creates OUs, users and memberships and adds clients to roles at run time, so the import API suits it better. File-backed mode fits types that rarely change, such as resource servers and user types, when a restart per change is acceptable.

## Common changes

### Add a scope and grant it through a role

`storage:internalwrite` shows the pattern: a new action on the NSW API, a role that grants it, and the role assigned to the client that needs it.

```yaml
# 10-nsw-platform.yaml, NSW API (excerpt): the new action
  - name: Storage
    handle: storage
    description: Storage resource
    actions:
      # the read and write actions, then:
      - name: Internal Write
        handle: internalwrite
        description: Internal Write action, for machine clients
---
# 15-tnsw-agency-clients.yaml: the role that grants it
resource_type: role
id: 01a1a224-2dcf-7bbe-b5a7-a9bb3ac0c17f
name: AGENCY_TO_TNSW_PRIVILEGED
description: Role for agency clients that store files through the NSW API's internal upload route
ouId: 01a1a224-2db6-7eb0-8113-d7d3abf81c1d
permissions:
  - resourceServerId: 01a13912-c46b-7138-a782-8a597d51062f
    permissions:
      - storage:internalwrite
assignments:
  - id: 01a13912-e499-78f1-9b2d-44e5c852cc46   # NPQS_TO_NSW
    type: app
```

Add the scope to the client's `scopes` list too, so the document reads true. For a scope that people use, add it to an existing role's full permission list instead. On the code side, the backend names the scope in `internal/scopes/scopes.go`, and a portal scope also goes in `IDP_SCOPES` and `portals/apps/trader-app/src/constants/scopes.ts`; [API](api.md) lists every place. A token carries the scopes granted when it was issued, so people sign in again to get the new one.

### Add a company OU and its users

The company's OU goes in Git; its users and memberships go in a one-off bundle that the pipeline does not re-sync.

```yaml
# idp/resources/30-companies.yaml
resource_type: organization_unit
id: <new-uuid>
handle: acme-exports
name: ACME EXPORTS (PVT) LTD
description: ACME EXPORTS (PVT) LTD
parent: 01a13912-d1d8-7926-b674-4acac460492f   # private-sector
isRegistrationFlowEnabled: false
isRecoveryFlowEnabled: false
```

```yaml
# one-off bundle, imported once
resource_type: user
id: <user-uuid>
type: Private_User
ouHandle: private-sector/acme-exports
attributes:
  username: <username>
  email: <email>
  phone_number: <Sri Lankan number>
credentials:
  password: "{{ .INITIAL_PASSWORD }}"
---
# Traders, restated as declared, plus the new member (members only merge)
resource_type: group
id: 01a13912-d46e-79f5-b937-7532771bd7b7
name: Traders
description: Trader members group
ouId: 01a13912-d1d8-7926-b674-4acac460492f
members:
  - id: <user-uuid>
    type: user
```

Restate the group's name, description and OU exactly, because an update replaces them; `POST /groups/{id}/members/add` does the same merge without that risk. Use `CHA` (`01a13912-d495-7400-b5bc-541433e05751`) for CHA users. The company's TNSW record, whose `ouHandle` must equal the OU's handle, is created with `otc` ([Onboarding](onboarding.md)).

### Add an agency

1. Copy a `20-agency-<a>.yaml` to a new file. Give every document a new id and update every reference to it. Change the handle, names, API identifier and portal client ID, and make the portal's redirect URIs a list variable.
2. In `15-tnsw-agency-clients.yaml`, add the agency's `<A>_TO_NSW` client in the `tnsw` OU with its own secret variable, and add its id to the `AGENCY_TO_TNSW` assignments; also to `AGENCY_TO_TNSW_PRIVILEGED` if it stores files through the internal upload route.
3. Add the portal's origin to the environment's `PORTAL_ORIGINS` and the two new secrets to `IDP_SECRET_VARIABLES`.
4. Open the pull request. The dry run must report `create` for exactly the new documents and `update` for the rest.
5. After the apply, configure the agency deployment and TNSW's `catalog.clients` and `services` entries ([Onboarding](onboarding.md)).

### Rotate an M2M client secret

1. Put the new secret in the environment's `IDP_SECRET_VARIABLES` under the client's variable.
2. Run the sync with `--apply`. The update stores the new secret and the old one stops working.
3. Update the caller's copy straight away: TNSW's `M2M_NSW_TO_<A>_SECRET`, the agency's `M2M_<A>_TO_NSW_SECRET`, or the external party's for `SLCE_TO_NSW` and `GOVPAY_TO_NSW`. Tokens already issued stay valid until they expire, 3600 seconds for these clients, but token requests with the old secret fail at once.

### Add a portal redirect URI or CORS origin

1. Add the URL to the environment's list for that portal (for example `TRADER_PORTAL_URLS`) and its origin to `PORTAL_ORIGINS`.
2. Run the sync. An application update replaces its redirect URIs with the document's, and the `cors` value is replaced whole, so both lists must be complete.
3. Check that the portal's `APP_URL` is one of the application's redirect URIs.

## Behaviours that surprise people

Each of these is confirmed in the 1.1.0 source.

| Behaviour                                                                                                                                                                                                                                            | What it means for TNSW                                                                                                                                                                                                                                         |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Token scopes come from role grants. No grant handler reads the application's `scopes` list ([`client_credentials`.go](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/oauth/oauth2/granthandlers/client_credentials.go)).       | Grant a scope through a role. `TraderApp` lists no admin scopes, yet NSW admins get them through the `NSW Admin` role.                                                                                                                                         |
| `allowedUserTypes` is not checked at sign-in. The default authentication flow, which every TNSW application uses, never reads it; ThunderID applies it in registration and onboarding flows.                                                         | Any user on the instance can sign in to any portal and gets only the scopes their roles grant on the requested API. A wrong user type shows up as missing scopes, not as a refused sign-in.                                                                    |
| The `roles` claim lists every role the user holds anywhere on the instance, directly or through any group ([`auth_assert_executor`.go](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/flow/executor/auth_assert_executor.go)). | Relying parties filter it: the portal menu shows only roles in `IDP_ROLE_LABELS`, and the backend matches only role names its configuration names. Role names are unique only within an OU, so keep them unique across the instance, as the `CDA` prefixes do. |
| Role assignments and permissions work across OUs.                                                                                                                                                                                                    | A role in `tnsw` can be assigned to a group in `private-sector` and grant on a resource server anywhere.                                                                                                                                                       |
| An upsert moves a role, group, resource server, user type or user to the OU its document names, but leaves an existing application in the OU it was created in, and reports success.                                                                 | Moving an application means deleting it and creating it again. Locally, recreate the IdP volumes after changing any `ouId`.                                                                                                                                    |
| An upsert never deletes. Role assignments, group members and resource-server actions only accumulate.                                                                                                                                                | Remove through the REST API ([What an import does not do](#what-an-import-does-not-do)).                                                                                                                                                                       |
| `ouHandle` in a document is a path from the root, but the `ouHandle` claim is the OU's own handle.                                                                                                                                                   | Write `private-sector/acme-exports` in documents. Handles are unique only among siblings, so keep company handles unique across the instance.                                                                                                                  |
| The import API's OpenAPI examples ([`api/import.yaml`](https://github.com/thunder-id/thunderid/blob/v1.1.0/api/import.yaml)) use `apiVersion` and `kind`, and its guide says a dry run skips handle lookups.                                         | The 1.1.0 parser needs `resource_type`, and a dry run does resolve the `ouHandle` of roles, groups, resource servers and users. Follow the bootstrap documents and this page, not those examples.                                                              |

## Rotating ThunderID's own keys and passwords

M2M client secrets are in [Common changes](#common-changes) and the sync client's secret in [A token for the import API](#a-token-for-the-import-api). This part covers ThunderID's own material.

| Material                                                            | Rotation                                                                     |
| ------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| Token-signing key (`crypto.keys`, `jwt.preferred_key_id`)           | Planned, without downtime: add a key, switch to it, remove the old one later |
| Admin password                                                      | One REST call on a running instance                                          |
| TLS certificate                                                     | Replace it where TLS terminates                                              |
| Encryption key (`crypto.encryption.key`, `config/certs/crypto.key`) | Not possible in place                                                        |

### Token-signing key

ThunderID 1.1.0 signs every token with the key that `jwt.preferred_key_id` names (default `default-key`), and its JWKS publishes every key in `crypto.keys` ([`jwks/service.go`](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/oauth/jwks/service.go)). A token's `kid` is the signing certificate's thumbprint, and ThunderID checks its own refresh tokens against any configured key with that `kid` ([`runtime_crypto_provider`.go](https://github.com/thunder-id/thunderid/blob/v1.1.0/backend/internal/system/kmprovider/defaultkm/runtime_crypto_provider.go)). TNSW and the agency backends fetch the JWKS again, once, when a token carries a `kid` they have not cached ([`authn/token_parser.go`](https://github.com/OpenNSW/core/blob/ae68af6d5868ce16dfe5078adc9b2ac0b3cbe087/authn/token_parser.go)), so a rotation needs no change in TNSW.

1. Generate a new RSA key and certificate as `setup.sh` does, for example `openssl req -x509 -nodes -days 365 -newkey rsa:2048 -keyout signing-2.key -out signing-2.cert -subj "/O=ThunderID/CN=localhost"`, and put both files in `config/certs`: the `thunderid-certs` volume in compose, or the chart's `<release>-certs-pvc`, which the server pods mount read-only, so write it from a one-off pod. Keep the key file as secret as `signing.key`.

2. List every key and switch the preferred one. A `crypto.keys` list in `deployment.yaml` replaces the default list whole, so keep `default-key` and `ecdsa-key` in it. With the chart the same values are `configuration.crypto.keys` (`certFile`, `keyFile`) and `configuration.jwt.preferredKeyId`.

   ```yaml
   crypto:
     keys:
       - id: default-key
         cert_file: config/certs/signing.cert
         key_file: config/certs/signing.key
       - id: ecdsa-key
         cert_file: config/certs/ecdsa-signing.cert
         key_file: config/certs/ecdsa-signing.key
       - id: signing-key-2
         cert_file: config/certs/signing-2.cert
         key_file: config/certs/signing-2.key
   jwt:
     preferred_key_id: signing-key-2
   ```

3. Restart every replica. New tokens carry the new `kid`; the JWKS lists both RSA keys, so tokens signed with the old key still validate.

4. Wait until every token signed with the old key has expired: refresh tokens last 86400 seconds, the longest lifetime any TNSW application gets. Then remove the `default-key` entry, restart, and delete its files.

> [!WARNING]
> The new preferred key must be RSA: TNSW refuses tokens signed with any other algorithm. Removing the old key sooner makes the refresh tokens it signed fail, so portal users have to sign in again.

### Admin password

Call `POST /users/{id}/update-credentials` with the sync client's token; the route needs `system` because the permission map does not list it. The admin user's id is fixed by the image's bootstrap: `01900000-0000-7000-8000-000000000030`. The call answers 204.

```bash
jq -n --arg p "$NEW_ADMIN_PASSWORD" '{credentials: {password: $p}}' |
  curl -sS -H @<(printf 'Authorization: Bearer %s\n' "$token") \
    -H 'Content-Type: application/json' -d @- \
    "$IDP_URL/users/01900000-0000-7000-8000-000000000030/update-credentials"
```

Then store the same value where setup reads it: `ADMIN_PASSWORD` in `idp/.env` for compose, whose setup runs on every `docker compose up` and would otherwise set the old password back, or the Secret named by `setup.admin.passwordRef` for the chart, so that the record matches. Locally, changing `ADMIN_PASSWORD` and running `docker compose up` is enough on its own.

### TLS certificate

Where TLS terminates at the ingress, replace the certificate in the ingress's Secret: with the chart that is the Secret named by `ingress.tlsSecretsName`, or `gateway.tls.secretName` with the Gateway API (both default to `thunderid-tls`). Where ThunderID serves TLS itself (`server.http_only: false`), replace the files that `tls.cert_file` and `tls.key_file` name (default `config/certs/server.cert` and `server.key`) and restart. The TLS certificate signs no tokens, so nothing else changes.

### Encryption key

ThunderID 1.1.0 reads one encryption key and has no setting for a second key or step that re-encrypts stored data. Replacing `crypto.key` loses everything encrypted with it, stored client secrets included, so it cannot be rotated without losing that data. Keep it for the life of the instance and back it up with the databases.

## Upgrading ThunderID

The version lives in `compose.yml` (three services) and in the deployment's own manifests, which with ThunderID's chart means the chart version and `deployment.image.tag`. Change them together. A `helm upgrade` does not run the setup job again.

1. Read the release notes between 1.1.0 and the target for changes to the importer, token claims, `deployment.yaml` keys and databases. Because `deployment.yaml` is decoded strictly, a renamed or removed key stops the server.
2. On a branch, change the tag on the three compose services and bootstrap a throwaway local IdP: `docker compose down`, remove the `thunderid-db`, `thunderid-certs` and `thunderid-secrets` volumes as `idp/README.md` shows, and `docker compose up`. This discards the local IdP's data. `thunderid-setup` must exit 0, which means every document imported.
3. Sign in to the trader portal and one agency portal with sample users, and decode a token of each kind: check `aud`, `scope`, `roles`, `ouHandle` and `grant_type` against [What TNSW reads from tokens](#what-tnsw-reads-from-tokens). Request an M2M token and the sync client's token.
4. Re-check the behaviours in [Behaviours that surprise people](#behaviours-that-surprise-people) and the import API's request and response.
5. Upgrade staging, then run the sync's dry run, which should report `update` for every document, and the drift report.
6. Back up the four databases with `config/certs` and `config/secrets`, then upgrade production the same way.
