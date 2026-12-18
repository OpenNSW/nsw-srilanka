# Artifacts

Artifacts define every flow; TNSW runs them by manifest version. This page covers OpenNSW/one-trade-artifacts: the JSON workflows, task and step templates, forms, views, templates and reference lists that TNSW loads at run time, how TNSW executes them, and how a change is checked, released and made live. The one thing to know: a release is an immutable manifest version, every flow keeps the version it started on, and TNSW must keep reading every artifact already released.

## Artifacts are data that TNSW reads at run time

The nsw-srilanka server runs the workflow engine from OpenNSW core, the task types and the integrations, but defines no trade process. Every process is JSON in [`OpenNSW/one-trade-artifacts`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/CLAUDE.md): workflow graphs, task and step templates, JSONForms forms, render configs, markdown, notification and HTML templates, and static reference lists. The same server binary runs as TNSW and as each agency instance (see [Architecture](architecture.md)), and each loads one bundle of the repository: `tnsw/` for TNSW, and `cda/`, `efc/`, `fcau/`, `npqs/` or `sltb/` for an agency instance.

- **Backward compatibility:** Every TNSW release keeps reading every artifact already released. What new artifacts need is added as something they opt in to, and TNSW never changes how it reads what released artifacts use ([`AGENTS.md`](../../AGENTS.md)). A TNSW release that drops that compatibility is a major version ([`CONTRIBUTING.md`](../../CONTRIBUTING.md), "Version numbers").
- **Oldest TNSW release:** Each artifacts release names the oldest nsw-srilanka release it works with: the `nsw_srilanka` input of the release workflow, recorded in `release.json` and on the first line of the release notes. TNSW release notes never pin artifacts.
- **Release order:** If the artifacts need a TNSW change that is not released, release TNSW first.
- **Immutability:** A published release, its manifests and the files they list never change. A bad release is fixed forward with a new one.

A few artifact ids are also named in TNSW code; [Changing a flow safely](#changing-a-flow-safely) lists them.

## TNSW reads manifests at startup and files on use

The server config's `artifactLoader` section picks one loader, and its `artifacts` section says how manifest versions are used ([`internal/bootstrap/app.go`](../../internal/bootstrap/app.go)). Every key is in [Configuration](configuration.md).

| Loader   | Reads from                                                                                                                             | Used for                                                                                                                                                                                                                                            |
| -------- | -------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `local`  | A directory, `local.root`                                                                                                              | Development against a checkout. The agency services in `compose.yml` mount `../one-trade-artifacts/<agency>` at `/app/artifacts`.                                                                                                                   |
| `github` | One ref of a repository (`owner`, `repo`, `ref`, `basePath`), through the REST Contents API, or the raw-content host with `useRawHost` | The TNSW example configs and Helm values: `OpenNSW/one-trade-artifacts`, `ref: main`, `basePath: tnsw`. The repository holds only `manifest.json`, so this is a working-copy source. Without a `token` the Contents API allows 60 requests an hour. |
| `s3`     | A bucket and `prefix` (`bucket`, `region`, optional `endpoint`, `accessKey`, `secretKey`)                                              | A release store filled by `deploy-release.yml`, one bundle per `<prefix>/<bundle>`.                                                                                                                                                                 |

### Manifests and bundles

Every top-level folder with a `manifest.json` is a bundle. Each row names one artifact by id, kind and version and gives its path from the bundle's root, so the loader's root, `basePath` or `prefix` points at the bundle folder. TNSW never scans folders: a file no row lists is never read.

```json
{ "id": "trade-cha-selection-flow", "kind": "task_template", "version": "", "path": "trade/1-cha_selection/task_template.json" }
```

A checkout holds only `manifest.json`, the current state. A release store holds `manifest_v1.json`, `manifest_v2.json` and so on, whose rows point at content-hashed copies and say where each came from. This row is from the v1.3.0 artifacts release:

```json
{ "id": "trade-cha-selection-flow:render", "kind": "generic_template", "version": "",
  "path": "trade/1-cha_selection/render.415548e7d03ca21e.json",
  "source": "trade/1-cha_selection/render.json", "since": 1 }
```

At startup the server probes `manifest_v1.json` upward and stops at the first one missing, so versions must be contiguous; with no `manifest_v1.json` it loads `manifest.json` as version 1 ([`core/artifact/set.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/set.go)). Each manifest is checked: id, kind and path are required, a second row with the same id, kind and version stops startup, and a row with an explicit version must point at the same file in every manifest that lists it. Apart from a background warm-up, startup reads only the workflows the `flows` section lists and, for client flows, their task templates.

### Manifest versions and running work

- New flows start on the current version: the highest published when the server started, or `artifacts.manifestVersion` when it pins one. A pin to a version that does not exist stops startup.
- A flow records its version in `case_flows.manifest_version` and passes it, as the variable `_manifest_version`, to every child workflow and task (`taskflow_tasks.manifest_version`). Every template, render, notification, static-data list and HTML document in the flow resolves through that version until it ends, so a deploy never changes a running flow.
- A new manifest becomes current only when the server restarts. A replica that started earlier loads a newer manifest on demand when a flow pinned to it reaches that replica.
- To roll back, set `artifacts.manifestVersion` to the last good version and restart. Flows already started on the bad version keep it.

### Caching and edits

- **Release store:** files are kept in memory up to 64 MiB by default, evicting the least recently used (`artifacts.fileCacheBytes`; negative turns the cache off). The current version's files are fetched in the background at startup; a failed warm-up only costs latency.
- **`manifest.json` source** (a checkout, or the `github` loader on any ref): nothing is cached. An edit to a listed file reaches the next request that reads it, in running cases too, though a running workflow keeps the graph it started with. A new or removed row needs a restart, as the manifest is read once.
- **Static data:** `GET /api/v1/static-data/{id}?manifestVersion=` answers `Cache-Control: private, max-age=31536000, immutable`, and the trader portal keeps the rows for the life of the page. After a static-data edit on a `manifest.json` source, reload the browser fully.

> [!WARNING]
> Only a release store gives each release a version of its own. On a `manifest.json` source every manifest is version 1, so moving `ref` or pushing to the branch it names changes the files of running flows. And a flow records only the number: flows started on such a source and later served from a release store resolve through its `manifest_v1.json`, the first release, whatever files they started with. [Releasing and deploying artifacts](#releasing-and-deploying-artifacts) gives the procedure for the switch.

## Repository layout

| Path                                      | Holds                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| ----------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `tnsw/`                                   | The definitions TNSW runs, by domain: `trade/` (consignment set-up and the root workflow `trade-export`), `customs/`, `slpa/`, `cda/`, `fcau/`, `npqs/`, `sltb/`. One shared [`tnsw/manifest.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/manifest.json) indexes them all.                                                                                                                                                                                                                                                               |
| `cda/`, `efc/`, `fcau/`, `npqs/`, `sltb/` | The definitions each agency instance runs: one folder per officer task (12, 1, 12, 24 and 11 task templates; CDA's sit under one folder per process), each bundle with its own `manifest.json`.                                                                                                                                                                                                                                                                                                                                                                                                      |
| `…/static-data/`                          | `*.data.json` reference lists (`tnsw/trade`, `tnsw/customs`, `tnsw/npqs`, `npqs/`); their content is in [Data](data.md).                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `schemas/`                                | [`render.schema.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/schemas/render.schema.json) (checks a render config's `files` only), [`staticdata.schema.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/schemas/staticdata.schema.json), and [`workflow-context.schema.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/schemas/workflow-context.schema.json), a reference for the seeded `company` and `cha` shapes that no check runs. |
| `scripts/`                                | [`build_release.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/scripts/build_release.py), [`deploy_release.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/scripts/deploy_release.py), their unittest suites, and [`check_file_fields.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/scripts/check_file_fields.py).                                                                                                                          |
| `.github/`                                | Eight check workflows, `release.yml` and `deploy-release.yml` in `workflows/`; the `check_*.py` scripts in `scripts/`; `CODEOWNERS`, one wildcard rule naming the repository's reviewers; update it when the reviewers change.                                                                                                                                                                                                                                                                                                                                                                       |
| `CLAUDE.md`                               | The authoring conventions. Read it before any change.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `.claude/skills/`                         | [`nsw-trade-flows`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.claude/skills/nsw-trade-flows/SKILL.md) (trace, edit and check a flow; ships `validate_artifacts.py`) and [`autofill-global-context`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/.claude/skills/autofill-global-context/SKILL.md) (prefill a form from company or CHA data).                                                                                                                                                     |
| `.vscode/`, `.idea/`                      | Editor settings that validate `*.data.json` against the static data schema.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |

- `tnsw/<domain>/<domain>_workflow.json` is a domain's top-level workflow; numbered folders (`1-application/`, `2-payment_app_fee/`, `3a-dropoff/`) hold one task each, a letter marking branches of one stage. A domain with several processes nests one folder per process on both sides; only CDA does. `tnsw/npqs/test-stages/` holds four NPQS workflows (`npqs-test-*-reg`) that the manifest lists but no HS code mapping or example config starts.
- An agency task folder holds the `workflow.json` TNSW starts, its `task_template.json`, the task's `review_workflow.json`, step templates, forms, `render.json` and markdown. A form several tasks share lives in one folder and is listed once.
- Ids are kebab-case and scoped by domain (`sltb-record-sample-draw-flow`, `npqs-draw-sample--officer-draw`); render config ids end in `:render`. Ids, folders and file names carry no version.

## Six artifact kinds

A row's `kind` decides how its file is parsed (each kind's `Kind` constant is in [`core/artifact/adapter`](https://github.com/OpenNSW/core/tree/1797681d049862999a3351d6d1653adf7a057c2d/artifact/adapter), and `static_data` in core/staticdata). Ids are unique per kind, so a task's workflow and its task template can share one. A row with `"version": ""` is that manifest's artifact; only `static_data` rows carry an explicit version, and every one on main is `"1"`.

| Kind               | Files                                                                          | Purpose                                                                                                                                                 | Checked by                                                                                                                                                             | Read by                                                                                                                                         |
| ------------------ | ------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| `workflow`         | `*_workflow.json`, `workflow.json`, `review_workflow.json`                     | A graph of nodes and edges: a flow, or the workflow of one task                                                                                         | `check_tea_customs_steps.py` (two files); read by `check_agency_authz.py` and `check_file_fields.py` to trace commands and files; `validate_artifacts.py` (local only) | [`core/workflow/dsl.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/dsl.go)                         |
| `task_template`    | `task_template.json`                                                           | One task: its workflow, render config, `read.roles`, `claimable`                                                                                        | `check_agency_authz.py`                                                                                                                                                | [`types.TaskTemplate`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/adapter/types/types.go)           |
| `subtask_template` | `userinput.json`, `reviewerinput.json`, `officerinput.json`, `payment.json`, … | One step: `task_type`, `plugin_properties`, `output_namespace`, `extensions`, `draft`                                                                   | `check_agency_authz.py`, `check_payload_schema.py`                                                                                                                     | [`types.StepTemplate`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/adapter/types/types.go)           |
| `generic_template` | `*_jsonform.json`, `*_markdown.json`, `render.json`, notification templates    | A JSONForms form (`schema`, `uiSchema`), a markdown template (`template`), a render config, or a notification template (`subject`, `body`, `html_body`) | `render.schema.json`, `check_file_fields.py`, `check_static_data_fields.py`                                                                                            | [`core/uiprojector`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/uiprojector/projector.go) and the extensions |
| `static_data`      | `static-data/*.data.json`                                                      | Option lists for `x-search` fields and the `staticdata` template function                                                                               | `staticdata.schema.json`, `check_static_data_rows.py`, `check_static_data_fields.py`                                                                                   | [`core/staticdata`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/staticdata/staticdata.go)                     |
| `html_template`    | `*.gohtml`                                                                     | A print-ready HTML document (dispatch note, boat note, phytosanitary certificate)                                                                       | `check_html_templates.py`, `check_static_data_refs.py`                                                                                                                 | `HTML_DOCUMENT_GENERATOR`                                                                                                                       |

A generic template is only checked to be JSON when it loads; its shape is checked where it is used. A top-level workflow's `name` is the flow's `templateName` in the case views ([`caseflow/view.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/view.go)). The server reads no `version` on a workflow, no `name`, `lane` or `end` on a node, and none of `user_jsonforms_id`, `officer_jsonforms_id` and `reviewer_jsonforms_id` in `plugin_properties`; only the artifact checks (`check_payload_schema.py`, `check_agency_authz.py`, `check_file_fields.py`) read `user_jsonforms_id`. The CHA selection task shows how the kinds fit together. Its task template:

```json
{
  "id": "trade-cha-selection-flow",
  "type": "APPLICATION",
  "workflow_id": "trade-cha-selection-flow",
  "render_config_id": "trade-cha-selection-flow:render",
  "read": { "roles": ["trader"] }
}
```

Its workflow, with one step:

```json
{
  "id": "trade-cha-selection-flow",
  "name": "Customs House Agent (CHA) Selection",
  "nodes": [
    { "id": "start", "type": "START" },
    { "id": "cha_selection_task", "type": "TASK",
      "task_template_id": "trade-cha-selection--user-input",
      "input_mapping": { "notifyRecipient?": "traderinput.notifyRecipient" },
      "output_mapping": { "cha_company_id": "traderinput.cha_company_id",
                          "consignment_name": "traderinput.consignment_name" } },
    { "id": "end", "type": "END" }
  ],
  "edges": [
    { "id": "e1", "source_id": "start", "target_id": "cha_selection_task" },
    { "id": "e2", "source_id": "cha_selection_task", "target_id": "end" }
  ]
}
```

And the step template that node names ([`tnsw/trade/1-cha_selection/userinput.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/1-cha_selection/userinput.json)):

```json
{
  "id": "trade-cha-selection--user-input",
  "task_type": "USER_INPUT",
  "output_namespace": "traderinput",
  "plugin_properties": { "user_jsonforms_id": "trade-cha-selection--form" },
  "extensions": [
    { "id": "authz", "phase": "PRE_RESUME",
      "properties": { "PENDING_USER": { "submit": ["trader"] } } },
    { "id": "notification", "phase": "POST_RESUME",
      "properties": { "channel": "email", "template_id": "trade-cha-selection--notification" } },
    { "id": "payload_schema", "phase": "PRE_RESUME",
      "properties": { "form": "trade-cha-selection--form" } }
  ]
}
```

```mermaid
flowchart TD
  accTitle: How the CHA selection task's artifacts name each other
  accDescr: The CHA selection task: a flow node names a task template, which names the task's workflow and its render config; the workflow's node names a step template, whose task_type picks the plugin and whose payload_schema names the form the render shows.
  subgraph rows["Every box but the plugin is a row of tnsw/manifest.json"]
    cwf["workflow (the case flow)<br/>trade-export"]
    tt["task_template<br/>trade-cha-selection-flow"]
    rc["generic_template<br/>(render config)<br/>trade-cha-selection-flow:render"]
    form["generic_template<br/>(JSON form)<br/>trade-cha-selection--form"]
    twf["workflow (the task's)<br/>trade-cha-selection-flow"]
    step["subtask_template (step)<br/>trade-cha-selection--user-input"]
  end
  plugin["Plugin USER_INPUT<br/>registered at startup"]
  cwf -->|task_template_id| tt
  tt -->|render_config_id| rc
  rc -->|sections.workspace.templateId| form
  tt -->|workflow_id| twf
  twf -->|task_template_id| step
  step -->|task_type| plugin
  step -..->|payload_schema| form
```

_How the CHA selection task's artifacts name each other. Solid arrows are the fields that link them; the dashed one is the step's `payload_schema` extension naming the form its render config shows._

A markdown template is a Go `text/template` filled with its section's data ([`sltb_officer_review/previous_review_markdown.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/sltb/sltb_officer_review/previous_review_markdown.json)):

```json
{
  "id": "sltb-officer-review--previous-review",
  "template": "{{if .}}\n### Previous Review\n\nYou asked the applicant to resubmit the blend sheet. This is their resubmission.\n\n> **Your feedback**: {{.}}\n{{end}}"
}
```

An HTML template is Go `html/template` source with core htmlgen's helpers (`split`, `part`, `join`, `date`, `decimal`, `lookup`, `coalesce`, `trim`, `zero`) and a `staticdata` function that prints a stored code's title ([`tnsw/customs/4-create_cdn/cdn.gohtml`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/customs/4-create_cdn/cdn.gohtml)):

```text
<span class="value">{{ staticdata "customs-cusdec--port-of-entry-and-discharge" .userform.transport.placeOfLoading }}</span>
```

## A consignment runs as flows, tasks and steps

Creating a consignment starts the workflow `trade-export`, named in [`internal/consignment/router.go`](../../internal/consignment/router.go), as a flow on the consignment's case, seeded with `traderCompany` (the trader's company record, [`consignment/service.go`](../../internal/consignment/service.go)), `_case_id` and `_manifest_version` ([`caseflow/service.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/caseflow/service.go)). Other flows join the same case: those a trader or CHA starts from the consignment page (`flows.users`, seeded with `consignmentId` and `traderCompany`; the list is off in the example config, whose comments name `slpa-sundry-payment` and `customs-additional-cdn`), and those Customs webhooks start (`customs-cusdec-amended`, `customs-cusdec-cancelled`, `customs-cdn-amended`).

1. **Flow.** A top-level workflow, such as `trade-export`. Its `SPLIT_TASK` node starts one child per agency process the consignment needs, chosen by `HSCODE_SPLIT_BUILDER` from the HS codes. Each child, such as `fcau-health-certificate-reg` in `tnsw/fcau/fcau_workflow.json`, is a domain's top-level workflow.
2. **Task.** Every `TASK` node in a flow names a task template. TNSW writes a `taskflow_tasks` row and one `taskflow_task_roles` row per role in the template's `read.roles`, and starts the template's workflow as `task-wf-<taskId>` ([`StartTask`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/taskflow/orchestrator/manager.go)). A task is what a user opens and reads.
3. **Step.** Every `TASK` node in a task's workflow names a step template, whose `task_type` picks the plugin. A task has one active step at a time, so a task's workflow cannot hold a `PARALLEL_SPLIT`.

```mermaid
flowchart TD
  accTitle: Flows, tasks, steps and their task queues
  accDescr: A case flow fans out to agency flows on one Temporal queue; every TASK node starts a task whose own workflow runs steps through plugins on a second queue.
  subgraph top["Top-level workflows: INTERPRETER_TASK_QUEUE"]
    direction LR
    cf["Case flow<br/>trade-export"]
    af["Agency flow<br/>chosen by HS code"]
  end
  subgraph tq["Task workflows: MICRO_WORKFLOW_QUEUE"]
    direction LR
    task["Task<br/>task_template"]
    step["Step<br/>subtask_template"]
    plugin["Plugin<br/>task_type"]
  end
  cf -->|SPLIT_TASK| af
  af -->|TASK node| task
  cf -.->|own TASK nodes| task
  task -->|TASK node| step
  step --> plugin
```

_Every TASK node in a case or agency flow starts a task; the task's own workflow runs its steps, each through the plugin its `task_type` names. The two groups are the Temporal task queues each kind of workflow runs on._

Top-level and agency flows run on the Temporal task queue `INTERPRETER_TASK_QUEUE`, task workflows on `MICRO_WORKFLOW_QUEUE` ([`internal/bootstrap/app.go`](../../internal/bootstrap/app.go)).

### Node types

| Node                                          | What it does                                                                                                                                                                                                                                                                   |
| --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `START`, `END`                                | Entry and exit. A task's workflow reaching `END` completes the task and hands its variables to the parent node.                                                                                                                                                                |
| `TASK`                                        | In a flow, starts a task; in a task's workflow, runs a step.                                                                                                                                                                                                                   |
| `GATEWAY` `EXCLUSIVE_SPLIT`, `EXCLUSIVE_JOIN` | Takes the first outgoing edge whose `condition` holds; the join brings the branches back together.                                                                                                                                                                             |
| `GATEWAY` `PARALLEL_SPLIT`, `PARALLEL_JOIN`   | Runs each branch as a child workflow on a copy of the variables; the join (`parallel_join.gateway_node_id`, optional `merge_by_id`) merges them, the later branch by edge id winning a conflict.                                                                               |
| `GATEWAY` `BATCH_SPLIT`, `BATCH_JOIN`         | Partitions a list (`batch_gateway.items_variable`, `id_field`) by each edge's condition evaluated per `item`, runs one child per partition, and merges the items back by id. Used in the NPQS and FCAU flows.                                                                  |
| `SPLIT_TASK`                                  | Starts a child workflow per entry of `split_task.items_variable`: each entry's `template_id` with `DIFFERENT_TEMPLATES`, the node's `task_template_id` (a workflow id) with `SAME_TEMPLATE`. Results go to `results_variable`; `failure_mode` is `FAIL_FAST` or `COLLECT_ALL`. |
| `SIGNALING`                                   | `EMIT` or `WAIT` on `signaling.signal_name` between children of one `SPLIT_TASK`: `customs-workflow`, or the tea flow in its place, emits `cusdec_assessed`; the SLPA flow and two CDA flows, `cda-certificate-reg` and `cda-kernel-asycuda-approval`, wait for it.            |
| `TIMER`                                       | Waits `timer.duration`, counting runs in `timer.counter_key`. No artifact on main uses it.                                                                                                                                                                                     |

### How a step runs and waits

When a step starts, the task manager makes it the active step, sets the task's data to the step's mapped inputs and runs the plugin ([`core/taskflow/orchestrator/manager.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/taskflow/orchestrator/manager.go)). A synchronous plugin returns and the workflow moves on. A waiting plugin leaves the task in a state the render config draws: `PENDING_USER`, `QUEUED_EXTERNALLY`, `PENDING_PAYMENT`, or the state a `USER_INPUT` step's `status_override` names, such as `PENDING_SLIP_UPLOAD`. A person completes it with `POST /api/v1/tasks/{id}/steps/{stepId}` and another system with `POST /api/v1/callbacks/{token}`, both taking `{"command": …, "payload": {…}}`; TNSW's webhook handlers complete steps in code. Completing runs the step's `PRE_RESUME` extensions, which can refuse it, then completes it; `POST_RESUME` extensions run afterwards in the background.

The task row's `state` follows its steps ([`core/taskflow/store/db.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/taskflow/store/db.go)); a render config's `states` and `visibleWhen.states` name these values:

```mermaid
stateDiagram-v2
  accTitle: A task's state through its steps
  accDescr: A task goes from STARTING to STARTING_STEP, waits in its step's state, moves to ADVANCING when the step completes, and loops back for the next step until COMPLETED; a parked node puts it ON_HOLD and a cancel ends it CANCELLED.
  STARTING --> STARTING_STEP: step starts
  state "The step's waiting state<br/>PENDING_USER, PENDING_PAYMENT,<br/>QUEUED_EXTERNALLY or status_override" as Waiting
  STARTING_STEP --> STARTING_STEP: synchronous step
  STARTING_STEP --> Waiting: step waits
  Waiting --> ADVANCING: completed
  ADVANCING --> STARTING_STEP: next step
  ADVANCING --> COMPLETED: END reached
  Waiting --> ON_HOLD: node parks
  Waiting --> CANCELLED: cancelled
  ON_HOLD --> STARTING_STEP: admin RETRY or COMPLETE
```

_A task's state through its steps. The waiting state is wherever the active step's plugin leaves it; a synchronous plugin goes straight to the next step, and a task workflow reaching END completes the task._

One attempt of a step may run 10 minutes. A failed attempt is retried from 1 second, doubling to 1 hour, 36 attempts in all (about a day), then the node parks for an admin; an error no retry can fix (a missing artifact, an unregistered task type) parks it at once ([`core/workflow/workflow.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/workflow.go)). A node also parks on a missing required mapping source, on an exclusive split where no condition holds, and on a condition that fails to evaluate. The task then shows `ON_HOLD` until an admin retries, completes or aborts the node (see [Deploy and operate](deploy-operate.md)).

## Task types and extensions

A step template's `task_type` names a plugin registered at startup ([`internal/bootstrap/app.go`](../../internal/bootstrap/app.go), [`internal/tasks/plugins/wiring.go`](../../internal/tasks/plugins/wiring.go)); any other name parks the step. `traderinput.json`, `officerinput.json` and `reviewerinput.json` are file names, not task types. nsw-srilanka's [`docs/WORKFLOW_GUIDE.md`](../../docs/WORKFLOW_GUIDE.md) and core's [tasktypes README](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasktypes/README.md) give each generic type's full rules.

### Generic task types (OpenNSW core)

| Task type                 | What a step does                                                                                                                                                                            | `plugin_properties`                                                                          |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| `USER_INPUT`              | Waits for a submission in `PENDING_USER`, or in `status_override`'s state; `QUEUED_EXTERNALLY` marks a step a webhook completes.                                                            | `status_override`                                                                            |
| `EXTERNAL_REVIEW`         | Starts a flow on another service on the same case, or replies on a token that service handed over, then waits in `QUEUED_EXTERNALLY` ([The two halves](#an-agency-process-has-two-halves)). | `service_id`; `path` and `service_workflow_id` to dispatch; `reply_command` to reply         |
| `PAYMENT`                 | Opens a checkout for a fee and waits in `PENDING_PAYMENT` until the gateway reports it settled; the `cancel` command closes the checkout, though no `PAYMENT` step on main allows it.       | `org_id`, `service_id` (the payee), `amount`, `currency`, `reference`                        |
| `AUTH_API_CALL`           | Sends one request to a `services` entry and completes with `{status, response}` on 2xx or 409; 408, 429 and 5xx are retried, other refusals park.                                           | `service_id`, `path` (`{name}` filled from inputs), `method`, `result_field`, `retain_state` |
| `VALUE_WRITER`            | Writes values the workflow holds into a copy of its inputs.                                                                                                                                 | `writes`: `each`, `path`, `from` or `template` and `params`                                  |
| `REFID_GENERATOR`         | Fills fields with reference ids from the server config's `refid` formats.                                                                                                                   | `ids`: `each`, `path`, `issuer`, `id_type`, `params`, `overwrite`                            |
| `HTML_DOCUMENT_GENERATOR` | Renders an `html_template` with the step's inputs, stores it, and writes `{key, name, mime_type, size}`.                                                                                    | `template_id`, `filename`                                                                    |
| `REMOTE_FILE_ARCHIVER`    | Stores a copy of a document a service links to, or of a `data:` URI.                                                                                                                        | `service_id`, `source_input`, `mime_type`, `filename`                                        |

Core also defines a `NOTIFICATION` task type, which TNSW does not register; steps send mail or SMS through the `notification` extension.

### TNSW task types (Sri Lankan integrations)

| Task type                                                                                                                                                                                                            | What a step does                                                                                                                                                                                                                                                                                                                                                         |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `HSCODE_SPLIT_BUILDER`                                                                                                                                                                                               | Turns `hs_codes` into `SPLIT_TASK` entries, one per workflow the codes map to in `plugin_properties.mappings`, minus those a selected workflow `replaces`. Every other input travels in each entry's payload, read by the child as `_iter.input` ([`plugin_hscode_split.go`](../../internal/trade/plugin_hscode_split.go)). An unmapped HS code fails the step.          |
| `CHA_PERSIST_WRITER`                                                                                                                                                                                                 | Checks that the chosen company (`cha_company_id`) holds the `cha` role, then in one transaction names the case after `consignment_name`, if given, records the company's OU as the case's `cha` party and writes `consignments.cha_company_id` ([`consignment/cha.go`](../../internal/consignment/cha.go)). Outputs `cha` with the data fields `cha_data_fields` allows. |
| `CDN_SPLIT_BUILDER`, `CDN_RESULTS_COLLECTOR`                                                                                                                                                                         | Fan Customs dispatch notes out per container and fold the results back.                                                                                                                                                                                                                                                                                                  |
| `SLPA_CONTAINER_SPLIT_BUILDER`, `SLPA_CONSOLIDATION_RESOLVE`, `SLPA_CASE_CONTAINERS`                                                                                                                                 | Fan SLPA consolidation out per container, record the chosen container, and list the consignment's SLPA containers from its tasks.                                                                                                                                                                                                                                        |
| `CUSTOMS_CUSDEC_DISPATCH`, `CUSTOMS_CUSDEC_VERIFY`, `CUSTOMS_CUSDEC_RETRIEVE`, `CUSTOMS_CDN_DISPATCH`                                                                                                                | `AUTH_API_CALL` with an SLC Edge interpreter: register, verify (price and validate without registering) or fetch a CusDec, or raise one container's dispatch note.                                                                                                                                                                                                       |
| `CUSTOMS_BOAT_NOTE_PREFILL`, `CUSTOMS_CASE_DECLARATION`, `CUSTOMS_CDN_CANCEL`                                                                                                                                        | Prefill the boat note from Customs, find the case's registered declaration, mark a cancelled dispatch-note branch.                                                                                                                                                                                                                                                       |
| `SLPA_ECDN_UPLOAD`, `SLPA_SERVICE_ORDER`, `SLPA_SUNDRY_ORDER`, `SLPA_SUNDRY_SERVICES`, `SLPA_INVOICE_GENERATE`, `SLPA_CONSOLIDATION_FETCH`, `SLPA_CONSOLIDATION_SAVE`, `SLPA_CONSOLIDATION_DELETE`, `SLPA_GATE_PASS` | `AUTH_API_CALL` with an SLPA CMS interpreter.                                                                                                                                                                                                                                                                                                                            |
| `NPQS_EPHYTO_HUB`                                                                                                                                                                                                    | The generic SOAP-call plugin with the IPPC ePhyto Hub interpreter; `plugin_properties.operation` is `submit`, `poll` or `withdraw` ([`ephyto/interpreter.go`](../../external-integration/ephyto/interpreter.go)).                                                                                                                                                        |

The protocols are in [Integrations](integrations.md). A task type's name, and the input names its code reads (`hs_codes`, `cha_company_id`, `consignment_name`), are a contract with every released artifact that uses them.

### Extensions

| Extension id     | Phase         | What it does                                                                                                                                                                                                                                                                                                          |
| ---------------- | ------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `authz`          | `PRE_RESUME`  | Says who may run each command in the state the step waits in, deny by default ([Who may act](#who-may-read-act-on-and-claim-a-task)). TNSW refuses to complete or draft a step without it.                                                                                                                            |
| `payload_schema` | `PRE_RESUME`  | Checks the submission against the JSON Schema of the form `properties.form` names, and each `x-search` value against its search service ([Validation](#validation-drafts-and-buttons); [`README`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/payloadschema/README.md)).   |
| `notification`   | `POST_RESUME` | Emails or texts the submission's `notifyRecipient`: `channel`, `subject`, `body`, `html_body`, or `template_id` naming a generic template ([`README`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasks/extensions/notify/README.md)). A failed send never fails the step. |

A step that lists a `PRE_RESUME` extension the running server does not register refuses every submission.

## Variables, mappings and conditions

Every workflow has its own variables. A task's workflow sees only what its parent `TASK` node's `input_mapping` passes, and its variables at `END` return through that node's `output_mapping`. A `SPLIT_TASK` child sees only `_iter` (`index`, `branch_id`, and `input`, the entry's payload) and the engine's variables; a `BATCH_SPLIT` partition sees its items and what the split's `input_mapping` passes. Names starting with `_` belong to the engine (`_case_id`, `_manifest_version`, `_iter`, `_branch_id`, `_parent_workflow_id`, `_split_node_id`, `_scope_path`, and `_task_id` in a task's workflow). In a submission, `__command` holds the command; it reaches the workflow but not the stored data.

A mapping's keys are source paths and its values destination paths, with dots for nesting. A step's result is the submitted form plus `__command` for `USER_INPUT`, the callback's payload plus `__command` for `EXTERNAL_REVIEW`, and the step's data (its inputs plus what it wrote, such as `refid.order`) for a synchronous plugin.

The HS code step of `trade-export` shows both levels ([`trade_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/trade_workflow.json), [`2-hscode_selection/workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/trade/2-hscode_selection/workflow.json)):

```mermaid
flowchart TD
  accTitle: Variables passed between flow, task and step
  accDescr: The CHA id goes down from the trade-export variables through two input mappings to the step; the submitted hs_codes come back up through two output mappings to trade.hs_codes.
  subgraph l1["trade-export: flow variables"]
    h1["trade.hs_codes"]
    c1["trade.cha_company_id"]
  end
  subgraph l2["trade-hscode-selection-flow: task workflow variables"]
    h2["traderinput.hs_codes"]
    c2["cha_company_id"]
  end
  subgraph l3["trade-hscode-selection--user-input: step inputs and result"]
    r3["hs_codes, __command"]
    c3["cha_company_id"]
  end
  h1 ~~~ h2
  h2 ~~~ r3
  c1 -->|input_mapping| c2
  c2 -->|input_mapping| c3
  c3 -->|CHA submits| r3
  r3 -->|output_mapping| h2
  h2 -->|output_mapping at END| h1
```

_Each level sees only what its parent's `input_mapping` passes down, and hands back only what its `output_mapping` names. The `hs_codes, __command` box is the step's result: the submitted form plus the command._

| Key   | When the source is absent                                                                                                 |
| ----- | ------------------------------------------------------------------------------------------------------------------------- |
| `x`   | Required: the node parks.                                                                                                 |
| `x?`  | Optional: the destination keeps what it held.                                                                             |
| `x?!` | Optional: an `output_mapping` destination is removed, so a field the user cleared on a reopened form is cleared here too. |

An `output_mapping` entry replaces its destination with the latest result rather than merging into it ([`mapTaskOutputs`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/workflow.go)). `input_mapping` entries writing into one destination object merge, which is how a step gets a whole namespace plus one extra field. The TNSW SLTB application's officer step ([`tnsw/sltb/1-application/workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/sltb/1-application/workflow.json)) sends the application as `submission`, passes back the agency's token for a reply, and reads the decision:

```json
{
  "id": "officer_review", "type": "TASK",
  "task_template_id": "sltb-submit-blendsheet--officer-review",
  "input_mapping": {
    "reviewerform?": "reviewerform", "rejection_reason?": "rejection_reason",
    "userform?": "userform", "userform": "submission", "agency_token?": "replyToken"
  },
  "output_mapping": {
    "review_outcome": "reviewerform.review_outcome", "feedback?": "rejection_reason",
    "levy_amount?": "reviewerform.levy_amount", "callbackToken?": "agency_token"
  }
}
```

An edge `condition` is an [expr-lang](https://github.com/expr-lang/expr) expression over the workflow's variables ([`evaluator.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/workflow/evaluator.go)): `command == 'verify'`, `reviewform.review_outcome in [nil, 'approve', 'reject']`. An empty condition always holds, and an exclusive split takes the first edge in the file whose condition holds. CLAUDE.md asks for conditions that match the values they accept, never a catch-all such as `!= 'fail'`, so a value no form offers parks the flow instead of taking a wrong edge; list `nil` when a missing field must take the edge.

The seeded company travels by mapping: `trade-export` passes `traderCompany`, the chosen `cha` and the CusDec number into `HSCODE_SPLIT_BUILDER`, and each agency flow reads them as `_iter.input.company.name`, `_iter.input.company.data.address` and so on. On main the company record carries a `roles` list in place of v1.3.1's `hasCha`; no artifact reads either.

## Who may read, act on and claim a task

- **Read:** a task template's `read.roles` lists, in precedence order, the catalog's logical roles that may open the task (such as `["trader", "cha"]` in `tnsw/`, and `["officer"]` or the agency's own roles in an agency bundle). The caller must hold a listed role and own the case in it; anyone else gets a 404. A caller holding several acts as the first listed, so put the role that acts first.
- **Act:** every step that waits for a caller declares `authz` rules for the state it waits in: state, command, then the logical names allowed. Name `trader`, `cha` or the agency's roles for a person's commands, including the draft command; the agency's client (the step's `service_id`) for what an agency sends back to a TNSW `EXTERNAL_REVIEW` step; `tnsw` for what TNSW sends an agency step; and `system`, reserved for the server's own code, for a `PAYMENT` step's `submit` and a webhook-completed step. Every role a rule names must be in the task's `read.roles`.
- **See:** a render section can require `"requireClaim": "role:<name>"`, so the acting role gets the form and button and a viewing role a notice. A claim the catalog does not produce fails the task view with a 500.
- **Claim:** `"claimable": true` lets a user claim a task so others see who works it; a hint, never a lock. Most agency task templates set it (the payment receipt review and payment confirmation tasks of CDA, FCAU, NPQS and SLTB do not); the `tnsw/` ones leave it out. Without it the claim routes answer 404.

In an agency instance, starting a client flow makes the agency's OU an owner of the case in each role its task's `read.roles` names, which is what shows that role's officers the case ([`docs/agency.md`](../../docs/agency.md), "Roles per task"). An agency refuses to start when a listed flow's task names a role its catalog lacks. Changes to `read.roles` or `authz` apply to tasks started on the new manifest. IdP roles are covered in [Onboarding](onboarding.md), catalog keys in [Configuration](configuration.md).

## Render configs, forms, files and static data

A task's view comes from its render config, the generic template its task template names, read in the task's manifest version on every request. Its `title` names the task in lists.

| Key              | Meaning                                                                                                                                                                                                                                                                                                                |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `sections.<key>` | One zone: `templateId`, `projector` (`FORM`, `MARKDOWN`, `RAW`, `PAYMENT`, and TNSW's `SLPA_CONSOLIDATION`, `SLPA_SUNDRY`), `dataKey` (the top-level key of the task's data it shows; left out, all of it), `title`, `visibleWhen` (`states`, `requireDataKey`, `requireClaim`, all of which must hold) and `handles`. |
| `handles[]`      | A button: `command`, `label`, `element`, optional `pre_confirm`. It shows only if its section shows and the state's `actions` include its command; a form section without handles is read-only.                                                                                                                        |
| `states.<STATE>` | `actions` (the legal commands) and `order`, a `{"$ref": "#/layouts/<name>"}`.                                                                                                                                                                                                                                          |
| `layouts.<name>` | The order of the section keys. Without one, visible sections sort by key.                                                                                                                                                                                                                                              |
| `files`          | The paths in the task's data that hold uploaded files (below).                                                                                                                                                                                                                                                         |

The portal asks the user to confirm every action except a draft save. A handle's `pre_confirm` words that dialog (`title`, `description`) or skips it (`"skip": true`); an older TNSW drops it and shows its own text. From [`tnsw/fcau/2-payment_app_fee/render.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/fcau/2-payment_app_fee/render.json), trimmed:

```json
{
  "id": "fcau-pay-app-fee-flow:render",
  "type": "PAYMENT",
  "title": "[FCAU] Pay Application Fee",
  "files": ["receipt.payment_slip", "submission.payment_slip"],
  "sections": {
    "workspace": {
      "templateId": "fcau-pay-app-fee--select-method-form",
      "title": "Select Payment Gateway",
      "projector": "FORM",
      "dataKey": "payment_method",
      "visibleWhen": { "states": ["PENDING_USER"] },
      "handles": [ { "command": "submit", "label": "Proceed to Payment", "element": "primary_action",
        "pre_confirm": { "title": "Proceed with this payment method?",
          "description": "The next screen shows the amount and how to pay it." } } ]
    }
  },
  "states": {
    "PENDING_USER": { "actions": [ { "command": "submit" } ] },
    "PENDING_PAYMENT": { "actions": [] }
  }
}
```

### Validation, drafts and buttons

A form is a JSONForms document (`id`, `title`, `schema`, `uiSchema`), checked in the browser and, when the step lists `payload_schema`, on the server against the same schema read as draft-07. On the server, a `readOnly` value must come back as the step stored it, and any other `x-search` value must be one its search service offers: for `static-data`, the `const` of a row of the list `params.id` names, in the task's manifest version; for `cha`, the id of a company holding the `cha` role ([`searchValidators` in `app.go`](../../internal/bootstrap/app.go), [`cha_search.go`](../../internal/trade/cha_search.go)). The server does not apply `dependsOn`, so any row of the list passes. A refused submission answers 400, with the failing fields in the server's warn log; a form the server cannot read, or one with a search field naming another service, fails every submission and draft on its step with a 500, and a submission whose value the search service cannot look up fails with a 500 too. nsw-srilanka's [`docs/guides/form-validation.md`](../../docs/guides/form-validation.md) lists the rules both sides apply. The handle's `element` decides what is checked:

| `element`                         | Browser checks | Server checks              |
| --------------------------------- | -------------- | -------------------------- |
| `primary_action`, `danger_action` | the whole form | the whole form             |
| `secondary_action`                | nothing        | the whole form             |
| `draft_action`                    | nothing        | only the `readOnly` values |

In the browser, the portal checks each `static-data` value with `useSearchErrors` from `@opennsw/jsonforms-renderers` 0.22.0 ([how it checks](https://github.com/OpenNSW/ui-packages/blob/jsonforms-renderers-v0.22.0/packages/jsonforms-renderers/docs/search-value-check.md)). It looks the value up in the list the field names, among the rows whose `parents` hold the `dependsOn` field's value once that field is set ([`service.ts`](../../portals/apps/trader-app/src/features/static-data/service.ts)). A `primary_action` or `danger_action` is refused, with the reason on the field, while a lookup finds nothing, a lookup failed, or a `{value, label}` field's label differs from the name its `displayTemplate` gives the row; the refusal looks failed values up again. Clicked on an otherwise valid form while lookups are still running, the handle waits for them, with only its own button disabled, and then goes on or is refused; an edit before they answer drops the click ([`FormRenderer.tsx`](../../portals/apps/trader-app/src/features/zone/components/renderers/FormRenderer.tsx)). A draft save, from its button or on its own, and a `secondary_action` neither wait for the lookups nor are refused by them. The portal's `cha` service has no `resolve` ([`cha.ts`](../../portals/apps/trader-app/src/features/cha/cha.ts)), so only the server checks a CHA.

Drafts never go through the workflow. A step that offers one declares `"draft": {"command": "save_as_draft"}` and a `draft_action` handle; the portal saves a draft with `PUT /api/v1/tasks/{id}/steps/{stepId}/draft`, from the button and on its own once input has stayed unsaved for 30 seconds. That call stores the form under the step's `output_namespace` without completing the step, so the section's `dataKey` must be the namespace. The draft command needs an `authz` rule.

### File fields

A file field is a string with `"format": "file"`, or a list of them, whose `x-file` gives `accept` as extensions (`".pdf,.png"` or `"*"`) and, on a list, `maxFiles` above 1. The render config's `files` lists every path in the task's data that can hold a file, `[*]` stepping into lists: `"userform.invoice"`, `"submission.documents[*].file"`. TNSW hands only those values out as file references for the reader, takes them back the same way, and sends agencies references issued to their client; an undeclared file field goes out as its raw storage key. Offer only extensions the deployment's `storage.allowedUploadTypes` accepts. In a markdown template, `[label](files:{{.path}})` links a declared file, and ``[`{{.reference_number}}`](copy:)`` shows a value with a copy button.

### Static data lookups

A field takes its options from a `static_data` artifact named by id alone:

```json
"items": {
  "type": "string",
  "x-search": {
    "service": "static-data",
    "mode": "large-paginated-list",
    "displayTemplate": "{name}",
    "params": { "id": "trade-hscode-selection--hs-codes" }
  }
}
```

The portal calls `GET /api/v1/static-data/{id}?manifestVersion=` with the task's version, adding `q`, `offset`, `limit`, `parent` and `searchKeys` to search ([`core/staticdata/handler.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/staticdata/handler.go)); the server serves the id's row without a version in that manifest, else its highest version. A row is `{"const": …, "title": …}` plus optional keys: `parents` feeds `x-search.dependsOn`, and `displayTemplate` can print any key (`{id}` and `{name}` also mean `const` and `title`). A richer list is a new file at the next version, loaded by every field naming the id on flows started on that manifest, so it must keep every row and key those fields use. HTML templates print a code's title with `{{ staticdata "<id>" .value }}`, resolved the same way. What each list holds is in [Data](data.md); the `x-search` service `cha` lists CHA companies instead. Before an action that needs the whole form, the portal refuses a static-data value outside the list, or outside the chosen `dependsOn` parent's rows; on a step that lists `payload_schema`, the server refuses a value the field's service does not offer, whatever the parent ([Validation](#validation-drafts-and-buttons)).

Other `x-` keywords in the forms (`x-spreadsheet`, `x-xml`, `x-xml-export`, `x-evaluate`, `x-computed`, `x-template`, `x-text`) are implemented in the browser by `@opennsw/jsonforms-renderers` from OpenNSW/ui-packages.

## An agency process has two halves

Each agency appears twice, and the halves must be read together (CLAUDE.md, "Two halves of every agency"). The TNSW half, in `tnsw/<agency>/`, holds the agency's top-level workflow and the trader's steps; one step of a task is an `EXTERNAL_REVIEW` that hands the work over. The agency half, in `<agency>/`, holds the officer's task the agency instance runs. The forms on each side are separate copies, and a form id on both sides may differ in content.

```mermaid
sequenceDiagram
  accTitle: SLTB blend-sheet review across TNSW and the agency
  accDescr: TNSW's EXTERNAL_REVIEW step starts the agency's review flow; the officer's decision comes back as a callback on the step's token, or a needs_more_info reply that TNSW answers with resubmit after the trader resubmits.
  autonumber
  participant T as Trader<br/>TNSW portal
  participant S as TNSW task step<br/>EXTERNAL_REVIEW
  participant I as SLTB instance<br/>client flows route
  participant F as SLTB review flow<br/>review_workflow.json
  participant O as Officer<br/>SLTB portal
  S->>I: POST start flow
  I->>F: starts sltb_officer_review
  O->>F: submits review form
  alt approve or reject
    F->>S: callback: approve or reject
    S->>S: gateway, task ends
  else needs_more_info
    F->>S: callback: needs_more_info
    S-->>T: form reopens
    T->>S: resubmits
    S->>F: callback: resubmit
    F-->>O: review again
  end
```

_The SLTB blend-sheet review. Message 1 posts to /api/v1/internal/cases/{`caseId`}/flows; messages 4, 6 and 9 post {command, payload} to /api/v1/callbacks/{token}. In 6 the agency's step sends its own token, which TNSW keeps as `agency_token` and answers in 9._

1. **Dispatch.** The TNSW step template names the agency ([`tnsw/sltb/1-application/reviewerinput.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/tnsw/sltb/1-application/reviewerinput.json)):

   ```json
   {
     "id": "sltb-submit-blendsheet--officer-review",
     "task_type": "EXTERNAL_REVIEW",
     "output_namespace": "reviewerform",
     "plugin_properties": {
       "officer_jsonforms_id": "sltb-submit-blendsheet--officer-review-form",
       "service_id": "sltb",
       "path": "/api/v1/internal/cases/{caseId}/flows",
       "service_workflow_id": "sltb_officer_review",
       "reply_command": "resubmit"
     },
     "extensions": [ { "id": "authz", "phase": "PRE_RESUME", "properties": {
       "QUEUED_EXTERNALLY": { "approve": ["sltb"], "needs_more_info": ["sltb"], "reject": ["sltb"] } } } ]
   }
   ```

   It posts `{workflowId, flowId, input, callbackToken, attributes}` to the `services` entry `sltb` at that path, with the case id filled in. `flowId` is `<TNSW task id>-<service_workflow_id>`; `input` is the step's `submission` input, or all its inputs; declared files go as file tokens that let the agency's client open them and nothing more; `attributes` are the case's ([`external_review.go`](https://github.com/OpenNSW/core/blob/1e14fc12794ffd2f3bf262a2f4572eee035f49ff/platform/tasktypes/external_review.go)).

2. **Agency flow.** The agency starts the workflow only if its `flows.clients` lists it for the caller ([`configs/agency/sltb/config.yaml`](../../configs/agency/sltb/config.yaml)), on its own current manifest, seeded with `notification` (the input), `taskId` (the flow id; treat it as opaque), `taskCode` (the workflow), `consignmentId` (the case) and `callbackToken` ([`agency.go`](../../internal/bootstrap/agency.go)). Its `workflow.json` has exactly one `TASK` node, whose task template runs `review_workflow.json`: the officer's form, then a gateway on the outcome.

3. **Decision.** An `AUTH_API_CALL` step with `"service_id": "tnsw"` and `"path": "/api/v1/callbacks/{callbackToken}"` sends `{"command": <outcome>, "payload": <review form>}`, mapped as `"reviewform.review_outcome": "payload.command"` and `"reviewform": "payload.payload"` ([`review_workflow.json`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/sltb/sltb_officer_review/review_workflow.json)). TNSW's `authz` rule must allow that command for the agency's client; the step completes and the TNSW gateway routes on it.

4. **More information.** For `needs_more_info`, the agency's `EXTERNAL_REVIEW` step (`"service_id": "tnsw"`, `"reply_command": "needs_more_info"`) replies on TNSW's token and parks with a token of its own, which TNSW keeps (`"callbackToken?": "agency_token"`). After the trader resubmits, TNSW's step, given that token as `replyToken`, replies with its `reply_command` instead of starting a second flow. A reply to a step that has stopped waiting gets a 409 and parks the replying step.

When both halves change, keep the outcome literals identical in the officer form's enum, both gateways' conditions and the TNSW `authz` rule. A field the officer needs that the trader's form lacks goes, `readOnly`, into the agency-side form only, fed through the TNSW `EXTERNAL_REVIEW` node's `input_mapping` (`"reference_number": "submission.reference_number"`). Agency set-up is in [Onboarding](onboarding.md); what each process does is in [Flows](flows.md).

## Designing flows in Workflow Studio

[Workflow Studio](https://github.com/OpenNSW/workflow-studio/blob/a8edb95d38ead5dddd7de702cdb8c3b340085225/README.md) (`OpenNSW/workflow-studio`) is a visual editor for these artifacts. It opens a clone of this repository, shows each workflow as a graph, and edits workflows, task templates and render configs on a canvas. It saves them as the same JSON files TNSW loads. The studio has no releases, so run it from a clone at a known commit, on Node.js 24.15 or newer with pnpm 12:

```bash
git clone https://github.com/OpenNSW/workflow-studio.git && cd workflow-studio
pnpm install
STUDIO_WORKSPACE=/path/to/one-trade-artifacts pnpm dev
```

`pnpm dev` prints a local link with the `STUDIO_WORKSPACE` path filled in, which must be absolute; open the link and press **Open workspace**. The page reads and writes files through the studio's own file API. That API answers only the same machine, and stays off when the server is started with `--host` or over HTTPS.

- **Everything opens read-only.** Press **Edit** to change anything.
- **Large workflows open as an overview** of collapsed blocks: parts of the graph with one way in and one way out. Expand every block before moving or adding nodes.
- **Focus mode** fades everything more than two steps from the selected node: press **F**, and **Escape** to leave it. **?** lists the keyboard shortcuts.
- **TNSW's own task types are not checked yet.** The studio checks a step's `plugin_properties` against a descriptor of its task type. It has descriptors for core's task types, but none for TNSW's ([TNSW task types](#tnsw-task-types-sri-lankan-integrations)), so it shows their properties as raw JSON. A descriptor at `plugins/<TASK_TYPE>.json` in this repository makes it check them ([`docs/plugins.md`](https://github.com/OpenNSW/workflow-studio/blob/a8edb95d38ead5dddd7de702cdb8c3b340085225/docs/plugins.md)); the repository holds none yet.

### Using it on one-trade-artifacts

1. **Clone this repository beside nsw-srilanka**, as `../one-trade-artifacts`, where the local stack reads it ([Testing in the local stack](#testing-in-the-local-stack)), and branch from `main`.
2. **Open the clone, or one bundle in it.** The workspace is the clone's root, and the studio lists each [bundle](#manifests-and-bundles): `tnsw` and the five agency bundles. A path into a bundle, such as `/path/to/one-trade-artifacts/tnsw`, opens with that bundle shown. A clone inside a hidden directory is refused.
3. **Find the flow.** A bundle lists its top-level workflows first, grouped by folder. The TNSW half of a process is in `tnsw`: its domain's top-level workflow, then one workflow per task. The agency half is in the agency's bundle: an `EXTERNAL_REVIEW` step's `service_workflow_id` opens the workflow it starts, in the bundle its `service_id` names. Every id is a link: a `task_template_id`, `workflow_id`, `render_config_id` or form id opens the artifact it names.
4. **Change or add.** On a top-level workflow, a `TASK` node without a template offers a new task: `task_template.json`, `workflow.json` and `render.json`, by default in a folder beside the workflow. On a task's workflow it offers a new step template, started with the values its task type's descriptor gives. The studio adds a manifest row for every file it creates, and refuses a second artifact with the same id and kind.
5. **Save.** The studio checks each file it writes against the rules TNSW applies when it loads and runs a flow, and saves nothing while one has an error. Fields it does not show are kept as they are.
6. **Fill in what the studio leaves to you.** A new task template starts with an empty `read.roles`, which `check_agency_authz.py` refuses: add the roles under **Who can read it**. A step's `authz` and `payload_schema` are raw JSON under **Other members**, and the studio checks neither. Static data is added by hand, as a new file at the next version with its row.
7. **Check and test.** Review `git diff`, run the [checks](#validation-in-ci-and-before-a-pull-request), and try the change in the local stack on the `local` loader. An edit to a listed file is read on the next request, a new file needs the server restarted to read its manifest row ([Caching and edits](#caching-and-edits)), and a changed workflow shows in a new consignment. **Preview form** draws a form with the studio's own copy of the form renderers, `@opennsw/jsonforms-renderers` 0.20.0, older than the trader portal's 0.22.0, so check a changed form in the portal too.
8. **Commit and open a pull request** with the JSON files, `manifest.json` and the `.layout` files. A `.layout` file, `<dir>/.layout/<name>.layout` beside each workflow, holds node positions, so everyone sees the same layout. No check reads one, and a release copies only the files a manifest lists, so none reaches a server. Release and deploy as for any change ([Changing a flow safely](#changing-a-flow-safely)).

```mermaid
flowchart LR
  accTitle: Designing a flow in Workflow Studio
  accDescr: Workflow Studio edits a clone of one-trade-artifacts beside nsw-srilanka and saves the JSON files, the manifest rows for new files, and layout files there. The change then goes through the checks, the local stack, a pull request and the release workflows, like a change made by hand.
  clone["Clone beside<br/>nsw-srilanka"]
  studio["Workflow<br/>Studio:<br/>edit, save"]
  files["JSON,<br/>manifest,<br/>.layout"]
  checks["Checks and<br/>local stack"]
  pr["Pull request,<br/>release and<br/>deploy"]
  clone --> studio --> files --> checks --> pr
```

_The studio only writes files in a clone, with the manifest rows for the files it creates. Review, checks, the pull request and the release work as they do for a change made by hand._

## Validation in CI and before a pull request

The repository has no build; its checks are Python scripts and JSON Schema runs. TNSW checks only manifests and the workflows its `flows` section lists at startup, so a broken reference elsewhere shows as a parked node at run time.

| Workflow                          | Runs                                                                                                 | Fails on                                                                                                                                                                                                                                                                                                                                                                                                |
| --------------------------------- | ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `validate-agency-authz.yml`       | `check_agency_authz.py`, every pull request                                                          | A waiting step without `authz`, or with rules that differ from what it needs (its waiting state, its render's commands and draft command, the commands the other side sends, `system` for payment and webhook steps, and on a payment step nothing else); a task template without `read.roles` or a rule role missing from it; a non-boolean `claimable`. Its `NAMES` mirror each deployment's catalog. |
| `validate-payload-schema.yml`     | `check_payload_schema.py`                                                                            | A step a person completes without `payload_schema` (outside its `EXEMPT` list); a `form` the render does not show with a button in the waiting state; the extension on a step no person completes.                                                                                                                                                                                                      |
| `validate-render-configs.yml`     | `check-jsonschema` with `render.schema.json` on every `*render.json`; `scripts/check_file_fields.py` | A malformed or repeated `files` path; a file field reaching a task's data undeclared or in the wrong shape; a file link without `files:`; an `x-file` without `accept` as extensions, or a list without `maxFiles` above 1.                                                                                                                                                                             |
| `validate-staticdata.yml`         | `check-jsonschema` with `staticdata.schema.json` on every `*.data.json`; `check_static_data_rows.py` | A row without `const` and `title`; a key named `id` or `name`, or not letters, digits and underscores; a value that is not a string, number or boolean; a row whose keys differ from its file's first row.                                                                                                                                                                                              |
| `validate-static-data-fields.yml` | `check_static_data_fields.py`, every pull request                                                    | An `x-search` id its bundle does not list; a `displayTemplate` key or `searchKeys` entry no row has; over 10 `searchKeys`. `{id}`, `{name}` and `params.version` only warn.                                                                                                                                                                                                                             |
| `validate-html-templates.yml`     | `check_html_templates.py`; `check_static_data_refs.py`, every pull request                           | A script, frame, form, `svg`, event handler, outside URL, or `{{ }}` inside a tag or `<style>`; a `staticdata` id that is not a quoted string its bundle lists.                                                                                                                                                                                                                                         |
| `validate-tea-customs-steps.yml`  | `check_tea_customs_steps.py`                                                                         | The tea flow (`tnsw/sltb/sltb_workflow.json`) not running `customs-workflow`'s Customs steps node for node.                                                                                                                                                                                                                                                                                             |
| `test-release-builder.yml`        | The release scripts' unittest suites (S3 against moto)                                               | A regression in `build_release.py` or `deploy_release.py`.                                                                                                                                                                                                                                                                                                                                              |

Run the same checks from the root of a checkout before opening a pull request:

```bash
python3 .github/scripts/check_agency_authz.py
python3 .github/scripts/check_payload_schema.py
python3 .github/scripts/check_static_data_fields.py
python3 .github/scripts/check_static_data_rows.py
python3 .github/scripts/check_static_data_refs.py
python3 .github/scripts/check_html_templates.py
python3 .github/scripts/check_tea_customs_steps.py
python3 scripts/check_file_fields.py
pip install check-jsonschema
find . -name '*render.json' -not -path './.git/*' -print0 | xargs -0 check-jsonschema --schemafile schemas/render.schema.json
find . -name '*.data.json' -print0 | xargs -0 check-jsonschema --schemafile schemas/staticdata.schema.json
# not in CI: manifest paths, unlisted files, EXTERNAL_REVIEW targets, node types, edges, drafts
python3 .claude/skills/nsw-trade-flows/scripts/validate_artifacts.py --root .
```

nsw-srilanka's replay suite ([`test/e2e/replay/README.md`](../../test/e2e/replay/README.md)) runs the whole server in process against artifacts `main`, read from GitHub's raw-content host, with a mock agency and a mock GovPay. Run `make deps`, then `make test-e2e`; no CI workflow runs it. When an artifact changes a form or step that `test/e2e/replay/flows/` uses, update those flows. To run it against a checkout, set `artifactLoader.type: local` and `local.root` in `configs/config.example.yaml` locally, without committing.

## Releasing and deploying artifacts

Merging to `main` publishes nothing. Two manual `workflow_dispatch` runs make a change live: `release.yml` builds an immutable release, `deploy-release.yml` copies it into a store, and each server picks it up on restart.

```mermaid
flowchart TD
  accTitle: Releasing and deploying artifacts
  accDescr: release.yml builds main on the previous release into a GitHub release; deploy-release.yml copies its snapshot into the S3 store; a restarted server starts new flows on the highest manifest.
  repo["one-trade-artifacts<br/>main, manifest.json"]
  rel["release.yml<br/>build_release.py"]
  gh["GitHub release vX.Y.Z<br/>snapshot.tar.gz, release.json"]
  dep["deploy-release.yml<br/>deploy_release.py"]
  s3["S3 artifact store<br/>&lt;prefix&gt;/&lt;bundle&gt;/manifest_vN.json"]
  srv["TNSW or agency server<br/>s3 loader, read at restart"]
  nf["New flows<br/>start on the highest version"]
  repo -->|run| rel
  rel -->|publish| gh
  gh -->|tag| dep
  gh -.->|baseline of the next release| rel
  dep -->|"environment's bucket"| s3
  s3 -->|restart| srv
  srv --> nf
```

_From a merged change to running flows. Both workflows are manual runs; the deploy adds only what the store lacks, so flows started earlier keep reading their own manifest version._

### Release: `.github/workflows/release.yml`

- **Inputs:** `bump` (`patch`, `minor` or `major`; default `minor`) and `nsw_srilanka`, the oldest nsw-srilanka release the artifacts work with, as `vX.Y.Z`. Empty takes the latest nsw-srilanka release; a tag that is not a published release fails the run. Pick the branch under "Use workflow from", usually `main`.
- **Tags:** the next tag bumps the newest `vX.Y.Z` release; the series starts at `v1.0.0`, and the older `tnsw-vX.Y.Z` tags are never a baseline. An existing tag stops the run, and one release runs at a time.
- **Build:** it downloads the baseline's `release.json` and `snapshot.tar.gz` and runs `build_release.py`. A bundle in its `BUNDLES` (`cda`, `efc`, `fcau`, `npqs`, `sltb`, `tnsw`; add a new bundle there) gets its next version only if a row changed or went away. Files are stored as `<name>.<16 hex of SHA-256>.<ext>`, and `manifest_vN.json` records `version`, `commit` and `released_at`.
- **Refusals:** a duplicate id, kind and version; a listed file missing, outside the bundle or not valid JSON; a versioned row whose content differs from what an earlier release published; uncommitted changes in a bundle; a missing or incomplete baseline snapshot; a write over different content; a baseline bundle the build lacks.
- **Publish:** nothing when no bundle changed. Otherwise a GitHub release with `<bundle>.tar.gz` per changed bundle, `snapshot.tar.gz` (every `manifest_vN.json` ever released and every file they list, under `<bundle>/`) and `release.json`. The notes open with "Works with nsw-srilanka vX.Y.Z and later", list each bundle's changed and removed rows, and end with GitHub's generated notes.

`release.json` holds `format`, `commit`, `released_at`, `nsw_srilanka`, `changed` and `snapshot`, and per bundle its `version`, `previous`, `released`, `archive`, `changed` and `removed` rows, latest `manifest`, and every `versioned` row ever published, which the next build compares against.

### Deploy: `.github/workflows/deploy-release.yml`

Inputs are `environment` (a GitHub environment, required), `tag` (empty for the newest), `bundles` (space-separated; empty for all) and `dry_run` (default on). For each bundle it runs [`deploy_release.py`](https://github.com/OpenNSW/one-trade-artifacts/blob/529291f09a4cc58d181f401c326452f80c4b1c90/scripts/deploy_release.py) against `s3://<S3_BUCKET>/[<S3_PREFIX>/]<bundle>` and adds a row to the run summary (Bundle, Destination, Release, Store before, Writes, Uploaded, Deployed). The script:

1. checks the release: manifests from `manifest_v1.json` with no gap, every listed file present and matching its hash, nothing else;
2. reads the store's manifests as the server does, and refuses a store whose manifest differs byte for byte from the release's of that version (clear it or use another prefix);
3. uploads the files the missing manifests list that the store lacks;
4. writes the missing manifests last, oldest first, each only if absent (`IfNoneMatch: *`).

Nothing is overwritten or deleted, so a flow pinned to an older version keeps its files, and deploying a release the store holds, or an older one, writes nothing. Run it with `dry_run` on, read the summary, then run it again with `dry_run` off.

| Setting                                             | Kind                  | Purpose                                                                                                              |
| --------------------------------------------------- | --------------------- | -------------------------------------------------------------------------------------------------------------------- |
| `GITHUB_TOKEN`                                      | built in              | `release.yml` publishes with `contents: write` and reads OpenNSW/nsw-srilanka's releases.                            |
| `S3_BUCKET` (required)                              | environment variable  | The store's bucket.                                                                                                  |
| `S3_ENDPOINT_URL`, `S3_REGION`, `S3_PREFIX`         | environment variables | Endpoint of an S3-compatible store (empty for AWS S3), region (`auto` by default with an endpoint), optional prefix. |
| `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` (secret) | environment secrets   | Read and write access to the bucket; the servers' loaders only read.                                                 |

The destination comes only from the chosen environment, never from an input, so create one GitHub environment per store. `release.yml` and `build_release.py` name `OpenNSW/nsw-srilanka`; change both if that repository moves.

### Making a release live

1. Point each server's `artifactLoader` at its bundle: `type: s3`, `prefix: [<S3_PREFIX>/]<bundle>` ([Configuration](configuration.md)). A server that runs on a `local` or `github` loader switches once, by the next procedure.
2. Deploy the release.
3. Restart each agency instance whose bundle changed, then TNSW. New flows start on the highest manifest; running flows finish on theirs. To deploy a manifest before using it, pin `artifacts.manifestVersion` first.

### Switching a running deployment to a release store

The Helm example runs TNSW on the `github` loader, where every flow records manifest version 1. After the switch, those flows resolve through the store's `manifest_v1.json`, the first artifacts release, whatever files they started with ([`core/artifact/set.go`](https://github.com/OpenNSW/core/blob/1797681d049862999a3351d6d1653adf7a057c2d/artifact/set.go)). A template that changed since then gives the flow different content mid-flow, and one that the first release lacks parks the node at once.

1. Deploy the release to the store for every bundle the deployment runs, with `dry_run` on and then off. The servers do not read the store yet.

2. In TNSW's database and in each agency instance's, count the open flows on version 1:

   ```sql
   SELECT count(*) FROM case_flows WHERE status <> 'COMPLETED' AND manifest_version = 1;
   ```

   New consignments keep starting on version 1 until the switch, so run the count again just before it, in a quiet period.

3. For flows that stay open, either let them finish first, or confirm that the store's `manifest_v1.json` holds the same content for the templates they have yet to use: each row's `source` names the file it was copied from. Expect any other open flow to park, for an admin to handle (see [Deploy and operate](deploy-operate.md)).

4. Change each server's `artifactLoader` to `type: s3` with its bundle's prefix and restart it, agency instances first, then TNSW.

5. Check the startup log line `artifact manifests loaded`: `latest` and `current` name the highest version in the store.

## Changing a flow safely

1. Read both halves of the flow: the `tnsw/<domain>/` top-level workflow and step folders, and for an agency step its `<agency>/` task folder. The nsw-trade-flows skill describes the trace.
2. Branch from `main` and edit the JSON in place, or in [Workflow Studio](#designing-flows-in-workflow-studio). Keep ids, folders and file names free of versions, add a manifest row for every new file, and list each id, kind and version once.
3. For static data, add a file at the next version with its row; never edit a released file.
4. Check that every feature you use is in the TNSW release you will name (rules below); if not, release nsw-srilanka first.
5. Run the checks in [Validation](#validation-in-ci-and-before-a-pull-request) and fix what they report.
6. Test in the local stack (below): start a fresh consignment and work the changed steps as trader, CHA and officer.
7. Open a pull request for the CODEOWNERS to review; CI runs the checks. Merging publishes nothing.
8. If a replay flow uses the changed form or step, update it in nsw-srilanka.
9. Run `release.yml` with the bump and the oldest nsw-srilanka release the artifacts need.
10. Run `deploy-release.yml` with `dry_run` on, check the summary, then with it off.
11. If an agency gained a workflow that TNSW starts, add it to that agency's `flows.clients` after the deploy: an agency refuses to start with a listed workflow its manifest lacks.
12. Restart the changed agency instances, then TNSW.
13. To roll back, pin `artifacts.manifestVersion` to the last good version and restart, then fix forward with a new release.

### Compatibility rules

- **Use only what the named TNSW release reads.** A handle's `pre_confirm` needs a release after v1.3.1; an older one drops it. A `PRE_RESUME` extension the server lacks refuses every submission on its step. A `displayTemplate` key beyond `const`, `title` and `parents` shows as the literal `{key}` after a search on a server that returns only those.
- **Running flows keep their definitions, not their partners.** An agency starts a dispatched flow on its own current manifest, whatever version the TNSW task runs on. Keep an agency workflow, its `flows.clients` entry, the inputs it reads and the commands it sends back for as long as a TNSW flow can dispatch to it; add a new workflow id rather than change an old contract. A dispatch to a workflow the agency does not list gets a 404, and the TNSW step parks.
- **Commands are checked on the TNSW side's version.** A command an agency starts sending is refused with a 403 by TNSW steps whose manifest does not name it, and the agency's decision step parks.
- **Listed workflows must stay.** TNSW and agency instances refuse to start when a workflow their `flows` section lists is missing from the current manifest.
- **Released static data is fixed.** The build refuses changed content under a released id and version.
- **Renamed outcomes change everywhere.** Rename an outcome in the form's enum and in every condition and `authz` rule on both sides at once.

### Ids TNSW code names

| Artifact id                                                                                                         | Kind               | Named in                                                                                                                                                                                                                                                                  | Why                                                                                                                               |
| ------------------------------------------------------------------------------------------------------------------- | ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `trade-export`                                                                                                      | workflow           | [`consignment/router.go`](../../internal/consignment/router.go)                                                                                                                                                                                                           | Started for every new consignment.                                                                                                |
| `customs-cusdec-amended`, `customs-cusdec-cancelled`, `customs-cdn-amended`                                         | workflow           | [`cusdec/amendment.go`](../../external-integration/customs/asycuda/cusdec/amendment.go), [`cusdec/cancellation.go`](../../external-integration/customs/asycuda/cusdec/cancellation.go), [`cdn/amendment.go`](../../external-integration/customs/asycuda/cdn/amendment.go) | Started by Customs webhooks.                                                                                                      |
| `customs-cusdec--external-review`, `customs-wait-payment`, `customs-wait-warranting`, `customs-wait-export-release` | `subtask_template` | [`cusdec/service.go`](../../external-integration/customs/asycuda/cusdec/service.go)                                                                                                                                                                                       | Customs webhooks find the parked step by its template id and complete it.                                                         |
| `customs-cdn--integration-wait`, `customs-wait-cdn-ack`                                                             | `subtask_template` | [`cdn/resume.go`](../../external-integration/customs/asycuda/cdn/resume.go)                                                                                                                                                                                               | The same, for dispatch notes.                                                                                                     |
| `slpa-approval--wait`, `slpa-invoice--wait`                                                                         | `subtask_template` | [`service_order.go`](../../external-integration/slpa/webhook/service_order.go), [`invoice.go`](../../external-integration/slpa/webhook/invoice.go)                                                                                                                        | SLPA webhooks find the step waiting in `QUEUED_EXTERNALLY` by its template id and `so.slug` or `so.service_order_no` in its data. |

### Testing in the local stack

- `make dev` in nsw-srilanka starts TNSW and the five agency instances. The agencies read `../one-trade-artifacts/<agency>` through the `local` loader (`<AGENCY>_ARTIFACT_LOCAL_ROOT` in `.env` overrides it, as `SLTB_ARTIFACT_LOCAL_ROOT` does). TNSW reads GitHub `main`; for local edits set `ARTIFACT_LOCAL_ROOT` in `.env` (default `../one-trade-artifacts/tnsw`) and, in `configs/config.docker.yaml`, `artifactLoader` to `type: local` with `local.root: /app/artifacts`. A native run (`make deps`, `go run ./cmd/server`) points `local.root` in `configs/config.yaml` at the checkout's `tnsw` folder.
- Edits follow the `manifest.json` rules above ([`WORKFLOW_GUIDE.md`](../../docs/WORKFLOW_GUIDE.md), section 6). Start a fresh consignment to see a changed workflow.
- To try versioned manifests and the file cache, deploy a trial release to a directory and point the `local` loader at `<store>/tnsw`:

```bash
python3 scripts/build_release.py --out <empty-dir> --allow-dirty
python3 scripts/deploy_release.py <empty-dir>/snapshot.tar.gz tnsw --dest <store>/tnsw --yes
```
