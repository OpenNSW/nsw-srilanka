import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getCases } from '@/features/case/service'
import { http } from '@/services/http'

vi.mock('@/services/http', () => ({ http: { request: vi.fn() }, HttpError: class extends Error {} }))
vi.mock('@/constants', () => ({ API_BASE_URL: 'https://api.test' }))

const mockRequest = vi.mocked(http.request)

beforeEach(() => {
  mockRequest.mockReset()
  mockRequest.mockResolvedValue({ data: { items: [], total: 0, offset: 0, limit: 50 } })
})

// The query parameters of the latest request.
function requestParams(): Record<string, unknown> {
  const [config] = mockRequest.mock.lastCall as unknown as [{ params: Record<string, unknown> }]
  return config.params
}

describe('getCases', () => {
  it('asks for the page, the search text and the state', async () => {
    const signal = new AbortController().signal

    await getCases({ offset: 50, limit: 50, q: 'adam', state: 'FINISHED' }, signal)

    expect(mockRequest).toHaveBeenCalledWith(
      expect.objectContaining({ url: 'https://api.test/api/v1/cases', attachToken: true, signal }),
    )
    expect(requestParams()).toEqual({ offset: 50, limit: 50, q: 'adam', state: 'FINISHED' })
  })

  it('sends neither a search nor a state when none is set', async () => {
    await getCases({ offset: 0, limit: 50 })

    expect(requestParams()).toEqual({ offset: 0, limit: 50 })
  })

  it('trims the search text, and sends none when only spaces are left', async () => {
    await getCases({ offset: 0, limit: 50, q: '  adam ' })
    expect(requestParams()).toEqual({ offset: 0, limit: 50, q: 'adam' })

    await getCases({ offset: 0, limit: 50, q: '   ' })
    expect(requestParams()).toEqual({ offset: 0, limit: 50 })
  })
})
