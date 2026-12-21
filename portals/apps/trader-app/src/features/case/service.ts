import { http, HttpError } from '@portals/platform'
import { API_BASE_URL } from '@/constants'
import type { ConsignmentDetail } from '@/features/consignment/types'
import type { ListParams } from '@/features/case/list/types'
import type { CaseListResult } from './types'

// One page of the caller's cases. q matches a case's ID or name, ignoring case.
// q and state are sent only when set.
export async function getCases({ offset, limit, q, state }: ListParams, signal?: AbortSignal): Promise<CaseListResult> {
  const params: Record<string, string | number> = { offset, limit }
  if (q && q.trim() !== '') params.q = q.trim()
  if (state) params.state = state

  const { data } = await http.request<CaseListResult>({
    url: `${API_BASE_URL}/api/v1/cases`,
    params,
    attachToken: true,
    signal,
  })
  return data
}

// Typed as ConsignmentDetail so ConsignmentDetailScreen can take it as its fetcher. The
// backend returns the same field names but none of the trade-only ones (flow, trader,
// items, globalContext), which the screen tolerates being absent.
export async function getCase(id: string, signal?: AbortSignal): Promise<ConsignmentDetail | null> {
  try {
    const { data } = await http.request<ConsignmentDetail>({
      url: `${API_BASE_URL}/api/v1/cases/${id}`,
      attachToken: true,
      signal,
    })
    return data
  } catch (error) {
    if (error instanceof HttpError && error.status === 404) {
      return null
    }
    throw error
  }
}
