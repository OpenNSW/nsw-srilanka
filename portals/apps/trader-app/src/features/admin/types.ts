import type { ConsignmentDetail } from '@/features/consignment/types'
import type { PaginatedResponse } from '@/services/types/common'

// Raw engine state as reported by the workflow manager (see
// OpenNSW/core workflow.NodeInfo / workflow.WorkflowInstance) — distinct from
// the trader-facing WorkflowNodeState in features/consignment/types.ts, which
// reflects task-store/business state instead.
export type EngineNodeStatus = 'NOT_STARTED' | 'RUNNING' | 'COMPLETED' | 'FAILED' | 'AWAITING_ADMIN'

// Why a node parked in AWAITING_ADMIN (workflow.ParkCategory on the backend) — lets the resolve
// screen say what went wrong without parsing last_error.
export type ParkCategory =
  | 'INPUT_MAPPING'
  | 'OUTPUT_MAPPING'
  | 'TASK_FAILURE'
  | 'GATEWAY_CONDITION'
  | 'SPLIT_DATA'
  | 'CHILD_FAILURE'
  | 'DEFINITION_ERROR'
  | 'ADMIN_FORCED'
  | 'UNKNOWN'

export interface EngineNode {
  id: string
  // The node's latest run. A retry or loop revisit gives it a new one; a parked node is resolved
  // by it, so a resolve made against an earlier parking is rejected (409).
  step_id?: string
  type: string
  // Only present when type is 'GATEWAY' — which kind (EXCLUSIVE_SPLIT, PARALLEL_SPLIT,
  // EXCLUSIVE_JOIN, PARALLEL_JOIN, BATCH_SPLIT, BATCH_JOIN).
  gateway_type?: string
  task_template_id?: string
  status: EngineNodeStatus
  last_error?: string
  // Set together with last_error, only while the node is AWAITING_ADMIN.
  park_category?: ParkCategory
  // The node's mappings, present only while it is parked. input_mapping is keyed by the workflow
  // variable it reads (a trailing "?" or "?!" marks it optional) with the task input it fills as
  // the value; output_mapping is keyed by the task result field with the workflow variable it
  // writes as the value. There a trailing "?" marks the field optional, and the variable keeps its
  // value when the field is absent; with "?!", the variable is removed instead. So a RETRY fixes
  // input_mapping keys, and a COMPLETE patch supplies output_mapping values.
  input_mapping?: Record<string, string>
  output_mapping?: Record<string, string>
  created_at: string
  updated_at: string
  // IDs of any child workflow executions this node spawned (SPLIT_TASK / BATCH_SPLIT). Each can
  // be looked up via the same engine-status endpoint to drill down, whether or not it has since
  // completed.
  child_workflow_ids?: string[]
  // Set only for a TASK node whose task has actually started — the workflow ID of the
  // independent per-task ("micro") workflow spawned to fulfill it. A separate ID space/manager
  // from child_workflow_ids above: fetch it via getTaskWorkflowEngineStatus, not
  // getWorkflowEngineStatus, to drill down (see EngineNodeDTO.TaskWorkflowID on the backend).
  task_workflow_id?: string
  // The most recent raw Activity result for a TASK node, if its Activity already ran — cleared
  // once the node fully completes. When present on a node AWAITING_ADMIN, the Activity has
  // already happened, so COMPLETE (supply its output in the patch) is usually preferable to RETRY
  // (re-runs it) — see ResolveAdminInterventionForm.
  cached_task_result?: Record<string, unknown>
}

export type EngineWorkflowStatus = 'RUNNING' | 'COMPLETED' | 'FAILED'

// This workflow instance's own graph connections (workflow.Edge on the backend) — source_id/
// target_id are the node IDs in EngineStatus.nodes[i].id. condition is
// the raw expr-lang expression evaluated against global_variables, verbatim.
export interface EngineEdge {
  id: string
  source_id: string
  target_id: string
  condition?: string
}

export interface EngineStatus {
  workflow_id: string
  status: EngineWorkflowStatus
  nodes: EngineNode[]
  audit_trail: string[]
  // Workflow-wide shared/dynamic business data (workflow.WorkflowInstance.WorkflowVariables on
  // the backend) — the same snapshot regardless of which node you're looking at.
  global_variables?: Record<string, unknown>
  edges?: EngineEdge[]
}

// Which family of admin routes addresses a workflow instance. 'workflow' covers a consignment's
// flows and their child-branch workflows; 'task' is a TASK node's own task workflow
// (EngineNode.task_workflow_id), a separate ID space on a separate workflow manager. The
// engine-status and resolve endpoints are split the same way.
export type AdminWorkflowKind = 'workflow' | 'task'

// How an admin resolves a node parked in AWAITING_ADMIN (see core/workflow.AdminResolutionAction
// on the backend). COMPLETE is rejected by the engine for GATEWAY nodes — a gateway's routing
// can't be completed without bypassing its own condition logic.
export type AdminResolutionAction = 'RETRY' | 'COMPLETE' | 'ABORT'

export interface AdminResolutionRequest {
  action: AdminResolutionAction
  // A patch, not the full set of global variables: dotted paths (e.g. "review.outcome") to the
  // values to write, applied before RETRY re-runs the node or COMPLETE marks it done. A map value
  // is merged into an existing map at that path; any other value replaces it. What it writes is
  // workflow-wide and persists, so it affects later nodes too. Only RETRY and COMPLETE use it.
  global_variables_patch?: Record<string, unknown>
  reason: string
}

// One top-level workflow (flow) of a consignment: the export flow, a flow a trader started, a
// notice. Its engine state is fetched by workflowId (getWorkflowEngineStatus).
export interface ConsignmentFlow {
  workflowId: string
  templateId: string
  // The workflow definition's name, else templateId.
  templateName: string
  status: 'STARTING' | 'STARTED' | 'COMPLETED'
  createdAt: string
  updatedAt: string
}

// The admin view of a consignment: its detail plus its flows, oldest first.
export interface AdminConsignmentDetail extends ConsignmentDetail {
  // The trader user who created the consignment.
  traderId: string
  flows: ConsignmentFlow[]
}

// Which deployment a DashboardSummary describes: TNSW counts consignments, an agency its own tasks.
export type DashboardMode = 'tnsw' | 'agency'

// What started since the start of the caller's day: consignments in TNSW, by flow; an agency's
// own tasks, with byFlow empty.
export interface DashboardCreatedToday {
  count: number
  byFlow: Partial<Record<'IMPORT' | 'EXPORT', number>>
}

// The work still open: consignments IN_PROGRESS in TNSW, an agency's own open tasks.
// finishedToday counts what closed since the start of the day. awaitingUser counts an agency's
// open tasks waiting on its officer; it is always 0 in TNSW.
export interface DashboardInProgress {
  count: number
  finishedToday: number
  awaitingUser: number
}

// GET /api/v1/admin/dashboard/summary: the dashboard's KPI tiles.
export interface DashboardSummary {
  mode: DashboardMode
  createdToday: DashboardCreatedToday
  inProgress: DashboardInProgress
}

// Why an item is on the needs-attention list: a task parked for an admin; a task whose workflow
// failed while on hold (an admin aborted it), so it can't be resumed; or (TNSW only) an
// in-progress consignment whose latest CusDec or cargo dispatch note ASYCUDA rejected.
export type AttentionReason = 'ON_HOLD' | 'TASK_FAILED' | 'ASYCUDA_REJECTED'

// One row of the dashboard's needs-attention list.
export interface AttentionItem {
  reason: AttentionReason
  caseId: string
  // Unique to the row among items of its reason: the task's id, or the rejected document's. A
  // case can have several rejected dispatch notes, one per CDN workflow, so key rows on this.
  itemId: string
  // The task on hold or failed; absent for an ASYCUDA rejection.
  taskId?: string
  // The task's title, or the ASYCUDA document that was rejected.
  taskName: string
  // The agency the task belongs to ("NPQS", "Customs"); absent in an agency, where every task is
  // its own.
  agency?: string
  // When the item started waiting (RFC 3339).
  since: string
}

// GET /api/v1/admin/dashboard/attention: a page of the list, newest first; total is
// the whole list's size.
export type DashboardAttentionPage = PaginatedResponse<AttentionItem>
