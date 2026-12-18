import type { PaginatedResponse } from '@/services/types/common'

// Every case is in progress until its workflow finishes.
export type CaseState = 'IN_PROGRESS' | 'FINISHED'

// One row of GET /api/v1/cases.
export interface CaseSummary {
  id: string
  name?: string
  state: CaseState
  createdAt: string
  updatedAt: string
}

export type CaseListResult = PaginatedResponse<CaseSummary>
