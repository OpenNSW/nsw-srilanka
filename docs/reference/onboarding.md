# Onboarding

Each new party starts in ThunderID; TNSW adds records or config. This page gives the procedures for bringing trader and CHA companies, agency-mode agencies, officers, NSW administrators and the machine clients of external systems onto TNSW, and for taking them off again. Every party starts as ThunderID resources, written as YAML documents and applied through the import API; TNSW then needs a company record written with `otc`, or configuration that it reads at startup. The one thing to know: the same names and handles repeat in ThunderID, `config.yaml`, the portal configuration and the artifacts, and a mismatch shows up as a 401, a 403 or an empty list, not as an error that names it.

## Parties, the people who onboard them, and the order

TNSW knows six kinds of party. Each needs resources in ThunderID, and most need something on the TNSW side as well.

| Party                                | In ThunderID                                                                                                                                                                                                 | On the TNSW side                                                                                                                                                       | Done by                                                      |
| ------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------ |
| Trader company                       | An OU under `private-sector`, its users of type `Private_User`, and their membership of `Traders`, whose role `Trader` grants the NSW API scopes                                                             | A `company_records` row written with `otc`, with the OU's handle as its `ouHandle`                                                                                     | IdP administrator, TNSW administrator                        |
| CHA company                          | The same, with membership of `CHA` (role `CHA`). One company can be both                                                                                                                                     | The same row, holding the company role `cha`                                                                                                                           | IdP administrator, TNSW administrator                        |
| Agency-mode agency                   | An OU under `government-organization`; its API as a resource server; officer and admin roles with their groups; a portal application; the clients `NSW_TO_<A>` and `<A>_TO_NSW`; its portal origin in `cors` | Its own release of the chart in `mode: agency`, with a database and a Temporal namespace. In TNSW: a `services` entry, a `catalog.clients` entry and a trade-flow step | Artifact author, IdP administrator, agency IT, TNSW operator |
| Officer or agency administrator      | A `Government_User` in the agency's OU, in the groups of the roles their tasks name                                                                                                                          | Nothing, unless the officer needs a new role: then the agency's `catalog.roles` and artifacts                                                                          | IdP administrator                                            |
| NSW administrator                    | An `Admin_User` in `tnsw`, member of `NSW Admins`                                                                                                                                                            | Nothing                                                                                                                                                                | IdP administrator                                            |
| Machine client of an external system | An M2M application in `tnsw` and a role that grants its scopes                                                                                                                                               | Depends on the client: `webhook_client_id` for GovPay+, `catalog.clients` for an agency                                                                                | IdP administrator, TNSW operator, the external party         |

`<A>` stands for an agency code such as CDA, and `<a>` for its lower-case handle. The people in the last column are roles, and one person may hold several:

- **IdP administrator:** Writes the ThunderID documents and applies them through the import API ([ThunderID](thunderid.md)). Also makes the few removals that need a REST call.
- **TNSW administrator:** Runs `otc` in the TNSW backend pod, which needs `kubectl exec` there.
- **Agency IT:** Runs an agency's release of the chart, its database and its Temporal namespace.
- **Artifact author:** Changes and releases one-trade-artifacts ([Artifacts](artifacts.md)).
- **TNSW operator:** Changes TNSW's Helm values and Secrets and rolls its backend ([Deploy and operate](deploy-operate.md)).

Every procedure assumes TNSW is deployed and its platform documents are applied to ThunderID: [`10-nsw-platform.yaml`](../../idp/bootstrap/10-nsw-platform.yaml) and [`15-tnsw-agency-clients.yaml`](../../idp/bootstrap/15-tnsw-agency-clients.yaml), with the environment's URLs and secrets. After that the procedures are independent, except that an agency's documents come before its officers.

```mermaid
flowchart TD
  accTitle: Onboarding procedures and their order
  accDescr: Every onboarding procedure starts from the platform documents in ThunderID, and a new agency's ThunderID documents come before its officers.
  PD["Platform documents in ThunderID"]
  subgraph mc["Machine client of an external system"]
    M1["App and role"] --> M2["Share secret"] --> M3["TNSW config"] --> M4["Test call"]
  end
  subgraph of["Officers and NSW admins"]
    O1["User document"] --> O2["Join groups"] --> O3["Sign-in check"]
  end
  subgraph ag["Agency-mode agency"]
    A1["Artifacts"] --> A2["IdP documents"] --> A3["DB, namespace"] --> A4["Agency release"] --> A5["Connect TNSW"]
  end
  subgraph co["Trader or CHA company"]
    C1["Company OU"] --> C2["Users, groups"] --> C3["otc record"] --> C4["Sign-in check"]
  end
  PD --> C1
  PD --> A1
  PD --> O1
  PD --> M1
  A2 -.->|agency OU and groups| O2
```

_Read each column top to bottom. All four procedures start from the platform documents (10-nsw-platform.yaml and 15-tnsw-agency-clients.yaml); a new agency's ThunderID documents must exist before its officers can join its groups._

## ThunderID steps are documents sent to the import API

Every ThunderID step below is a set of YAML documents in ThunderID's declarative format, sent to `POST /import` as a dry run and then for real. [ThunderID](thunderid.md) covers the format, the request, the token it needs and a sync pipeline. The repository runs no such pipeline; the file layout used here, with `idp/resources/` as the synced set, is that section's proposal. The procedures rely on these rules:

- **Configuration is synced; people are imported once.** OUs, resource servers, roles, groups, applications and the `cors` config belong in the set a pipeline applies on every change. Users and their group memberships go in one-off bundles: importing a user again resets its password, and group members are only ever added. The bundles hold names, emails and phone numbers, so keep them out of public repositories.
- **Every document has a fixed `id`.** Make one with `uuidgen` and keep it. Documents refer to each other by id, and a document without one is created afresh on every import, which duplicates it or fails on a name conflict. The platform ids below are those of the bootstrap files, shared by every instance built from those documents; an instance built by hand has its own.
- **Values are variables.** Secrets and per-environment URLs are `{{ .NAME }}` placeholders, filled from the request's `variables`. Never write placeholder syntax in a comment.
- **An update replaces some fields.** A re-declared role keeps only the permissions its document lists, and a re-declared group takes its name, description and OU from the document, so copy them exactly. Role assignments and group members are added to, never replaced.
- **`ouHandle` has two meanings.** In a document it is a path from the root, such as `private-sector/acme-exports`. In a token, in `otc` and in `flows.clients.ouHandle` it is the OU's own handle, `acme-exports`.
- **A user type fixes where its users go.** A user must sit in its type's OU or below it: `Private_User` under `private-sector`, `Government_User` under `government-organization`, `Admin_User` under `tnsw`. ThunderID refuses any other placement with `USR-1023` ([`user/service.go`](https://github.com/thunder-id/thunderid/blob/v1.1.2/backend/internal/user/service.go)).
- **The IdP administrator sets passwords.** A user document sets the initial password under `credentials`, from a variable; hand it over out of band. The portals have no password screen and every TNSW application has recovery turned off, so a reset is the same import with a new initial password.

| Platform resource                                                                    | id                                                                     | Declared in                                                                      |
| ------------------------------------------------------------------------------------ | ---------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `tnsw` OU                                                                            | `01a1a224-2db6-7eb0-8113-d7d3abf81c1d`                                 | [`10-nsw-platform.yaml`](../../idp/bootstrap/10-nsw-platform.yaml)               |
| `government-organization` OU                                                         | `01a13912-d1aa-7deb-8259-1f32e1f7983b`                                 | 10-nsw-platform.yaml                                                             |
| `private-sector` OU                                                                  | `01a13912-d1d8-7926-b674-4acac460492f`                                 | 10-nsw-platform.yaml                                                             |
| NSW API (resource server)                                                            | `01a13912-c46b-7138-a782-8a597d51062f`                                 | 10-nsw-platform.yaml                                                             |
| `Traders` group                                                                      | `01a13912-d46e-79f5-b937-7532771bd7b7`                                 | [`10-nsw-platform.yaml`](../../idp/bootstrap/10-nsw-platform.yaml)               |
| `CHA` group                                                                          | `01a13912-d495-7400-b5bc-541433e05751`                                 | 10-nsw-platform.yaml                                                             |
| `NSW Admins` group                                                                   | `01a13912-d377-73d1-a3e4-a5877421ca85`                                 | 10-nsw-platform.yaml                                                             |
| `AGENCY_TO_TNSW` role                                                                | `01a1a224-2dc3-79d6-a97f-801e129acf94`                                 | [`15-tnsw-agency-clients.yaml`](../../idp/bootstrap/15-tnsw-agency-clients.yaml) |
| `AGENCY_TO_TNSW_PRIVILEGED` role                                                     | `01a1a224-2dcf-7bbe-b5a7-a9bb3ac0c17f`                                 | 15-tnsw-agency-clients.yaml                                                      |
| The image's flows: authentication, registration, recovery, sign-out; theme `classic` | `01900000-0000-7000-8000-000000000061`, `…064`, `…067`, `…06a`; `…073` | ThunderID's own documents                                                        |

### When a change reaches a person

TNSW validates each token itself, against ThunderID's published keys, and cannot withdraw one. A change in ThunderID therefore takes effect only through the tokens ThunderID issues next ([`refresh_token.go`](https://github.com/thunder-id/thunderid/blob/v1.1.2/backend/internal/oauth/oauth2/granthandlers/refresh_token.go)):

| Change in ThunderID               | Effect                                                                                                                                                                                                                                  |
| --------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Added to a group, so given a role | After the person's next sign-in. A token refresh only keeps or drops the scopes the session started with.                                                                                                                               |
| Removed from a group              | At the next token refresh ThunderID drops the scopes no remaining role grants. An access token already issued stays valid until it expires, 3600 seconds after issue. The `roles` claim keeps its sign-in value until the next sign-in. |
| Password set again by import      | Sign-in needs the new password, and refresh tokens issued before the change are refused.                                                                                                                                                |
| User deleted                      | Refreshes fail. An issued access token works until it expires.                                                                                                                                                                          |

## Trader and CHA companies: OU, users and groups

A company is two things that must agree: an OU in ThunderID, whose handle every token of its users carries as `ouHandle`, and a row in `company_records` with the same handle. The OU decides which company a user acts for. The groups decide what the user may do: `Traders` gives the role `Trader`, which can create consignments, and `CHA` gives the role `CHA`, which cannot. The record's company role `cha` decides whether traders can pick the company as their CHA. The repository's own guide is [`docs/guides/onboarding-traders-and-chas.md`](../../docs/guides/onboarding-traders-and-chas.md).

```mermaid
flowchart TD
  accTitle: Onboarding a trader or CHA company
  accDescr: The IdP administrator creates the company's OU and users, the TNSW administrator registers the company under the same OU handle, and the company's users then sign in and verify.
  subgraph idp["IdP administrator"]
    S1["1 Company OU<br/>organization_unit"] --> S2["2 Users<br/>Traders, CHA groups"]
  end
  subgraph tadm["TNSW administrator, runs otc in the pod"]
    S3["3 otc company apply<br/>company_records row"]
  end
  subgraph users["Company users"]
    S4["4 Sign in<br/>trader portal"] --> S5["5 Verify<br/>company and scopes"]
  end
  S2 --> S3
  S3 --> S4
  S1 -.-|same OU handle| S3
```

_Steps 1 and 2 happen in ThunderID and step 3 in TNSW's database; the dashed line marks the OU handle the two must share. Steps 4 and 5 are the company users' check._

### Before you start

- The company id, lowercase and hyphenated, for example `acme-exports`. It is permanent. Use it as the OU handle too: the two may differ, but keeping them equal avoids a whole class of mismatch.
- The legal name, whether the company acts as a CHA, and its company data ([below](#registering-the-company-with-otc)), taken from Customs' record of the company.
- For each user: username, email, given and family name, a Sri Lankan phone number, and whether they trade, act as CHA, or both. The user types accept nine digits starting 1 to 9, optionally after `0`, `+94` or `94` (`^(?:0|\+94|94)?[1-9]\d{8}$`), and refuse any other form.
- Access to the IdP administrator's import pipeline, and a TNSW administrator who can `kubectl exec` into the TNSW backend pod.

### Step 1: the company's OU

Add the OU to the synced set, as a child of `private-sector`. `parent` takes the parent OU's id, not its handle: a handle there makes the import of this document fail.

```yaml
# idp/resources/30-companies.yaml
resource_type: organization_unit
id: <acme-ou-id>
handle: acme-exports
name: ACME EXPORTS (PVT) LTD
description: ACME EXPORTS (PVT) LTD
parent: 01a13912-d1d8-7926-b674-4acac460492f   # private-sector
isRegistrationFlowEnabled: false
isRecoveryFlowEnabled: false
```

### Step 2: the users and their groups

| The user should                           | Group     | Role it gives |
| ----------------------------------------- | --------- | ------------- |
| Create and run the company's consignments | `Traders` | `Trader`      |
| Act as CHA on other traders' consignments | `CHA`     | `CHA`         |
| Do both                                   | Both      | Both          |

People get roles only through groups; never assign `Trader` or `CHA` to a user. Put a user in `CHA` only if the company will hold the company role `cha`. Import one bundle per company, with a user document per person and each group restated with its new members, copied from [`90-sample-data.yaml`](../../idp/bootstrap/90-sample-data.yaml):

```yaml
# One-off bundle: imported once, never re-synced
resource_type: user
id: <user-id>
type: Private_User
ouHandle: private-sector/acme-exports
attributes:
  username: <username>
  email: <email>
  given_name: <given name>
  family_name: <family name>
  phone_number: <phone number>
credentials:
  password: "{{ .INITIAL_PASSWORD }}"
---
resource_type: group
id: 01a13912-d46e-79f5-b937-7532771bd7b7
name: Traders
description: Trader members group
ouId: 01a13912-d1d8-7926-b674-4acac460492f   # private-sector
members:
  - id: <user-id>
    type: user
---
resource_type: group
id: 01a13912-d495-7400-b5bc-541433e05751
name: CHA
description: CHA members group
ouId: 01a13912-d1d8-7926-b674-4acac460492f
members:
  - id: <user-id>
    type: user
```

The importer applies users before groups, whatever the order in the bundle. With several users, give each password its own variable. The dry run reports `create` for each user and `update` for both groups.

## Registering the company with otc

The company's TNSW record is written with `otc`, a CLI in the backend image at `/usr/local/bin/otc` ([`cmd/otc`](../../cmd/otc/main.go)). It reads the `db` section of the file `CONFIG_PATH` names, default `configs/config.yaml`, and resolves every placeholder in that file ([`config.go`](../../cmd/otc/config.go)). In the backend pod the chart points `CONFIG_PATH` at the server's own `/app/config/config.yaml` and sets every variable it names, so `otc` needs no setup there.

```bash
NS=tnsw
POD=$(kubectl get pods -n "$NS" -l app.kubernetes.io/component=backend \
  -o jsonpath='{.items[0].metadata.name}')
```

### Option A: apply a file

Keep each company as a file and apply it. The shape is that of [`configs/companies.example.json`](../../configs/companies.example.json):

```json
{
  "companies": [
    {
      "id": "acme-exports",
      "name": "ACME EXPORTS (PVT) LTD",
      "ouHandle": "acme-exports",
      "roles": ["cha"],
      "data": {
        "br_no": "<BR number>",
        "vat_no": "<VAT number>",
        "tin_no": "<TIN>",
        "tin_valid_from": "2020-01-01T00:00:00+05:30",
        "tin_valid_to": null,
        "address": "<full address>",
        "address2": "",
        "address3": "",
        "address4": "",
        "tel": "<phone>",
        "fax": "<fax>",
        "web": "<website>",
        "contact_email": "<email>",
        "slpacmsuser_key": "<key issued by SLPA>",
        "agencies": {
          "cda": { "registration_number": "<CDA registration number>" },
          "customs": { "status": 1 }
        }
      }
    }
  ]
}
```

Stream it into the pod on stdin, so nothing is written to the container:

```bash
kubectl exec -i -n "$NS" "$POD" -- otc company apply -f /dev/stdin < acme-exports.json
# [1/1] OK "acme-exports"
#
# Applied 1/1 company definitions (0 failed).
```

- `apply` upserts by `id`: it sets `name`, `ouHandle` and `roles`, and replaces `data` as a whole, so always apply the complete record ([`handleApplyCompanies`](../../cmd/otc/main.go)).
- The file must hold a `companies` array. A key the format does not have, such as a misspelled one, fails the whole file before anything is written. Inside `data` any key goes; nothing checks it.
- An empty `ouHandle` becomes the `id`. Roles are trimmed and de-duplicated, and a blank one is refused with `company role cannot be empty` ([`prepareWrite`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/profile/company/service.go)). `cha` is the only company role the code acts on.
- A company whose `ouHandle` another company holds fails with `ou_handle "…" is already used by another company.` The others are still applied, and the command exits 1.
- A company missing from the file is left alone. There is no `otc company delete`.

The files make a good record of what each company should hold. Keep them where the operator keeps deployment configuration, not in a public repository: they hold the SLPA keys.

### Option B: the wizard

```bash
kubectl exec -it -n "$NS" "$POD" -- env EDITOR=vi otc company add
```

It asks for the id, the name, the OU handle (Enter keeps the id) and the roles, comma-separated: `cha` for a CHA, `-` for none. It then offers to open `data` in an editor: `EDITOR`, or else the first of `nano`, `vim` and `vi` it finds. `add` refuses an id that exists. `otc company edit <id>` works the same way on an existing company: Enter keeps each value, and the edited `data` replaces the old.

### Check the record

```bash
kubectl exec -n "$NS" "$POD" -- otc company list
kubectl exec -n "$NS" "$POD" -- otc company view acme-exports
```

`view` prints `OU Handle:` and `Roles:`. The handle must equal the OU's, character for character.

v1.3.1 takes `"hasCha": true` where main takes `roles`; its wizard asks _Has Customs House Agent (CHA) capability?_, `list` and `view` show `HAS CHA` and `Has CHA:`, and its `apply` ignores unknown keys, so a file with `roles` makes a company that is not a CHA. On main a file with `hasCha` fails with `unknown field "hasCha"`, and migration [`000002_company_roles.sql`](../../migrations/000002_company_roles.sql) turns each `has_cha` into the role `cha` at upgrade.

### Company data

`data` is a JSON object that TNSW stores as given and the artifacts read; its keys, their formats and what reads each are in [Data](data.md), "User and company profiles and CHA links". Take the values from Customs' record of the company, so that what TNSW sends Customs matches what Customs holds. For every company, fill:

- `tin_no`: the CusDec carries it as the exporter code, or as the declarant code when the company is the consignment's CHA.
- `address`, `tel` and `contact_email`: agency forms and the SLPA flow are prefilled from them, and a missing one leaves its field empty. When the company is picked as CHA, the trade flow's `1b-persist_cha` step passes these three and `tin_no` on to later steps and agency flows.
- `slpacmsuser_key` (secret) , only when the company is registered with SLPA: the CMS client key SLPA issued it, which the SLPA flows send on the company's calls ([Integrations](integrations.md)).

## Verifying, changing and troubleshooting a company

### Verify end to end

1. A user of the company signs in to the trader portal. The top bar shows the company's name, from `GET /api/v1/users/me`. If it shows none, the user's OU handle and the record's `ou_handle` differ.
2. A trader sees **New Consignment** and can create a consignment. A CHA-only user does not see it.
3. If the company holds `cha`, a trader of another company finds it in the CHA picker (`GET /api/v1/companies?role=cha`; v1.3.1 asks `has_cha=true`), and its CHA users see the consignments that name it once one does.
4. A user in both groups sees, in one list, the consignments the company trades on and those it acts on as CHA.
5. For a closer look, decode the user's access token locally and check `aud` (the NSW API identifier), `ouHandle`, `roles` and `scope`.

### Common changes

| Change                           | How                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Add a user                       | Step 2 alone, with the company's OU path.                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| Make a trader company a CHA      | Add `cha` to `roles` and apply the full record, then put its CHA users in `CHA`.                                                                                                                                                                                                                                                                                                                                                                                              |
| Change the company's data        | Edit the file and apply it, or run `otc company edit <id>` with `-it`.                                                                                                                                                                                                                                                                                                                                                                                                        |
| Stop a company acting as CHA     | Remove `cha` and apply. The picker leaves the company out, and a trader who picked it before gets 400 `submission does not match the form` on submitting, from the form's `x-search` check ([`cha_search.go`](../../internal/trade/cha_search.go)); `1b-persist_cha` refuses it too, with `cha_persist: company "…" is not enabled as a CHA` ([`plugin_cha_persist.go`](../../internal/trade/plugin_cha_persist.go)). Consignments that already name it keep it as their CHA. |
| Remove a user's access           | Take the user out of `Traders` and `CHA`, then delete or lock the user ([Offboarding](#offboarding-uses-thunderid-removals-and-tnsw-configuration)). Nothing changes in TNSW.                                                                                                                                                                                                                                                                                                 |
| Move a person to another company | Create a new user in the other company's OU, deleting the old user first if the new one reuses its username or email. Do not move the existing user: TNSW stores the OU handle a user had at their first request in `user_records`, consignment creation reads that stored handle while lists read the token's, and no code updates it ([`consignment/service.go`](../../internal/consignment/service.go)).                                                                   |
| Rename an OU handle              | Avoid it. If it must happen, change together the OU in ThunderID, the record's `ouHandle` with `otc`, and the old handle wherever TNSW stored it: `case_parties.party_id` and `user_records.ou_handle`. Otherwise the company loses its consignments.                                                                                                                                                                                                                         |

### Troubleshooting

| Symptom                                                | Cause                                                                                                                                                                                   |
| ------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| No company in the top bar                              | No record has the OU handle TNSW stored for the user in `user_records`, which is the token's `ouHandle` at their first request. Compare `otc company view` with the token's `ouHandle`. |
| **Access Restricted** after sign-in                    | The token holds none of the portal's scopes: the user is in neither `Traders` nor `CHA`, or the portal's `IDP_SCOPES` lacks them.                                                       |
| 403 `caller holds neither the trader nor the cha role` | The token's `roles` lacks the names `catalog.roles` maps `trader` and `cha` to.                                                                                                         |
| 403 `creating a consignment requires the trader role`  | The token has `consignment:write`, but its `roles` lacks the name `catalog.roles` maps `trader` to.                                                                                     |
| 500 on creating a consignment                          | No record has the OU handle stored in the user's `user_records` row.                                                                                                                    |
| `invalid_target` at sign-in                            | The portal does not send `resource=` with the NSW API identifier in `IDP_EXTRA_QUERY_PARAMS`.                                                                                           |
| A user added to a group sees nothing new               | They have not signed in again since.                                                                                                                                                    |
| Import fails with `USR-1023`                           | The user's OU is not under `private-sector`.                                                                                                                                            |
| Company missing from the CHA picker                    | Its `roles` lacks `cha`.                                                                                                                                                                |
| `otc`: `Failed to load configuration`                  | Run outside the pod without `CONFIG_PATH`, or a placeholder in the file has no value.                                                                                                   |
| `otc`: `unknown field "hasCha"`                        | A v1.3.1 file on main. Write `"roles": ["cha"]`.                                                                                                                                        |

### Checklist

| Item                                                                                             | Who                         | Confirmed by                        |
| ------------------------------------------------------------------------------------------------ | --------------------------- | ----------------------------------- |
| OU document in the synced set and applied                                                        | IdP administrator           | The import reports `success` for it |
| User bundle imported, with each user in the right groups                                         | IdP administrator           | `success` for every user and group  |
| Initial passwords handed over out of band                                                        | IdP administrator           | The users can sign in               |
| Record applied with the OU's handle and the right roles                                          | TNSW administrator          | `otc company view`                  |
| `tin_no`, `address`, `tel` and `contact_email` filled; `slpacmsuser_key` if registered with SLPA | TNSW administrator          | `otc company view`                  |
| The top bar shows the company; a trader sees New Consignment                                     | A company user              | The trader portal                   |
| A CHA company appears in another company's CHA picker                                            | A trader of another company | The trader portal                   |

## Agency-mode agencies: names and artifacts first

An agency-mode agency runs TNSW's own images in `mode: agency`, with its own database, Temporal namespace, ThunderID resources and artifacts. TNSW starts the agency's review flows from a trade-flow step, and the agency's workflow sends the officer's decision back on TNSW's callback route ([Architecture](architecture.md)). The repository's guide, [`onboarding-agency-mode-agencies.md`](../../docs/guides/onboarding-agency-mode-agencies.md), creates the ThunderID resources in the Console; here they are documents. The guide's example agency, DEA, runs through this procedure. Choose your own names.

### Decide the names

Each name appears in more than one place, and the places must agree.

| What                         | Example                                                   | Repeated in                                                                                                                                     |
| ---------------------------- | --------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| Handle                       | `dea`                                                     | TNSW's `services` id and `catalog.clients` key; the trade-flow step's `service_id` and `authz` names; TNSW's clients in `check_agency_authz.py` |
| OU                           | `dea`, under `government-organization`                    | The agency's `flows.clients.ouHandle`                                                                                                           |
| API identifier               | `https://api.dea.nsw-agency.local`                        | The resource server; the agency's `authn.audience`; its portal's `resource=`; TNSW's `services` entry, `endpointParams.resource`                |
| Officer role and group       | `DEA Officer`, `DEA Officers`                             | The agency's `catalog.roles`; its portal's `IDP_ROLE_LABELS`                                                                                    |
| Admin role and group         | `DEA Admin`, `DEA Admins`                                 | The portal's `IDP_ROLE_LABELS`                                                                                                                  |
| Portal application           | `DEAPortalApp`, client `OGA_PORTAL_APP_DEA`               | The portal's `IDP_CLIENT_ID`                                                                                                                    |
| TNSW-to-agency client        | `NSW_TO_DEA_M2M`, client `NSW_TO_DEA`, role `NswToDeaM2M` | TNSW's `services` entry; the agency's `catalog.clients.tnsw`                                                                                    |
| Agency-to-TNSW client        | `DEA_TO_NSW_M2M`, client `DEA_TO_NSW`                     | The agency's `services` entry `tnsw`; TNSW's `catalog.clients.dea`                                                                              |
| Review workflow              | `dea_permit_review`                                       | The agency's `flows.clients`; the trade-flow step's `service_workflow_id`                                                                       |
| Database, Temporal namespace | `dea_db`, `dea`                                           | The agency's `db` and `temporal` sections                                                                                                       |
| Kubernetes namespace, Secret | `dea`, `dea-secrets`                                      | The agency's Helm values                                                                                                                        |
| Artifacts folder             | `dea/`, beside `cda/`                                     | The bundle name: `BUNDLES` in `build_release.py`, `deploy-release.yml`'s `bundles`, the agency's `artifactLoader` `s3.prefix`                   |

Nine steps follow, by four people. The diagram gives their order and owners; steps 2 to 9 are in the next three subsections.

```mermaid
flowchart TD
  accTitle: Onboarding an agency-mode agency
  accDescr: Onboarding an agency takes nine steps across four people, starting with the agency's artifacts and ThunderID documents and ending with TNSW connected, its review step released and deployed, and a first consignment.
  subgraph op["TNSW operator"]
    S7["7 Connect TNSW<br/>secret, service, catalog"]
    S9["9 Go live<br/>deploy, restart, test"]
  end
  subgraph ait["Agency IT"]
    S4["4 Database, namespace<br/>dea_db, Temporal dea"]
    S5["5 Agency release<br/>Secret, values, install"]
    S6["6 Check on its own<br/>officer, TNSW token"]
  end
  subgraph idp["IdP administrator"]
    S2["2 Agency documents<br/>OU, API, roles, apps"]
    S3["3 Officers<br/>users, group members"]
  end
  subgraph art["Artifact author"]
    S1["1 Agency workflows<br/>flows, release, deploy"]
    S8["8 TNSW review step<br/>EXTERNAL_REVIEW"]
  end
  S1 --> S2 --> S3 --> S4 --> S5 --> S6 --> S7 --> S8 --> S9
```

_Steps are numbered in order, each in the group of the person who does it. The ThunderID documents (2) come early because both deployments' configuration repeats their names; TNSW is connected (7) only once the agency works on its own (6), and step 9 releases and deploys the TNSW review step, then restarts the agency and TNSW._

### Step 1: the agency's artifacts

This is design work in one-trade-artifacts, released like any artifact change ([Artifacts](artifacts.md)); `cda/` is a complete example. For each kind of review, the agency's folder needs:

- A workflow with exactly one task, which the agency lists in `flows.clients`. Its task template names in `read.roles` the catalog roles that may open the task, the acting role first. The agency's OU owns the case in those roles, so they decide which officers see it. Each officer step names in its `authz` extension the roles that may run each command; a step without one refuses every write.
- A last step that sends the decision to TNSW. CDA's, from [`notify_decision.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/cda/1-export-coconut-certificate-registration/cda_officer_verification/notify_decision.json):

```json
{
  "id": "cda-officer-verification--notify-decision",
  "task_type": "AUTH_API_CALL",
  "output_namespace": "notifyresult",
  "plugin_properties": {
    "service_id": "tnsw",
    "path": "/api/v1/callbacks/{callbackToken}"
  }
}
```

TNSW's request seeds the workflow: its input becomes the `notification` variable, and its `callbackToken` is the token this step calls back on. If TNSW cannot be reached or answers 408, 429 or 5xx, the step retries for about a day and then parks for an admin; any other refusal, 401 and 403 included, parks it at once. The TNSW side of the review is step 8: agree its workflow ids and commands with the agency first.

Two scripts in the repository keep fixed lists that a new folder must join, in the same pull request:

- [`scripts/build_release.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/scripts/build_release.py): add `dea` to `BUNDLES` (`cda`, `efc`, `fcau`, `npqs`, `sltb`, `tnsw`). `release.yml` releases only the bundles listed there.
- [`check_agency_authz.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/scripts/check_agency_authz.py), which every pull request runs: an agency with roles other than `officer` needs its own entry in `NAMES`, holding its catalog roles and `"clients": {TNSW}`.

Once merged, run `release.yml`, then `deploy-release.yml` with `bundles: dea`, first with `dry_run` on and then off ([Artifacts](artifacts.md), "Releasing and deploying artifacts"). The agency's store must hold its workflows before step 5: an agency refuses to start when a workflow in `flows.clients` is missing from its current manifest.

## Agency steps 2 and 3: ThunderID documents and officers

Copy [`20-agency-cda.yaml`](../../idp/bootstrap/20-agency-cda.yaml) to `20-agency-dea.yaml` in the synced set, give every document a new id, and change the names. The importer sorts documents by type (OUs, resource servers, applications, users, groups, roles, then server configs), so a role may name a group or an application that comes after it in the file. The documents, subject by subject:

### The OU and the API

```yaml
# idp/resources/20-agency-dea.yaml
resource_type: organization_unit
id: <dea-ou-id>
handle: dea
name: DEA
description: Department of Export Agriculture
parent: 01a13912-d1aa-7deb-8259-1f32e1f7983b   # government-organization
isRegistrationFlowEnabled: false
isRecoveryFlowEnabled: false
---
resource_type: resource_server
id: <dea-api-id>
name: DEA API
description: DEA API resource server
identifier: https://api.dea.nsw-agency.local
type: API
ouId: <dea-ou-id>
delimiter: ":"
resources:
  - name: Consignment
    handle: consignment
    description: Consignment resource
    actions:
      - { name: Read, handle: read, description: Read action }
      - { name: Admin Read, handle: adminread, description: Admin Read action }
      - { name: Admin Write, handle: adminwrite, description: Admin Write action }
  - name: Task
    handle: task
    description: Task resource
    actions:
      - { name: Read, handle: read, description: Read action }
      - { name: Write, handle: write, description: Write action }
  - name: Profile
    handle: profile
    description: Profile resource
    actions:
      - { name: Read, handle: read, description: Read action }
  - name: Storage
    handle: storage
    description: Storage resource
    actions:
      - { name: Read, handle: read, description: Read action }
      - { name: Write, handle: write, description: Write action }
  - name: Workflow
    handle: workflow
    description: Workflow resource
    actions:
      - { name: Inject, handle: inject, description: Inject action }
```

Keep the OU under `government-organization`: officers are `Government_User` users, which ThunderID places only in that OU or below it. The resource handles and actions are fixed, because the backend checks the scope names they make (`task:write`, `workflow:inject` and the rest) in both modes. The identifier is a name, never fetched; it must equal the agency's `authn.audience`. Set no default resource server ([ThunderID](thunderid.md)).

### Roles and groups

```yaml
resource_type: role
id: <dea-officer-role-id>
name: DEA Officer
description: Role for DEA officers working tasks in the DEA deployment
ouId: <dea-ou-id>
permissions:
  - resourceServerId: <dea-api-id>
    permissions:
      - consignment:read
      - profile:read
      - storage:read
      - storage:write
      - task:read
      - task:write
assignments:
  - id: <dea-officers-group-id>
    type: group
---
resource_type: group
id: <dea-officers-group-id>
name: DEA Officers
description: DEA officers group
ouId: <dea-ou-id>
---
resource_type: role
id: <dea-admin-role-id>
name: DEA Admin
description: Role for DEA admins, who view any case and its workflows and resolve or force-park their nodes
ouId: <dea-ou-id>
permissions:
  - resourceServerId: <dea-api-id>
    permissions:
      - consignment:adminread
      - consignment:adminwrite
      - profile:read
assignments:
  - id: <dea-admins-group-id>
    type: group
---
resource_type: group
id: <dea-admins-group-id>
name: DEA Admins
description: DEA admins group
ouId: <dea-ou-id>
```

Each further role the agency's tasks name gets a role and group of its own, shaped like the officer's, as CDA's staff roles are ([Officers and per-task roles](#officers-and-per-task-roles)).

### The portal and the TNSW-to-agency client

The portal application is `CDAPortalApp` with these keys changed. Everything else stays as in CDA's document: the flows and theme, `allowedUserTypes: [Government_User]`, PKCE with no secret, the token attributes, the scopes and the scope claims.

```yaml
# DEAPortalApp: CDAPortalApp with these keys changed (excerpt)
resource_type: application
id: <dea-portal-app-id>
ouId: <dea-ou-id>
name: DEAPortalApp
description: Application for the DEA officer portal (trader-app in agency mode)
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: OGA_PORTAL_APP_DEA
      redirectUris:
        {{- range .DEA_PORTAL_URLS }}
        - "{{ . }}"
        {{- end }}
      postLogoutRedirectUris:
        {{- range .DEA_PORTAL_URLS }}
        - "{{ . }}"
        {{- end }}
```

TNSW calls the agency as `NSW_TO_DEA`, a client in the agency's OU with a role on the agency's API. The application is `NSW_TO_CDA_M2M` with its names changed, in full:

```yaml
resource_type: application
id: <nsw-to-dea-app-id>
ouId: <dea-ou-id>
name: NSW_TO_DEA_M2M
description: Machine-to-machine integration for NSW to DEA
type: m2m
authFlowId: 01900000-0000-7000-8000-000000000061
registrationFlowId: 01900000-0000-7000-8000-000000000064
isRegistrationFlowEnabled: false
recoveryFlowId: 01900000-0000-7000-8000-000000000067
isRecoveryFlowEnabled: false
signOutFlowId: 01900000-0000-7000-8000-00000000006a
assertion:
  validityPeriod: 3600
loginConsent:
  validityPeriod: 0
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: NSW_TO_DEA
      clientSecret: "{{ .NSW_TO_DEA_SECRET }}"
      grantTypes:
        - client_credentials
      tokenEndpointAuthMethod: client_secret_basic
      pkceRequired: false
      publicClient: false
      requirePushedAuthorizationRequests: false
      dpopBoundAccessTokens: false
      includeActClaim: false
      token:
        accessToken:
          userConfig:
            validityPeriod: 3600
          clientConfig:
            validityPeriod: 3600
        idToken: { validityPeriod: 3600 }
        refreshToken: { validityPeriod: 86400 }
      scopes:
        - workflow:inject
        - task:write
      userInfo:
        responseType: JSON
      scopeClaims:
        phone:
        profile:
        roles:
          - roles
        address:
        email:
---
resource_type: role
id: <nsw-to-dea-role-id>
name: NswToDeaM2M
description: Role for NSW injecting workflows into the DEA deployment and replying on its parked steps
ouId: <dea-ou-id>
permissions:
  - resourceServerId: <dea-api-id>
    permissions:
      - task:write
      - workflow:inject
assignments:
  - id: <nsw-to-dea-app-id>
    type: app
```

`workflow:inject` lets TNSW start the agency's flows, and `task:write` lets it reply on the agency's parked steps.

### The agency-to-TNSW client, in TNSW's OU

The agency calls TNSW as a client in the `tnsw` OU that shares TNSW's role `AGENCY_TO_TNSW`. Add the client to `15-tnsw-agency-clients.yaml` as a copy of `CDA_TO_NSW_M2M`, and add its id to the role's assignments. The role document keeps its full permission list:

```yaml
# DEA_TO_NSW_M2M: CDA_TO_NSW_M2M with these keys changed (excerpt)
resource_type: application
id: <dea-to-nsw-app-id>
ouId: 01a1a224-2db6-7eb0-8113-d7d3abf81c1d   # tnsw
name: DEA_TO_NSW_M2M
description: Machine-to-machine integration for DEA to NSW
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: DEA_TO_NSW
      clientSecret: "{{ .DEA_TO_NSW_SECRET }}"
---
resource_type: role
id: 01a1a224-2dc3-79d6-a97f-801e129acf94
name: AGENCY_TO_TNSW
description: Role for the agencies' machine-to-machine clients calling the NSW API
ouId: 01a1a224-2db6-7eb0-8113-d7d3abf81c1d
permissions:
  - resourceServerId: 01a13912-c46b-7138-a782-8a597d51062f   # NSW API
    permissions:
      - consignment:read
      - storage:read
      - storage:write
      - task:write
assignments:
  - id: 01a13912-e039-7385-947d-9c38ce44e56d   # CDA_TO_NSW_M2M
    type: app
  - id: 01a13912-e193-75f7-b42d-bb146f782490   # EFC_TO_NSW_M2M
    type: app
  - id: 01a13912-e345-7d54-8bc2-d72a77458fda   # FCAU_TO_NSW_M2M
    type: app
  - id: 01a13912-e499-78f1-9b2d-44e5c852cc46   # NPQS_TO_NSW_M2M
    type: app
  - id: 01a13912-e66f-7d35-b722-1dda19c2f501   # SLTB_TO_NSW_M2M
    type: app
  - id: <dea-to-nsw-app-id>                    # DEA_TO_NSW_M2M
    type: app
```

If the agency's workflows generate documents (an `HTML_DOCUMENT_GENERATOR` step), add `storage:internalwrite` to the client's `scopes` and its id to the assignments of `AGENCY_TO_TNSW_PRIVILEGED`, as `NPQS_TO_NSW` has. Leave both out otherwise.

### CORS and the variables

The bootstrap's `cors` document lists the local origins as a literal; in the synced set it takes them from a list variable:

```yaml
# cors, in idp/resources/10-nsw-platform.yaml: every portal's origin
resource_type: server_config
name: cors
value:
  allowedOrigins:
    {{- range .PORTAL_ORIGINS }}
    - "{{ . }}"
    {{- end }}
```

Add to the environment's values `DEA_PORTAL_URLS`, and the portal's origin to `PORTAL_ORIGINS`, which must keep every other portal's origin because the import replaces the whole `cors` value. Add the secrets `NSW_TO_DEA_SECRET` and `DEA_TO_NSW_SECRET`, made with `openssl rand -hex 32`; the same values go into the agency's Secret (step 5) and TNSW's (step 7). The dry run must report `create` for each new document and `update` for `AGENCY_TO_TNSW` and `cors`.

### Step 3: the officers

Create the officers as [Officers and per-task roles](#officers-and-per-task-roles) shows, with `ouHandle: government-organization/dea` and the groups above. Step 6 needs at least one.

## Agency steps 4 to 6: database, release and a check on its own

### Step 4: the database and the Temporal namespace

The agency shares the PostgreSQL server and the Temporal cluster with TNSW, and nothing else: it has its own database, and its own namespace so that neither deployment's workers pick up the other's workflows.

```bash
psql -h <db-host> -U <admin-user> -d postgres -c 'CREATE DATABASE dea_db'
temporal operator namespace create --namespace dea --address <temporal-host>:7233
```

The release's migration Job creates the tables. They are TNSW's own migrations, so keep the agency on TNSW's chart version.

### Step 5: the agency's release

The agency is a second release of the `lk-tnsw` chart, in its own namespace, running the same images. Create its Secret first. The agency-to-TNSW secret is step 2's `DEA_TO_NSW_SECRET`, and the storage token keyset is the agency's own, never TNSW's:

```bash
kubectl create namespace dea
read -rs -p 'DB password: ' DB; echo
read -rs -p 'DEA_TO_NSW secret: ' A2N; echo
KEYSET="$(date +%Y-%m):$(openssl rand -base64 32)"
DB="$DB" A2N="$A2N" KEYSET="$KEYSET" jq -n '{
  apiVersion: "v1", kind: "Secret", metadata: {name: "dea-secrets"},
  stringData: {"db-password": $ENV.DB, "m2m-dea-to-nsw-secret": $ENV.A2N,
               "storage-token-keyset": $ENV.KEYSET}
}' | kubectl apply -n dea -f -
unset DB A2N KEYSET
```

Start the values from [`values-example.yaml`](../../deployments/helm/values-example.yaml) for images, routes and resources, and change what differs for an agency, with [`configs/agency/cda/config.yaml`](../../configs/agency/cda/config.yaml) as the reference. An agency takes no payments, so drop the `payment` section and the GovPay+ key volume. [Configuration](configuration.md) explains every key.

```yaml
backend:
  env:
    DB_PASSWORD:
      valueFrom: { secretKeyRef: { name: dea-secrets, key: db-password } }
    M2M_DEA_TO_NSW_SECRET:
      valueFrom: { secretKeyRef: { name: dea-secrets, key: m2m-dea-to-nsw-secret } }
    STORAGE_TOKEN_KEYSET:
      valueFrom: { secretKeyRef: { name: dea-secrets, key: storage-token-keyset } }
  volumes: []
  volumeMounts: []
  config:
    mode: agency
    server:
      port: 8080
      logLevel: info
      serviceURL: "https://dea-api.example.com"
      maxRequestBytes: 1048576
      readHeaderTimeout: 5s
      readTimeout: 15s
      writeTimeout: 30s
      idleTimeout: 60s
    db:
      driver: postgres
      postgres:
        host: <db-host>
        port: 5432
        user: <db-user>
        password: "{{env:DB_PASSWORD}}"
        name: dea_db
        sslMode: require
        pool: { maxIdleConns: 10, maxOpenConns: 100, maxConnLifetimeSeconds: 3600 }
    temporal: { host: <temporal-host>, port: 7233, namespace: dea }
    storage:
      type: proxy
      tokenKeyset: "{{env:STORAGE_TOKEN_KEYSET}}"
      proxy:
        service: tnsw
        uploadPath: /api/v1/storage
        internalUploadPath: /api/v1/internal/storage
        downloadPath: /api/v1/storage/{key}
        deletePath: /api/v1/storage/{key}
        allowedUploadTypes: [application/pdf, image/jpeg, image/png]
    authn:
      jwksURL: https://idp.example.com/oauth2/jwks
      issuer: https://idp.example.com
      audience: https://api.dea.nsw-agency.local
    catalog:
      roles:
        officer: DEA Officer
      clients:
        tnsw: NSW_TO_DEA
    flows:
      clients:
        enabled: true
        ouHandle: dea
        caseColumns: { name: /traderCompany/name }
        workflows:
          - { id: dea_permit_review, clients: [tnsw] }
    artifactLoader:
      type: s3
      s3:
        bucket: <artifact-bucket>
        region: <region>
        endpoint: <S3-compatible endpoint, or empty for AWS S3>
        prefix: <S3_PREFIX>/dea   # where deploy-release.yml writes the dea bundle
        # accessKey, secretKey: read-only credentials, else the default AWS chain
    cors:
      allowedOrigins: ["https://dea.example.com"]
      allowedMethods: [GET, POST, PUT, DELETE, OPTIONS]
      allowedHeaders: [Content-Type, Authorization]
      allowCredentials: true
      maxAge: 3600
    services:
      - id: tnsw
        url: https://nsw-api.example.com
        timeout: 30s
        auth:
          type: oauth2
          oauth2:
            tokenURL: https://idp.example.com/oauth2/token
            clientID: DEA_TO_NSW
            clientSecret: "{{env:M2M_DEA_TO_NSW_SECRET}}"
            scopes: ["task:write", "storage:read", "storage:write"]
            endpointParams:
              resource: https://api.nsw-srilanka.local
    # notification: as for TNSW, if the agency's workflows send email or SMS
migration:
  enabled: true
  env:
    DB_PASSWORD:
      valueFrom: { secretKeyRef: { name: dea-secrets, key: db-password } }
  config:
    db:
      driver: postgres
      postgres: { host: <db-host>, port: 5432, user: <db-user>, password: "{{env:DB_PASSWORD}}", name: dea_db, sslMode: require }
frontend:
  config:
    APP_MODE: "agency"
    API_BASE_URL: "https://dea-api.example.com"
    APP_URL: "https://dea.example.com"
    IDP_BASE_URL: "https://idp.example.com"
    IDP_CLIENT_ID: "OGA_PORTAL_APP_DEA"
    IDP_EXTRA_QUERY_PARAMS: "resource=https://api.dea.nsw-agency.local"
    IDP_SCOPES: "openid,profile,email,group,role,ou,consignment:read,task:read,task:write,storage:read,storage:write,profile:read,consignment:adminread,consignment:adminwrite"
    IDP_ROLE_LABELS:
      "DEA Officer": { title: "DEA Officer", description: "Reviews and completes the tasks DEA receives from the National Single Window." }
      "DEA Admin": { title: "DEA Admin", description: "Views any case and its workflows, and resolves or force-parks their nodes." }
```

```bash
helm install dea oci://ghcr.io/opennsw/charts/lk-tnsw --version <TNSW version> -n dea -f dea-values.yaml
kubectl get pods -n dea
```

The migration Job runs first, and the backend becomes ready once it reaches its database and ThunderID's keys. The config has no built-in defaults: the backend stops at startup without `server`, the three `db.postgres.pool` settings, or `cors.allowedMethods` and `cors.allowedHeaders`. The agency also refuses to start if `flows.clients` is off or empty, or if a workflow it lists is missing from the current manifest in the store, does not have exactly one task, or has a task whose `read.roles` is empty or names a role `catalog.roles` lacks ([`caseflow/config.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/config.go)).

### Step 6: check the agency on its own

1. An officer signs in at the portal URL and sees an empty case list. A 403 there means the officer role's name differs between ThunderID and `catalog.roles`.

2. TNSW's client can get a token for the agency's API. On a machine that may hold the secret:

   ```bash
   read -rs -p 'NSW_TO_DEA secret: ' SECRET; echo
   printf 'user = "NSW_TO_DEA:%s"\n' "$SECRET" |
     curl -sS --config - https://idp.example.com/oauth2/token \
       -d grant_type=client_credentials \
       --data-urlencode 'scope=workflow:inject task:write' \
       --data-urlencode 'resource=https://api.dea.nsw-agency.local' |
     jq -r .access_token |
     jq -R 'split(".")[1] | gsub("-";"+") | gsub("_";"/")
            | . + ("=" * ((4 - length % 4) % 4)) | @base64d | fromjson | {aud, scope, client_id}'
   unset SECRET
   ```

   `aud` must be the API identifier, and `scope` must hold `workflow:inject` and `task:write`.

3. Start no flow by hand: it would leave a case that no one can finish. The first real one comes from TNSW in step 9.

## Agency steps 7 to 9: connecting TNSW

TNSW reads its side at startup, so make the changes together and roll its backend once.

### Step 7: secret, service and catalog

```bash
read -rs -p 'NSW_TO_DEA secret: ' S; echo
S="$S" jq -n '{stringData: {"m2m-dea-secret": $ENV.S}}' |
  kubectl patch secret nsw-secrets -n tnsw --type merge --patch-file /dev/stdin
unset S
```

```yaml
# TNSW's Helm values: add beside the existing entries
backend:
  env:
    M2M_NSW_TO_DEA_SECRET:
      valueFrom: { secretKeyRef: { name: nsw-secrets, key: m2m-dea-secret } }
  config:
    catalog:
      clients:
        dea: DEA_TO_NSW
    services:
      - id: dea
        url: https://dea-api.example.com
        timeout: 30s
        auth:
          type: oauth2
          oauth2:
            tokenURL: https://idp.example.com/oauth2/token
            clientID: NSW_TO_DEA
            clientSecret: "{{env:M2M_NSW_TO_DEA_SECRET}}"
            scopes: ["workflow:inject", "task:write"]
            endpointParams:
              resource: https://api.dea.nsw-agency.local
    storage:
      allowedInternalUploadTypes:
        dea: [text/html]   # only if the agency generates documents
```

```bash
helm upgrade lk-tnsw oci://ghcr.io/opennsw/charts/lk-tnsw --version <TNSW version> -n tnsw -f <tnsw-values>.yaml
```

- The `services` id, the `catalog.clients` key, and the trade-flow step's `service_id` and `authz` names are all the handle. TNSW issues the file tokens it sends the agency to the client that `catalog.clients` maps the step's `service_id` to.
- Helm replaces a list whole, so the `services` list in the values keeps every other entry.
- Each type in `allowedInternalUploadTypes` needs an entry in `storage.uploadTypeExtensions`, or TNSW does not start; the example config has `text/html`.

### Step 8: the trade-flow step

In one-trade-artifacts, under `tnsw/`, the step that hands work to an agency is an `EXTERNAL_REVIEW` task. CDA's application review, from [`officer_verification.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/cda/1-export-coconut-certificate-registration/1-application/officer_verification.json):

```json
{
  "id": "cda-apply-coconut-cert--officer-verification",
  "task_type": "EXTERNAL_REVIEW",
  "output_namespace": "verificationform",
  "plugin_properties": {
    "officer_jsonforms_id": "cda-apply-coconut-cert--officer-verification-form",
    "service_id": "cda",
    "path": "/api/v1/internal/cases/{caseId}/flows",
    "service_workflow_id": "cda_officer_verification",
    "reply_command": "resubmit"
  },
  "extensions": [
    {
      "id": "authz",
      "phase": "PRE_RESUME",
      "properties": {
        "QUEUED_EXTERNALLY": { "approve": ["cda"], "needs_more_info": ["cda"] }
      }
    }
  ]
}
```

- For DEA, `service_id` is `dea` and `service_workflow_id` is `dea_permit_review`, the workflow as the agency's `flows.clients` lists it. `{caseId}` becomes the consignment's id.
- `authz` lists, for each command the agency's decision can carry, the catalog names allowed to send it. TNSW refuses every write to a step that declares no `authz`, the agency's callback included ([`app.go`](../../internal/bootstrap/app.go)).
- `reply_command` appears where the artifacts let the two sides ask each other for more information without a new flow ([Artifacts](artifacts.md)).
- In the same pull request, add `dea` to `NAMES[TNSW]["clients"]` in [`check_agency_authz.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.github/scripts/check_agency_authz.py). Without it CI refuses the step with `its service_id 'dea' is not a client of the tnsw catalog`.

### Step 9: go live

1. Run `release.yml` for the step 8 change.
2. Run `deploy-release.yml` with `bundles: dea tnsw` (or `tnsw` alone if `dea/` did not change), first with `dry_run` on, then off.
3. Restart the agency's backend if its bundle changed, then TNSW's ([Artifacts](artifacts.md), "Making a release live"). New flows start on the highest manifest; running flows keep theirs.
4. Run a real consignment through. The officer sees the case and decides, and the trader's consignment moves on.

This assumes TNSW reads the `tnsw` bundle from the store. A TNSW on the `github` loader, as in the Helm example, switches to the store once first, by the procedure in [Artifacts](artifacts.md), "Switching a running deployment to a release store": on a `github` source every flow is version 1, so changing the source changes the templates under running flows.

## Agency values that must match, changes and faults

### Values that must match

| This value                                 | Must equal                                                                                                        | Otherwise                                                                                                                     |
| ------------------------------------------ | ----------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| The agency's `authn.audience`              | The resource server's identifier, the portal's `resource=`, and TNSW's `services` entry `endpointParams.resource` | 401 for officers, or for TNSW's flow start                                                                                    |
| Each value in the agency's `catalog.roles` | The role's name in ThunderID                                                                                      | 403 for officers                                                                                                              |
| The agency's `flows.clients.ouHandle`      | The agency OU's handle                                                                                            | Officers see no cases; opening a task answers 404 `task not found`, and acting on one answers 403                             |
| The agency's `catalog.clients.tnsw`        | `NSW_TO_DEA`, the client ID, not the application name `NSW_TO_DEA_M2M` (CDA's config maps `tnsw: NSW_TO_CDA`)     | TNSW's replies get 403 `client "…" is not permitted for this command`                                                         |
| TNSW's `catalog.clients.dea`               | `DEA_TO_NSW`                                                                                                      | Decisions get 403, and the step fails with `service "dea" maps to no client in the catalog, so it cannot be sent file tokens` |
| The agency's `flows.clients` workflow id   | The step's `service_workflow_id`                                                                                  | 404 `flow not found` on the flow start                                                                                        |
| The keys of `IDP_ROLE_LABELS`              | The role names                                                                                                    | The user menu lists no role; nothing else changes                                                                             |

### Common changes

| Change                       | Where                                                                                                                                                                                 |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Add an officer               | [Officers and per-task roles](#officers-and-per-task-roles)                                                                                                                           |
| Add a role                   | A role and group in ThunderID, the agency's `catalog.roles`, the tasks' `read.roles` and `authz`, and `IDP_ROLE_LABELS` ([Officers and per-task roles](#officers-and-per-task-roles)) |
| Add a kind of review         | A workflow (step 1), released and deployed to the agency's store before it goes in `flows.clients`; the TNSW step (step 8); then step 9's release, deploy and restarts                |
| Add a portal URL             | `DEA_PORTAL_URLS`, `PORTAL_ORIGINS`, and the agency's `cors.allowedOrigins`                                                                                                           |
| Rename the officer role      | The role document, the agency's `catalog.roles` and `IDP_ROLE_LABELS`, together                                                                                                       |
| Rotate `NSW_TO_DEA`'s secret | New value in the pipeline's secrets, sync, then TNSW's Secret and a restart of TNSW's backend                                                                                         |
| Rotate `DEA_TO_NSW`'s secret | New value in the pipeline's secrets, sync, then the agency's Secret and a restart of its backend                                                                                      |
| Upgrade                      | `helm upgrade` with TNSW's chart version; the two share migrations ([Deploy and operate](deploy-operate.md))                                                                          |

### Troubleshooting

| Symptom                                                     | Likely cause                                                                                                                                                                                                                                                        |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Importing an officer fails with `USR-1023`                  | The agency's OU is not under `government-organization`.                                                                                                                                                                                                             |
| A client's token lacks a scope it asked for                 | No role assigned to the client grants it. ThunderID drops ungranted scopes without an error.                                                                                                                                                                        |
| A token request fails with `invalid_target`                 | No `resource`, or one that is no resource server's identifier.                                                                                                                                                                                                      |
| The backend exits at startup naming `mode` or `tokenKeyset` | `mode` is missing or misspelled, or `STORAGE_TOKEN_KEYSET` is unset.                                                                                                                                                                                                |
| Temporal errors about the namespace                         | The namespace was not created, or `temporal.namespace` differs.                                                                                                                                                                                                     |
| Flow start 403 `insufficient scope`                         | `NswToDeaM2M` is not assigned to `NSW_TO_DEA`, or TNSW's `services` entry does not request `workflow:inject`.                                                                                                                                                       |
| Flow start 409                                              | A flow with this `flowId` exists on another case, or `flows.clients` maps its workflow id to a different template.                                                                                                                                                  |
| Officers cannot open or upload documents                    | `DEA_TO_NSW` lacks `AGENCY_TO_TNSW`, or `M2M_DEA_TO_NSW_SECRET` is wrong.                                                                                                                                                                                           |
| The officer decides but the consignment does not move       | The decision step is retrying or parked: look for `api_call: call refused` in the agency's log. A 401 means the token's `aud` is not TNSW's `authn.audience`; a 403, that `DEA_TO_NSW` lacks `task:write` or is not `dea` in TNSW's catalog and the step's `authz`. |

### Checklist

| Item                                                                                                                    | Who                            | Confirmed by                                            |
| ----------------------------------------------------------------------------------------------------------------------- | ------------------------------ | ------------------------------------------------------- |
| Names decided and agreed by both sides                                                                                  | All four                       | The names table filled in                               |
| `dea` in `BUNDLES` of `build_release.py` and, with roles beyond `officer`, its `NAMES` entry in `check_agency_authz.py` | Artifact author                | CI green on the pull request                            |
| Agency workflows released and deployed to the store                                                                     | Artifact author                | The `deploy-release.yml` summary lists the `dea` bundle |
| Agency documents applied, `AGENCY_TO_TNSW` and `cors` updated                                                           | IdP administrator              | Dry run, then apply, with no failures                   |
| Officers imported into the right groups                                                                                 | IdP administrator              | The import result                                       |
| Database and namespace created                                                                                          | Agency IT                      | `psql` and `temporal operator namespace describe`       |
| Agency release installed and ready                                                                                      | Agency IT                      | `kubectl get pods -n dea`                               |
| Officer sign-in and TNSW token checked                                                                                  | Agency IT                      | Step 6                                                  |
| TNSW's secret, `services`, `catalog.clients` rolled out                                                                 | TNSW operator                  | TNSW starts and is ready                                |
| TNSW review step merged with `dea` in `NAMES[TNSW]["clients"]`, released and deployed; agency then TNSW restarted       | Artifact author, TNSW operator | A real consignment completes the review                 |

## Officers and per-task roles

An officer is a `Government_User` in the agency's OU who gets roles through the agency's groups. What an officer sees follows the tasks ([`docs/agency.md`](../../docs/agency.md), "Roles per task"). Each task template names in `read.roles` the catalog roles that may open it, and starting its flow makes the agency's OU an owner of the case in each of those roles. Each step's `authz` names the roles that may run each command. So an officer opens a task only in a role their token holds and the agency's OU owns the case in, and acts on it only if `authz` names that role too.

```mermaid
flowchart TD
  accTitle: How an officer reaches an agency task
  accDescr: An officer opens an agency task only through a role that ThunderID puts in the token, the agency's catalog maps, and the agency's OU owns the case in; the step's authz then decides who may run each command.
  subgraph tid["ThunderID"]
    OF["Officer<br/>Government_User in cda"]
    GM["Group membership<br/>e.g. CDA Officers"]
    AT["Access token<br/>roles, ouHandle, scope"]
  end
  subgraph cfg["Agency config.yaml"]
    CR["catalog.roles<br/>officer: CDA Officer"]
  end
  subgraph cas["Case and artifacts"]
    FS["Flow start from TNSW<br/>listed in flows.clients"]
    CP["case_parties<br/>agency OU per read.roles role"]
    OT["Open the task<br/>role in read.roles, OU owns case"]
    RC["Run a command<br/>step authz names the role"]
  end
  OF --> GM --> AT
  AT --> CR --> OT
  FS --> CP --> OT --> RC
```

_Read the left column down, then across to the task. The token's role must be one the agency's `catalog.roles` maps, and the agency's OU must own the case in that role, which the flow start records from the task's `read.roles`; the step's `authz` then decides which of those roles may run each command._

### Add an officer

1. Pick the groups the officer's work needs: find the catalog names that open and act on their tasks in [Flows](flows.md), "Who acts on each step", and their groups in the table below. A stand-in officer joins the _(In Lieu)_ group, not the group of the officer they stand in for. An agency administrator joins `<A> Admins`, whose role grants the admin scopes and opens the admin views rather than cases.

2. Import a bundle with the user and each group restated with the new member. For CDA's Application Reviewing Officers, from [`20-agency-cda.yaml`](../../idp/bootstrap/20-agency-cda.yaml):

   ```yaml
   # One-off bundle
   resource_type: user
   id: <officer-id>
   type: Government_User
   ouHandle: government-organization/cda
   attributes:
     username: <username>
     email: <email>
     given_name: <given name>
     family_name: <family name>
     phone_number: <phone number>
   credentials:
     password: "{{ .INITIAL_PASSWORD }}"
   ---
   resource_type: group
   id: c8ba60d2-1b87-455e-baf9-45eaed9e9f2e
   name: CDA Application Reviewing Officers
   description: CDA Application Reviewing Officers group
   ouId: 01a13912-d209-78da-9de0-dd544935e1ae   # cda
   members:
     - id: <officer-id>
       type: user
   ```

3. Hand the initial password over out of band.

4. The officer signs in to the agency's portal. The case list shows the cases whose tasks read one of their roles, and the user menu lists each role the portal's `IDP_ROLE_LABELS` names; the menu is for display only.

### Groups, catalog names and token roles

Each agency group grants one role, and the agency's `catalog.roles` maps a catalog name to that role's name. Which tasks each catalog name opens and acts on is in [Flows](flows.md), "Who acts on each step". A flow keeps the templates of the manifest version it started on, so a change to `read.roles` or `authz` reaches only flows started after it.

| Agency | Group                                                    | Catalog name                     | Token role                                                |
| ------ | -------------------------------------------------------- | -------------------------------- | --------------------------------------------------------- |
| CDA    | `CDA Officers`                                           | `officer`                        | `CDA Officer`                                             |
| CDA    | `CDA Application Reviewing Officers`                     | `application_reviewer`           | `CDA Application Reviewing Officer`                       |
| CDA    | `CDA Application Reviewing Officers (In Lieu)`           | `application_reviewer_in_lieu`   | `CDA Application Reviewing Officer (In Lieu)`             |
| CDA    | `CDA Payment Confirming Officers`                        | `payment_officer`                | `CDA Payment Confirming Officer`                          |
| CDA    | `CDA Technical Support Officers`                         | `technical_support_officer`      | `CDA Technical Support Officer`                           |
| CDA    | `CDA Quality Certificate Authorizing Officers`           | `certificate_authorizer`         | `CDA Quality Certificate Authorizing Officer`             |
| CDA    | `CDA Quality Certificate Authorizing Officers (In Lieu)` | `certificate_authorizer_in_lieu` | `CDA Quality Certificate Authorizing Officer (In Lieu)`   |
| CDA    | `CDA Processing Division Senior Officers`                | `processing_senior_officer`      | `CDA Processing Division Senior Officer`                  |
| CDA    | `CDA Marketing Division Senior Officers`                 | `marketing_senior_officer`       | `CDA Marketing Division Senior Officer`                   |
| CDA    | `CDA ASYCUDA Green Check Officers`                       | `asycuda_officer`                | `CDA ASYCUDA Green Check Officer`                         |
| CDA    | `CDA ASYCUDA Green Check Officers (In Lieu)`             | `asycuda_officer_in_lieu`        | `CDA ASYCUDA Green Check Officer (In Lieu)`               |
| EFC    | `EFC Officers`                                           | `officer`                        | `EFC Officer`                                             |
| FCAU   | `FCAU Officers`                                          | `officer`                        | `FCAU Officer`                                            |
| FCAU   | `FCAU Directors`                                         | `director`                       | `FCAU Director`                                           |
| FCAU   | `FCAU Assistant Directors`                               | `assistant_director`             | `FCAU Assistant Director`                                 |
| FCAU   | `FCAU Food and Drugs Inspectors`                         | `food_drugs_inspector`           | `FCAU Food and Drugs Inspector`                           |
| NPQS   | `NPQS Officers`                                          | `officer`                        | `NPQS Officer`                                            |
| NPQS   | `NPPO Officers`                                          | `nppo_officer`                   | `NPPO Officer`                                            |
| NPQS   | `NPPO Inspectors`                                        | `nppo_inspector`                 | `NPPO Inspector`                                          |
| NPQS   | `NPPO Assistants`                                        | `nppo_assistant`                 | `NPPO Assistant`                                          |
| SLTB   | `SLTB Officers`                                          | `officer`                        | `SLTB Officer`                                            |
| Each   | `<A> Admins`                                             | None                             | `<A> Admin`: opens the admin views of the agency's portal |

Sources: `catalog.roles` in [`configs/agency/<agency>/config.yaml`](../../configs/agency/cda/config.yaml), and the role and group documents in [`idp/bootstrap/20-agency-<agency>.yaml`](../../idp/bootstrap/20-agency-cda.yaml).

### Add a role

1. In ThunderID, add a role with the officer's scopes on the agency's API and a group that grants it, both in the agency's OU, shaped like CDA's staff roles in `20-agency-cda.yaml`.
2. In the agency's `config.yaml`, map a catalog name to the role under `catalog.roles`, for example `reviewer: DEA Reviewer`, and roll the agency's backend. Do this before the artifacts change: the agency refuses to start while a client flow's task reads a role its catalog lacks.
3. In one-trade-artifacts, name the role in the `read.roles` of the tasks it may open, the `authz` of the steps it may act on, and the agency's entry in `check_agency_authz.py`. Where a role only reads, hide the form's buttons from it with `visibleWhen.requireClaim`, for example `"role:reviewer"`. Release, deploy the agency's bundle (dry run first) and restart the agency's backend ([Artifacts](artifacts.md)).
4. Add the role to the portal's `IDP_ROLE_LABELS` so that the user menu lists it, then add officers to the group.

A role that `authz` names but `read.roles` does not owns no case, so it can never act. A case keeps the roles recorded when its flow started.

### Check that an IdP holds every agency role

The agency configs map the staff roles in the table above: ten CDA staff roles beside `CDA Officer`, three FCAU roles beside `FCAU Officer`, and three NPPO roles beside `NPQS Officer`. An agency refuses to start while a client flow's task reads a role its `catalog.roles` lacks, and an officer opens nothing without the role in their token.

1. Compare the IdP's roles and groups with the role and group documents in [`20-agency-cda.yaml`](../../idp/bootstrap/20-agency-cda.yaml), [`20-agency-fcau.yaml`](../../idp/bootstrap/20-agency-fcau.yaml) and [`20-agency-npqs.yaml`](../../idp/bootstrap/20-agency-npqs.yaml).
2. Import any that are missing through the sync, with the ids those files give them.
3. Check that each agency's `catalog.roles` and its portal's `IDP_ROLE_LABELS` hold the entries in the reference files, `config.yaml` and `portal-config.js` under [`configs/agency/cda/`](../../configs/agency/cda/config.yaml), [`configs/agency/fcau/`](../../configs/agency/fcau/config.yaml) and [`configs/agency/npqs/`](../../configs/agency/npqs/config.yaml), and add any that are missing.
4. Put each staff member in the group of their role. At one-trade-artifacts 529291f0 the four export coconut certificate reviews, `asycuda_green_check` and every FCAU task read only the staff roles, so a member of `CDA Officers` or `FCAU Officers` needs a staff group for that work.

### Checklist

| Item                                                           | Who                        | Confirmed by                                                   |
| -------------------------------------------------------------- | -------------------------- | -------------------------------------------------------------- |
| Groups chosen from the tasks the officer works on              | The agency                 | [Flows](flows.md), "Who acts on each step" and the table above |
| User bundle imported                                           | IdP administrator          | `success` for the user and each group                          |
| Initial password handed over out of band                       | IdP administrator          | The officer can sign in                                        |
| The officer sees the expected cases and can open a task        | The officer                | The agency's portal                                            |
| A new role only: `catalog.roles`, artifacts, `IDP_ROLE_LABELS` | Agency IT, artifact author | The agency starts; the artifacts' authz check passes           |

## NSW administrators

An NSW administrator is an `Admin_User` in the `tnsw` OU and a member of `NSW Admins`, whose role `NSW Admin` grants `consignment:adminread`, `consignment:adminwrite` and `profile:read` on the NSW API. The admin routes check only those scopes, so an administrator needs no company record and no catalog entry ([API](api.md) lists the routes).

1. Import a bundle:

   ```yaml
   # One-off bundle
   resource_type: user
   id: <admin-id>
   type: Admin_User
   ouHandle: tnsw
   attributes:
     username: <username>
     email: <email>
     given_name: <given name>
     family_name: <family name>
   credentials:
     password: "{{ .INITIAL_PASSWORD }}"
   ---
   resource_type: group
   id: 01a13912-d377-73d1-a3e4-a5877421ca85
   name: NSW Admins
   description: NSW admin members group
   ouId: 01a1a224-2db6-7eb0-8113-d7d3abf81c1d   # tnsw
   members:
     - id: <admin-id>
       type: user
   ```

2. Check that the trader portal requests the admin scopes and labels the role. In values-example, `IDP_SCOPES` ends with `consignment:adminread,consignment:adminwrite` and `IDP_ROLE_LABELS` has `NSW Admin`.

3. The administrator signs in to the trader portal. A user who holds only the admin scopes lands on `/admin`, which finds a consignment by id and opens its debugger. Resolving or force-parking a step needs `consignment:adminwrite`.

An agency administrator follows the same pattern in the agency: a `Government_User` in the agency's OU, in `<A> Admins`, using `/admin` in the agency's portal.

| Item                                                    | Who               | Confirmed by                         |
| ------------------------------------------------------- | ----------------- | ------------------------------------ |
| Bundle imported into `tnsw` and `NSW Admins`            | IdP administrator | `success` for the user and the group |
| Portal requests the admin scopes and labels `NSW Admin` | TNSW operator     | The portal's `config.js`             |
| Sign-in lands on `/admin` and a consignment opens       | The administrator | The trader portal                    |

## Machine clients of external systems

A system that calls TNSW gets its own client in ThunderID: an M2M application in the `tnsw` OU, which uses `client_credentials` with `client_secret_basic`, and a role that grants its scopes on the NSW API. Its tokens last 3600 seconds. SLPA is the exception: it signs its calls with a shared secret instead.

| Caller                          | Client                                                                  | Role and scopes                                                                                                                           | Routes                                                                                | TNSW configuration                                                                                                                                                                                                                 |
| ------------------------------- | ----------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| SLC Edge, for Customs           | `SLCE to NSW`, client `SLCE_TO_NSW`, in `10-nsw-platform.yaml`          | `SLCE Webhook`: `slce-webhooks:write`                                                                                                     | `POST /webhooks/slce`                                                                 | None: the route checks only the scope. `catalog.clients.slce` names the client                                                                                                                                                     |
| GovPay+                         | `GOVPAY to NSW`, client `GOVPAY_TO_NSW`, in `10-nsw-platform.yaml`      | `Payment Webhook`: `payment-webhooks:validate`, `payment-webhooks:process`                                                                | `POST /api/v1/payments/{gatewayId}/validate` and `/webhook`                           | `config.webhook_client_id` of the `govpay` payment method must equal the client ID, or every call is refused ([`VerifyWebhook`](../../external-integration/payment/govpay/identity.go))                                            |
| An agency's backend             | `<A>_TO_NSW_M2M`, client `<A>_TO_NSW`, in `15-tnsw-agency-clients.yaml` | `AGENCY_TO_TNSW`: `consignment:read`, `storage:read`, `storage:write`, `task:write`; `AGENCY_TO_TNSW_PRIVILEGED`: `storage:internalwrite` | `POST /api/v1/callbacks/{token}`, the storage routes, `POST /api/v1/internal/storage` | `catalog.clients.<a>`; `storage.allowedInternalUploadTypes.<a>` for generated documents                                                                                                                                            |
| SLPA, for service order updates | None in ThunderID                                                       | None                                                                                                                                      | `POST /webhooks/slpa`                                                                 | The route takes no token: it checks an HMAC signature made with a secret shared with SLPA, `integrations.slpaWebhookSecret` (`SLPA_WEBHOOK_SECRET`), and the backend refuses to start without it ([Integrations](integrations.md)) |

The diagram shows one call from such a client.

```mermaid
sequenceDiagram
  accTitle: A machine client calls TNSW
  accDescr: A machine client gets a token for the NSW API from ThunderID and calls TNSW with it, and TNSW checks the token against ThunderID's cached keys.
  autonumber
  participant E as External system<br/>SLC Edge, GovPay+
  participant I as ThunderID<br/>token endpoint, JWKS
  participant A as TNSW API<br/>webhook or callback
  E->>I: POST /oauth2/token, resource
  I-->>E: token: aud, scope, client_id
  E->>A: POST /webhooks/slce + token
  A-->>I: JWKS, cached
  A->>A: check signature, iss,<br/>aud, exp and scope#59;<br/>GovPay+: also client_id
  A-->>E: response
```

_The client asks ThunderID for a token bound to the NSW API (1, 2) and calls TNSW with it (3). TNSW checks the token against ThunderID's published keys, fetched and cached (4, 5); a GovPay+ call must also come from the configured client. An agency calls its own routes the same way._

### Onboard a client

1. Keep the client's documents in the synced set with its secret as a variable of its own. SLC Edge's, from [`10-nsw-platform.yaml`](../../idp/bootstrap/10-nsw-platform.yaml); the rest of the application stays as there:

   ```yaml
   # SLCE to NSW (excerpt) and its role
   resource_type: application
   id: 01a13912-e7d9-7dd6-a187-1e9c60456335
   ouId: 01a1a224-2db6-7eb0-8113-d7d3abf81c1d   # tnsw
   name: SLCE to NSW
   type: m2m
   inboundAuthConfig:
     - type: oauth2
       config:
         clientId: SLCE_TO_NSW
         clientSecret: "{{ .SLCE_TO_NSW_SECRET }}"
         grantTypes:
           - client_credentials
         tokenEndpointAuthMethod: client_secret_basic
         scopes:
           - slce-webhooks:write
   ---
   resource_type: role
   id: 01a13912-d7ca-706d-86fa-7864e2f48493
   name: SLCE Webhook
   description: Role for SLCE webhook clients
   ouId: 01a1a224-2db6-7eb0-8113-d7d3abf81c1d
   permissions:
     - resourceServerId: 01a13912-c46b-7138-a782-8a597d51062f   # NSW API
       permissions:
         - slce-webhooks:write
   assignments:
     - id: 01a13912-e7d9-7dd6-a187-1e9c60456335
       type: app
   ```

2. Make the secret with `openssl rand -hex 32`, put it in the pipeline's secrets, and apply. The role, not the application's `scopes` list, is what grants the scope.

3. Hand the external party what it needs, the secret through a channel the operator trusts:

   - **Token endpoint:** `<ThunderID public URL>/oauth2/token`
   - **Client:** `SLCE_TO_NSW` and its secret, sent as HTTP Basic, with `grant_type=client_credentials`
   - **Scope:** `slce-webhooks:write`
   - **Resource:** `resource=` the NSW API identifier (`https://api.nsw-srilanka.local` in the examples). ThunderID has no default resource server here, so a request without it fails with `invalid_target`.
   - **Lifetime:** 3600 seconds; get a new token before it ends.

4. Set TNSW's side from the table above, and roll the backend if anything changed ([Configuration](configuration.md)).

5. Request a token as the client, as in agency step 6 with `SLCE_TO_NSW`, its scope and the NSW API's identifier, and check `aud`, `scope` and `client_id`. Then the external party sends a test call ([Integrations](integrations.md) has the payloads).

A caller that needs a scope TNSW does not define is a code change: a route, its scope in `internal/scopes/scopes.go`, and the spec ([API](api.md)). TNSW's own outbound credentials are in [Integrations](integrations.md): `NSW_TO_<A>` are ThunderID clients made with each agency, `slpa` uses a client that SLPA's server issues, `ippc-hub` a client certificate, and `customs-asycuda` a client at the token URL its entry names.

| Item                                                                  | Who                               | Confirmed by                    |
| --------------------------------------------------------------------- | --------------------------------- | ------------------------------- |
| Application and role in the synced set, with the secret as a variable | IdP administrator                 | The import result               |
| Client ID, secret, token endpoint, scope and `resource` handed over   | IdP administrator                 | The external party gets a token |
| TNSW's configuration for the client set and rolled out                | TNSW operator                     | TNSW starts and is ready        |
| Token checked and a test call accepted                                | The external party, TNSW operator | TNSW's logs or audit stream     |

## Offboarding uses ThunderID removals and TNSW configuration

Nothing in TNSW deletes or disables a party, and ThunderID 1.1.2 has no disabled state for a user ([`user/model.go`](https://github.com/thunder-id/thunderid/blob/v1.1.2/backend/internal/user/model.go)). Offboarding therefore happens in ThunderID, plus a configuration change for clients and agencies. An import never removes anything, so removals are REST calls made with the sync client's token, in a reviewed change that also removes the documents ([ThunderID](thunderid.md)). [When a change reaches a person](#thunderid-steps-are-documents-sent-to-the-import-api) gives the timing.

| Party            | Steps                                                                                                                                                                                                                                                                                                                                                        | What stays                                                                                                                                                        |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A person         | Remove them from their groups with `POST /groups/{id}/members/remove`, body `{"members": [{"id": "<user-id>", "type": "user"}]}`. Then either delete the user (`DELETE /users/{id}`), or keep the account and lock it: import its document again, every attribute restated, with a new random password that nobody holds.                                    | TNSW's `user_records` row, which consignments and tasks refer to. Tasks an officer claimed stay claimed in their name until another officer takes the claim over. |
| A company        | Offboard each of its users. If it acts as CHA, remove `cha` from its roles with `otc` so that traders cannot pick it.                                                                                                                                                                                                                                        | The record and the OU: consignments refer to the company and its OU handle. There is no `otc company delete`.                                                     |
| A machine client | Import its application with a new random secret, which stops new tokens at once. Then remove its role assignment (`POST /roles/{id}/assignments/remove`, body `{"assignments": [{"id": "<app-id>", "type": "app"}]}`) or delete it (`DELETE /applications/{id}`), and remove what TNSW configures for it.                                                    | Tokens issued before, for up to 3600 seconds.                                                                                                                     |
| An agency        | Release artifacts whose trade flows hand it no work. Flows keep the manifest version they started on, so keep the agency and TNSW's configuration for it until the consignments that started earlier are past its steps. Then remove TNSW's `services` entry, `catalog.clients` entry and secret, uninstall the release, and remove its ThunderID resources. | The agency's database, the record of its cases.                                                                                                                   |

| Item                                                             | Who                              | Confirmed by                                                                                                                                                       |
| ---------------------------------------------------------------- | -------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Group memberships removed, user deleted or locked                | IdP administrator                | `GET /users/{id}/groups` lists no group                                                                                                                            |
| Documents removed from Git in the same change as the REST calls  | IdP administrator                | The drift report ([ThunderID](thunderid.md)) shows nothing for them                                                                                                |
| Company's `cha` role removed, if it had one                      | TNSW administrator               | `otc company view`                                                                                                                                                 |
| Client secret replaced, role removed, TNSW configuration removed | IdP administrator, TNSW operator | A token request with the old secret fails                                                                                                                          |
| An agency: no open flow can still reach its steps                | TNSW operator                    | TNSW's `case_flows` holds no row whose `status` is not `COMPLETED` and whose `manifest_version` is older than the first manifest version without the agency's step |

## Trying a procedure on the local stack

Compose applies `idp/bootstrap/` to the local IdP on every `docker compose up`, and its `seed-companies` service applies `configs/companies.json`, which `make setup` copies from the example once. To rehearse a company, add its OU, users and memberships to `90-sample-data.yaml` after the `adam-pvt-ltd` entries, each with its own id, and the company to `configs/companies.json`; then run `docker compose up`, or `docker compose run --rm seed-companies` to apply the companies again. A natively run backend takes `go run ./cmd/otc company apply -f configs/companies.json`. An agency starts from a copy of `configs/agency/cda/` and of `20-agency-cda.yaml`, as [`configs/agency/cda/README.md`](../../configs/agency/cda/README.md) describes. [Build and release](build-release.md) covers the local stack.

> [!WARNING]
> `make setup` copies `companies.example.json` only when `configs/companies.json` is missing. A local file that holds `hasCha` makes `seed-companies` fail with `unknown field "hasCha"`: copy the example again, or write `"roles": ["cha"]`. After changing any `ouId` in the bootstrap files, recreate the IdP volumes, because an upsert never moves an existing application to another OU.
