import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { http } from './http'
import { getDownloadUrl, uploadFile } from './storage'

vi.mock('./http', () => ({ http: { request: vi.fn(), baseUrl: 'https://api.test' } }))

const mockRequest = vi.mocked(http.request)
const mockFetch = vi.fn<typeof fetch>()

const uploadTarget = { data: { key: 'k1', name: 'invoice.pdf', upload_url: 'https://storage.test/k1?sig=s' } }

beforeEach(() => {
  mockRequest.mockReset()
  mockFetch.mockReset()
  vi.stubGlobal('fetch', mockFetch)
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('uploadFile', () => {
  it('asks the API where to upload, then puts the file there', async () => {
    mockRequest.mockResolvedValue(uploadTarget)
    mockFetch.mockResolvedValue(new Response(null, { status: 200 }))
    const file = new File(['%PDF'], 'invoice.pdf', { type: 'application/pdf' })
    const signal = new AbortController().signal

    await expect(uploadFile(file, signal)).resolves.toEqual({ key: 'k1', name: 'invoice.pdf' })

    expect(mockRequest).toHaveBeenCalledWith({
      url: 'https://api.test/api/v1/storage',
      method: 'POST',
      data: { filename: 'invoice.pdf', mime_type: 'application/pdf', size: 4 },
      attachToken: true,
      signal,
    })
    expect(mockFetch).toHaveBeenCalledWith('https://storage.test/k1?sig=s', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/pdf' },
      body: file,
      signal,
    })
  })

  it('sends a file with no type as application/octet-stream', async () => {
    mockRequest.mockResolvedValue(uploadTarget)
    mockFetch.mockResolvedValue(new Response(null, { status: 200 }))

    await uploadFile(new File(['x'], 'data'))

    expect(mockRequest).toHaveBeenCalledWith(
      expect.objectContaining({ data: { filename: 'data', mime_type: 'application/octet-stream', size: 1 } }),
    )
    expect(mockFetch).toHaveBeenCalledWith(
      'https://storage.test/k1?sig=s',
      expect.objectContaining({ headers: { 'Content-Type': 'application/octet-stream' } }),
    )
  })

  it('throws when the storage refuses the file', async () => {
    mockRequest.mockResolvedValue(uploadTarget)
    mockFetch.mockResolvedValue(new Response('denied', { status: 403, statusText: 'Forbidden' }))
    vi.spyOn(console, 'error').mockImplementation(() => undefined)

    await expect(uploadFile(new File(['x'], 'a.pdf'))).rejects.toThrow(
      'Failed to upload file to storage: 403 Forbidden',
    )
  })

  it('uploads nothing when the API refuses to give an upload URL', async () => {
    mockRequest.mockRejectedValue(new Error('refused'))

    await expect(uploadFile(new File(['x'], 'a.pdf'))).rejects.toThrow('refused')
    expect(mockFetch).not.toHaveBeenCalled()
  })
})

describe('getDownloadUrl', () => {
  it('resolves a relative download URL against the base URL', async () => {
    mockRequest.mockResolvedValue({
      data: {
        download_url: '/api/v1/storage/k1/content?token=t',
        expires_at: 1767225600,
        extension: 'pdf',
        mime_type: 'application/pdf',
        disposition: 'inline',
      },
    })
    const signal = new AbortController().signal

    await expect(getDownloadUrl('k1', signal)).resolves.toEqual({
      url: 'https://api.test/api/v1/storage/k1/content?token=t',
      expiresAt: 1767225600,
      extension: 'pdf',
      mimeType: 'application/pdf',
      disposition: 'inline',
    })
    expect(mockRequest).toHaveBeenCalledWith({ url: 'https://api.test/api/v1/storage/k1', attachToken: true, signal })
  })

  it('keeps an absolute download URL', async () => {
    mockRequest.mockResolvedValue({ data: { download_url: 'https://storage.test/k1?sig=s', expires_at: 1767225600 } })

    await expect(getDownloadUrl('k1')).resolves.toEqual({
      url: 'https://storage.test/k1?sig=s',
      expiresAt: 1767225600,
    })
  })
})
