# TNSW technical reference

TNSW is Sri Lanka's trade National Single Window, built on the OpenNSW platform. These pages describe how it is built, configured, deployed and operated: its architecture, its own API and the external systems it exchanges data with, its data, every setting and secret, its dependencies, how ThunderID is managed, how the workflow artifacts in [OpenNSW/one-trade-artifacts](https://github.com/OpenNSW/one-trade-artifacts) run, the trade flows they implement, and the procedures for onboarding, releasing and operating it. Every statement was checked against the code, and each page links the files it describes. Where a page and the code disagree, the code is right: fix the page in the same pull request as the code it describes.

```mermaid
flowchart TB
  accTitle: TNSW system context
  accDescr: TNSW sits between traders, CHAs and NSW admins, five agency instances that run the same software in agency mode, and the external systems it exchanges data with, on shared infrastructure.
  traders["Traders"] -->|file consignments| portal
  chas["CHAs"] -->|act for traders| portal
  admins["NSW admins"] -->|"/admin: find, resolve"| portal
  subgraph tnsw["TNSW: nsw-srilanka in mode: tnsw"]
    portal["Trader portal<br/>React app served by nginx"] --> api["TNSW API<br/>Go server and Temporal workers"]
  end
  api <-->|"CusDec, CDN, events"| slce["SLC Edge,<br/>ASYCUDA World"]
  api <-->|"eCDN, orders,<br/>signed events"| slpa["SLPA CMS"]
  govpay["GovPay+"] -->|"presentment,<br/>payment updates"| api
  api -->|"SOAP over<br/>mutual TLS"| ippc["IPPC ePhyto hub"]
  api -->|"notifications,<br/>optional"| notify["Email and SMS"]
  api <-->|"review flows out,<br/>decisions back"| agencies["Agency instances in mode: agency<br/>CDA, EFC, FCAU, NPQS, SLTB"]
  officers["Agency officers"] -->|review cases| agencies
```

_TNSW and the five agency instances each have their own database and Temporal namespace on shared infrastructure: PostgreSQL, Temporal, ThunderID, object storage, an artifact store and an OTLP collector. A migration job runs before each rollout, and the `otc` CLI registers companies._

## Pages

| Page                                        | What it covers                                                                                                                                                                                                   |
| ------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [Architecture](architecture.md)             | Runtime components, `mode: tnsw` and `mode: agency`, a code map, how requests, workflows, tasks, files, payments, logs, audit and metrics work, and the design decisions behind them.                            |
| [TNSW API](api.md)                          | Every route with its scope and purpose, the OpenAPI specs, authentication, error and paging conventions, the machine-to-machine routes and the scope catalogue.                                                  |
| [Integrations](integrations.md)             | Each external system and the agency instances: protocol, authentication, messages, callbacks, retries and failure handling, and the test sandboxes.                                                              |
| [Data](data.md)                             | Every table and column, the migrations and their tooling, the other stores, and where each piece of reference data comes from.                                                                                   |
| [Configuration & secrets](configuration.md) | Every config key, environment variable and portal setting, the Helm values that feed them, the values that must agree across components, and an inventory of every secret.                                       |
| [Dependencies](dependencies.md)             | Every runtime service, image, Go module and npm package with its version and licence, the OpenNSW modules TNSW pins, how upgrades are done, and how to keep ThunderID and Temporal current.                      |
| [ThunderID](thunderid.md)                   | TNSW's identity model, and managing it without the Console: resources as YAML in Git, applied with the import API, with dry runs, drift checks, deletes and secret rotation.                                     |
| [Artifacts](artifacts.md)                   | The one-trade-artifacts repository: artifact kinds, the workflow, task and form model, plugins, validation, releases, deployment to the artifact store, changing a flow, and designing flows in Workflow Studio. |
| [Trade flows](flows.md)                     | The business flows step by step: trade, Customs, SLPA, CDA, FCAU, NPQS, SLTB and EFC.                                                                                                                            |
| [Onboarding](onboarding.md)                 | Procedures with checklists for trader and CHA companies, users, officers, admins, agency-mode agencies and the machine clients of external systems.                                                              |
| [Build & release](build-release.md)         | Toolchain, local development, tests, CI, versioning, releases and patch releases, changes to upstream OpenNSW modules, and the repository settings the workflows need.                                           |
| [Deploy & operate](deploy-operate.md)       | Topology, the Helm chart, install and upgrade order, migrations, health, logs, audit, metrics, traces, Temporal operations, backups, troubleshooting and known issues.                                           |
| [Glossary](glossary.md)                     | Trade, agency and platform terms, with every acronym expanded.                                                                                                                                                   |

## Where to start

| To                                                 | Read                                                                                                          |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| Understand how TNSW works                          | [Architecture](architecture.md), then [Trade flows](flows.md)                                                 |
| Set up an environment from nothing                 | [Deploy & operate](deploy-operate.md), [Configuration & secrets](configuration.md), [ThunderID](thunderid.md) |
| Onboard a company, an agency or an external system | [Onboarding](onboarding.md)                                                                                   |
| Change a workflow or a form and deploy it          | [Artifacts](artifacts.md), [Trade flows](flows.md)                                                            |
| Design a flow visually                             | [Artifacts](artifacts.md#designing-flows-in-workflow-studio)                                                  |
| Add or change a scope                              | [TNSW API](api.md), [ThunderID](thunderid.md)                                                                 |
| Release TNSW                                       | [Build & release](build-release.md)                                                                           |
| Keep ThunderID and Temporal current                | [Dependencies](dependencies.md#keeping-thunderid-and-temporal-current), [Deploy & operate](deploy-operate.md) |
| Recover a consignment whose step is stuck          | [Deploy & operate](deploy-operate.md), [Integrations](integrations.md)                                        |

The step-by-step [guides](../guides/README.md), the [workflow authoring guide](../WORKFLOW_GUIDE.md) and the [agency-mode notes](../agency.md) cover some of the same ground in more procedural detail.

## What the pages describe

The pages describe this repository at the commit they are in, one-trade-artifacts at `529291f0`, OpenNSW/core at the versions `go.mod` pins, the OpenNSW/ui-packages npm packages at the versions `portals/pnpm-lock.yaml` resolves, ThunderID 1.1.2, and Workflow Studio at `a8edb95`. Links into other repositories point at the commit or tag the text was checked against. Diagrams are Mermaid, which GitHub renders in place.
