import { http, HttpError } from '@/services/http'
import { API_BASE_URL } from '@/constants'
import type {
  AdminConsignmentDetail,
  AdminResolutionRequest,
  AdminWorkflowKind,
  DashboardAttentionPage,
  DashboardSummary,
  EngineStatus,
} from './types'

// Ids are interpolated into URL paths through encodeURIComponent throughout this file. Workflow ids
// are often "<name>:<uuid>" composites and node ids are workflow-definition ids, so both come from
// data, not something this app controls: a "/", "?" or "#" in it would otherwise change the path,
// query or fragment before the server saw the id. The server decodes them (r.PathValue), so an
// encoded ":" (%3A) reaches the handler as the same id as before.

// Every admin lookup here treats a 404 as "not found" (null) rather than an error to throw —
// the id was well-formed but nothing (yet, or any more) exists for it, not a broken request.
async function fetchOrNull<T>(url: string, signal?: AbortSignal): Promise<T | null> {
  try {
    const { data } = await http.request<T>({ url, attachToken: true, signal })
    return data
  } catch (error) {
    if (error instanceof HttpError && error.status === 404) {
      return null
    }
    throw error
  }
}

// One workflow's engine state: a consignment's flow (AdminConsignmentDetail.flows) or a child
// workflow of one (EngineNode.child_workflow_ids).
export function getWorkflowEngineStatus(workflowId: string, signal?: AbortSignal): Promise<EngineStatus | null> {
  return fetchOrNull(`${API_BASE_URL}/api/v1/admin/workflows/${encodeURIComponent(workflowId)}/engine-status`, signal)
}

// A TASK node's independent per-task ("micro") workflow (see EngineNode.task_workflow_id) — a
// separate ID space/manager from getWorkflowEngineStatus's flow/child-workflow IDs.
export function getTaskWorkflowEngineStatus(
  taskWorkflowId: string,
  signal?: AbortSignal,
): Promise<EngineStatus | null> {
  return fetchOrNull(`${API_BASE_URL}/api/v1/admin/task/${encodeURIComponent(taskWorkflowId)}/engine-status`, signal)
}

// Resolves a node AWAITING_ADMIN, addressed by its parking: stepId is the node's step_id from the
// engine status, so a resolve made after the node re-parked is rejected (409). workflowId is the
// workflow instance containing the node, and
// workflowKind says which route family it belongs to: 'workflow' for a flow or a child branch
// (child_workflow_ids), 'task' for a task workflow (task_workflow_id), which is a separate ID space
// with its own route, like the two engine-status functions above. Required rather than defaulted, so
// a caller can't silently address a task workflow through the workflows route. Requires
// consignment:adminwrite.
export async function resolveAdminIntervention(
  workflowId: string,
  stepId: string,
  request: AdminResolutionRequest,
  workflowKind: AdminWorkflowKind,
  signal?: AbortSignal,
): Promise<void> {
  const route = workflowKind === 'task' ? 'task' : 'workflows'
  await http.request({
    url: `${API_BASE_URL}/api/v1/admin/${route}/${encodeURIComponent(workflowId)}/steps/${encodeURIComponent(stepId)}/resolve`,
    method: 'POST',
    data: request,
    attachToken: true,
    signal,
  })
}

// Moves a RUNNING TASK node into AWAITING_ADMIN, so it can then be resolved like any parked node.
// stepId is the node's step_id. workflowKind picks the route family, as for resolveAdminIntervention:
// - 'workflow' (a flow or a child branch): the node's whole task is closed, so the trader or
//   officer cannot submit it.
// - 'task' (a task workflow): only that step parks, and the task stays open.
// Requires consignment:adminwrite.
export async function forceParkNode(
  workflowId: string,
  stepId: string,
  reason: string,
  workflowKind: AdminWorkflowKind,
  signal?: AbortSignal,
): Promise<void> {
  const route = workflowKind === 'task' ? 'task' : 'workflows'
  await http.request({
    url: `${API_BASE_URL}/api/v1/admin/${route}/${encodeURIComponent(workflowId)}/steps/${encodeURIComponent(stepId)}/force-park`,
    method: 'POST',
    data: { reason },
    attachToken: true,
    signal,
  })
}

// Ops/admin view of the full consignment detail plus its flows, no trader/CHA ownership check —
// not the trader/CHA-facing getConsignment() in features/consignment/service.ts, which 404s/403s
// for admins inspecting a consignment outside their own company.
export function getConsignmentForAdmin(
  consignmentId: string,
  signal?: AbortSignal,
): Promise<AdminConsignmentDetail | null> {
  return fetchOrNull(`${API_BASE_URL}/api/v1/admin/consignments/${encodeURIComponent(consignmentId)}`, signal)
}

// Ops/admin view of any case plus its flows, no ownership check. Typed as AdminConsignmentDetail
// so useAdminConsignment can take it as its fetcher in agency mode — see case/service.ts's
// getCase for the same convention. The backend returns the same field names but none of the
// trade-only ones (flow, traderId, traderCompanyId, chaId, chaCompanyId, startableFlows), which
// the debugger hides in agency mode.
export function getCaseForAdmin(caseId: string, signal?: AbortSignal): Promise<AdminConsignmentDetail | null> {
  return fetchOrNull(`${API_BASE_URL}/api/v1/admin/cases/${encodeURIComponent(caseId)}`, signal)
}

// The admin dashboard's KPI tiles. since is the start of "today" in the admin's time zone (RFC
// 3339), so the server needs no time zone of its own.
export async function getDashboardSummary(since: string, signal?: AbortSignal): Promise<DashboardSummary> {
  const { data } = await http.request<DashboardSummary>({
    url: `${API_BASE_URL}/api/v1/admin/dashboard/summary`,
    params: { since },
    attachToken: true,
    signal,
  })
  return data
}

// A page of the admin dashboard's needs-attention list.
export async function getDashboardAttention(
  { offset, limit }: { offset: number; limit: number },
  signal?: AbortSignal,
): Promise<DashboardAttentionPage> {
  const { data } = await http.request<DashboardAttentionPage>({
    url: `${API_BASE_URL}/api/v1/admin/dashboard/attention`,
    params: { offset, limit },
    attachToken: true,
    signal,
  })
  return data
}
