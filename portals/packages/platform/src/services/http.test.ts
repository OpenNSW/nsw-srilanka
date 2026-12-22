import { authHeader } from '@opennsw/auth'
import type { UserManager } from 'oidc-client-ts'
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { configureHttp, http, HttpError } from './http'

vi.mock('@opennsw/auth', () => ({ authHeader: vi.fn() }))

const userManager = {} as UserManager
const mockAuthHeader = vi.mocked(authHeader)
const mockFetch = vi.fn<typeof fetch>()

// The Node process the tests run in. It emits unhandledRejection for a rejected promise that
// nothing handles.
interface RejectionEvents {
  on(event: 'unhandledRejection', listener: (reason: unknown) => void): void
  off(event: 'unhandledRejection', listener: (reason: unknown) => void): void
}
const nodeProcess = (globalThis as unknown as { process: RejectionEvents }).process

function jsonResponse(body: unknown, init: ResponseInit = {}): Response {
  return new Response(JSON.stringify(body), { ...init, headers: { 'Content-Type': 'application/json' } })
}

// The URL and init of the latest fetch.
function lastFetch(): [string, RequestInit] {
  const call = mockFetch.mock.lastCall
  if (!call) throw new Error('fetch was not called')
  return [call[0] as string, call[1] ?? {}]
}

beforeEach(() => {
  mockAuthHeader.mockReset()
  mockAuthHeader.mockResolvedValue({ Authorization: 'Bearer token' })
  mockFetch.mockReset()
  vi.stubGlobal('fetch', mockFetch)
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('before configureHttp', () => {
  // A copy of the module that no test has configured.
  async function unconfiguredHttp() {
    vi.resetModules()
    return (await import('./http')).http
  }

  it('throws on baseUrl', async () => {
    const client = await unconfiguredHttp()

    expect(() => client.baseUrl).toThrow('configureHttp has not run')
  })

  it('refuses a request that carries the token', async () => {
    const client = await unconfiguredHttp()

    await expect(client.request({ url: 'https://api.test/a', attachToken: true })).rejects.toThrow(
      'configureHttp has not run',
    )
    expect(mockFetch).not.toHaveBeenCalled()
  })

  it('sends a request without the token', async () => {
    const client = await unconfiguredHttp()
    mockFetch.mockResolvedValue(jsonResponse({ ok: true }))

    await expect(client.request({ url: 'https://api.test/a' })).resolves.toEqual({ data: { ok: true } })
  })
})

describe('http', () => {
  beforeEach(() => {
    configureHttp({ userManager, baseUrl: 'https://api.test' })
  })

  it('takes baseUrl from configureHttp', () => {
    expect(http.baseUrl).toBe('https://api.test')
  })

  it("adds the signed-in user's bearer token to a request that asks for it", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}))

    await http.request({ url: 'https://api.test/a', attachToken: true, headers: { 'X-Trace': '1' } })

    expect(mockAuthHeader).toHaveBeenCalledWith(userManager)
    expect(lastFetch()[1].headers).toEqual({ 'X-Trace': '1', Authorization: 'Bearer token' })
  })

  it("sends no token when the request doesn't ask for it", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}))

    await http.request({ url: 'https://api.test/a' })

    expect(mockAuthHeader).not.toHaveBeenCalled()
    expect(lastFetch()[1].headers).toEqual({})
  })

  it('sorts the query parameters and drops empty ones', async () => {
    mockFetch.mockResolvedValue(jsonResponse({}))

    await http.request({ url: 'https://api.test/a?x=1', params: { b: 2, a: 'one', c: undefined, d: null, e: false } })

    expect(lastFetch()[0]).toBe('https://api.test/a?x=1&a=one&b=2&e=false')
  })

  it('keeps the URL as it is when every parameter is empty', async () => {
    mockFetch.mockResolvedValue(jsonResponse({}))

    await http.request({ url: 'https://api.test/a', params: { c: undefined, d: null } })

    expect(lastFetch()[0]).toBe('https://api.test/a')
  })

  it('sends a plain object as JSON', async () => {
    mockFetch.mockResolvedValue(jsonResponse({}))

    await http.request({ url: 'https://api.test/a', method: 'POST', data: { name: 'x' } })

    expect(lastFetch()[1]).toMatchObject({
      method: 'POST',
      body: '{"name":"x"}',
      headers: { 'Content-Type': 'application/json' },
    })
  })

  it("keeps the caller's Content-Type", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}))

    await http.request({
      url: 'https://api.test/a',
      method: 'PATCH',
      data: { name: 'x' },
      headers: { 'Content-Type': 'application/merge-patch+json' },
    })

    expect(lastFetch()[1].headers).toEqual({ 'Content-Type': 'application/merge-patch+json' })
  })

  it('sends FormData as it is, without a Content-Type', async () => {
    mockFetch.mockResolvedValue(jsonResponse({}))
    const form = new FormData()
    form.append('name', 'x')

    await http.request({ url: 'https://api.test/a', method: 'POST', data: form })

    expect(lastFetch()[1].body).toBe(form)
    expect(lastFetch()[1].headers).toEqual({})
  })

  it('throws an HttpError with the JSON body of a failed response', async () => {
    mockFetch.mockResolvedValue(jsonResponse({ error: 'bad id' }, { status: 400, statusText: 'Bad Request' }))

    const error = await http.request({ url: 'https://api.test/a' }).catch((err: unknown) => err)

    expect(error).toBeInstanceOf(HttpError)
    expect(error).toMatchObject({ status: 400, statusText: 'Bad Request', body: { error: 'bad id' } })
  })

  it("keeps the text of a failed response that isn't JSON", async () => {
    mockFetch.mockResolvedValue(new Response('upstream down', { status: 502, statusText: 'Bad Gateway' }))

    await expect(http.request({ url: 'https://api.test/a' })).rejects.toMatchObject({
      status: 502,
      body: 'upstream down',
    })
  })

  it("throws when a JSON response doesn't parse", async () => {
    mockFetch.mockResolvedValue(new Response('{"items":', { headers: { 'Content-Type': 'application/json' } }))

    await expect(http.request({ url: 'https://api.test/a' })).rejects.toThrow('Failed to parse JSON response body')
  })

  it("returns a response that isn't JSON as text", async () => {
    mockFetch.mockResolvedValue(new Response('plain text', { headers: { 'Content-Type': 'text/plain' } }))

    await expect(http.request({ url: 'https://api.test/a' })).resolves.toEqual({ data: 'plain text' })
  })

  it('shares one fetch between GETs of the same URL that are in flight together', async () => {
    mockFetch.mockImplementation(() => Promise.resolve(jsonResponse({ n: 1 })))

    const [first, second] = await Promise.all([
      http.request({ url: 'https://api.test/a' }),
      http.request({ url: 'https://api.test/a' }),
    ])

    expect(mockFetch).toHaveBeenCalledTimes(1)
    expect(second).toBe(first)
  })

  it('fetches again once the first GET has finished', async () => {
    mockFetch.mockImplementation(() => Promise.resolve(jsonResponse({})))

    await http.request({ url: 'https://api.test/a' })
    await http.request({ url: 'https://api.test/a' })

    expect(mockFetch).toHaveBeenCalledTimes(2)
  })

  it('fails every caller of a shared GET, then fetches again, with no unhandled rejection', async () => {
    const unhandled = vi.fn()
    nodeProcess.on('unhandledRejection', unhandled)
    onTestFinished(() => nodeProcess.off('unhandledRejection', unhandled))
    mockFetch.mockImplementation(() =>
      Promise.resolve(jsonResponse({ error: 'down' }, { status: 503, statusText: 'Service Unavailable' })),
    )

    const first = http.request({ url: 'https://api.test/a' })
    const second = http.request({ url: 'https://api.test/a' })

    await Promise.all([
      expect(first).rejects.toBeInstanceOf(HttpError),
      expect(second).rejects.toBeInstanceOf(HttpError),
    ])
    // Node reports an unhandled rejection once the pending promise callbacks have run.
    await new Promise((resolve) => setTimeout(resolve, 0))

    expect(mockFetch).toHaveBeenCalledTimes(1)
    expect(unhandled).not.toHaveBeenCalled()

    mockFetch.mockImplementation(() => Promise.resolve(jsonResponse({ ok: true })))

    await expect(http.request({ url: 'https://api.test/a' })).resolves.toEqual({ data: { ok: true } })
    expect(mockFetch).toHaveBeenCalledTimes(2)
  })

  it("doesn't share a GET that has its own signal, or a POST", async () => {
    mockFetch.mockImplementation(() => Promise.resolve(jsonResponse({})))
    const signal = new AbortController().signal

    await Promise.all([
      http.request({ url: 'https://api.test/a', signal }),
      http.request({ url: 'https://api.test/a', signal }),
      http.request({ url: 'https://api.test/a', method: 'POST' }),
      http.request({ url: 'https://api.test/a', method: 'POST' }),
    ])

    expect(mockFetch).toHaveBeenCalledTimes(4)
  })
})
