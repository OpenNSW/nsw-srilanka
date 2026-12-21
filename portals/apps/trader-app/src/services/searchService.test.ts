import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { UserManager } from 'oidc-client-ts'
import { configureHttp, http } from '@portals/platform'
import { searchServices, taskSearchServices } from './searchService'

vi.mock('@/constants', () => ({ API_BASE_URL: 'https://api.test' }))

const mockRequest = vi.spyOn(http, 'request')

beforeEach(() => {
  configureHttp({ userManager: {} as UserManager, baseUrl: 'https://api.test' })
  mockRequest.mockReset()
  mockRequest.mockResolvedValue({ data: { data: [] } })
})

describe('taskSearchServices', () => {
  it('keeps every other service', () => {
    const services = taskSearchServices(4)

    expect(Object.keys(services).sort()).toEqual(Object.keys(searchServices).sort())
    expect(services.cha).toBe(searchServices.cha)
  })

  it('loads static data at the manifest version', async () => {
    await taskSearchServices(4)['static-data'].search({
      query: '',
      signal: new AbortController().signal,
      params: { id: 'task-search-ports', version: '1' },
    })

    expect(mockRequest).toHaveBeenCalledWith(expect.objectContaining({ params: { manifestVersion: 4 } }))
  })
})
