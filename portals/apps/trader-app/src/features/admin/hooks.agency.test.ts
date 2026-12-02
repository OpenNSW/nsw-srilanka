import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useAdminConsignment, useAdminConsignmentLookup } from '@/features/admin/hooks'
import { getCaseForAdmin, getConsignmentForAdmin } from '@/features/admin/service'
import type { AdminConsignmentDetail } from '@/features/admin/types'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

// An agency deployment shows cases. isAgencyMode is read once as the hooks module loads, so this
// case gets a file of its own.
vi.mock('@/features/case/mode', () => ({ isAgencyMode: true }))
vi.mock('@/features/admin/service', () => ({
  getConsignmentForAdmin: vi.fn(),
  getCaseForAdmin: vi.fn(),
  getWorkflowEngineStatus: vi.fn(),
  getTaskWorkflowEngineStatus: vi.fn(),
  forceParkNode: vi.fn(),
  resolveAdminIntervention: vi.fn(),
}))

describe('useAdminConsignment in an agency', () => {
  it('loads the case through the admin cases endpoint', async () => {
    vi.mocked(getCaseForAdmin).mockResolvedValue({ id: 'case-1', flows: [] } as unknown as AdminConsignmentDetail)

    const { result } = renderHook(() => useAdminConsignment('case-1'))

    await waitFor(() => expect(result.current.consignment?.id).toBe('case-1'))
    expect(getCaseForAdmin).toHaveBeenCalledWith('case-1', expect.any(AbortSignal))
    expect(getConsignmentForAdmin).not.toHaveBeenCalled()
  })

  it('looks a case up through the admin cases endpoint', async () => {
    vi.mocked(getCaseForAdmin).mockResolvedValue(null)

    const { result } = renderHook(() => useAdminConsignmentLookup(vi.fn()))
    act(() => result.current.search('case-2'))
    await waitFor(() => expect(result.current.status).toBe('notFound'))
    expect(getCaseForAdmin).toHaveBeenCalledWith('case-2', expect.any(AbortSignal))
    expect(getConsignmentForAdmin).not.toHaveBeenCalled()
  })
})
