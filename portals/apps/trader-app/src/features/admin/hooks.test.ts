import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  useAdminConsignment,
  useAdminConsignmentLookup,
  useDashboardAttention,
  useDashboardSummary,
  useEngineStatus,
  useForcePark,
  useResolveAdminIntervention,
} from '@/features/admin/hooks'
import {
  forceParkNode,
  getCaseForAdmin,
  getConsignmentForAdmin,
  getDashboardAttention,
  getDashboardSummary,
  getTaskWorkflowEngineStatus,
  getWorkflowEngineStatus,
  resolveAdminIntervention,
} from '@/features/admin/service'
import type {
  AdminConsignmentDetail,
  DashboardAttentionPage,
  DashboardSummary,
  EngineStatus,
} from '@/features/admin/types'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

vi.mock('@/features/admin/service', () => ({
  getConsignmentForAdmin: vi.fn(),
  getCaseForAdmin: vi.fn(),
  getWorkflowEngineStatus: vi.fn(),
  getTaskWorkflowEngineStatus: vi.fn(),
  forceParkNode: vi.fn(),
  resolveAdminIntervention: vi.fn(),
  getDashboardSummary: vi.fn(),
  getDashboardAttention: vi.fn(),
}))

const mockGetConsignment = vi.mocked(getConsignmentForAdmin)
const mockGetCase = vi.mocked(getCaseForAdmin)
const mockGetWorkflowStatus = vi.mocked(getWorkflowEngineStatus)
const mockGetTaskStatus = vi.mocked(getTaskWorkflowEngineStatus)
const mockForcePark = vi.mocked(forceParkNode)
const mockResolve = vi.mocked(resolveAdminIntervention)

function makeConsignment(id: string): AdminConsignmentDetail {
  return {
    id,
    name: `Shipment ${id}`,
    flow: 'EXPORT',
    traderId: 't-1',
    state: 'IN_PROGRESS',
    items: [],
    globalContext: {} as AdminConsignmentDetail['globalContext'],
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    workflowNodes: [],
    flows: [],
  }
}

function makeStatus(workflowId: string): EngineStatus {
  return { workflow_id: workflowId, status: 'RUNNING', nodes: [], audit_trail: [] }
}

describe('useAdminConsignment', () => {
  afterEach(() => {
    vi.resetAllMocks()
  })

  it('loads the consignment through the admin endpoint', async () => {
    mockGetConsignment.mockResolvedValue(makeConsignment('c-1'))

    const { result } = renderHook(() => useAdminConsignment('c-1'))
    expect(result.current.loading).toBe(true)

    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.consignment?.id).toBe('c-1')
    expect(result.current.error).toBeNull()
    expect(mockGetConsignment).toHaveBeenCalledWith('c-1', expect.any(AbortSignal))
    expect(mockGetCase).not.toHaveBeenCalled()
  })

  it('reports notFound when the consignment does not exist', async () => {
    mockGetConsignment.mockResolvedValue(null)

    const { result } = renderHook(() => useAdminConsignment('missing'))

    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.error).toBe('notFound')
    expect(result.current.consignment).toBeNull()
  })

  it('reports loadFailed when the request fails, and loads again on refetch', async () => {
    mockGetConsignment.mockRejectedValueOnce(new Error('network down'))
    mockGetConsignment.mockResolvedValueOnce(makeConsignment('c-1'))

    const { result } = renderHook(() => useAdminConsignment('c-1'))
    await waitFor(() => expect(result.current.error).toBe('loadFailed'))

    act(() => result.current.refetch())

    await waitFor(() => expect(result.current.consignment?.id).toBe('c-1'))
    expect(result.current.error).toBeNull()
    expect(mockGetConsignment).toHaveBeenCalledTimes(2)
  })

  it("drops the previous consignment's data while the next one loads", async () => {
    mockGetConsignment.mockResolvedValueOnce(makeConsignment('c-1'))
    mockGetConsignment.mockReturnValueOnce(new Promise(() => undefined))

    const { result, rerender } = renderHook(({ id }) => useAdminConsignment(id), { initialProps: { id: 'c-1' } })
    await waitFor(() => expect(result.current.consignment?.id).toBe('c-1'))

    rerender({ id: 'c-2' })

    expect(result.current.loading).toBe(true)
    expect(result.current.consignment).toBeNull()
    expect(mockGetConsignment).toHaveBeenLastCalledWith('c-2', expect.any(AbortSignal))
  })

  it('loads nothing without a consignment ID', () => {
    renderHook(() => useAdminConsignment(undefined))
    expect(mockGetConsignment).not.toHaveBeenCalled()
  })
})

describe('useEngineStatus', () => {
  afterEach(() => {
    vi.resetAllMocks()
  })

  it('reads a flow or child branch through the workflows route', async () => {
    mockGetWorkflowStatus.mockResolvedValue(makeStatus('wf-1'))

    const { result } = renderHook(() => useEngineStatus('wf-1', 'workflow'))

    await waitFor(() => expect(result.current.status?.workflow_id).toBe('wf-1'))
    expect(result.current.loading).toBe(false)
    expect(result.current.error).toBeNull()
    expect(mockGetWorkflowStatus).toHaveBeenCalledWith('wf-1', expect.any(AbortSignal))
    expect(mockGetTaskStatus).not.toHaveBeenCalled()
  })

  it('reads a task workflow through the task route', async () => {
    mockGetTaskStatus.mockResolvedValue(makeStatus('tw-1'))

    const { result } = renderHook(() => useEngineStatus('tw-1', 'task'))

    await waitFor(() => expect(result.current.status?.workflow_id).toBe('tw-1'))
    expect(mockGetTaskStatus).toHaveBeenCalledWith('tw-1', expect.any(AbortSignal))
    expect(mockGetWorkflowStatus).not.toHaveBeenCalled()
  })

  it('tells a missing execution apart from a failed load', async () => {
    mockGetWorkflowStatus.mockResolvedValueOnce(null)
    const notFound = renderHook(() => useEngineStatus('wf-gone', 'workflow'))
    await waitFor(() => expect(notFound.result.current.error).toBe('notFound'))

    mockGetWorkflowStatus.mockRejectedValueOnce(new Error('500'))
    const failed = renderHook(() => useEngineStatus('wf-broken', 'workflow'))
    await waitFor(() => expect(failed.result.current.error).toBe('loadFailed'))
  })

  it('keeps the status on screen while a refresh is in flight', async () => {
    mockGetWorkflowStatus.mockResolvedValueOnce(makeStatus('wf-1'))
    mockGetWorkflowStatus.mockReturnValueOnce(new Promise(() => undefined))

    const { result } = renderHook(() => useEngineStatus('wf-1', 'workflow'))
    await waitFor(() => expect(result.current.status).not.toBeNull())

    act(() => result.current.refetch())

    expect(result.current.isFetching).toBe(true)
    expect(result.current.loading).toBe(false)
    expect(result.current.status?.workflow_id).toBe('wf-1')
  })

  it('loads nothing while disabled or without a workflow ID', () => {
    renderHook(() => useEngineStatus('wf-1', 'workflow', { enabled: false }))
    renderHook(() => useEngineStatus('', 'task'))

    expect(mockGetWorkflowStatus).not.toHaveBeenCalled()
    expect(mockGetTaskStatus).not.toHaveBeenCalled()
  })

  it('loads again from scratch when the attempt changes', async () => {
    mockGetWorkflowStatus.mockRejectedValueOnce(new Error('500'))
    mockGetWorkflowStatus.mockResolvedValueOnce(makeStatus('wf-1'))

    const { result, rerender } = renderHook(({ attempt }) => useEngineStatus('wf-1', 'workflow', { attempt }), {
      initialProps: { attempt: 1 },
    })
    await waitFor(() => expect(result.current.error).toBe('loadFailed'))

    rerender({ attempt: 2 })

    expect(result.current.loading).toBe(true)
    expect(result.current.error).toBeNull()
    await waitFor(() => expect(result.current.status?.workflow_id).toBe('wf-1'))
  })
})

describe('admin actions', () => {
  afterEach(() => {
    vi.resetAllMocks()
  })

  it('force-parks a node and reports a failure', async () => {
    mockForcePark.mockResolvedValueOnce(undefined)
    mockForcePark.mockRejectedValueOnce(new Error('node is not running'))

    const { result } = renderHook(() => useForcePark())

    await act(() => result.current.mutate('wf-1', 'step-1', 'stuck callback', 'task'))
    expect(mockForcePark).toHaveBeenCalledWith('wf-1', 'step-1', 'stuck callback', 'task')
    expect(result.current.error).toBeNull()

    await act(async () => {
      await expect(result.current.mutate('wf-1', 'step-1', 'again', 'task')).rejects.toThrow('node is not running')
    })
    expect(result.current.error?.message).toBe('node is not running')
  })

  it('resolves a node through the admin endpoint', async () => {
    mockResolve.mockResolvedValue(undefined)

    const { result } = renderHook(() => useResolveAdminIntervention())
    const request = { action: 'RETRY' as const, reason: 'fixed the mapping' }

    await act(() => result.current.mutate('wf-1', 'step-1', request, 'workflow'))
    expect(mockResolve).toHaveBeenCalledWith('wf-1', 'step-1', request, 'workflow')
    expect(result.current.isPending).toBe(false)
  })
})

describe('useAdminConsignmentLookup', () => {
  afterEach(() => {
    vi.clearAllMocks()
  })

  // A lookup the test settles itself, with the signal it was given.
  function deferredLookup() {
    let resolve!: (value: AdminConsignmentDetail | null) => void
    let reject!: (error: Error) => void
    mockGetConsignment.mockReturnValueOnce(
      new Promise((res, rej) => {
        resolve = res
        reject = rej
      }),
    )
    const signal = () => mockGetConsignment.mock.calls.at(-1)![1]!
    return { resolve, reject, signal }
  }

  it('looks the consignment up through the admin endpoint and reports it found', async () => {
    mockGetConsignment.mockResolvedValue(makeConsignment('c-1'))
    const onFound = vi.fn()
    const { result } = renderHook(() => useAdminConsignmentLookup(onFound))

    act(() => result.current.search('c-1'))
    await waitFor(() => expect(onFound).toHaveBeenCalledWith(makeConsignment('c-1')))
    expect(mockGetConsignment).toHaveBeenCalledWith('c-1', expect.any(AbortSignal))
    expect(mockGetCase).not.toHaveBeenCalled()
    expect(result.current.status).toBe('idle')
  })

  it('reports notFound when there is no such consignment', async () => {
    mockGetConsignment.mockResolvedValue(null)
    const onFound = vi.fn()
    const { result } = renderHook(() => useAdminConsignmentLookup(onFound))

    act(() => result.current.search('missing'))
    await waitFor(() => expect(result.current.status).toBe('notFound'))
    expect(onFound).not.toHaveBeenCalled()
    expect(result.current.isPending).toBe(false)
  })

  it('reports error when the lookup fails, and retry looks the same ID up again', async () => {
    mockGetConsignment.mockRejectedValueOnce(new Error('network down'))
    mockGetConsignment.mockResolvedValueOnce(makeConsignment('c-1'))
    const onFound = vi.fn()
    const { result } = renderHook(() => useAdminConsignmentLookup(onFound))

    act(() => result.current.search('c-1'))
    await waitFor(() => expect(result.current.status).toBe('error'))
    expect(result.current.isPending).toBe(false)

    act(() => result.current.retry())
    expect(result.current.status).toBe('idle')
    await waitFor(() => expect(onFound).toHaveBeenCalledWith(makeConsignment('c-1')))
    expect(mockGetConsignment).toHaveBeenCalledTimes(2)
    expect(mockGetConsignment).toHaveBeenLastCalledWith('c-1', expect.any(AbortSignal))
  })

  it('is pending while the lookup runs', async () => {
    const lookup = deferredLookup()
    const { result } = renderHook(() => useAdminConsignmentLookup(vi.fn()))
    expect(result.current.isPending).toBe(false)

    act(() => result.current.search('c-1'))
    expect(result.current.isPending).toBe(true)

    await act(async () => {
      lookup.resolve(null)
      await Promise.resolve()
    })
    expect(result.current.isPending).toBe(false)
  })

  it('clears a status back to idle', async () => {
    mockGetConsignment.mockResolvedValue(null)
    const { result } = renderHook(() => useAdminConsignmentLookup(vi.fn()))

    act(() => result.current.search('missing'))
    await waitFor(() => expect(result.current.status).toBe('notFound'))
    act(() => result.current.clear())
    expect(result.current.status).toBe('idle')
  })

  it('cancels the lookup on unmount and never reports it', async () => {
    const lookup = deferredLookup()
    const onFound = vi.fn()
    const { result, unmount } = renderHook(() => useAdminConsignmentLookup(onFound))

    act(() => result.current.search('c-1'))
    unmount()
    expect(lookup.signal().aborted).toBe(true)

    await act(async () => {
      lookup.resolve(makeConsignment('c-1'))
      await Promise.resolve()
    })
    expect(onFound).not.toHaveBeenCalled()
  })

  it('cancels an earlier search when a new one starts, and reports only the new one', async () => {
    const first = deferredLookup()
    const onFound = vi.fn()
    const { result } = renderHook(() => useAdminConsignmentLookup(onFound))
    act(() => result.current.search('c-1'))
    const firstSignal = first.signal()

    const second = deferredLookup()
    act(() => result.current.search('c-2'))
    expect(firstSignal.aborted).toBe(true)

    await act(async () => {
      first.reject(new Error('aborted'))
      await Promise.resolve()
    })
    expect(result.current.status).toBe('idle')
    expect(result.current.isPending).toBe(true)

    await act(async () => {
      second.resolve(makeConsignment('c-2'))
      await Promise.resolve()
    })
    expect(onFound).toHaveBeenCalledTimes(1)
    expect(onFound).toHaveBeenCalledWith(makeConsignment('c-2'))
    expect(result.current.isPending).toBe(false)
  })
})

describe('useDashboardSummary', () => {
  const SUMMARY: DashboardSummary = {
    mode: 'tnsw',
    createdToday: { count: 42, byFlow: { EXPORT: 42 } },
    inProgress: { count: 318, finishedToday: 25, awaitingUser: 0 },
  }

  afterEach(() => {
    vi.resetAllMocks()
  })

  it("loads the summary from the local day's start and stamps when it arrived", async () => {
    vi.mocked(getDashboardSummary).mockResolvedValue(SUMMARY)
    const { result } = renderHook(() => useDashboardSummary())
    expect(result.current.summary).toBeNull()
    expect(result.current.isFetching).toBe(true)

    await waitFor(() => expect(result.current.summary).toEqual(SUMMARY))
    expect(result.current.error).toBe(false)
    expect(result.current.fetchedAt).toBeInstanceOf(Date)
    const since = new Date(vi.mocked(getDashboardSummary).mock.calls[0][0])
    expect([since.getHours(), since.getMinutes(), since.getSeconds(), since.getMilliseconds()]).toEqual([0, 0, 0, 0])
  })

  it('reports a failure, and refetch loads it again', async () => {
    vi.mocked(getDashboardSummary).mockRejectedValueOnce(new Error('server down'))
    vi.mocked(getDashboardSummary).mockResolvedValueOnce(SUMMARY)
    const { result } = renderHook(() => useDashboardSummary())
    await waitFor(() => expect(result.current.error).toBe(true))
    expect(result.current.summary).toBeNull()

    act(() => result.current.refetch())
    await waitFor(() => expect(result.current.summary).toEqual(SUMMARY))
    expect(result.current.error).toBe(false)
  })

  // The dashboard's header must not show this fetchedAt as "Updated hh:mm" once error is set.
  it('keeps the last figures and their time when a refresh fails', async () => {
    vi.mocked(getDashboardSummary).mockResolvedValueOnce(SUMMARY)
    vi.mocked(getDashboardSummary).mockRejectedValueOnce(new Error('server down'))
    const { result } = renderHook(() => useDashboardSummary())
    await waitFor(() => expect(result.current.summary).toEqual(SUMMARY))
    const fetchedAt = result.current.fetchedAt

    act(() => result.current.refetch())
    await waitFor(() => expect(result.current.error).toBe(true))
    expect(result.current.isFetching).toBe(false)
    expect(result.current.fetchedAt).toBe(fetchedAt)
  })
})

describe('useDashboardAttention', () => {
  const page = (offset: number, total: number): DashboardAttentionPage => ({ items: [], total, offset, limit: 10 })

  it('loads a page of 10 at its offset', async () => {
    vi.mocked(getDashboardAttention).mockResolvedValue(page(20, 25))
    const { result } = renderHook(() => useDashboardAttention(2))
    expect(result.current.loading).toBe(true)

    await waitFor(() => expect(result.current.page).toEqual(page(20, 25)))
    expect(getDashboardAttention).toHaveBeenCalledWith({ offset: 20, limit: 10 }, expect.any(AbortSignal))
    expect(result.current.fetchedAt).toBeInstanceOf(Date)
  })

  it('keeps the page on screen while the next one loads', async () => {
    vi.mocked(getDashboardAttention).mockResolvedValueOnce(page(0, 25))
    let resolveNext!: (value: DashboardAttentionPage) => void
    const next = new Promise<DashboardAttentionPage>((r) => (resolveNext = r))
    vi.mocked(getDashboardAttention).mockReturnValueOnce(next)
    const { result, rerender } = renderHook(({ n }) => useDashboardAttention(n), { initialProps: { n: 0 } })
    await waitFor(() => expect(result.current.page).toEqual(page(0, 25)))
    const firstFetchedAt = result.current.fetchedAt

    rerender({ n: 1 })
    expect(result.current.page).toEqual(page(0, 25))
    expect(result.current.fetchedAt).toBe(firstFetchedAt)
    expect(result.current.loading).toBe(false)
    expect(result.current.isFetching).toBe(true)

    await act(async () => {
      resolveNext(page(10, 25))
      await next
    })
    expect(result.current.page).toEqual(page(10, 25))
  })

  it('reports a failure', async () => {
    vi.mocked(getDashboardAttention).mockRejectedValue(new Error('server down'))
    const { result } = renderHook(() => useDashboardAttention(0))
    await waitFor(() => expect(result.current.error).toBe(true))
    expect(result.current.fetchedAt).toBeNull()
  })
})
