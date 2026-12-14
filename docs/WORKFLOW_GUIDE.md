# Single-Window Workflow & Task Template Configuration Guide

This document serves as an exhaustive reference for creating, modifying, and debugging workflows, task templates, JSONForms, and rendering configurations in the NSW (National Single Window) system. Keep this guide as a direct instruction manual for any AI model (Gemini, Claude, Antigravity, etc.) tasked with writing configuration files.

---

## 1. Directory Structure: Folder-as-Task Convention

> [!IMPORTANT]
> These workflow/form artifacts are **not** committed to this application repo. They live in the public repo [OpenNSW/one-trade-artifacts](https://github.com/OpenNSW/one-trade-artifacts) under the `tnsw/` base path (`tnsw/manifest.json` + `tnsw/<agency_code>/…`) and are fetched at startup by the artifact loader (see `artifactLoader` in [`configs/config.example.yaml`](../configs/config.example.yaml)). Every path below is relative to that base path, so `<agency_code>/…` here means `tnsw/<agency_code>/…` in the artifacts repo. To edit them locally, clone that repo and point the local loader at its `tnsw` dir (`artifactLoader.type: local`, `artifactLoader.local.root: <path>/tnsw`).

Task definitions are grouped into self-contained folders representing micro-workflows under an agency-specific folder (e.g. `<agency_code>/`).

> [!NOTE]
> `fcau` (Food Control Administration Unit) is used as the reference example throughout this guide. For each agency process in our NSW system, we will write a similar set of configs (e.g. Coconut Development Authority (`cda`), National Plant Quarantine Service (`npqs`), etc.).

Each task folder is recognized by the `config_loader.go` registry scanner and must conform to the following file layout:

```text
<agency_code>/
├── <agency_code>_workflow.json       # Parent (top-level) workflow definition (e.g. fcau_workflow.json)
└── <task-folder>/                    # E.g. "3-1-warehouse_scheduling/" or "2-payment_app_fee/"
    ├── workflow.json                 # Micro-workflow graph definition (Required)
    ├── render.json                   # UI Zone rendering configuration (Required)
    ├── <role>input.json              # Task definition type & properties (E.g. traderinput.json, officerinput.json)
    ├── <role>input_jsonform.json     # JSONForms schema/uiSchema for interactive forms
    ├── [instructions_jsonform.json]  # Optional Markdown template for static instruction boxes
    └── [<name>.gohtml]               # Optional htmlgen template for a generated document (see HTML_DOCUMENT_GENERATOR)
```

---

## 2. Parent Workflow Definition (`<agency_code>_workflow.json`)

The parent workflow coordinates the high-level execution graph across multiple micro-workflows.

### Core Structure

- **Nodes**: List of blocks representing steps.
  - `type`: `START`, `TASK`, `GATEWAY` (split or join), or `END`.
  - `task_template_id`: Matches the `id` declared inside the child subworkflow `workflow.json`.
- **Edges**: Connectivity path mapping.
  - `condition`: String expression for conditional branching (e.g. `fcau.warehouse_inspection_required == true`).

### Critical Mapping Variable Scope Rules (Common Gotchas)

1. **Namespace isolation**: Parent variables live in the agency/process namespace (e.g. `fcau.reference_number`, `fcau.userform`). Child workflows expect local variables, which can be:
   - A **bare variable** (e.g. `reference_number`), or
   - A **nested variable** (e.g. `userform` can contain all the fields in the userform as a JSON object, and you can access them using dot notation).
2. **Initial Task Outputs**: The first assessment task (usually `fcau_1_0_apply`) must capture critical workflow state like `reference_number` and the user form object:

   ```json
   "output_mapping": {
     "reviewerform.reference_number": "fcau.reference_number",
     "userform": "fcau.userform",
     "reviewerform.application_review_outcome": "fcau.application_review_outcome"
   }
   ```

3. **Subworkflow Inputs**: All subsequent tasks (`type: TASK`) in the parent workflow **must** pass down these states via `input_mapping`. Leaving this empty will cause the child tasks to fail execution:

   ```json
   "input_mapping": {
     "fcau.reference_number": "reference_number",
     "fcau.userform": "userform"
   }
   ```

4. **Cross-Subworkflow / Inter-Task Variable Propagation**:
   - Subworkflows run in completely isolated execution contexts. They ONLY have access to variables mapped into them in the parent workflow's task node `input_mapping`.
   - If a subworkflow (e.g., `npqs-review-treatment-certs`) needs to access data produced in a previous subworkflow (e.g., `traderinput` from `npqs-upload-treatment-certs`), this data **must** be explicitly propagated:
     1. The producing subworkflow must return the variable in its outputs (e.g., `"traderinput"`).
     2. The parent workflow task node must map this output back to a parent global variable:

        ```json
        "output_mapping": {
          "traderinput": "npqs.treatment_traderinput"
        }
        ```

     3. The parent workflow task node invoking the subsequent subworkflow must map that parent variable to the child's input variable:

        ```json
        "input_mapping": {
          "npqs.treatment_traderinput": "traderinput"
        }
        ```

     Without this chain of input/output mappings, the child workflow interpreter will fail with an error like `input mapping error: required global variable 'traderinput' not found in workflow variables`.

---

## 3. Subworkflow Definitions (`workflow.json`)

The child subworkflow defines the execution path of a single transaction stage.

```json
{
  "id": "fcau-pay-app-fee-flow",
  "name": "Pay Application Fee",
  "version": 1,
  "nodes": [
    { "id": "start", "type": "START" },
    {
      "id": "pay_app_fee_task",
      "type": "TASK",
      "task_template_id": "fcau-pay-app-fee--payment",
      "input_mapping": {
        "reference_number": "reference_number"
      },
      "output_mapping": {
        "payment_status": "payment_status"
      }
    },
    { "id": "end", "type": "END" }
  ],
  "edges": [ ... ]
}
```

---

## 4. UI Rendering Configuration (`render.json`)

`render.json` instructs the trader-app (or officer-app) frontend how to lay out the workspace zones, what blueprints to load, and which interactions are legal.

### Schema Fields

- `id`: Unique identifier, conventionally `<subworkflow-id>:render` (e.g. `fcau-warehouse-scheduling-flow:render`).
- `type`: A user-facing category for the view. `APPLICATION` (trader/applicant submission view) and `REVIEW` (officer review split pane) are the common ones; the shipped configs also use `PAYMENT`, `SYSTEM`, `LAB_TEST`, `SAMPLE_COLLECTION`, `VISUAL_ASSESSMENT`, and `CERTIFICATE_ISSUANCE`.
- `title`: Human-readable name for the whole task view (e.g. `[Trade] Select HS Codes`).
- `read`: **Who may read this task at all** — see [Read authorization](#read-authorization) below.
- `files`: **Which values in the task's data are stored files** — see [File fields](#file-fields) below.
- `sections`: Map of slots (e.g. `user_form`, `status_messsage`). The slot key is the section's identifier: it is sent to the frontend as the `id` of the section's view entry, and `layouts` refer to sections by it. Sections have no `id` field of their own.
  - `templateId`: Identifies the schema file to display (maps to `id` in the respective `*_jsonform.json`).
  - `projector`: `FORM` (interactive JSONForm), `MARKDOWN` (static instructions), or `PAYMENT` (checkout page).
  - `dataKey`: Variable name matching the task's output namespace (e.g. `traderinput`, `reviewerform`). Omit it to hand the projector the whole variable map.
  - `title`: Heading rendered above the section. Optional; a section without one renders with no heading.
  - `visibleWhen`: Declarative rules deciding whether the section renders at all. All rules present must hold (they AND together); omitting the block renders the section always. There is no `OR` — express alternatives as separate slots.
    - `states`: List of task states the section shows in, matched case-insensitively (e.g. `["PENDING_USER"]`).
    - `requireDataKey`: Section only renders if this **top-level** key exists and is non-null in the task's data. Not a dotted path.
    - `requireClaim`: Section only renders if the caller holds this claim — see [Read authorization](#read-authorization).
  - `handles`: **CRITICAL FOR EDITABILITY**. Defines what actions/buttons can be clicked on the form zone. **If `handles` is missing or empty, the frontend renders the form fields as read-only (non-interactive).** A handle only reaches the frontend if its section rendered _and_ its `command` is legal in the current state, so hiding a section also removes its buttons.
- `layouts`: Named orderings of the sections (e.g. `"layout_1": ["feedback", "user_form"]`). Each layout lists **all** section keys and expresses relative order only, never visibility. visibility stays with each section's `visibleWhen`. States that agree on the relative order of the sections they show can share one layout.
- `states`: Defines the operational lifecycle.
  - `PENDING_USER`: Active state where user can perform actions.
    - `actions`: List of allowed commands (e.g. `{ "command": "submit" }`).
    - `order`: Which layout to render this state in, as `{ "$ref": "#/layouts/<name>" }`.

### Section order

The task view reaches the frontend as an **ordered list**, and the frontend renders it as-is. The order is:

1. The current state's layout, filtered down to the sections visible right now.
2. Then any visible section the layout doesn't list, sorted by key.
3. Any malformed/additional keys in the layout are ignored, and any section key not present in the `sections` block is ignored.

A state with no `order` therefore renders its visible sections sorted alphabetically by key. Declare a layout whenever that isn't the order you want (e.g. `status_awaiting` sorts after `review_history`).

```json
{
  "id": "cda-apply-coconut-cert-flow:render",
  "sections": {
    "feedback": {
      "templateId": "cda-apply-coconut-cert--feedback",
      "title": "Officer Feedback & Deficiencies",
      "projector": "MARKDOWN",
      "dataKey": "rejection_reason",
      "visibleWhen": { "states": ["PENDING_USER"], "requireDataKey": "rejection_reason" }
    },
    "user_form": {
      "templateId": "cda-apply-coconut-cert--user-form",
      "title": "CDA Export Coconut Certificate Application",
      "projector": "FORM",
      "dataKey": "userform",
      "handles": [
        { "command": "submit", "label": "Submit Application", "element": "primary_action" }
      ]
    }
  },
  "layouts": {
    "layout_1": ["feedback", "user_form"]
  },
  "states": {
    "PENDING_USER": {
      "order": { "$ref": "#/layouts/layout_1" },
      "actions": [{ "command": "submit" }]
    },
    "COMPLETED": { "order": { "$ref": "#/layouts/layout_1" } }
  }
}
```

In `PENDING_USER` the feedback (when present) renders above the form; in `COMPLETED` the same layout applies and the feedback is simply not visible.

### Read authorization

`GET /api/v1/tasks/{id}` is scoped to the caller. Before rendering, the backend resolves one **claim** per role in the catalog (`catalog.roles` in `config.yaml`), named `role:<logicalName>` — so `role:trader` and `role:cha` today. A claim is true only when the caller both holds that role in their token **and** their company owns the task's consignment in that same slot; holding the role is not enough.

Two levers use those claims:

- **`read.roles`**, at the top level of the task's **task template** (`task_template.json`), lists the logical roles allowed to read the task at all. A caller eligible for none of them gets a `404` — deliberately indistinguishable from a task that does not exist. Omit the block (or leave the list empty) to admit any role that owns the consignment.
- **`visibleWhen.requireClaim`** (per section) gates one section on one claim, which is how a single task state shows different content to different roles.

> [!IMPORTANT]
> **`read.roles` is ordered, and the order is precedence.** One user can be eligible for several roles at once — a self-clearing operator holding both Trader and CHA at a company that is both the trader and the CHA on its own consignment. Since `visibleWhen` rules only ever AND, two true claims would render two contradictory sections side by side ("here is the form" next to "waiting for your CHA"). So when `read.roles` is declared, the caller **acts as the first role in the list they are eligible for**, and exactly one `role:*` claim is true.
>
> Put the role that _acts_ on the task first: `["cha", "trader"]` for a step the CHA performs, `["trader", "cha"]` for one the trader performs. Reordering the list changes which screen a dual-role user gets.
>
> A task template that declares **no** `read.roles` has expressed no precedence, so every eligible role's claim is reported. That is safe only when its render config has no per-role sections to disagree — **if the render config uses `requireClaim` anywhere, declare `read.roles` on the task template.**

The task template names who may read the task, and in what order:

```json
{
  "id": "trade-hscode-selection-flow",
  "type": "APPLICATION",
  "workflow_id": "trade-hscode-selection-flow",
  "render_config_id": "trade-hscode-selection-flow:render",
  "read": { "roles": ["cha", "trader"] }
}
```

Its render config gates each section on a claim:

```json
{
  "id": "trade-hscode-selection-flow:render",
  "type": "APPLICATION",
  "sections": {
    "status_message": {
      "templateId": "trade-hscode-selection--waiting-markdown",
      "projector": "MARKDOWN",
      "visibleWhen": { "states": ["PENDING_USER"], "requireClaim": "role:trader" }
    },
    "workspace": {
      "templateId": "trade-hscode-selection--form",
      "projector": "FORM",
      "dataKey": "traderinput",
      "visibleWhen": { "states": ["PENDING_USER"], "requireClaim": "role:cha" },
      "handles": [{ "command": "submit", "label": "Complete Selection", "element": "primary_action" }]
    }
  },
  "states": { "PENDING_USER": { "actions": [{ "command": "submit" }] } }
}
```

In the same `PENDING_USER` state the CHA gets the form and its submit button, while the trader gets only a waiting notice. A section with no `requireClaim` is visible to whichever role the caller is acting as — which is how both roles share one completed-summary section.

> [!WARNING]
> Claim names are matched **exactly and case-sensitively**, and a `requireClaim` naming a claim the backend does not produce fails the whole request with a `500` rather than silently hiding the section. Only use names of the form `role:<key>` where `<key>` is a role in the catalog (`catalog.roles` in `config.yaml`).

> [!IMPORTANT]
> This is presentation-layer scoping and the read gate — it does not authorize _writes_. Who may run a command is a separate, deny-by-default rule in the subtask template's `authz` extension (see [`core/platform/tasks/extensions/authz/README.md`](https://github.com/OpenNSW/core/blob/main/platform/tasks/extensions/authz/README.md)). A section hidden here still needs its command denied there.

### Claiming a task

A user can claim a task, so others see who is working it, when its task template sets `"claimable": true`. A claim is a hint, never a lock: submitting a step does not check it. Any user who can read the task may claim it, release their own claim, or take over another user's. Without `claimable` the task has no claims: the task view carries no `claim`, and `POST /api/v1/tasks/{id}/claim` and `/release` answer `404`. The agency task templates set it, since every officer of an agency can read every injected task; the TNSW ones leave it out.

(This claim, on a task, is unrelated to the `role:<key>` read claims above.)

### File fields

`files` (top level) lists the values in the task's data that are stored files, such as the value a form's file upload puts in a field. Each entry is a path into the task's data, starting at the top-level key, which is usually a step's output namespace:

```json
{
  "id": "cda-apply-coconut-cert-flow:render",
  "files": ["userform.invoice", "userform.supportingDocuments[*].file"],
  "sections": { "...": "..." }
}
```

A path is names joined by `.`. A name can be followed by `[*]` to step into every element of an array, once per level of nesting. Names are letters, digits, `_` and `-`; there are no indexes and no wildcard names.

| Path                                     | Points at                                    |
| ---------------------------------------- | -------------------------------------------- |
| `traderinput.invoice_file_url`           | one file in a field                          |
| `fcau.analysis_certificates[*]`          | every file in an array                       |
| `userform.supportingDocuments[*].file`   | the `file` field of every object in an array |
| `userform.items[*].lines[*].certificate` | a field of objects in arrays inside an array |
| `review.batches[*][*]`                   | every file in an array of arrays             |

Each path must be listed once and must match the data's shape. A field that holds several files is a list, so declare it with `[*]`. A file upload that allows more than one file (`maxFiles` above 1) stores a list even when its schema says `string`.

- A missing value, `null` or an empty string has no file and is skipped.
- Any other value of another shape fails the request rather than going out unprotected: a list where one file was declared, `[*]` on a single file, or an object or number at the end of a path.

Like the rest of `render.json`, `files` is resolved through the task's manifest version on every request (see [Development Workflow & Hot-Reloading](#6-development-workflow--hot-reloading)), so with a local checkout edits take effect on the next request, while published releases remain immutable per manifest version.

> [!WARNING]
> **Known limitation:** the backend protects only the paths listed in `files`. A file value at a path that isn't listed goes out exactly as stored: a raw storage key, which opens nothing once only file references are accepted. A server-side step that reads files, such as a CusDec or ePhyto attachment, fetches whatever key such a field holds. one-trade-artifacts' CI checks that every file field is declared.

The backend never hands a declared value to a caller as it is stored:

Each reference names who it was issued to and lists its **scopes**, what it allows: `read` (open the file on `GET /api/v1/storage/{ref}`) and `submit` (send it back in a submission or a draft).

- An upload (`POST /api/v1/storage`) returns a file reference issued to the uploader as its `key`, which is what a form's file field holds. A user's has `submit` only: it can't open the file (`403`), so it never expires, and once the form is submitted or saved as a draft, the task's view gives a reference that opens it. A machine client's, such as an agency forwarding its officer's upload, has `read` and `submit`, since the agency opens the file with it.
- `GET /api/v1/tasks/{id}` replaces each one with a reference issued to the reader, with `read`, and `submit` too when the reader may act on the task's active step: its `authz` extension allows them some command in the task's current state (a step without one is refused to everyone). It is accepted from that reader only, for `storage.tokenTTLSeconds` (an hour by default). Anything else is refused with a `403`, a raw storage key included, and an expired reference with a `410`.
- A submission, or a draft (`PUT /api/v1/tasks/{id}/steps/{stepId}/draft`), must send each declared field back as a reference issued to the submitter that allows `submit`, and the value it stands for is what gets stored. Someone else's reference, or one without `submit`, is refused with a `403`, an expired one with a `410`, and a value that is not a reference at all, such as a raw storage key, with a `400`.
- An `EXTERNAL_REVIEW` step, whether it dispatches a review or replies on the OGA's parked step, sends the OGA a reference issued to the machine client its `service_id` maps to under `clients` in the catalog (`catalog.clients` in `config.yaml`), with `read` only: the OGA can open the file but not send it back. It never expires, since the OGA keeps it. A step that would send a file to a service with no such client fails instead of sending it.

So declare every field a file upload writes: one missing from `files` reaches the reader as the stored value. A path that doesn't parse fails the task's reads and submissions with a `500` rather than leaving a file undeclared.

### Links in markdown sections

A `MARKDOWN` section's template is a Go `text/template` filled with the section's data, and the portal renders the result as markdown. Two kinds of link mean something of their own there:

- `[label](files:{{.path}})` links a file in the task's data. The path must be one of the render config's [`files`](#file-fields), so that the value the template prints is a reference issued to the reader. Clicking it opens the file in a new tab. A field with no file shows the label as plain text.
- ``[`{{.reference_number}}`](copy:)`` shows a value as code with a copy button inside it, for a value the reader quotes elsewhere, such as a reference, certificate or invoice number. Keep the value inside the code, so an `_` or `*` in it stays as written. A value that comes out empty or blank shows nothing. Code outside a `copy:` link has no button.

### Interactive Form Template Example (`render.json`)

```json
{
  "id": "fcau-warehouse-scheduling-flow:render",
  "type": "APPLICATION",
  "sections": {
    "workspace": {
      "templateId": "fcau-warehouse-scheduling--form",
      "title": "Warehouse Inspection Scheduling",
      "projector": "FORM",
      "dataKey": "traderinput",
      "handles": [
        {
          "command": "submit",
          "label": "Schedule Inspection",
          "element": "primary_action"
        }
      ]
    }
  },
  "states": {
    "PENDING_USER": {
      "actions": [
        {
          "command": "submit"
        }
      ]
    }
  }
}
```

---

## 5. Forms Config and Schemas

### Task Types Configuration (`traderinput.json` / `officerinput.json`)

Declares if the task is completed by the applicant (`USER_INPUT`) or another agency (`EXTERNAL_REVIEW`), and sets up callback routes:

```json
{
  "id": "fcau-warehouse-inspection--officer-review",
  "task_type": "EXTERNAL_REVIEW",
  "output_namespace": "reviewerform",
  "plugin_properties": {
    "service_id": "fcau",
    "path": "/api/v1/internal/cases/{caseId}/flows",
    "service_workflow_id": "fcau_warehouse_inspection"
  }
}
```

An `EXTERNAL_REVIEW` step starts the review flow on the other side and parks in `QUEUED_EXTERNALLY`. It POSTs `{workflowId, flowId, input, callbackToken}` to the service's `path`, the other side's client flows route, with `{caseId}` filled in from the task's case: `workflowId` is `service_workflow_id`, the workflow the other side's `flows.clients` lists; `flowId` is `<taskId>-<service_workflow_id>`, so one task can start several of the other side's workflows (a payment check, then the officer's review) and a retried dispatch is the same flow; `input` is the step's data. `path` and `service_workflow_id` are required to dispatch. The reviewer calls back on `POST /api/v1/callbacks/{callbackToken}` with `{"command": "...", "payload": {...}}`. The token is opaque: it names this one step, so a callback that arrives after the task has moved on gets `409` instead of completing a later step. A step that runs again in a loop must reply on the other side's token (`replyToken`, below) rather than dispatch again. It has a new `callbackToken`, but a second dispatch of the same workflow from the same task names the flow already started, which the other side returns as it is, still holding the first token: its decision would get `409`, and the step would never complete.

The step **replies** instead of dispatching when its inputs carry a `replyToken`: the token a step on the other side parked on and handed over. It then sends a POST with `{"command": "<reply_command>", "payload": {...}}` to that service's `/api/v1/callbacks/{replyToken}` and parks, as for a dispatch. The payload is the step's mapped inputs plus `callbackToken`, this step's own token, for the other side to answer on. If the step has a `payload` input (named as in `AUTH_API_CALL`), the reply sends only that one, plus `callbackToken`; the step's other inputs then stay on it for its page to show, as the submission an officer reviewed does while they wait for the resubmission. `payload` must be an object: anything else, `null` included, fails the step without retries, which parks it for an admin. An optional mapping to it whose variable is missing leaves the input out, so the reply sends all the inputs. Only `payload` is sent, so the reply's files are declared under it in `files` (e.g. `payload.invoice`), as a dispatch's are under `submission`. `reply_command` in `plugin_properties` is required to reply, and `path` only to dispatch. An empty `replyToken` dispatches, so the first round, which has none, goes through `path` as before. A `409` on a reply (the other step is no longer waiting) fails the step without retries, which parks it for an admin; other failures are retried. This is how a review asks for more information and gets the resubmission back on the same task (see `docs/agency.md`):

```json
"input_mapping":  { "userform": "submission", "agency_token?": "replyToken" },
"output_mapping": { "verification_outcome": "verificationform.verification_outcome", "callbackToken?": "agency_token" }
```

### Calling a service (`AUTH_API_CALL`)

Sends one request to a service from the `services` list and completes. `plugin_properties` takes `service_id` and `path`, both required, and `method` (default `POST`). `{name}` in `path` is filled from the step's input of that name, e.g. `/api/v1/callbacks/{callbackToken}`. The body is the step's `payload` input as it is, or all its mapped inputs when it maps no `payload`. The service's base URL and authentication come from its `services` entry.

| Response                               | Step                                                                                                             | Output               |
| -------------------------------------- | ---------------------------------------------------------------------------------------------------------------- | -------------------- |
| 2xx                                    | Completes                                                                                                        | `{status, response}` |
| 409                                    | Completes: what the call addresses is no longer waiting for it, typically because an earlier attempt got through | `{status, response}` |
| 408, 429, 5xx, no answer               | Fails and is retried for about a day, then parks for an admin                                                    | None                 |
| Any other status, 401 and 403 included | Parks for an admin                                                                                               | None                 |

`response` is the decoded JSON body, or its text when it isn't JSON, and is left out when the body is empty. A `service_id` not in `services`, or a `{name}` in `path` with no value, also parks the step. A step that parks writes no output, so a workflow never routes on a failed call: an admin retries, completes or aborts the step.

### Reference IDs (`REFID_GENERATOR`)

Fills fields of a copy of the step's inputs with reference IDs, and writes the filled copy to `<output_namespace>`. The formats are defined in the `refid` section of `configs/config.yaml` (see `configs/config.example.yaml`). The step is synchronous. It reads only its inputs, which come through `input_mapping`, and writes only its own namespace.

Each entry in `plugin_properties.ids` names a field to fill and the format to generate it from. Entries may use the same format or different ones. In the example below, an order gets one reference, and every line in it a number of its own, counted per warehouse:

```json
{
  "id": "acme-order--refid",
  "task_type": "REFID_GENERATOR",
  "output_namespace": "refid",
  "plugin_properties": {
    "ids": [
      { "path": "/order/order_ref", "issuer": "ACME", "id_type": "order" },
      { "each": "/order/lines", "path": "0/line_no", "issuer": "ACME", "id_type": "order_line",
        "params": { "warehouse": "0/warehouse_code", "region": "/order/region" } }
    ]
  }
}
```

The task workflow node passes the order in and takes it back out: `"input_mapping": {"order": "order"}`, `"output_mapping": {"refid.order": "order"}`. Any later node that maps `order` sees the IDs.

**Pointers:**

- **Absolute:** a pointer starting with `/` is a [JSON Pointer](https://www.rfc-editor.org/rfc/rfc6901.html) from the root of the inputs.
- **Relative:** a pointer starting with `0/` is a [Relative JSON Pointer](https://datatracker.ietf.org/doc/html/draft-bhutton-relative-json-pointer) from the current element. It's only allowed in an entry with `each`. Only `0/` is supported.

| Field       | Meaning                                                                                                                                                                                                                                          |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `path`      | The field to fill. Without `each` it is absolute. With `each` it must be relative, so each element gets its own ID. Two paths in the same scope (the root, or one `each` array) can't overlap: neither may sit inside the other.                 |
| `each`      | Optional. An absolute pointer to an array of objects; the entry applies to every element. A missing or `null` array has nothing to fill.                                                                                                         |
| `params`    | Optional. Maps each param the format expects (a list or param segment's `param`, or a `{name}` in a scope key) to a pointer to its value. A pointer with no value leaves that param out. Params are read before any ID of the step is generated. |
| `overwrite` | Optional, default `false`. When `true`, the field is generated on every run, even if it already holds a value.                                                                                                                                   |

**Behaviour:**

- **Single ID:** use one entry, e.g. `{"path": "/reference_id", ...}`. The node maps it on with `"output_mapping": {"refid.reference_id": "reference_id"}`. It reaches the parent workflow only through the parent TASK node's own `output_mapping`.
- **Order:** entries are filled in the order listed, and elements in index order.
- **Existing values are kept:** a field that already holds an ID keeps it. A resubmission that loops back through the step numbers only the fields that have none yet, such as a newly added line.
- **`overwrite`:** use it for an ID that must always come from the system. Every run then takes new numbers, and with `each` every element is renumbered, so don't use it for an ID another system has already seen. Where the form the ID comes back through marks it `readOnly`, the server holds it to what that step stored (see [Adding validation to a form](guides/form-validation.md#a-value-the-server-fills-in)), so a value sent straight to the API can't replace it; where the field is editable, such a value is kept unless `overwrite` is set.
- **Shape errors fail first:** the step fails before any number is used if:
  - a field to fill holds a non-string value (`null` counts as empty);
  - `each` isn't an array, or an element isn't an object;
  - a path runs through a non-object;
  - a param's value isn't a string.
- **Retries:** a Temporal retry of the step sees the same inputs and issues new numbers, so a sequence can have gaps. Nothing downstream has used the earlier ones.
- **Not configured:** if the deployment has no `refid.issuers`, the step fails.
- **Showing the IDs:** the step doesn't write the namespace a user's own form reads, e.g. the one its `USER_INPUT` step fills. So a form section reading that namespace shows the IDs only once a later step maps them back in. To show them straight away, add a `MARKDOWN` section with `"dataKey": "refid"`.

### Writing values into the inputs (`VALUE_WRITER`)

Writes values the workflow already has into fields of a copy of the step's inputs, and writes the filled copy to `<output_namespace>`, as `REFID_GENERATOR` does with IDs. Use it to put one value, issued once for a case, everywhere a form keeps it. The step is synchronous. In the example below, every blend sheet gets the CusDec reference and the CusDec gets its registration number:

```json
{
  "id": "sltb-submit-blendsheet--write-cusdec-reference",
  "task_type": "VALUE_WRITER",
  "output_namespace": "written",
  "plugin_properties": {
    "writes": [
      {
        "each": "/userform/blendsheet_data",
        "path": "0/cusdec_number",
        "template": "TNSW {year} E {registration_no}",
        "params": {
          "year": "/cusdec/year",
          "registration_no": "/cusdec/registration_no"
        }
      },
      {
        "path": "/userform/cusdec_draft/identification/registrationNumber",
        "from": "/cusdec/registration_no"
      }
    ]
  }
}
```

The node passes the form and the values in, `"input_mapping": {"userform": "userform", "cusdec": "cusdec"}`, and takes the form back out, `"output_mapping": {"written.userform": "userform"}`.

| Field      | Meaning                                                                                                                                |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `path`     | The field to write, a pointer as in `REFID_GENERATOR`. With `each` it must be relative (`0/…`), so every element is written.           |
| `each`     | Optional. An absolute pointer to an array of objects; the entry writes every element. A missing or `null` array has nothing to write.  |
| `from`     | The value to write, copied as it is: text, a number, an object or a list. Takes `from` or `template`, not both.                        |
| `template` | Text with a `{name}` placeholder for each of `params`, e.g. `"TNSW {year} E {registration_no}"`.                                       |
| `params`   | With `template`: maps each placeholder to a pointer to its value, which must be text. A placeholder `params` doesn't name is an error. |

**Behaviour:**

- **Always written:** a field is written whatever it held. Mark it `readOnly` in the form, so the user sees it isn't theirs to change and the server holds it to what this step stored (see [Adding validation to a form](guides/form-validation.md#a-value-the-server-fills-in)).
- **A missing source fails the step:** a `from` or a param with no value fails it, rather than leaving the field as it was.
- **Read before written:** every value is read before any field is written, so the order of the entries doesn't change what they read.
- **Shape errors:** `each` that isn't an array, an element that isn't an object, or a path that runs through a non-object fails the step.

### Exchange rates of a CusDec draft (`CUSDEC_EXCHANGE_RATES`)

Adds the weekly Customs exchange rates, which an admin stores in the agency's database (see the SLTB runbook, [Weekly exchange rates](../configs/agency/sltb/README.md#weekly-exchange-rates)), to a copy of a CusDec draft, and writes the copy to `<output_namespace>.cusdec_draft`. The draft's XML export then converts each item's invoice amount to LKR with a formula. The step is synchronous, takes no `plugin_properties`, and is registered only where `exchangeRates.enabled` is set in the config (SLTB).

```json
{
  "id": "sltb-officer-review--exchange-rates",
  "task_type": "CUSDEC_EXCHANGE_RATES",
  "output_namespace": "rates"
}
```

The node passes the draft in as `cusdec_draft` and takes it back out, `"input_mapping": {"submission.cusdec_draft?": "cusdec_draft"}` and `"output_mapping": {"rates.cusdec_draft?": "submission.cusdec_draft"}`.

| Field written                                   | Meaning                                                                                                                    |
| ----------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `items[i].valuation.invoiceAmount.exchangeRate` | A number: the LKR value of one unit of the item's `currencyCode`. An item without a `currencyCode` gets none.              |
| `exchangeRates.rates`                           | The rates used, one per currency: `currencyCode`, `rate` (exact, as text), `effectiveFrom`, `effectiveTo` and `sourceUrl`. |
| `exchangeRates.warnings`                        | Why a currency got rate 0 or an out-of-date rate. Each is also logged as a warning. Left out when there are none.          |

**Behaviour:**

- **Never blocks the step:** LKR is always 1. A currency with no stored rate gets 0. A rate whose week is over (its `effectiveTo` is before today in Colombo) is still used. The last two add a warning.
- **No draft, nothing written:** a task without a `cusdec_draft` object goes on without rates, so the export writes its `default`.
- **A failed lookup is retried:** only a failure to read the rates fails the step, and it is not permanent.

### Print-ready HTML documents (`HTML_DOCUMENT_GENERATOR`)

Renders a permit, licence, certificate or receipt as print-ready HTML with [`htmlgen`](https://github.com/OpenNSW/core/tree/main/htmlgen), stores it, and records its storage key. The step is synchronous. Adding one takes four pieces:

1. **The template** (`<task-folder>/permit.gohtml`): the document's HTML with `html/template` actions in it. It addresses the node's inputs by name and formats them with htmlgen's helpers (`decimal`, `date`, `lookup`, …); every value is escaped for where it is printed.

   ```html
   <!DOCTYPE html>
   <html><head><meta charset="utf-8"><style>@page { size: A4; margin: 12mm; }</style></head>
   <body>
     <h1>Permit</h1>
     <p>Permit No: {{ .permit_number }}</p>
     <p>Applicant: {{ .application.applicant_name }}</p>
     <p>Issued on {{ date .issued_at "2006-01-02" "02/01/2006" }}</p>
   </body></html>
   ```

2. **The subtask template** (`<task-folder>/permit_document.json`): names the template and the stored file.

   ```json
   {
     "id": "npqs-permit--generate-document",
     "task_type": "HTML_DOCUMENT_GENERATOR",
     "output_namespace": "permit_doc",
     "plugin_properties": { "template_id": "npqs-permit--html", "filename": "permit.html" }
   }
   ```

3. **The workflow node** (`<task-folder>/workflow.json`): its `input_mapping` assembles everything the document prints, and its `output_mapping` takes the key out. Put the issue date in the inputs too; templates have no clock.

   ```json
   {
     "id": "generate_permit_document",
     "type": "TASK",
     "task_template_id": "npqs-permit--generate-document",
     "input_mapping": {
       "application": "application",
       "reference_number": "permit_number",
       "issued_at": "issued_at"
     },
     "output_mapping": { "permit_doc.key": "permit_document_key" }
   }
   ```

4. **Two manifest rows**: the template's kind is `html_template` — the HTML file itself, not JSON.

   ```json
   { "id": "npqs-permit--generate-document", "kind": "subtask_template", "version": "", "path": "npqs/<task-folder>/permit_document.json" },
   { "id": "npqs-permit--html", "kind": "html_template", "version": "", "path": "npqs/<task-folder>/permit.gohtml" }
   ```

- **Output:** the stored file's `{key, name, mime_type, size}` is written to the task's own state at `<output_namespace>`. Map `permit_doc.key` up through the parent TASK node's `output_mapping` as with any plugin output; to show it, a client calls `GET /api/v1/storage/{key}`, which returns a short-lived `download_url`, and opens that URL, where the document is served as `text/html`, ready to print.
- **Names for codes:** `{{ staticdata "<id>" <value> }}` prints the title of the row whose `const` is the value, in the `static_data` artifact `<id>`, so a form that stores a code (an `x-search` field) can print its name: `{{ staticdata "customs-cusdec--port-of-entry-and-discharge" .userform.transport.placeOfLoading }}`. Name the same id as the field's `x-search` `params`. The template names no version: the artifact is read as the manifest version the task started on lists it (its row without a version, otherwise its highest version), the manifest version the template itself comes from. An empty or missing value prints nothing, and a value no row has prints as it is. An id that manifest doesn't list fails the step for an admin; a store that can't be read is retried. The artifact is read on every render, so an edit to it shows up as any other artifact's does.
- **Validation:** the template is checked as it is rendered, so a syntax error or an unescapable construct fails the step rather than producing a broken document. A value html/template refuses (a `javascript:` URL in an `href`) also fails the step.
- **Filename:** names the stored document, not the template: it defaults to `<template_id>.html`, and `.html` is added when missing. Templates use `.gohtml` so editors highlight the template actions.
- **Re-runs:** the step renders and stores a new document every time it runs, so a loop that brings it back after the inputs changed records the document for the new data. A Temporal retry can leave an extra copy in storage that nothing refers to; superseded files are not deleted.

### Copies of another service's documents (`REMOTE_FILE_ARCHIVER`)

Stores a copy of a document another service hands out by link, such as SLPA's payment slip. Those links are signed and expire, so a step that only shows them leaves the trader with a dead link later and the document outside this deployment. The step is synchronous.

```json
{
  "id": "slpa-invoice--archive-payment-slip",
  "task_type": "REMOTE_FILE_ARCHIVER",
  "output_namespace": "payment_slip_file",
  "plugin_properties": {
    "service_id": "slpa",
    "source_input": "payment_slip_url",
    "mime_type": "application/pdf",
    "filename": "slpa-payment-slip.pdf"
  }
}
```

The node maps the link into the input `source_input` names, and takes the key out as `HTML_DOCUMENT_GENERATOR`'s:

```json
{
  "id": "archive_payment_slip",
  "type": "TASK",
  "task_template_id": "slpa-invoice--archive-payment-slip",
  "input_mapping": { "payment.payment_slip_url?": "payment_slip_url" },
  "output_mapping": { "payment_slip_file?": "payment.payment_slip_file" }
}
```

- **Properties:** all four are required. `service_id` is the registered service the link is downloaded through (its credentials, and only its host: a URL on any other host is refused). `source_input` is the input holding the link. `mime_type` is the type the document is stored as. `filename` names it, extension included.
- **Inline documents:** a source that is a base64 `data:` URI, such as SLPA's gate pass barcode, carries the document itself, so it is decoded rather than downloaded. It is stored only when its type is `mime_type`.
- **Output:** `{key, name, mime_type, size}` at `<output_namespace>`, as `HTML_DOCUMENT_GENERATOR` writes it. Declare the key under the render config's `files` and link it as `[Download](files:{{.payment_slip_file.key}})`. An empty source stores nothing.
- **Failures:** a download the service refuses (a 4xx, such as an expired link), an empty answer, or a `data:` URI that is malformed or of another type is recorded as `{error}` at `<output_namespace>`, with no `key`, and the step goes on: show the service's own link when there is no key. A transport failure or a 5xx fails the step, so the engine retries it.

### Payments (`PAYMENT`)

Opens a checkout for a fee and waits in `PENDING_PAYMENT` until the gateway reports the payment settled. The payer pays against `reference_number`, generated from a format in the `refid` section of `configs/config.yaml`: the fee's own, named in `reference`, or `<payment.referenceIssuer>`/`payment_ref` (default `TNSW`/`payment_ref`) otherwise.

```json
{
  "plugin_properties": {
    "org_id": "cda",
    "service_id": "app_fee",
    "amount": "2000.00",
    "currency": "LKR",
    "reference": {
      "issuer": "CDA",
      "id_type": "fee_payment_ref",
      "params": { "exporterId": "/exporter_id" },
      "values": { "mainCategory": "01", "subCategory": "00002" }
    }
  }
}
```

In `reference`, `params` maps a param to a JSON Pointer into the step's inputs, as in `REFID_GENERATOR`, and `values` fixes a param per fee. A missing param, or a value the format rejects, fails the step.

`org_id` and `service_id` name the payee: who the fee is paid to and for what. They are the same in every environment. What a gateway needs to collect the fee, such as GovPay's sub-institution and service ids, differs per environment, so each payment method maps payees to its own ids under `payees`, in the `payment` section of `configs/config.yaml`:

```yaml
payees:
  cda:
    defaults: { subinst_id: "004" }
    services:
      app_fee: { service_id: "001" }
```

A service's entry is merged over its org's `defaults`. The GovPay method needs both `subinst_id` and `service_id`, and the backend refuses to start if a mapping lacks either. For where the ids come from and a checklist for adding a fee, see the [GovPay+ gateway README](../external-integration/payment/govpay/README.md).

The payment method is the step's `selected_method` input. It must be a method that maps the payee; with no selection, the only such method is used, and with several the step fails asking for one. A payee no method maps fails the step, naming the payee to add.

#### Letting the payer choose another method

A `PENDING_PAYMENT` step can be left with the `cancel` command, so the payer can go back and pick another method. The step closes its own checkout and completes with `payment_status` `cancelled` and its `reference_number`. The old reference stops being payable, and choosing GovPay again opens a new checkout with a new reference. The backend needs no configuration for this: a step opts in through its artifacts, in three files. Its `subtask_template` must also set a non-empty `output_namespace`: the plugin stores the checkout's reference there, and a cancel needs it. Every payment step has one today.

- `payment.json`, authz. `submit` stays with `system`, because it is how the payment webhook completes the step, and anyone who may send it can complete the step as paid. `cancel` goes to the payer's roles:

  ```json
  "PENDING_PAYMENT": { "submit": ["system"], "cancel": ["trader", "cha"] }
  ```

- `render.json`. A FORM section visible in `PENDING_PAYMENT`, and a handle in that state's `actions` that sends `cancel` with `"element": "secondary_action"`. The portal asks the payer to confirm every action except a draft save, so no dialog is configured.
- `workflow.json`. A split on `payment_status` after the payment node: `success` continues, and `cancelled` or `fail` goes back to the method selection task.

A `cancel` sent after the payment has settled is refused with `409`, and the client refetches the task. A `cancel` for a step that holds no checkout of its own, such as one whose template has no `output_namespace`, is a configuration fault and answers `500`. If the payer pays the old reference anyway after cancelling, the payment is recorded as `PAID_AFTER_CANCEL` and completes no step. Staff find these rows by that status and refund them (see the `payment` README in core).

Add the `cancel` rule only once the backend runs a version with this feature. Artifacts are read at runtime, and on an older backend `cancel` would complete the step with whatever payload the client sends.

### JSONForm Schemas (`*_jsonform.json`)

Follows standard [JSONForms](https://jsonforms.io/) schemas with a `schema` and `uiSchema` block:

```json
{
  "id": "fcau-warehouse-scheduling--form",
  "title": "Schedule Warehouse Inspection",
  "schema": {
    "type": "object",
    "properties": {
      "inspection_date": { "type": "string", "format": "date", "title": "Preferred Date" }
    },
    "required": [ "inspection_date" ]
  },
  "uiSchema": {
    "type": "VerticalLayout",
    "elements": [
      { "type": "Control", "scope": "#/properties/inspection_date" }
    ]
  }
}
```

## 6. Development Workflow & Hot-Reloading

1. **Manifests are read at startup**:
   - The server loads every `manifest_v<N>.json` once at startup, or `manifest.json` as version 1 where there are none (an artifacts repository checkout). New flows start on the highest one, or on `artifacts.manifestVersion` when it pins one. A new manifest takes effect for new flows on the next restart.
2. **A flow keeps its manifest version**:
   - Every flow records the manifest version it started on, and every task, form render and notification in it resolves through that version. Running flows never pick up a newer manifest; start a **fresh consignment** to see a change.
3. **Files are still read on use**:
   - Within a manifest version, files are fetched through the artifact loader when needed, so with `artifactLoader.type: local` an in-place edit shows up on the next request. That only holds for a local checkout: a release publishes each version as an immutable snapshot (see [Changing artifacts](#changing-artifacts)).
4. **Render configs**:
   - A task records its task template (`taskflow_tasks.task_template_id`). Every render, read check and file binding resolves `render.json` through that template in the task's manifest version, so like every other template it follows rules 2 and 3.

### Changing artifacts

The artifacts repo holds only the current state: edit its files and `manifest.json` in place. A release publishes that state to artifact storage as the next manifest version, an immutable `manifest_v<N>.json` whose rows point at copies of the files (see OpenNSW/one-trade-artifacts#243). After a restart new flows start on it, and running flows finish on the version they started on.

Manifest versions must be contiguous: the server probes `manifest_v1.json` upward and stops at the first one missing. To roll back, set `artifacts.manifestVersion` to the last good version.
