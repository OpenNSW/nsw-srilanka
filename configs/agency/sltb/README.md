# SLTB agency

Configuration to run this backend as the Sri Lanka Tea Board (SLTB),
next to TNSW on the same machine. How agency mode works is in [docs/agency.md](../../../docs/agency.md).
Values marked ASSUMED in `config.yaml` are placeholders to replace.

| File                 | Purpose                                                                                                                                                         |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `config.yaml`        | Server config for a native run: `mode: agency`, port 8086, own database, Temporal namespace, artifacts, authn, outbound services, reference ID formats, catalog |
| `config.docker.yaml` | `config.yaml` for the `sltb-init` and `sltb-api` containers: Postgres, Temporal and the IdP by container hostname                                               |
| `sltb.env`           | Environment for a native run: `CONFIG_PATH`, `APP_ENV` and the secrets `config.yaml` references                                                                 |
| `portal-config.js`   | Runtime config of the `sltb-portal` container: the trader-app in agency mode                                                                                    |
| `branding.json`      | Branding for the `sltb-portal` container, as the SLTB officer portal had it in nsw-agency                                                                       |

SLTB keeps no files of its own. Its `storage` section is `type: proxy` to the `tnsw`
service, so officers open and upload the documents in TNSW's storage, calling
TNSW as `SLTB_TO_NSW`. Officers' uploads go to TNSW's upload route (`storage:write`). SLTB generates no files itself, so its client doesn't hold `storage:internalwrite`, the scope of TNSW's internal upload route. `storage.proxy.allowedUploadTypes` is what its officers may upload.

One thing nsw-agency did for SLTB isn't here yet: a second round on the same
TNSW step. A review sent back to the trader (`needs_more_info` on the application
review or the levy receipt review) reaches TNSW, but the trader's resubmission
doesn't reach SLTB yet, and neither does a trader's counter-proposal to the pickup
date the officer proposed. See #600.

The YAML's `services` list registers `tnsw` for storage and the workflows'
`notify_decision` callbacks (`POST /api/v1/callbacks/{callbackToken}`).

## Run with Docker Compose

`make dev` and `make preview` start SLTB with the rest of the stack. It adds:

| Service       | What it does                                                                                      |
| ------------- | ------------------------------------------------------------------------------------------------- |
| `sltb-init`   | One-shot: creates `sltb_db` and the `sltb` Temporal namespace if missing, then migrates `sltb_db` |
| `sltb-api`    | The backend in agency mode, on <http://localhost:8086>                                            |
| `sltb-portal` | The officer portal, on <http://localhost:5179>                                                    |

`sltb-api` and `sltb-portal` run the built images even under `make dev` (no hot
reload); rebuild them after a change with
`docker compose up -d --build sltb-api sltb-portal`.

TNSW in compose reaches it at `host.docker.internal:8086`, through the `sltb` entry
its `config.docker.yaml` services list already has. To change a setting, edit `config.docker.yaml`
and restart `sltb-api`. `sltb-api` loads its artifacts from a `one-trade-artifacts`
clone next to this repo (`../one-trade-artifacts/sltb`); set
`SLTB_ARTIFACT_LOCAL_ROOT` in `.env` to use another clone's `sltb` dir.

## Run natively

With the shared stack up (`docker compose up db thunderid temporal`):

```sh
# Once: the SLTB database and Temporal namespace
docker compose run --rm sltb-init

set -a; . configs/agency/sltb/sltb.env; set +a
go run ./cmd/server
```

TNSW reaches it through its own `configs/config.yaml` services entry `sltb`
(`http://localhost:8086`).

It loads its artifacts from a `one-trade-artifacts` clone next to this repo
(`../one-trade-artifacts/sltb`); change `artifactLoader.local.root` in
`config.yaml` to use another clone.

For the officer UI, run the trader-app with the values in `portal-config.js`.

## Weekly exchange rates

A CusDec's statistical value is its invoice total in LKR. Until Customs offers an
API for it, SLTB keeps the exchange rates Customs publishes each week
(<https://www.customs.gov.lk/exchange-rates/>) in its `customs_exchange_rates`
table, and an SLTB admin replaces them every Monday. The table holds one rate per
currency, and a rate is used from the moment it is stored. A rate is the **LKR value of
one unit** of the currency, such as `"USD": "298.45"`. LKR itself is never listed:
its rate is always 1.

The officer review uses the rates stored when the review starts, and again after the
trader resubmits. An item whose currency has no rate exports a statistical value of `0`.

The `exchangeRates` section of `config.yaml` turns the admin routes on; only an
agency may. Both need the token of an SLTB admin (scope `consignment:adminwrite`):

| Route                              | What it does                                                 |
| ---------------------------------- | ------------------------------------------------------------ |
| `GET /api/v1/admin/exchange-rates` | The current rates                                            |
| `PUT /api/v1/admin/exchange-rates` | Replaces every rate with the week's in the body, all at once |

### The `rates.json` format

`rates.json` is the body of the update: one JSON object with exactly these four
fields, and no others. A field the API doesn't know is refused, so a typo can't be
dropped silently.

| Field           | Type   | Value                                                                                                 |
| --------------- | ------ | ----------------------------------------------------------------------------------------------------- |
| `effectiveFrom` | string | The first day the rates apply, as the PDF states it, in the form `YYYY-MM-DD`. Check the year         |
| `effectiveTo`   | string | The last day the rates apply, included, in the form `YYYY-MM-DD`; not before `effectiveFrom`          |
| `sourceUrl`     | string | Where the PDF was published: an `https` URL, such as `https://www.customs.gov.lk/exchange-rates/`     |
| `rates`         | object | Every currency in the PDF: its ISO 4217 code as the key, its rate as the value. At least one currency |

Each entry of `rates`:

- **Key**: the ISO 4217 currency code in 3 capital letters, such as `USD`, `EUR` or
  `JPY`; not the currency's name or symbol. Each currency appears once. `LKR` is never
  listed: its rate is always 1, and the API refuses it.
- **Value**: the LKR value of **one unit** of the currency, as a JSON **string**, not
  a number, so no digit is lost on the way. Write it as plain digits with a `.` as the
  decimal point: no thousands separators, currency signs, spaces, `+` or exponent.
  It must be greater than 0, with at most 6 decimal places and at most 12 digits
  before the point.
- **Per-unit**: when the PDF quotes a currency per 100 or 1000 units (as tables often
  do for JPY, for example), divide by that number, so the value is still for one unit.
- **No rounding**: copy each rate with every decimal place the PDF gives it. Trailing
  zeros are fine (`"298.450000"` and `"298.45"` are the same rate).

A complete example:

```json
{
  "effectiveFrom": "2026-12-07",
  "effectiveTo": "2026-12-13",
  "sourceUrl": "https://www.customs.gov.lk/exchange-rates/",
  "rates": {
    "USD": "298.450000",
    "EUR": "321.100000",
    "GBP": "377.900000",
    "JPY": "1.987600"
  }
}
```

A prompt to give the AI agent, with the PDF attached. It asks for a `rates.json` file
to download, and a short summary in the reply to check it with:

```text
Read the attached Sri Lanka Customs exchange rates PDF and create a downloadable file
named rates.json. The file must hold only one JSON object, UTF-8 encoded, with no
other text, comments or code fences, in exactly this shape:

{"effectiveFrom": "YYYY-MM-DD", "effectiveTo": "YYYY-MM-DD",
 "sourceUrl": "https://www.customs.gov.lk/exchange-rates/",
 "rates": {"<ISO 4217 code>": "<LKR per one unit>", ...}}

Rules:
- effectiveFrom and effectiveTo are the first and last day the PDF says the rates apply.
- List every currency in the PDF, once each, by its 3-letter ISO 4217 code in capitals.
  Leave out LKR.
- Each rate is a string of plain digits with "." as the decimal point: no thousands
  separators, symbols or spaces. Copy every decimal place the PDF gives; do not round.
- If the PDF quotes a currency per 100 or 1000 units, divide by that number so the
  rate is for one unit, and keep at most 6 decimal places.
- If a value is unreadable, the PDF has more than one rate per currency, or a currency
  has no ISO 4217 code you are sure of, stop and say so instead of guessing, and do
  not create the file.

After creating the file, give me the link to download it, and in your reply (not in
the file) list: effectiveFrom and effectiveTo, how many currencies the file holds,
and each currency you converted from a rate per 100 or 1000 units, with the PDF's
value and yours.
```

The agent can misread a PDF, so step 3 checks its output against the PDF before
anything is sent.

### Each Monday

**Store the rates on the week's first day (its `effectiveFrom`), never
before.** The API keeps no future weeks: whatever it stores replaces the current rates at
once, so next week's rates stored on Friday would apply to every CusDec drafted from
Friday to Sunday. When Customs publishes the PDF early, you can prepare `rates.json` and
do the dry run (step 5) before then, and store the rates (step 6) on Monday.

1. Download the week's rates PDF from the Customs site.
2. Turn it into [`rates.json`](#the-ratesjson-format), for example by giving the AI
   agent the PDF and the prompt above, and download the `rates.json` file it creates
   to the folder you run `curl` from.
3. Check the JSON against the PDF: both dates, that every currency in the PDF is
   there, and every rate, including any quoted per 100 or 1000 units. `effectiveFrom`
   must be this week's first day, today or earlier, with the right year: the API accepts
   any date, and a wrong future week blocks every correct one after it (see
   "A wrong week was stored" in step 6).
4. Sign in to the SLTB portal (<http://localhost:5179>) as an SLTB admin, such as
   `sltb_admin`, and copy the access token. It is the `access_token` in the tab's
   session storage, under `oidc.user:http://localhost:8090:OGA_PORTAL_APP_SLTB`
   (the browser's developer tools, Application tab). It lasts an hour.

   ```sh
   TOKEN=<access token>
   API=http://localhost:8086/api/v1/admin/exchange-rates
   ```

5. Do a dry run. It stores nothing, and lists each currency as `added`, `removed`,
   `changed` or `unchanged`, with its old rate, new rate and `changePercent`, and any
   anomalies:

   ```sh
   curl -sS -X PUT "$API?dryRun=true" -H "Authorization: Bearer $TOKEN" \
     -H 'Content-Type: application/json' --data @rates.json
   ```

6. Store the rates:

   ```sh
   curl -sS -X PUT "$API" -H "Authorization: Bearer $TOKEN" \
     -H 'Content-Type: application/json' --data @rates.json
   ```

   `200` with `"applied": true` means the new rates are stored. The update is held
   back with `409` and nothing changes when it has an anomaly:

   | Anomaly            | Means                                                                    |
   | ------------------ | ------------------------------------------------------------------------ |
   | `rate_change`      | A rate moves more than `exchangeRates.maxChangePercent` (10%) either way |
   | `missing_currency` | A currency that has a rate now is missing from the new rates             |
   | `stale_week`       | The new rates start before the stored ones: an older week, sent again    |

   Check each one against the PDF. If the PDF really says so, send the same request
   with `?force=true`; otherwise fix `rates.json` and start again from step 5.
   Sending the same week again, to correct a rate, is no anomaly.

   **A wrong week was stored.** If rates with a future `effectiveFrom`, such as a typo
   in the year (`2027-12-07`), were stored, every correct week after them is flagged
   `stale_week`, because it starts before the stored one. Check the stored week:

   ```sh
   curl -sS "$API" -H "Authorization: Bearer $TOKEN"
   ```

   If it is wrong, send the correct week's `rates.json` with `?force=true` straight
   away: until then, every CusDec uses the wrong week's rates.

A `400` with `problems` lists everything wrong with the rates, such as a rate of 0, a
rate not written as plain digits, a rate with more than 6 decimal places, LKR, or an
`http` source URL. A currency listed twice is reported on its own, before the other
checks run. A `400` with only an `error` means the request couldn't be read: JSON that
doesn't parse, a field name it doesn't know (the message names it), a rate sent as a
number, a query parameter other than `dryRun` and `force` (they are case-sensitive, so
`?dryrun=true` is refused, not ignored), or a `dryRun` or `force` given twice or with a
value other than `true` or `false`. A body over the
size limit gets `413`. `force` gets past none of these.

The audit log records, with the admin who sent it, each request whose rates were
checked: every update, dry run and forced update, and every refusal for anomalies
(`409`) or for the problems listed in a `400`. Each record holds the rates exactly as
sent, so a week's rates can still be found there after the next week replaces them. A
request refused before its rates are checked is not recorded: a currency listed twice, an
unreadable body, a bad query, or a body over the size limit.

### Removing the exchange rates

The rates are stored by hand only until Customs offers an API for them. To remove this:

1. Delete `internal/exchangerate`, and its wiring in `internal/bootstrap/agency.go` and `app.go`.
2. Remove the `exchangeRates` section from `cmd/server/config/config.go`, `loader_test.go`,
   `configs/config.example.yaml`, `configs/config.docker.example.yaml` and SLTB's `config.yaml` and
   `config.docker.yaml`.
3. Remove the `/api/v1/admin/exchange-rates` paths and their schemas from `api/admin.openapi.yaml`,
   and this section.
4. Add a migration that drops `customs_exchange_rates`. Don't delete or edit
   `000004_add_customs_exchange_rates.sql`: it has been applied.

## IdP

[`idp/bootstrap/20-agency-sltb.yaml`](../../../idp/bootstrap/20-agency-sltb.yaml)
creates SLTB for this deployment, on the `SLTB API` resource server
(`https://api.sltb.nsw-agency.local`, `authn.audience` in `config.yaml`):

| Caller                             | Client                | Grant                                                                                                                      |
| ---------------------------------- | --------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| Officer `sltb_officer`             | `OGA_PORTAL_APP_SLTB` | `SLTB Officer` role (via `SLTB Officers`): `consignment:read`, `task:*`, `profile:read`, `storage:*`                       |
| Admin `sltb_admin`                 | `OGA_PORTAL_APP_SLTB` | `SLTB Admin` role (via `SLTB Admins`): `consignment:adminread`/`adminwrite`, `profile:read`                                |
| TNSW injecting and replying        | `NSW_TO_SLTB`         | `NswToSltbM2M` role: `workflow:inject`, and `task:write` to reply on SLTB's parked steps, which its catalog maps `tnsw` to |
| SLTB decision callback and storage | `SLTB_TO_NSW`         | `AGENCY_TO_TNSW` role: `task:write` and `storage:read`/`write` on TNSW                                                     |

`SLTB_TO_NSW` and the roles that grant it the NSW API are in TNSW's OU, in
[`idp/bootstrap/15-tnsw-agency-clients.yaml`](../../../idp/bootstrap/15-tnsw-agency-clients.yaml).

TNSW's `config.yaml` services entry `sltb` requests `workflow:inject` and `task:write` with
`resource=https://api.sltb.nsw-agency.local` (see `configs/config*.example.yaml`).
An IdP seeded before the move to `idp/bootstrap/` holds the same entities under other
IDs, so `thunderid-setup` fails on it. Recreate the IdP volumes once (`docker compose
down` and remove the `thunderid-*` volumes; see
[idp/README.md](../../../idp/README.md#changing-resources)).
