import { beforeEach, describe, expect, it, vi } from 'vitest'
import { http } from '@/services/http'
import { chaSearchService } from './cha'

vi.mock('@/services/http', () => ({ http: { request: vi.fn() } }))
vi.mock('@/constants', () => ({ API_BASE_URL: 'https://api.test' }))

const mockRequest = vi.mocked(http.request)

function page(items: { id: string; name: string }[], total: number) {
  return { data: { items: items.map((c) => ({ ...c, roles: ['cha'] })), total, offset: 0, limit: 20 } }
}

beforeEach(() => {
  mockRequest.mockReset()
})

describe('chaSearchService', () => {
  it('lists the companies that hold the cha role, by name', async () => {
    mockRequest.mockResolvedValue(page([{ id: 'adam', name: 'ADAM PVT LTD' }], 1))
    const signal = new AbortController().signal

    const result = await chaSearchService.search({ query: 'ad', signal })

    expect(mockRequest).toHaveBeenCalledWith({
      url: 'https://api.test/api/v1/companies',
      params: { role: 'cha', name: 'ad', offset: 0, limit: 20 },
      attachToken: true,
      signal,
    })
    expect(result).toEqual({ options: [{ id: 'adam', name: 'ADAM PVT LTD' }], nextCursor: undefined })
  })

  it('leaves out an empty name and pages from the cursor', async () => {
    mockRequest.mockResolvedValue(page([{ id: 'b', name: 'B' }], 30))

    const result = await chaSearchService.search({ query: '', cursor: 20, signal: new AbortController().signal })

    expect(mockRequest).toHaveBeenCalledWith(
      expect.objectContaining({ params: { role: 'cha', name: undefined, offset: 20, limit: 20 } }),
    )
    expect(result.nextCursor).toBe(21)
  })

  it('passes on a failed request', async () => {
    mockRequest.mockRejectedValue(new Error('network down'))

    await expect(chaSearchService.search({ query: 'x', signal: new AbortController().signal })).rejects.toThrow(
      'network down',
    )
  })
})
