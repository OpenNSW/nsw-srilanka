# Trade flows

A consignment runs the trade flow, then one flow per agency. This page follows a consignment through the business processes in one-trade-artifacts: the trade flow that sets it up, the Customs, SLPA, SLTB, CDA, FCAU and NPQS flows its goods call for, the officer tasks each agency instance runs, and the certificates and reference numbers they produce. The one thing to know: the HS codes the CHA selects decide which flows start, and those flows then run side by side on the consignment's case, coordinated only by a signal that shares the assessed CusDec.

How workflows, tasks and steps execute is in [Artifacts](artifacts.md); how each outside system is called is in [Integrations](integrations.md). Folder names and ids below are those in [`tnsw/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw) and the agency bundles.

## A consignment from creation to export

A trader creates a consignment in the trader portal with `POST /api/v1/consignments`; only a caller holding the trader role may. TNSW creates the consignment's case, records the trader's company as its `trader` party and starts the workflow `trade-export`, whose id is fixed in [`internal/consignment/router.go`](../../internal/consignment/router.go). Apart from the engine's own variables, the flow starts with one: `traderCompany`, the trader's company record ([`internal/consignment/service.go`](../../internal/consignment/service.go)).

1. The trader names the consignment and picks its CHA. From then on the CHA's company sees the consignment too.
2. TNSW draws a CusDec registration number, and the CHA selects the HS codes.
3. The node `trade_4_trigger_flows`, a `SPLIT_TASK`, starts one child flow for each workflow those HS codes map to, all at once.
4. Each child flow runs its own tasks. The trader or CHA fills forms and pays fees, agency officers decide in their own portals, and Customs, SLPA, GovPay+ and the IPPC hub answer through calls and webhooks.
5. `trade-export` ends when every child has ended (failure mode `COLLECT_ALL`). The consignment shows `FINISHED` once every flow on its case has ended; a flow started later sets it back to `IN_PROGRESS`.

```mermaid
flowchart TD
  accTitle: A consignment from creation to export, part 1: the trade flow
  accDescr: The trade flow sets up the consignment, then starts the CDA, Customs, SLPA, FCAU and NPQS flows.
  subgraph trade["trade-export (tnsw/trade)"]
    direction TB
    create["Trader creates it<br/>POST /api/v1/consignments"]
    cha["1-cha_selection<br/>trader picks the CHA"]
    persist["1b-persist_cha<br/>CHA joins the case"]
    regno["1c-cusdec_registration_no<br/>draws a CusDec number"]
    hs["2-hscode_selection<br/>CHA selects HS codes"]
    prep["3-prepare_split_items<br/>one item per flow"]
    trig["trade_4_trigger_flows<br/>SPLIT_TASK"]
    create --> cha --> persist --> regno --> hs --> prep --> trig
  end
```

```mermaid
flowchart TD
  accTitle: A consignment from creation to export, part 2: the flows it starts
  accDescr: The trade flow starts the CDA, Customs, SLPA, FCAU and NPQS flows, each working with its agency instance or outside system.
  subgraph trade["trade-export (tnsw/trade)"]
    trig["trade_4_trigger_flows<br/>SPLIT_TASK"]
  end
  cda["tnsw/cda<br/>coconut goods,<br/>by HS code"]
  customs["tnsw/customs<br/>CusDec, CDNs,<br/>boat note, release<br/>tea: tnsw/sltb<br/>runs instead"]
  slpa["tnsw/slpa<br/>eCDN,<br/>service order,<br/>gate passes"]
  fcau["tnsw/fcau<br/>health certificate"]
  npqs["tnsw/npqs<br/>phytosanitary<br/>certificate"]
  cdai["CDA instance<br/>officer tasks"]
  slce["SLC Edge,<br/>EFC instance<br/>ASYCUDA World;<br/>boat note<br/>tea: SLTB<br/>instance too"]
  cms["SLPA CMS<br/>orders,<br/>invoices,<br/>gate passes"]
  fcaui["FCAU instance<br/>officer tasks"]
  npqsi["NPQS instance,<br/>IPPC hub<br/>officer tasks;<br/>ePhyto"]
  trig --> cda
  trig --> customs
  trig --> slpa
  trig --> fcau
  trig --> npqs
  customs -. "cusdec_assessed" .-> cda
  customs -. "cusdec_assessed" .-> slpa
  cda <--> cdai
  customs <--> slce
  slpa <--> cms
  fcau <--> fcaui
  npqs <--> npqsi
  subgraph later["Started later on the same case"]
    direction LR
    users["From the consignment page (flows.users)<br/>customs-additional-cdn,<br/>slpa-sundry-payment"]
    events["From SLC Edge events<br/>customs-cusdec-amended,<br/>customs-cdn-amended,<br/>customs-cusdec-cancelled"]
  end
  fcaui ~~~ later
```

_The trade flow (first part) runs five tasks, then its `SPLIT_TASK`, shown again at the top of the second part, starts one flow per workflow the HS codes map to; each works with an agency instance or outside system (below it). Dashed arrows are the `cusdec_assessed` signal. The group at the bottom lists the flows started later on the same case._

A child flow sees none of the trade flow's variables, only its split item. The item carries the trader's company as `company`, the chosen CHA as `cha` (its name and the data fields `tin_no`, `tel`, `contact_email` and `address`) and the CusDec registration number as `cusdec`. A flow reads them as `_iter.input.company`, `_iter.input.cha` and `_iter.input.cusdec` ([`internal/trade/plugin_hscode_split.go`](../../internal/trade/plugin_hscode_split.go)).

### How the flows hand over

- **The assessed CusDec.** When ASYCUDA assesses the CusDec, the Customs flow emits the signal `cusdec_assessed` with the CusDec number and the declaration. For tea, the SLTB flow submits the CusDec and emits the signal instead. The SLPA flow and the CDA export coconut certificate and kernel products flows wait for it at their first node; the CDA king coconut, FCAU and NPQS flows do not. A signal reaches only flows started by the same split.
- **Officer work.** A step that needs an officer starts a flow on the agency's instance and waits for the decision ([Patterns](#three-patterns-recur-in-the-agency-flows) below; the mechanics are in [Artifacts](artifacts.md)). The Customs flow hands the boat note to EFC the same way.
- **Outside systems.** A step that waits on Customs, SLPA or GovPay+ is completed by that system's webhook ([Integrations](integrations.md)).

### Flows that start later on the same case

Five more workflows run on a consignment's case outside `trade-export`. A trader or CHA who owns the consignment starts the first two from its page (`POST /api/v1/consignments/{id}/flows`), but only when the server config lists them under `flows.users`; the example configs leave that list off ([Configuration](configuration.md)). TNSW's SLC Edge webhook starts the other three by ids fixed in [`external-integration/customs/asycuda`](../../external-integration/customs/asycuda).

| Workflow                   | Started by                      | What happens                                                                                                                                                                                                                                                                  | Source                                                                                                                                                                       |
| -------------------------- | ------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `customs-additional-cdn`   | `flows.users`                   | Finds the consignment's registered declaration (`12-additional_cdn`), then the trader or CHA raises a Cargo Dispatch Note for one container and the flow waits for Customs to acknowledge it (`4-create_cdn`, `5-wait_cdn_ack`). For a container left without an active note. | [`additional_cdn_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/customs/additional_cdn_workflow.json)     |
| `slpa-sundry-payment`      | `flows.users`                   | The trader or CHA raises an SLPA sundry order for the consignment's containers (`aux-sundry_order`), then follows its approval and pays its invoice (`3-approval_tracking`, `4-invoice_payment`).                                                                             | [`sundry_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/slpa/sundry_workflow.json)                        |
| `customs-cusdec-amended`   | SLC Edge event `CUSDEC_AMENDED` | The trader or CHA acknowledges the amended declaration and its duties (`9-cusdec_amended`). The Customs flow carries on unchanged.                                                                                                                                            | [`cusdec_amended_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/customs/cusdec_amended_workflow.json)     |
| `customs-cusdec-cancelled` | `CUSDEC_CANCELLED`              | The trader or CHA acknowledges the cancellation (`10-cusdec_cancelled`). Nothing else in TNSW is cancelled.                                                                                                                                                                   | [`cusdec_cancelled_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/customs/cusdec_cancelled_workflow.json) |
| `customs-cdn-amended`      | `CDN_AMENDED`                   | The trader or CHA acknowledges the amended dispatch note (`11-cdn_amended`).                                                                                                                                                                                                  | [`cdn_amended_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/customs/cdn_amended_workflow.json)           |

> [!NOTE]
> A rejection ends only its own flow. An END node such as FCAU's `end_consignment_rejected` completes the flow like any other end, and no artifact stops the consignment's other flows. Some END nodes carry an `end` block with an outcome and a message, but no code reads it.

## HS codes decide which flows start

The CHA picks HS codes from the static data list `trade-hscode-selection--hs-codes`, 124 codes in [`tnsw/trade/static-data/hs_codes.data.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/static-data/hs_codes.data.json). The next step, `trade-prepare-split-items--transform` of task type `HSCODE_SPLIT_BUILDER`, looks each code up in its `plugin_properties.mappings`, keeps each workflow once in the order first seen, and drops every workflow that a kept one `replaces` ([`tnsw/trade/3-prepare_split_items/transform.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/3-prepare_split_items/transform.json)). Each remaining workflow becomes one split item that carries the consignment's details to the child flow ([`plugin_hscode_split.go`](../../internal/trade/plugin_hscode_split.go)).

```mermaid
flowchart TD
  accTitle: HS codes decide which flows start
  accDescr: HSCODE_SPLIT_BUILDER looks up each HS code's workflows, keeps each once in order, drops the workflows a kept one replaces, and hands one split item per workflow to trade_4_trigger_flows.
  subgraph codes["trade.hs_codes"]
    tea["0902.30.11<br/>Black Tea Bags"]
    oil["1513.11.11<br/>Virgin Coconut Oil"]
  end
  subgraph builder["3-prepare_split_items: HSCODE_SPLIT_BUILDER"]
    resolve["resolveTemplates<br/>mappings, each workflow once<br/><br/>1 sltb-blendsheet-approval<br/>2 fcau-health-certificate-reg<br/>3 npqs-export-phytosanitary-reg<br/>4 customs-workflow<br/>5 slpa-ecdn-submission<br/>6 cda-kernel-asycuda-approval"]
    replaces["applyReplaces<br/>sltb replaces customs-workflow<br/><br/>sltb-blendsheet-approval<br/>fcau-health-certificate-reg<br/>npqs-export-phytosanitary-reg<br/>slpa-ecdn-submission<br/>cda-kernel-asycuda-approval"]
  end
  items["trade.split_items<br/>{template_id, branch_id, payload}<br/>payload: company, cha, cusdec"]
  trig["trade_4_trigger_flows<br/>SPLIT_TASK: five child flows"]
  tea --> resolve
  oil --> resolve
  resolve --> replaces
  replaces --> items
  items --> trig
```

_A worked example: a consignment of black tea bags and virgin coconut oil. The two codes map to six distinct workflows, kept in the order first seen; `replaces` then drops `customs-workflow`, because the tea flow submits the CusDec, leaving five child flows._

| HS codes                                                                                                                 | Goods, from the list's titles                                                                               | Flows started                                                                                                      |
| ------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| 53 codes under 0902.10 to 0902.40, 2101.20.11 to 2101.20.13, and 2202.90.10                                              | Green, black and instant tea; ready-to-drink tea                                                            | `sltb-blendsheet-approval`, `fcau-health-certificate-reg`, `npqs-export-phytosanitary-reg`, `slpa-ecdn-submission` |
| 0801.11.90                                                                                                               | Desiccated coconut                                                                                          | `cda-certificate-reg`, `customs-workflow`, and the FCAU, NPQS and SLPA flows                                       |
| 0801.12.00, 0801.19.20, 0801.19.30, 0801.19.90                                                                           | King coconut and fresh nuts                                                                                 | `cda-kcfn-recommendation-letter`, `customs-workflow`, and the FCAU, NPQS and SLPA flows                            |
| 66 other codes, such as 1513.11.11 (virgin coconut oil), 4402.20.10 (coconut shell charcoal) and 5305.00.11 (coir fibre) | Coconut oil, milk, cream and flour, copra, coir and its products, shell charcoal, activated carbon and more | `cda-kernel-asycuda-approval`, `customs-workflow`, and the FCAU, NPQS and SLPA flows                               |

Every code maps to the FCAU, NPQS, Customs and SLPA flows, so every consignment runs those four, with SLTB in place of Customs for tea. The tea codes list `customs-workflow` too, but `"replaces": {"sltb-blendsheet-approval": ["customs-workflow"]}` drops it, because the tea flow submits the CusDec itself. The rule covers the whole consignment: one that mixes tea and coconut goods runs the SLTB flow and a CDA flow, and no `customs-workflow`. Codes from two CDA rows start both CDA flows.

> [!WARNING]
> The picker list and the mappings are separate files. A code that the list offers and `mappings` lacks fails `trade_3_prepare_split_items` at once, and the consignment waits there for an admin ([Deploy and operate](deploy-operate.md)). Add a code to both in the same artifacts release.

## Three patterns recur in the agency flows

### Review, with requests for more information

Most applications follow one loop. The trader or CHA submits a form, an officer reviews it in the agency's portal, and the decision comes back for the TNSW gateway to route on. When the officer picks `needs_more_info`, the form reopens with the officer's feedback. The resubmission goes back to the same officer task, not a new one, because each side replies on the token that the other side's waiting step handed over ([`docs/agency.md`](../../docs/agency.md), "Asking for more information").

```mermaid
sequenceDiagram
  accTitle: Asking for more information
  accDescr: A request for more information goes back to the trader, and the resubmission returns to the same officer task because each side replies on the other side's token.
  autonumber
  participant T as Trader or CHA<br/>trader portal
  participant N as TNSW task<br/>EXTERNAL_REVIEW step
  participant A as Agency task<br/>review_workflow.json
  participant O as Officer<br/>agency portal
  T->>N: submit
  N->>A: start flow, with tok_b
  A->>O: task to review
  O->>A: needs_more_info
  A-->>N: reply on tok_b, with tok_x
  N->>T: form reopens
  T->>N: resubmit
  N-->>A: reply on tok_x, with tok_c
  A->>O: form reopens
  O->>A: approve
  A-->>N: decision on tok_c
```

_Time runs down. Each side completes the other's waiting step by the token that step handed over (`tok_b`, `tok_x`, `tok_c`, as in `docs/agency.md`), so a resubmission reopens the same officer task. Dashed arrows are replies on a token; message 11 is the agency's `POST /api/v1/callbacks/{callbackToken}`, after which TNSW's gateway routes on the outcome._

Where the loop runs through the flow rather than inside one task, each round starts a new officer task. NPQS's document review works that way: `needs_more_info` returns to `6-1-upload_docs`, and the next `6-2-review_docs` task starts a new review flow on NPQS.

### Paying a fee

Every fee paid through TNSW uses one task shape; [`tnsw/npqs/7-payment/workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/npqs/7-payment/workflow.json) is typical. The trader or CHA first picks a method:

- `govpay`: a `PAYMENT` step opens a GovPay+ checkout and waits in `PENDING_PAYMENT` until GovPay+ reports the payment. The step takes no command from the trader or CHA, so once the reference is issued neither can switch to another method.
- `payment_slip`: the trader uploads a bank slip, and an agency officer accepts it or asks for another.
- `officer_confirm` (`pay_at_office` in SLTB): the trader pays at the agency's office and an officer confirms the money arrived. On `not_received` the trader tells the officer once paid, and the officer checks again.

```mermaid
flowchart TD
  accTitle: How a fee task is paid
  accDescr: A fee task lets the trader pay through GovPay+, upload a bank slip for an officer to check, or pay at the office for an officer to confirm.
  sel["select_method_task<br/>trader or CHA"]
  pay["PAYMENT step<br/>GovPay+ checkout"]
  up["upload_receipt_task<br/>trader uploads a slip"]
  rev["review_receipt_task<br/>officer checks it"]
  conf["confirm_payment_task<br/>officer confirms receipt"]
  again["pay_again_task<br/>trader notifies officer"]
  join["method_join<br/>fee settled"]
  sel -- "govpay" --> pay
  sel -- "payment_slip" --> up
  sel -- "officer_confirm" --> conf
  pay -- "success" --> join
  up --> rev
  rev -- "needs_more_info" --> up
  rev --> join
  conf -- "not_received" --> again
  again -- "notify officer" --> conf
  conf -- "success" --> join
```

_The task shape behind every fee in the table below; the CDA alteration fee runs the same steps inside `4-lot_adjustment`. The officer steps are `EXTERNAL_REVIEW` steps answered in the agency's portal; SLTB calls the office method `pay_at_office`, and its levy task also draws a payment reference before the slip and office paths. The SLTB fees and the CDA alteration fee also send a failed GovPay+ payment back to the choice, but TNSW's GovPay+ gateway reports only payments made._

| Fee                            | Step folder                                     | Payee (`org_id` / `service_id`) | Amount                                  | Payment reference                                   |
| ------------------------------ | ----------------------------------------------- | ------------------------------- | --------------------------------------- | --------------------------------------------------- |
| CDA quality certificate        | `tnsw/cda/1-…/2-payment_app_fee`                | `cda` / `app_fee`               | LKR 1814.25                             | CDA `fee_payment_ref`, categories 01 and 00002      |
| CDA alteration of bag details  | `tnsw/cda/1-…/4-lot_adjustment`                 | `cda` / `app_fee`               | LKR 604.75                              | The same                                            |
| CDA recommendation report      | `tnsw/cda/2-…/2-payment`                        | `cda` / `kcfn_fee`              | Set by the officer at inspection        | CDA `fee_payment_ref`, category 02 and the nut type |
| FCAU application               | `tnsw/fcau/2-payment_app_fee`                   | `fcau` / `app_fee`              | LKR 5000.00                             | The default `payment_ref`                           |
| NPQS treatment                 | `tnsw/npqs/5-2-treatment_payment`               | `npqs` / `treatment_fee`        | LKR 1000.00                             | NPQS `npqs_payment_ref`                             |
| NPQS phytosanitary certificate | `tnsw/npqs/7-payment`                           | `npqs` / `certificate_fee`      | LKR 162.00                              | The same                                            |
| NPQS replacement certificate   | `tnsw/npqs/18f-certificate_replacement_payment` | `npqs` / `certificate_fee`      | LKR 12.00                               | The same                                            |
| SLTB levy                      | `tnsw/sltb/2-levy_payment`                      | `sltb` / `levy_fee`             | Set by the officer at review            | SLTB `levy_payment_ref`                             |
| SLTB lab test                  | `tnsw/sltb/4-lab_payment`                       | `sltb` / `lab_fee`              | Set by the officer with the lab results | SLTB `lab_payment_ref`                              |

The amount is the `PAYMENT` step's `plugin_properties.amount` unless the workflow maps an `amount` input, as the SLTB fees and the CDA recommendation fee do ([`platform/tasktypes/payment.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasktypes/payment.go)). GovPay+ collects a fee only for a payee the deployment maps under `payment.methods[].payees` ([Configuration](configuration.md)). Three charges are paid outside these steps: Customs duty, paid to Customs and confirmed by `PAYMENT_CONFIRMED`; the SLPA invoice, paid to SLPA and confirmed by `invoice.paid`; and the FCAU lab fees, paid to the accredited lab, whose receipt FCAU checks.

### Checking each item separately

The FCAU and NPQS flows check each item of the consignment, an element of `commodities` keyed by `id`, on its own path. At application review the officer sets, per item, which checks it needs. A `BATCH_SPLIT` gateway then partitions the items by those fields and runs one child per partition, and a `BATCH_JOIN` merges the items back. One task can therefore cover several items, and the flow waits at each join for every partition.

## Who acts on each step

On the TNSW side every task but one names both `trader` and `cha` in `read.roles`, and the `authz` rule of every step that waits for a person lets both act. There are two exceptions. Only the trader opens and submits the CHA selection (`trade-cha-selection-flow`, `read.roles` `["trader"]`, `submit` `["trader"]`). Both see the HS code selection (`trade-hscode-selection-flow`, `read.roles` `["cha", "trader"]`), but its `authz` lets only the CHA submit it (`"submit": ["cha"]`). Access is company-wide: any user holding the role in the trader's or the chosen CHA's company may act. A step that a webhook or a GovPay+ settlement completes names `system`. A step that waits for an agency's decision names that agency's client, `cda`, `efc`, `fcau`, `npqs` or `sltb`, which TNSW's `catalog.clients` maps to `CDA_TO_NSW` and the others.

In an agency instance, a task's `read.roles` say who may open it and its `authz` rule says who may act. The catalog keys below map to IdP roles in each agency's [`configs/agency/<agency>/config.yaml`](../../configs/agency); creating the roles and users is in [Onboarding](onboarding.md).

| Agency | Catalog role: IdP role                                                                                                                                                                                                                                                                                                                    | Acts on                                                                                                                                                                                                                                             | May only view                                                                                                                  |
| ------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| CDA    | `application_reviewer`: CDA Application Reviewing Officer; `payment_officer`: CDA Payment Confirming Officer                                                                                                                                                                                                                              | The four review tasks of the export coconut certificate: `cda_officer_verification`, `cda_payment_review_receipt`, `cda_review_result`, `cda_lot_adjustment_review`                                                                                 |                                                                                                                                |
| CDA    | `application_reviewer_in_lieu`: CDA Application Reviewing Officer (In Lieu); `technical_support_officer`: CDA Technical Support Officer; `certificate_authorizer`: CDA Quality Certificate Authorizing Officer; `certificate_authorizer_in_lieu`: the same (In Lieu); `processing_senior_officer`: CDA Processing Division Senior Officer | The same four tasks                                                                                                                                                                                                                                 | `cda_asycuda_green_check`                                                                                                      |
| CDA    | `marketing_senior_officer`: CDA Marketing Division Senior Officer; `asycuda_officer`: CDA ASYCUDA Green Check Officer; `asycuda_officer_in_lieu`: the same (In Lieu)                                                                                                                                                                      | `cda_asycuda_green_check`                                                                                                                                                                                                                           | The four review tasks                                                                                                          |
| CDA    | `officer`: CDA Officer                                                                                                                                                                                                                                                                                                                    | `cda_payment_confirm`, and every king coconut and kernel products task                                                                                                                                                                              |                                                                                                                                |
| EFC    | `officer`: EFC Officer                                                                                                                                                                                                                                                                                                                    | `efc_boat_note_approval`                                                                                                                                                                                                                            |                                                                                                                                |
| FCAU   | `food_drugs_inspector`: FCAU Food and Drugs Inspector                                                                                                                                                                                                                                                                                     | All twelve FCAU tasks                                                                                                                                                                                                                               |                                                                                                                                |
| FCAU   | `director`: FCAU Director; `assistant_director`: FCAU Assistant Director                                                                                                                                                                                                                                                                  | None                                                                                                                                                                                                                                                | All twelve FCAU tasks                                                                                                          |
| FCAU   | `officer`: FCAU Officer                                                                                                                                                                                                                                                                                                                   | None: no FCAU task names it                                                                                                                                                                                                                         |                                                                                                                                |
| NPQS   | `nppo_officer`: NPPO Officer                                                                                                                                                                                                                                                                                                              | Application review, lab sample registration and draw, visual sample registration, lab testing, visual sample and system inspections, consignment inspection, treatment review, documents review, certificate issue, ePhyto transmission, withdrawal | Treatment request review, NPQS treatment certificates                                                                          |
| NPQS   | `nppo_inspector`: NPPO Inspector                                                                                                                                                                                                                                                                                                          | Application review, lab sample registration and draw, visual sample registration, lab testing, visual sample and system inspections, treatment review, ePhyto transmission                                                                          | Consignment inspection, documents review, certificate issue, withdrawal, treatment request review, NPQS treatment certificates |
| NPQS   | `nppo_assistant`: NPPO Assistant                                                                                                                                                                                                                                                                                                          | Application review, ePhyto transmission                                                                                                                                                                                                             | Consignment inspection, documents review, certificate issue, withdrawal                                                        |
| NPQS   | `officer`: NPQS Officer                                                                                                                                                                                                                                                                                                                   | Visual sample draw at site, visual inspection 2 decision and inspection, treatment request review, NPQS treatment certificates, non-ePhyto certificate and its signed copy, replacement decision, payment receipt review and confirmation           |                                                                                                                                |
| SLTB   | `officer`: SLTB Officer                                                                                                                                                                                                                                                                                                                   | All eleven SLTB tasks                                                                                                                                                                                                                               |                                                                                                                                |

Sources: each task's `task_template.json` and the `authz` extension of its officer step, under [`cda/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/cda), [`efc/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/efc), [`fcau/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/fcau), [`npqs/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/npqs) and [`sltb/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/sltb). A role that may only view sees the task and its case, but not the form's buttons. Roles are not scoped by office: an NPQS officer sees the cases of every NPPO office. Limiting officers by an attribute such as their office is tracked in issue #601.

## Trade: set up the consignment and pick its flows

`trade-export` ([`tnsw/trade/trade_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/trade_workflow.json)) runs five tasks in a fixed order, then the split. It has no branches.

| Step folder                  | Actor                           | What happens                                                                                                                                                                                                                                                  | Calls and outputs                                                                                                                |
| ---------------------------- | ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `1-cha_selection`            | Trader                          | Names the consignment and picks the CHA from the companies registered as CHAs; the server refuses a company without the `cha` role (the form's `x-search` check). An email goes to `notifyRecipient`, the trader company's contact email by default.          | Email template `trade-cha-selection--notification`, the only notification any flow sends                                         |
| `1b-persist_cha`             | System (`CHA_PERSIST_WRITER`)   | Refuses a company that lacks the `cha` company role (v1.3.1 checks the company's `has_cha` flag). Then, in one transaction, names the case, records the CHA's company as its `cha` party and writes `consignments.cha_company_id`; outputs the CHA's details. | [`plugin_cha_persist.go`](../../internal/trade/plugin_cha_persist.go), [`consignment/cha.go`](../../internal/consignment/cha.go) |
| `1c-cusdec_registration_no`  | System (`REFID_GENERATOR`)      | Draws `cusdec.registration_no` and `cusdec.year`. Only the tea flow uses them.                                                                                                                                                                                | TNSW `cusdec_registration_no`, `cusdec_year`                                                                                     |
| `2-hscode_selection`         | CHA                             | Selects the HS codes. The trader sees a notice that the CHA is choosing them.                                                                                                                                                                                 |                                                                                                                                  |
| `3-prepare_split_items`      | System (`HSCODE_SPLIT_BUILDER`) | Builds one split item per flow, as in [HS codes decide which flows start](#hs-codes-decide-which-flows-start).                                                                                                                                                |                                                                                                                                  |
| Node `trade_4_trigger_flows` | System (`SPLIT_TASK`)           | Starts every child flow (`DIFFERENT_TEMPLATES`) and collects their results in `trade.agency_results`.                                                                                                                                                         |                                                                                                                                  |

## Customs: declaration, duty, dispatch notes, boat note and release

`customs-workflow` ([`tnsw/customs/customs_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/customs/customs_workflow.json)) takes the export declaration (CusDec) through ASYCUDA World, waits for duty and warranting, raises one Cargo Dispatch Note (CDN) per container, gets the boat note approved by EFC and waits for export release. It runs for every consignment without tea. The trader and the CHA may both act on each task; the waits end on SLC Edge events, listed in [Integrations](integrations.md).

```mermaid
flowchart TD
  accTitle: The Customs flow, customs-workflow
  accDescr: The Customs flow submits the CusDec, waits for duty and warranting, raises one dispatch note per container, then gets the boat note approved and the export released in parallel.
  sub["1-cusdec_submission<br/>trader or CHA; SLC Edge"]
  emit["emit cusdec_assessed<br/>to CDA and SLPA flows"]
  pay["2-wait_payment<br/>PAYMENT_CONFIRMED"]
  warr["3-wait_warranting<br/>WARRANTING_COMPLETED"]
  prep["4a-prepare_cdn_items<br/>one item per container"]
  subgraph branch["customs-cdn-branch-flow, one per container"]
    cdn["4-create_cdn<br/>CDN_INTEGRATED"]
    ack["5-wait_cdn_ack<br/>CDN_ACKNOWLEDGED"]
  end
  collect["4b-collect_cdn_results<br/>CDN numbers"]
  check["4c-check_cdns<br/>every container has a CDN"]
  prefill["6a-prefill_boat_note<br/>from Customs' CDNs"]
  boat["6-create_boat_note<br/>approved by EFC"]
  rel["8-wait_export_release<br/>EXPORT_RELEASED"]
  join["PARALLEL_JOIN<br/>then END"]
  sub --> emit --> pay --> warr
  emit -- "nothing due" --> warr
  warr --> prep --> cdn --> ack --> collect
  collect -- "PARALLEL_SPLIT" --> check
  collect -- "PARALLEL_SPLIT" --> rel
  check --> prefill --> boat --> join
  rel --> join
```

_`customs-workflow` from the top. The duty wait is skipped when nothing is due; the `customs-cdn-branch-flow` group runs once per container; after `PARALLEL_SPLIT` the boat note and the export release proceed side by side, and the flow ends when both are done. The SLTB flow runs the same tasks from `2-wait_payment` on._

| Step folder                              | Actor                           | What happens                                                                                                                                                                                                                                                         | Calls and outputs                                                                                                 |
| ---------------------------------------- | ------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `1-cusdec_submission`                    | Trader or CHA                   | Fills the CusDec, prefilled with the exporter from the trader's company and the declarant code from the CHA's TIN. `verify` returns the duties or the errors; `submit` sends it. A refused send, or an assessment with errors (`needs_more_info`), reopens the form. | SLC Edge verify and dispatch; waits for `CUSDEC_INTEGRATED`, which brings the CusDec number and the amount to pay |
| Node `customs_1_emit_cusdec`             | System                          | Emits `cusdec_assessed` to the other flows of the split.                                                                                                                                                                                                             |                                                                                                                   |
| `2-wait_payment`                         | System                          | Only when `amount_to_pay` is above zero. The trader pays the duty to Customs outside TNSW.                                                                                                                                                                           | Waits for `PAYMENT_CONFIRMED`                                                                                     |
| `3-wait_warranting`                      | System                          | Waits for warranting.                                                                                                                                                                                                                                                | `WARRANTING_COMPLETED`, with the release order number                                                             |
| `4a-prepare_cdn_items`                   | System                          | Reads the declaration as ASYCUDA holds it and makes one item per container (at most 200), each prefilled from it.                                                                                                                                                    | SLC Edge retrieve                                                                                                 |
| `4-create_cdn`, one branch per container | Trader or CHA                   | Fills the CDN for one container, or cancels it from the form. A refused send or a failed integration reopens the form.                                                                                                                                               | SLC Edge dispatch; `CDN_INTEGRATED` brings the CDN number; TNSW renders `cargo-dispatch-note.html`                |
| `5-wait_cdn_ack`, in each branch         | System; trader or CHA to cancel | Waits for Customs to acknowledge the note. `CDN_CANCELLED` from Customs ends the branch. So does the trader's `cancel`, which marks the note cancelled in TNSW only.                                                                                                 | `CDN_ACKNOWLEDGED`                                                                                                |
| `4b-collect_cdn_results`                 | System                          | Collects the CDN numbers and containers.                                                                                                                                                                                                                             |                                                                                                                   |
| `4c-check_cdns`                          | Trader or CHA                   | Reads the declaration again. While a container has no active CDN it waits in `PENDING_CDNS`: the trader raises one with `customs-additional-cdn` and asks to check again.                                                                                            | SLC Edge retrieve                                                                                                 |
| `6a-prefill_boat_note`                   | System                          | Prefills the boat note from the declaration and the CDNs Customs holds.                                                                                                                                                                                              | SLC Edge                                                                                                          |
| `6-create_boat_note`                     | Trader or CHA; EFC officer      | Completes the boat note; TNSW renders it and sends it to EFC (`efc_boat_note_approval`). `needs_more_info` reopens it; `approved` returns the approved boat note.                                                                                                    | `boat-note.html`; approved boat note PDF                                                                          |
| `8-wait_export_release`                  | System                          | Runs alongside `4c` to `6`. The flow ends when the boat note is approved and the export is released.                                                                                                                                                                 | `EXPORT_RELEASED`, with vessel, voyage and port of loading                                                        |

Branches: the CusDec loops until ASYCUDA accepts it; the duty wait is skipped when nothing is due; each container's CDN loops until integrated or cancelled; a missing CDN holds the boat note at `4c-check_cdns`; EFC can send the boat note back. Customs' amendments and cancellations open the side flows [listed above](#a-consignment-from-creation-to-export) and change nothing in this one.

## SLPA: eCDN, service order, invoice and gate passes

`slpa-ecdn-submission` ([`tnsw/slpa/slpa_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/slpa/slpa_workflow.json)) runs for every consignment. It waits for the assessed CusDec, then the trader or CHA submits the eCDN to SLPA's Cargo Management System (CMS), raises the export service order, pays SLPA's invoice and gets a gate pass for each container. The flow passes the trader company's SLPA key, `slpacmsuser_key` in its profile, to its SLPA calls; without it SLPA refuses them ([Onboarding](onboarding.md)).

```mermaid
flowchart TD
  accTitle: The SLPA flows
  accDescr: The SLPA flow waits for the assessed CusDec, submits the eCDN, raises and pays the service order, then pairs each container and issues its gate pass; a sundry flow can be started separately.
  wait["WAIT cusdec_assessed<br/>slpa_0_wait_cusdec"]
  ecdn["1-ecdn_submission<br/>SLPA_ECDN_UPLOAD"]
  order["2-service_order<br/>SLPA_SERVICE_ORDER"]
  track["3-approval_tracking<br/>CMS decision webhooks"]
  inv["4-invoice_payment<br/>pay SLPA; invoice.paid"]
  prep["slpa_5_0_prepare_containers<br/>one item per container"]
  subgraph branch["slpa-container-branch, one per container"]
    cons["5-container_consolidation<br/>pair and save"]
    gate["6-gate_pass<br/>SLPA_GATE_PASS"]
  end
  wait --> ecdn --> order --> track
  track -- "REJECTED" --> order
  track -- "APPROVED" --> inv
  inv --> prep --> cons --> gate
  gate -- "pairing deleted" --> cons
  subgraph sundry["slpa-sundry-payment, started from the consignment page"]
    direction LR
    aux["aux-sundry_order<br/>SLPA_SUNDRY_ORDER"]
    track2["3-approval_tracking<br/>CMS decision webhooks"]
    inv2["4-invoice_payment<br/>pay SLPA; invoice.paid"]
    aux --> track2 --> inv2
  end
  gate ~~~ sundry
```

_`slpa-ecdn-submission` at the top, and the sundry flow a trader or CHA starts from the consignment page at the bottom. A rejected service order returns to `2-service_order`; the `slpa-container-branch` group runs once per container, and deleting a pairing before the gate pass returns to consolidation._

| Step folder                                           | Actor                 | What happens                                                                                                                                                            | Calls and outputs                                                                            |
| ----------------------------------------------------- | --------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| Node `slpa_0_wait_cusdec`                             | System                | Waits for `cusdec_assessed` and keeps the CusDec number and office.                                                                                                     |                                                                                              |
| `1-ecdn_submission`                                   | Trader or CHA         | Fills the Electronic Cargo Declaration Note: terminal, FCL or LCL, containers. A refusal reopens the form with SLPA's errors.                                           | `SLPA_ECDN_UPLOAD`                                                                           |
| `2-service_order`                                     | Trader or CHA         | Picks the SLPA services per container; TNSW raises the export service order. An order not raised reopens the form.                                                      | `SLPA_SERVICE_ORDER`; service order number                                                   |
| `3-approval_tracking`                                 | System                | Shows each approval stage the CMS reports. `REJECTED` returns to `2-service_order`.                                                                                     | CMS webhooks                                                                                 |
| `4-invoice_payment`                                   | Trader or CHA; system | Asks SLPA to issue the invoice, keeps a copy of its payment slip, and waits until the trader has paid SLPA directly. Keeps a copy of the receipt.                       | `SLPA_INVOICE_GENERATE`; `invoice.paid`; `slpa-payment-slip.pdf`, `slpa-payment-receipt.pdf` |
| `5-container_consolidation`, one branch per container | Trader or CHA         | Pairs the container SLPA was pre-advised of with the service order's container and saves the pairing. The node `slpa_5_0_prepare_containers` builds the branches first. | SLPA consolidation calls                                                                     |
| `6-gate_pass`, in each branch                         | Trader or CHA         | Enters the haulage details and generates the gate pass. Before a gate pass exists the trader may delete the pairing, which returns to consolidation.                    | `SLPA_GATE_PASS`; gate pass number, `slpa-gate-pass.pdf`, `slpa-gate-pass-barcode.png`       |

## CDA: three processes for coconut goods

CDA is the only agency with more than one process, so both halves nest one folder deeper: [`tnsw/cda/<process>/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/cda) and [`cda/<process>/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/cda). The HS code picks the process. In all three the trader or CHA files and pays, and CDA's officers decide.

```mermaid
flowchart TB
  accTitle: The three CDA processes, process 1: the export coconut certificate
  accDescr: The first of the three processes CDA runs by HS code: the export coconut certificate.
  subgraph cert["1-export-coconut-certificate-registration (cda-certificate-reg)"]
    direction TB
    c0["WAIT cusdec_assessed<br/>cda_0_wait_cusdec"]
    c1["1-application<br/>CDA verifies"]
    c2["2-payment_app_fee<br/>LKR 1814.25"]
    c3["3-review_result<br/>certificates issued"]
    c4["4-lot_adjustment<br/>complete, or alter bags"]
    c5["5-view_certificate<br/>revised certificates"]
    c2b["2b-asycuda_green_check<br/>officer, in ASYCUDA"]
    c0 --> c1
    c1 -- "dc, both" --> c2
    c2 --> c3
    c3 --> c4
    c4 -- request_lot_adjustment --> c5
    c5 --> c2b
    c1 -- value_added_dc --> c2b
    c4 -- complete_application --> c2b
  end
```

```mermaid
flowchart TB
  accTitle: The three CDA processes, processes 2 and 3: the king coconut recommendation letter and kernel products
  accDescr: The other two of the three processes CDA runs by HS code: the king coconut recommendation letter and the ASYCUDA approval for kernel products.
  subgraph kcfn["2-king-coconut-fresh-nuts-recommendation (cda-kcfn-recommendation-letter)"]
    direction TB
    k1["1-application<br/>container inspection"]
    k2["2-payment<br/>fee set by officer"]
    k3["3-issue_recommendation_letter<br/>letter uploaded"]
    k4["4-upload_documents<br/>documents, green check"]
    k1 --> k2 --> k3 --> k4
  end
  subgraph kernel["3-kernel-products-asycuda-approval (cda-kernel-asycuda-approval)"]
    direction LR
    n0["WAIT cusdec_assessed<br/>cda_0_wait_cusdec"]
    n1["1-application<br/>review and green check"]
    n0 --> n1
  end
  kcfn ~~~ kernel
```

_The three CDA processes, one per group; the HS code picks which runs. In the first, value-added DC goes straight to the ASYCUDA green check, and every other path reaches it after the certificates and the optional alteration of bag details._

### 1-export-coconut-certificate-registration: `cda-certificate-reg`

Desiccated coconut. The trader asks for the Physical Quality Certificate, the Salmonella Free Certificate or both (`cert_type` P, S or PS).

| Step folder               | Actor                      | What happens                                                                                                                                                                                                                                                                       | Calls and outputs                                                       |
| ------------------------- | -------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| Node `cda_0_wait_cusdec`  | System                     | Waits for `cusdec_assessed`. The CusDec number becomes the application's reference.                                                                                                                                                                                                |                                                                         |
| `1-application`           | Trader or CHA; CDA officer | The trader applies: product type, DC grades and packing, container, certificates required. CDA verifies it (`cda_officer_verification`); `needs_more_info` reopens the form.                                                                                                       | CDA instance; application reference `pqc_application_ref`               |
| Gateway on `product_type` |                            | `value_added_dc` goes straight to `2b-asycuda_green_check`; `dc` and `both` continue.                                                                                                                                                                                              |                                                                         |
| `2-payment_app_fee`       | Trader or CHA; CDA officer | Pays the certificate fee.                                                                                                                                                                                                                                                          | LKR 1814.25 ([Paying a fee](#three-patterns-recur-in-the-agency-flows)) |
| `3-review_result`         | CDA officer                | CDA reviews and issues the certificates (`cda_review_result`): the numbers are drawn, the officer uploads the PDFs.                                                                                                                                                                | Certificate numbers `PQC/P/…`, `PQC/S/…`; certificate PDFs              |
| `4-lot_adjustment`        | Trader or CHA; CDA officer | The trader completes the application, or applies to alter the bag details for bags not shipped, paying the alteration fee once. CDA reviews (`cda_lot_adjustment_review`) and uploads new certificates; `needs_more_info` returns to the trader, who may still choose to complete. | LKR 604.75; new certificate PDFs                                        |
| `5-view_certificate`      | Trader or CHA              | After an alteration: shows the revised certificates.                                                                                                                                                                                                                               |                                                                         |
| `2b-asycuda_green_check`  | CDA officer                | The officer approves the consignment in ASYCUDA by hand (the green check) and confirms it in the task. Every path ends here.                                                                                                                                                       | None from TNSW                                                          |

### 2-king-coconut-fresh-nuts-recommendation: `cda-kcfn-recommendation-letter`

King coconut and fresh nuts. This flow does not wait for the CusDec.

| Step folder                     | Actor                      | What happens                                                                                                                                                                                                                              | Calls and outputs                                         |
| ------------------------------- | -------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| `1-application`                 | Trader or CHA; CDA officer | The trader applies: cargo and container type, nut type, packing. CDA inspects the container and sets the recommendation fee (`cda_kcfn_inspection_review`); `needs_more_info` reopens the form.                                           | CDA instance                                              |
| `2-payment`                     | Trader or CHA; CDA officer | Pays the fee the officer set; the task repeats until the payment succeeds.                                                                                                                                                                | [Paying a fee](#three-patterns-recur-in-the-agency-flows) |
| `3-issue_recommendation_letter` | CDA officer                | Issues the recommendation letter (`cda_kcfn_issue_letter`): the officer enters its reference number and uploads it.                                                                                                                       | Recommendation letter PDF                                 |
| `4-upload_documents`            | Trader or CHA; CDA officer | The trader uploads the commercial invoice, the packing list, the Phytosanitary Certificate Application (fresh nuts only) and other documents; the officer checks them and does the ASYCUDA green check (`cda_kcfn_asycuda_verification`). |                                                           |

### 3-kernel-products-asycuda-approval: `cda-kernel-asycuda-approval`

Coconut oil, coir, charcoal and the other kernel products. After the node `cda_0_wait_cusdec`, one task: in `1-application` the trader or CHA applies with the kernel product manufacturer declarations, and CDA reviews it, does the ASYCUDA green check and approves (`cda_kernel_asycuda_review`); `needs_more_info` reopens the form.

## FCAU: the health certificate

`fcau-health-certificate-reg` ([`tnsw/fcau/fcau_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/fcau/fcau_workflow.json)) runs for every consignment and ends with FCAU's health certificate, or a rejection. At application review FCAU gives each item one inspection type, `visual`, `lab` or `warehouse`, and later results can refer an item onward. Neither the folder numbers nor the node names (`[FCAU 1.0/1.1]`, `[FCAU 6.0]` and so on) follow the run order; the table below lists the steps in the order they run.

```mermaid
flowchart TD
  accTitle: FCAU health certificate routing, part 1: lab and visual items
  accDescr: FCAU routes each item by the inspection type it set: lab and visual items through samples first, warehouse items on toward the warehouse stage.
  app["1-application<br/>FCAU sets each item's checks"]
  pay["2-payment_app_fee<br/>LKR 5000.00"]
  split1["fcau_gw_test_split<br/>BATCH_SPLIT"]
  subgraph labvis["Items with inspection_type lab or visual"]
    direction TB
    sc["4-1-sample_collection<br/>samples received"]
    pl1["4-3-payment_lab_fee<br/>lab receipt"]
    lt1["4-4-lab_testing<br/>result per item"]
    va["4-2-visual_assessment<br/>may refer onward"]
    pl2["4-3-payment_lab_fee<br/>items referred to lab"]
    lt2["4-4-lab_testing<br/>result per item"]
    sc -- lab --> pl1 --> lt1
    sc -- visual --> va
    va -- lab --> pl2 --> lt2
  end
  split2["fcau_gw_warehouse_split<br/>BATCH_SPLIT"]
  app --> pay --> split1
  split1 -- "lab, visual" --> labvis
  split1 -- warehouse --> split2
  labvis --> split2
```

```mermaid
flowchart TD
  accTitle: FCAU health certificate routing, part 2: warehouse items and the certificate
  accDescr: Warehouse items and items referred there go through the warehouse stage, then FCAU issues the certificate or rejects.
  split2["fcau_gw_warehouse_split<br/>BATCH_SPLIT"]
  subgraph wh["Items with inspection_type warehouse, or referred there"]
    direction TB
    ws["3-1-warehouse_scheduling<br/>agree date and place"]
    wi["3-2-warehouse_inspection<br/>may refer to lab"]
    wp["3-3-payment_post_wh_lab_fee<br/>lab receipt"]
    wt["3-4-post_wh_lab_testing<br/>result per item"]
    ws --> wi
    wi -- lab --> wp --> wt
  end
  issue["8-issue_certificate<br/>issue, or reject the consignment"]
  split2 --> wh
  split2 -- all other items --> issue
  wh --> issue
```

_The flow has five `BATCH_SPLIT` gateways; the drawing shows the two outer ones, `fcau_gw_test_split` and `fcau_gw_warehouse_split`, which send each item down its own path by the inspection type FCAU set at application review. Inside them, smaller splits route an item by its referral, so a visual or lab result can refer it onward. Every item meets again at `8-issue_certificate`, which issues the health certificate or rejects the consignment. The first part ends at `fcau_gw_warehouse_split`, where the second begins._

| Step folder                   | Actor                       | What happens                                                                                                                                                                                                                                             | Calls and outputs      |
| ----------------------------- | --------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------- |
| `1-application`               | Trader or CHA; FCAU officer | The trader applies: exporter, consignee, items, export date, documents. FCAU reviews (`fcau_application_review`), enters the FCAU reference number, and sets each item's inspection type, lab test and proposed lab; `needs_more_info` reopens the form. | FCAU instance          |
| `2-payment_app_fee`           | Trader or CHA; FCAU officer | Pays the application fee.                                                                                                                                                                                                                                | LKR 5000.00            |
| `4-1-sample_collection`       | FCAU officer                | For lab and visual items: FCAU records the samples it received and numbers them.                                                                                                                                                                         |                        |
| `4-3-payment_lab_fee`         | Trader or CHA; FCAU officer | Lab items: the trader pays the accredited lab and uploads its receipt; FCAU accepts it or asks for another.                                                                                                                                              | Paid to the lab        |
| `4-4-lab_testing`             | FCAU officer                | Records each lab result; may refer an item to warehouse inspection.                                                                                                                                                                                      |                        |
| `4-2-visual_assessment`       | FCAU officer                | Visual items: assesses the samples; may refer an item to the lab, which runs `4-3` and `4-4` again for it, or to warehouse inspection.                                                                                                                   |                        |
| `3-1-warehouse_scheduling`    | Trader or CHA; FCAU officer | Warehouse items and items referred there: the trader proposes a date and place, the officer accepts or proposes another, and the trader accepts or proposes again.                                                                                       |                        |
| `3-2-warehouse_inspection`    | FCAU officer                | Inspects each item at the warehouse; may refer an item to the lab.                                                                                                                                                                                       |                        |
| `3-3-payment_post_wh_lab_fee` | Trader or CHA; FCAU officer | The lab fee receipt for items referred from the warehouse.                                                                                                                                                                                               | Paid to the lab        |
| `3-4-post_wh_lab_testing`     | FCAU officer                | Records those items' lab results.                                                                                                                                                                                                                        |                        |
| `8-issue_certificate`         | FCAU officer                | Reviews every item's results and issues the health certificate, entering its ID and uploading it, or rejects the consignment (`end_consignment_rejected`).                                                                                               | Health certificate PDF |

## NPQS: the phytosanitary certificate and ePhyto

`npqs-export-phytosanitary-reg` ([`tnsw/npqs/npqs_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/npqs/npqs_workflow.json)) runs for every consignment. It checks each item by lab test or visual inspection as NPQS decides, treats the items that need it, may inspect them a second time, and then issues the phytosanitary certificate. For an importing country that takes ePhyto, TNSW sends the certificate to the IPPC hub; otherwise NPQS prints and signs it. Afterwards the trader can have it withdrawn or replaced.

At application review NPQS sets, per item, `inspection_type` (`lab`, `visual` or `none`), how a sample reaches it, the visual approach (`sample`, `consignment` or `system`) and `treatment_required`, and for the consignment whether the importing country takes ePhyto (`ephyto_country`).

```mermaid
flowchart TD
  accTitle: NPQS per-item inspection stages, stage 1: inspection
  accDescr: NPQS checks each item by lab test or visual inspection.
  apply["1-apply<br/>checks set per item"]
  subgraph s1["Stage 1: inspection, by inspection_type"]
    vce["4-2-visual_consignment<br/>on escalate_consignment"]
    sc["2-sample_collection<br/>or 15-sample_draw_at_site"]
    lt["3-lab_testing<br/>result per item"]
    vc["4-2-visual_consignment<br/>trader schedules first"]
    vsys["4-3-visual_system<br/>checked in the system"]
    vsc["4-0-visual_sample_collection<br/>or 4-0b, drawn at site"]
    vs["4-1-visual_sample<br/>pass, fail or escalate"]
    sc --> lt
    lt -. "fail_resubmit:<br/>once more" .-> sc
    vsc --> vs --> vce
    vsc ~~~ vc
    vc ~~~ vsys
    vs ~~~ vsys
  end
  s2["Stage 2: treatment, for items that need it and passed so far"]
  vs ~~~ s2
  apply -- none --> s2
  apply -- lab --> sc
  apply -- "visual:<br/>sample" --> vsc
  apply -- "visual:<br/>consignment" --> vc
  apply -- "visual:<br/>system" --> vsys
  s1 --> s2
```

```mermaid
flowchart TD
  accTitle: NPQS per-item inspection stages, stages 2 and 3: treatment and visual inspection 2
  accDescr: NPQS treats the items that need it, and may inspect them a second time before the certificate stage.
  subgraph s2["Stage 2: treatment, for items that need it and passed so far"]
    direction TB
    fr["14-treatment_final_review<br/>pass or fail per item"]
    tr["5-1-treatment_request<br/>provider set per item"]
    tp["5-2-treatment_payment<br/>LKR 1000.00"]
    ti["16-treatment_issue_npqs<br/>17 if supervised"]
    pu["12-treatment_provider_upload<br/>13 if supervised"]
    tr -- npqs --> tp --> ti --> fr
    tr -- external --> pu --> fr
  end
  subgraph s3["Stage 3: visual inspection 2"]
    direction TB
    v2d["10-visual2_decision<br/>needed for this item?"]
    v2i["11-visual2_inspection<br/>trader schedules"]
    gw["gw_consignment_clearance<br/>all failed: rejected"]
    v2d --> v2i --> gw
  end
  s2 --> s3
```

_The per-item stages of `npqs-export-phytosanitary-reg`. NPQS sets each item's path at `1-apply`; items with no inspection go straight on, items that need no treatment skip stage 2, and a failed item skips the rest. The certificate stage follows in the next figure._

```mermaid
flowchart TD
  accTitle: NPQS certificate stage
  accDescr: After the inspections, the trader uploads documents and pays, then NPQS issues the certificate: through the IPPC hub for ePhyto countries, printed and signed otherwise, with withdrawal and replacement afterwards.
  up["6-1-upload_docs<br/>trader uploads"]
  rd["6-2-review_docs<br/>NPPO officer"]
  pay["7-payment<br/>LKR 162.00"]
  ic["8-issue_certificate<br/>NPQS issues it"]
  eph["9-ephyto<br/>IPPC hub submit"]
  cs["18-certificate_status<br/>hub poll; trader chooses"]
  es1["end_success<br/>certificate issued"]
  wd["18a-certificate_withdrawal<br/>IPPC hub withdraw"]
  ew["end_withdrawn<br/>certificate withdrawn"]
  ib["8b-issue_certificate_non_ephyto<br/>print copy"]
  sg["8c-sign_certificate_non_ephyto<br/>signed copy uploaded"]
  na["18e-certificate_next_action<br/>keep or replace"]
  es2["end_success<br/>kept"]
  up --> rd --> pay
  rd -- needs_more_info --> up
  pay -- ephyto --> ic
  pay -- non_ephyto --> ib
  ic --> eph --> cs
  cs -- complete --> es1
  cs -- withdraw --> wd
  wd -- accept --> ew
  ib --> sg --> na --> es2
```

_The certificate stage of the NPQS flow. Replacements run `18b-certificate_replacement_request`, `18f-certificate_replacement_payment` and then a reissue: `18c` and `18d` for ePhyto, `8b` and `8c` otherwise. A rejected withdrawal or replacement returns to `18-certificate_status`, or to `18e-certificate_next_action` for a printed certificate._

Every NPQS step, in run order:

| Step folder                                                                 | Actor                                                      | What happens                                                                                                                                                                                                      | Calls and outputs                                                                                                                                           |
| --------------------------------------------------------------------------- | ---------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `1-apply`                                                                   | Trader or CHA; NPPO officer, inspector or assistant        | The trader applies: export or re-export, importing country, NPPO office, items, transport, attachments. NPQS reviews (`npqs_application_review`) and sets each item's checks; `needs_more_info` reopens the form. | Reference `phyto_request_ref`; for ePhyto countries `draft-phytosanitary-certificate.html`                                                                  |
| `2-sample_collection` or `15-sample_draw_at_site`                           | NPPO officer or inspector                                  | Lab items: NPQS registers a sample dropped off at NPQS or PQS, or records one drawn at the trader's site.                                                                                                         | Sample number `lab_sample_ref`                                                                                                                              |
| `3-lab_testing`                                                             | NPPO officer or inspector                                  | Records each item's result with the lab report: `pass`, `fail_final`, or `fail_resubmit`, which draws a second sample and tests once more.                                                                        |                                                                                                                                                             |
| `4-0-visual_sample_collection` or `4-0b-visual_sample_draw_at_site`         | NPPO officer or inspector; NPQS officer for a draw at site | Visual items inspected by sample: the sample is dropped off or drawn at site.                                                                                                                                     |                                                                                                                                                             |
| `4-1-visual_sample`                                                         | NPPO officer or inspector                                  | Inspects the sample: `pass`, `fail`, or `escalate_consignment`, which runs `4-2` for the item.                                                                                                                    |                                                                                                                                                             |
| `4-2-visual_consignment`                                                    | Trader or CHA; NPPO officer                                | The trader schedules the inspection and NPQS inspects the consignment: `pass` or `fail` per item.                                                                                                                 |                                                                                                                                                             |
| `4-3-visual_system`                                                         | NPPO officer or inspector                                  | Inspects through the system: `pass` or `fail`.                                                                                                                                                                    |                                                                                                                                                             |
| `5-1-treatment_request`                                                     | Trader or CHA; NPQS officer                                | Items needing treatment that passed so far: the trader requests treatment; NPQS approves it, choosing per item the provider (`npqs` or `external`) and the supervision; `needs_more_info` reopens the request.    |                                                                                                                                                             |
| `5-2-treatment_payment`                                                     | Trader or CHA; NPQS officer                                | NPQS treatment only: pays the treatment fee.                                                                                                                                                                      | LKR 1000.00                                                                                                                                                 |
| `16-treatment_issue_npqs` or `17-treatment_issue_npqs_supervised`           | NPQS officer                                               | Uploads the NPQS treatment certificate, with the supervision report when supervised.                                                                                                                              | Treatment certificate, supervision report                                                                                                                   |
| `12-treatment_provider_upload` or `13-treatment_provider_upload_supervised` | Trader or CHA                                              | External treatment: uploads the provider's certificate, with the supervision report when supervised.                                                                                                              |                                                                                                                                                             |
| `14-treatment_final_review`                                                 | NPPO officer or inspector                                  | Reviews the treatment documents: `pass` or `fail` per item.                                                                                                                                                       |                                                                                                                                                             |
| `10-visual2_decision`                                                       | NPQS officer                                               | For items still passing: decides whether each needs a second visual inspection.                                                                                                                                   |                                                                                                                                                             |
| `11-visual2_inspection`                                                     | Trader or CHA; NPQS officer                                | The trader schedules it and NPQS inspects: `pass` or `fail`.                                                                                                                                                      |                                                                                                                                                             |
| Gateway `gw_consignment_clearance`                                          |                                                            | Every item failed: the flow ends at `end_consignment_rejected`. Otherwise the passed items go on.                                                                                                                 |                                                                                                                                                             |
| `6-1-upload_docs`                                                           | Trader or CHA                                              | Uploads the consignment documents.                                                                                                                                                                                |                                                                                                                                                             |
| `6-2-review_docs`                                                           | NPPO officer                                               | Approves the documents, or `needs_more_info` returns to `6-1`.                                                                                                                                                    |                                                                                                                                                             |
| `7-payment`                                                                 | Trader or CHA; NPQS officer                                | Pays the certificate fee. The task ends only once the fee is paid, so the flow's `end_payment_failed` branch is never taken.                                                                                      | LKR 162.00                                                                                                                                                  |
| `8-issue_certificate`                                                       | NPPO officer                                               | ePhyto countries: issues the certificate.                                                                                                                                                                         | Certificate number `phytosanitary_certificate_ref`; for re-export, a replacement certificate reference in the same format; `phytosanitary-certificate.html` |
| `9-ephyto`                                                                  | NPPO officer, inspector or assistant; system               | NPQS chooses the documents to send and confirms; TNSW submits the certificate to the hub. A failed submit reopens the officer's task.                                                                             | IPPC hub submit; hub tracking number                                                                                                                        |
| `18-certificate_status`                                                     | Trader or CHA                                              | Shows the hub's delivery status, refreshed on request. The trader completes (`end_success`), asks to withdraw, or asks for a replacement.                                                                         | IPPC hub poll                                                                                                                                               |
| `18a-certificate_withdrawal`                                                | NPPO officer; system                                       | NPQS accepts or rejects. On accept TNSW withdraws the certificate from the hub and the flow ends at `end_withdrawn`; a failed hub withdrawal runs the task again; a rejection returns to `18`.                    | IPPC hub withdraw; `phytosanitary-certificate-withdrawn.html`                                                                                               |
| `18b-certificate_replacement_request`                                       | Trader or CHA; NPQS officer                                | NPQS accepts or rejects the request. On accept the trader amends the application and, for ePhyto, writes a replacement note.                                                                                      |                                                                                                                                                             |
| `18f-certificate_replacement_payment`                                       | Trader or CHA; NPQS officer                                | Pays the replacement fee.                                                                                                                                                                                         | LKR 12.00                                                                                                                                                   |
| `18c-certificate_reissue`                                                   | NPPO officer                                               | Issues the replacement through `npqs_certificate_issue`.                                                                                                                                                          | As `8-issue_certificate`                                                                                                                                    |
| `18d-certificate_replacement_transmit`                                      | NPPO officer, inspector or assistant; system               | Sends the replacement to the hub as `9-ephyto` does, then returns to `18`.                                                                                                                                        | IPPC hub submit                                                                                                                                             |
| `8b-issue_certificate_non_ephyto`                                           | NPQS officer                                               | Other countries: prepares the certificate for printing.                                                                                                                                                           | `phytosanitary-certificate-print-copy.html`                                                                                                                 |
| `8c-sign_certificate_non_ephyto`                                            | NPQS officer                                               | Uploads the signed certificate.                                                                                                                                                                                   | Signed certificate                                                                                                                                          |
| `18e-certificate_next_action`                                               | Trader or CHA                                              | Keeps the certificate (`end_success`) or asks for a replacement: `18b`, `18f`, then `8b` and `8c` again.                                                                                                          |                                                                                                                                                             |

The folder [`tnsw/npqs/test-stages/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/npqs/test-stages) holds four cut-down workflows, such as `npqs-test-lab-reg`, that no HS code mapping or config starts.

## SLTB: tea approval, then Customs

`sltb-blendsheet-approval` ([`tnsw/sltb/sltb_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/sltb/sltb_workflow.json)) runs for tea in place of `customs-workflow`. SLTB reviews the blend sheets together with the CusDec draft, the levy is paid, the tea is tasted and lab tested when SLTB asks, and after SLTB's final approval the trader submits the CusDec to Customs. The flow then runs the same Customs tasks as `customs-workflow`, from `2-wait_payment` to `8-wait_export_release`. Folder numbers do not follow the run order; the node names `[SLTB 1]` to `[SLTB 9]` do.

```mermaid
flowchart TD
  accTitle: SLTB blend sheet approval
  accDescr: The tea flow takes the blend sheets and CusDec through SLTB review, levy, tasting and lab tests, then final approval, and only then submits the CusDec to Customs.
  app["1-application<br/>SLTB 1: review"]
  levy["2-levy_payment<br/>SLTB 2: levy"]
  labd["4-lab_decision<br/>SLTB 3: taste?"]
  drop["3a-dropoff<br/>or 3c-record_sample_draw"]
  taste["3d-tasting_result<br/>SLTB 5: tasting"]
  lt["6-lab_testing<br/>SLTB 6: lab"]
  lp["4-lab_payment<br/>SLTB 7: lab fee"]
  appr["5-approval<br/>SLTB 8: final decision"]
  cus["9-cusdec_submission<br/>SLTB 9: to Customs"]
  ct["Customs tasks<br/>2-wait_payment to<br/>8-wait_export_release"]
  done["end_success<br/>export released"]
  app -- approve --> levy --> labd
  labd -- yes --> drop --> taste
  taste -- send_to_lab --> lt
  lt -- "partial, fail" --> lp
  labd -- no --> appr
  lp -- partial --> appr
  lt -- pass --> appr
  taste -- approve --> appr
  appr -- approve --> cus
  cus -- assessed --> ct --> done
  cus -- "amend, or errors" --> app
```

_`sltb-blendsheet-approval`. Every route to the final approval meets on one line. Four outcomes end the flow as rejected: reject at review, tasting or final approval, and `fail` after the lab fee. When the CusDec comes back from `9-cusdec_submission` and SLTB approves the amendment, the flow goes straight to `5-approval`, skipping the levy, tasting and lab steps._

| Step folder (node)                                          | Actor                       | What happens                                                                                                                                                                                                                                                                                                                                                            | Calls and outputs                      |
| ----------------------------------------------------------- | --------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------- |
| `1-application` (SLTB 1)                                    | Trader or CHA; SLTB officer | The trader submits the blend sheets and the CusDec draft; `verify` checks the CusDec with SLC Edge. On submit TNSW numbers each blend sheet, writes the CusDec reference `{office} {year} E {registration_no}` onto it, and sends them to SLTB (`sltb_officer_review`). The officer sets the levy and approves, asks for more information, or rejects (`end_rejected`). | SLC Edge verify; `blend_sheet_no`      |
| `2-levy_payment` (SLTB 2)                                   | Trader or CHA; SLTB officer | Pays the levy the officer set.                                                                                                                                                                                                                                                                                                                                          | `levy_payment_ref`                     |
| `4-lab_decision` (SLTB 3)                                   | SLTB officer                | Decides whether the tea is tasted and, if so, whether the sample is dropped off or drawn at the warehouse. No tasting goes to the final approval.                                                                                                                                                                                                                       |                                        |
| `3a-dropoff` (SLTB 4A) or `3c-record_sample_draw` (SLTB 4B) | SLTB officer                | Registers the dropped-off sample, or records the sample drawn at the warehouse.                                                                                                                                                                                                                                                                                         | Sample number `sample_ref`             |
| `3d-tasting_result` (SLTB 5)                                | SLTB officer                | `approve` goes to the final approval, `send_to_lab` to lab testing, `reject` ends the flow (`end_tasting_rejected`).                                                                                                                                                                                                                                                    |                                        |
| `6-lab_testing` (SLTB 6)                                    | SLTB officer                | Records each blend sheet's result and report: `pass` goes to the final approval; `partial` or `fail` sets the lab fee for the failed samples.                                                                                                                                                                                                                           | Lab reports                            |
| `4-lab_payment` (SLTB 7)                                    | Trader or CHA; SLTB officer | Pays the lab fee. Then `partial` goes to the final approval and `fail` ends the flow (`end_lab_rejected`).                                                                                                                                                                                                                                                              | `lab_payment_ref`                      |
| `5-approval` (SLTB 8)                                       | SLTB officer; trader or CHA | Final decision. `needs_more_info` lets the trader amend the blend sheets and CusDec (renumbered) for the officer to decide again; `reject` ends the flow (`end_final_rejected`).                                                                                                                                                                                        |                                        |
| `9-cusdec_submission` (SLTB 9)                              | Trader or CHA; system       | The trader confirms and TNSW sends the approved CusDec. On a refused send the trader retries or amends. When ASYCUDA assesses it, the flow emits `cusdec_assessed` and continues with the Customs tasks.                                                                                                                                                                | SLC Edge dispatch; `CUSDEC_INTEGRATED` |

Branches: amending at `9-cusdec_submission`, or an assessment with errors, returns to `1-application`. Once the CusDec has been submitted, the gateway `sltb_1_round_gateway` sends an approved amendment straight to the final approval, skipping the levy, tasting and lab steps. Four rejection ends exist: on review, tasting, lab testing and final approval. The flow ends at `end_success` after export release.

## CDA instance: twelve officer tasks

Each row is one folder under [`cda/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/cda) and one workflow the CDA config lists under `flows.clients`. Who acts is in [Who acts on each step](#who-acts-on-each-step); the process 1 tasks other than `cda_payment_confirm` act through the role matrix, and `cda_payment_confirm` and the process 2 and 3 tasks through `officer`.

| Task folder                       | Started by (TNSW step)                         | Outcomes sent back                                                               | Records or produces                                                                                                                                     |
| --------------------------------- | ---------------------------------------------- | -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `cda_officer_verification`        | `1-application`                                | `approve`, `needs_more_info`                                                     | Draws `pqc_application_ref` when it opens                                                                                                               |
| `cda_payment_review_receipt`      | `2-payment_app_fee`, `4-lot_adjustment` (slip) | `success`, `needs_more_info`                                                     |                                                                                                                                                         |
| `cda_payment_confirm`             | The same steps (office payment)                | `success`, `not_received`                                                        |                                                                                                                                                         |
| `cda_review_result`               | `3-review_result`                              | `approve`                                                                        | Draws `pqc_certificate_serial`, then the Physical and Salmonella certificate numbers the `cert_type` asks for; the officer uploads the certificate PDFs |
| `cda_lot_adjustment_review`       | `4-lot_adjustment`                             | `approve`, `needs_more_info`; TNSW may answer `complete_application` to close it | New certificate PDFs                                                                                                                                    |
| `cda_asycuda_green_check`         | `2b-asycuda_green_check`                       | `approve`                                                                        | Confirms the ASYCUDA green check                                                                                                                        |
| `cda_kcfn_inspection_review`      | `1-application` (king coconut)                 | `approve`, `needs_more_info`                                                     | Sets the recommendation fee                                                                                                                             |
| `cda_kcfn_payment_review_receipt` | `2-payment` (slip)                             | `success`, `needs_more_info`                                                     |                                                                                                                                                         |
| `cda_kcfn_payment_confirm`        | `2-payment` (office payment)                   | `success`, `not_received`                                                        |                                                                                                                                                         |
| `cda_kcfn_issue_letter`           | `3-issue_recommendation_letter`                | `submit`                                                                         | The letter's reference and PDFs                                                                                                                         |
| `cda_kcfn_asycuda_verification`   | `4-upload_documents`                           | `submit`                                                                         | Confirms the documents and the green check                                                                                                              |
| `cda_kernel_asycuda_review`       | `1-application` (kernel products)              | `approve`, `needs_more_info`                                                     | Confirms the green check                                                                                                                                |

## EFC instance: the boat note

EFC runs one task, [`efc/efc_boat_note_approval/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/efc/efc_boat_note_approval), started by the step `6-create_boat_note` in `customs-workflow` or in the SLTB flow. An EFC officer (`officer`) reviews the boat note TNSW rendered and answers `approved`, uploading the approved boat note PDF, or `needs_more_info` with remarks. A resubmitted boat note returns to the same task. The task's review workflow, `efc-boat-note-approval--review-workflow`, has the shape most agency tasks share: an officer form, a decision gateway, a parked `request_info` step for requests for more information, and an `AUTH_API_CALL` that sends the decision to TNSW's callback route.

```mermaid
flowchart TD
  accTitle: EFC boat note approval
  accDescr: TNSW's boat note step starts the EFC review flow; the officer approves, which calls TNSW back, or asks for more information, which parks until TNSW resubmits.
  tnsw["6-create_boat_note<br/>TNSW approval_task"]
  subgraph efc["EFC instance: efc_boat_note_approval"]
    uf["userform<br/>EFC officer decides"]
    dg["decision_gateway<br/>approval_status"]
    api["api_call<br/>AUTH_API_CALL"]
    ri["request_info<br/>EXTERNAL_REVIEW, parks"]
    uf --> dg
    dg -- approved --> api
    dg -- needs_more_info --> ri
    ri -- TNSW resubmits --> uf
  end
  tnsw -- start flow --> uf
  ri -. reply needs_more_info .-> tnsw
  api -. callback with the decision .-> tnsw
```

_The EFC side of the boat note approval. The start comes from TNSW's `EXTERNAL_REVIEW` step (`POST /api/v1/internal/cases/{caseId}/flows`); dashed lines are calls back to TNSW's `POST /api/v1/callbacks/{token}`. After a `needs_more_info` reply the trader edits the boat note in TNSW, and TNSW's reply completes `request_info`, which returns to the officer._

## FCAU instance: twelve officer tasks

`food_drugs_inspector` acts on every task under [`fcau/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/fcau); `director` and `assistant_director` may view them.

| Task folder                         | Started by (TNSW step)               | Outcomes sent back                                          | Records                                                                           |
| ----------------------------------- | ------------------------------------ | ----------------------------------------------------------- | --------------------------------------------------------------------------------- |
| `fcau_application_review`           | `1-application`                      | `approve`, `needs_more_info`                                | Each item's inspection type, lab test and proposed lab; the FCAU reference number |
| `fcau_payment_review_receipt`       | `2-payment_app_fee` (slip)           | `success`, `needs_more_info`                                |                                                                                   |
| `fcau_payment_confirm`              | `2-payment_app_fee` (office payment) | `success`, `not_received`                                   |                                                                                   |
| `fcau_sample_collection`            | `4-1-sample_collection`              | `submit`                                                    | Samples received, with sample numbers                                             |
| `fcau_lab_fee_payment_review`       | `4-3-payment_lab_fee`                | `approve`, `needs_more_info`                                |                                                                                   |
| `fcau_lab_test`                     | `4-4-lab_testing`                    | `submit`                                                    | Lab result and any referral to the warehouse, per item                            |
| `fcau_visual_assessment`            | `4-2-visual_assessment`              | `submit`                                                    | Visual result and any referral to the lab or the warehouse, per item              |
| `fcau-warehouse-scheduling--review` | `3-1-warehouse_scheduling`           | `accept`, `reschedule`; TNSW answers `accept` or `resubmit` | The agreed date                                                                   |
| `fcau_warehouse_inspection`         | `3-2-warehouse_inspection`           | `submit`                                                    | Warehouse result and any referral to the lab, per item                            |
| `fcau_post_wh_lab_fee_review`       | `3-3-payment_post_wh_lab_fee`        | `approve`, `needs_more_info`                                |                                                                                   |
| `fcau_post_wh_lab_test`             | `3-4-post_wh_lab_testing`            | `submit`                                                    | Lab result, per item                                                              |
| `fcau_issue_certificate`            | `8-issue_certificate`                | `submit`, with the decision `issue` or `reject`             | Health certificate ID and PDF                                                     |

## NPQS instance: twenty-four officer tasks

NPQS splits its tasks between the NPPO roles and `officer` (see [Who acts on each step](#who-acts-on-each-step)). Its static data, importing countries, commodity common names and scientific names, sits in [`npqs/static-data/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/npqs/static-data): copies of three of the lists in `tnsw/npqs/static-data/` that TNSW serves the trader.

The NPQS tasks:

| Task folder                                               | Started by (TNSW step)                             | Acts                                               | Outcomes, records and documents                                                                                              |
| --------------------------------------------------------- | -------------------------------------------------- | -------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `npqs_application_review`                                 | `1-apply`                                          | `nppo_officer`, `nppo_inspector`, `nppo_assistant` | `approve`, `needs_more_info`; draws `phyto_request_ref`; renders `draft-phytosanitary-certificate.html` for ePhyto countries |
| `npqs_sample_receive`                                     | `2-sample_collection`                              | `nppo_officer`, `nppo_inspector`                   | Draws `lab_sample_ref`                                                                                                       |
| `npqs_sample_draw`                                        | `15-sample_draw_at_site`                           | `nppo_officer`, `nppo_inspector`                   | Draws `lab_sample_ref`                                                                                                       |
| `npqs_lab_testing`                                        | `3-lab_testing`                                    | `nppo_officer`, `nppo_inspector`                   | Result per item; lab report                                                                                                  |
| `npqs_visual_sample_receive`                              | `4-0-visual_sample_collection`                     | `nppo_officer`, `nppo_inspector`                   | Sample received                                                                                                              |
| `npqs_visual_sample_draw`                                 | `4-0b-visual_sample_draw_at_site`                  | `officer`                                          | Sample drawn                                                                                                                 |
| `npqs_visual_sample`                                      | `4-1-visual_sample`                                | `nppo_officer`, `nppo_inspector`                   | `pass`, `fail`, `escalate_consignment` per item                                                                              |
| `npqs_consignment_inspection`                             | `4-2-visual_consignment`                           | `nppo_officer`                                     | `pass`, `fail` per item                                                                                                      |
| `npqs_visual_system`                                      | `4-3-visual_system`                                | `nppo_officer`, `nppo_inspector`                   | `pass`, `fail` per item                                                                                                      |
| `npqs_treatment_request_review`                           | `5-1-treatment_request`                            | `officer`                                          | `approve`, `needs_more_info`; provider and supervision per item                                                              |
| `npqs_treatment_issue`, `npqs_treatment_issue_supervised` | `16-…`, `17-…`                                     | `officer`                                          | Treatment certificate; supervision report                                                                                    |
| `npqs_treatment_final_review`                             | `14-treatment_final_review`                        | `nppo_officer`, `nppo_inspector`                   | `pass`, `fail` per item                                                                                                      |
| `npqs_visual2_decision`                                   | `10-visual2_decision`                              | `officer`                                          | Whether each item needs visual inspection 2                                                                                  |
| `npqs_visual2_inspection`                                 | `11-visual2_inspection`                            | `officer`                                          | `pass`, `fail` per item                                                                                                      |
| `npqs_docs_review`                                        | `6-2-review_docs`                                  | `nppo_officer`                                     | `approve`, `needs_more_info`                                                                                                 |
| `npqs_payment_review_receipt`                             | Payment steps (slip)                               | `officer`                                          | `success`, `needs_more_info`                                                                                                 |
| `npqs_payment_confirm`                                    | Payment steps (office payment)                     | `officer`                                          | `success`, `not_received`                                                                                                    |
| `npqs_certificate_issue`                                  | `8-issue_certificate`, `18c-certificate_reissue`   | `nppo_officer`                                     | Draws `phytosanitary_certificate_ref`, and a second one for re-export; renders `phytosanitary-certificate.html`              |
| `npqs_ephyto_transmit`                                    | `9-ephyto`, `18d-certificate_replacement_transmit` | `nppo_officer`, `nppo_inspector`, `nppo_assistant` | Documents to send; waits for TNSW to report `submitted`, or reopens on `resubmit`                                            |
| `npqs_certificate_withdrawal`                             | `18a-certificate_withdrawal`                       | `nppo_officer`                                     | `accept`, `reject`; renders `phytosanitary-certificate-withdrawn.html` on accept                                             |
| `npqs_certificate_replacement`                            | `18b-certificate_replacement_request`              | `officer`                                          | `accept`, `reject`                                                                                                           |
| `npqs_certificate_issue_non_ephyto`                       | `8b-issue_certificate_non_ephyto`                  | `officer`                                          | Renders `phytosanitary-certificate-print-copy.html`                                                                          |
| `npqs_certificate_signed_upload`                          | `8c-sign_certificate_non_ephyto`                   | `officer`                                          | The signed certificate                                                                                                       |

## SLTB instance: eleven officer tasks

`officer` acts on every task under [`sltb/`](https://github.com/OpenNSW/one-trade-artifacts/tree/529291f09a4cc58d181f401c326452f80c4b1c90/sltb).

| Task folder                        | Started by (TNSW step)            | Outcomes sent back                     | Records                                        |
| ---------------------------------- | --------------------------------- | -------------------------------------- | ---------------------------------------------- |
| `sltb_officer_review`              | `1-application`                   | `approve`, `needs_more_info`, `reject` | The levy per blend sheet and in total          |
| `sltb_levy_payment_review_receipt` | `2-levy_payment` (slip)           | `approve`, `needs_more_info`           |                                                |
| `sltb_levy_payment_confirm_office` | `2-levy_payment` (office payment) | `received`, `not_received`             |                                                |
| `sltb_lab_decision`                | `4-lab_decision`                  | `yes`, `no`                            | Collection method, `pickup` or `dropoff`       |
| `sltb_sample_ack_dropoff`          | `3a-dropoff`                      | `submit`                               | Draws `sample_ref`                             |
| `sltb_sample_draw`                 | `3c-record_sample_draw`           | `submit`                               | Draws `sample_ref`; draw date                  |
| `sltb_tasting_result`              | `3d-tasting_result`               | `approve`, `send_to_lab`, `reject`     | Tasting notes                                  |
| `sltb_lab_testing`                 | `6-lab_testing`                   | `pass`, `partial`, `fail`              | Result and report per blend sheet; the lab fee |
| `sltb_payment_review_receipt`      | `4-lab_payment` (slip)            | `success`, `needs_more_info`           |                                                |
| `sltb_payment_confirm`             | `4-lab_payment` (office payment)  | `received`, `not_received`             |                                                |
| `sltb_final_decision`              | `5-approval`                      | `approve`, `needs_more_info`, `reject` | Remarks                                        |

## Certificates, documents and reference numbers

Reference number formats belong to the deployment: the artifacts name only an issuer and an `id_type`, and the server config's `refid` section defines each format, in TNSW's config or the agency's ([Configuration](configuration.md); storage in [Data](data.md)). The examples below are from the comments in [`configs/config.example.yaml`](../../configs/config.example.yaml) and the agency configs.

| Reference (issuer / `id_type`)                                                                          | Drawn in                                                                | Format                                                                                                                        | Example                            |
| ------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- | ---------------------------------- |
| TNSW / `cusdec_registration_no`, `cusdec_year`                                                          | `1c-cusdec_registration_no`                                             | `90` and a 6-digit count that never restarts; the year in Colombo time                                                        | `90000001`, `2026`                 |
| `payment.referenceIssuer` (default `TNSW`) / `payment_ref`                                              | A `PAYMENT` step without a format of its own (the FCAU application fee) | `TNSW` and 8 random letters and digits                                                                                        | `TNSW7K2QQXAB`                     |
| CDA / `fee_payment_ref`                                                                                 | CDA `PAYMENT` steps                                                     | Exporter's CDA registration number (4 digits), main category (2), sub category (5), then a 4-digit count per exporter and fee | `000201000020001`                  |
| SLTB / `blend_sheet_no`                                                                                 | `1-application`, `5-approval`                                           | Year and a 5-digit count restarting each year                                                                                 | `202600001`                        |
| SLTB / `levy_payment_ref`, `lab_payment_ref`                                                            | `2-levy_payment`, `4-lab_payment`                                       | `EXPH` or `LAB` and 10 random digits                                                                                          | `EXPH2000016863`                   |
| NPQS / `npqs_payment_ref`                                                                               | NPQS `PAYMENT` steps                                                    | `NPQS-`, year and month, and a 5-digit monthly count shared by all NPQS fees                                                  | `NPQS-2026-09-00001`               |
| CDA / `pqc_application_ref` (CDA instance)                                                              | `cda_officer_verification`                                              | `PQC/`, the `cert_type`, a 4-digit count per year, the two-digit year, `/T`                                                   | `PQC/PS/0042/26/T`                 |
| CDA / `pqc_certificate_serial`, `pqc_physical_certificate`, `pqc_salmonella_certificate` (CDA instance) | `cda_review_result`                                                     | One serial per issue, a 4-digit count per year and the two-digit year, shared by both certificates                            | `PQC/P/1205/26`, `PQC/S/1205/26`   |
| NPQS / `phyto_request_ref` (NPQS instance)                                                              | `npqs_application_review`                                               | `TNSW/NPQS/`, the NPPO office code, `/PC/`, year, a 6-digit count per office and year                                         | `TNSW/NPQS/SEA-CMB/PC/2026/000001` |
| NPQS / `lab_sample_ref` (NPQS instance)                                                                 | `npqs_sample_receive`, `npqs_sample_draw`                               | `PQS/`, year, a 4-digit count per year                                                                                        | `PQS/2026/0001`                    |
| NPQS / `phytosanitary_certificate_ref` (NPQS instance)                                                  | `npqs_certificate_issue`                                                | `PCTSL-` and 10 random letters and digits; sent to the IPPC hub as the NPPO certificate number                                | `PCTSL-4FKU5794MV`                 |
| SLTB / `sample_ref` (SLTB instance)                                                                     | `sltb_sample_ack_dropoff`, `sltb_sample_draw`                           | Year, month, a 4-digit count per year                                                                                         | `2026/09/0001`                     |

Numbers that come from outside: the CusDec number and amount to pay (`CUSDEC_INTEGRATED`), the release order number (`WARRANTING_COMPLETED`) and each CDN number (`CDN_INTEGRATED`) from Customs; the service order, invoice and gate pass numbers from SLPA; the IPPC hub's tracking number. Officers type in the FCAU reference number, FCAU's sample numbers and the health certificate ID, and the CDA recommendation letter's reference.

| Document                                                  | Flow and step                                        | How it is made                                                                                                                                                                  |
| --------------------------------------------------------- | ---------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Cargo Dispatch Note, one per container                    | Customs `4-create_cdn`                               | Rendered by TNSW from `customs-cdn--html` as `cargo-dispatch-note.html`                                                                                                         |
| Boat note                                                 | Customs `6-create_boat_note`                         | Rendered from `customs-boat-note--html` as `boat-note.html`; EFC uploads the approved boat note PDF                                                                             |
| Physical Quality Certificate, Salmonella Free Certificate | CDA `3-review_result`; revised in `4-lot_adjustment` | Uploaded by the CDA officer; numbers drawn by refid                                                                                                                             |
| Recommendation letter                                     | CDA `3-issue_recommendation_letter`                  | Uploaded by the CDA officer                                                                                                                                                     |
| Health certificate                                        | FCAU `8-issue_certificate`                           | Uploaded by the FCAU officer                                                                                                                                                    |
| Phytosanitary certificate                                 | NPQS `8-issue_certificate`, `8b` and `8c`, `18c`     | Rendered by the NPQS instance from `npqs-phyto-certificate--html` (draft, issued and withdrawn copies) or `npqs-phyto-print-copy--html`; the signed non-ePhyto copy is uploaded |
| Treatment certificate, supervision report, lab reports    | NPQS treatment and lab steps; SLTB `6-lab_testing`   | Uploaded by the officer, or by the trader for an external treatment provider                                                                                                    |
| SLPA payment slip, receipt, gate pass and its barcode     | SLPA `4-invoice_payment`, `6-gate_pass`              | Copies of what the CMS links to, kept in TNSW's storage                                                                                                                         |

TNSW renders a document with the step type `HTML_DOCUMENT_GENERATOR` from an `html_template` artifact, and the NPQS instance renders its own the same way. NPQS stores them through TNSW's internal upload route, which is why `NPQS_TO_NSW` is the only agency client that holds `storage:internalwrite` ([API](api.md)).
