import { afterEach, expect, it, vi } from 'vitest'
import { uploadR2, type R2Bucket } from './r2Buckets'
const api = vi.hoisted(() => ({post: vi.fn(), delete: vi.fn()}))
vi.mock('../client', () => ({apiClient: api}))
afterEach(() => { vi.unstubAllGlobals(); vi.resetAllMocks() })
const account = { name: '', account_id: 'account', s3_api: '', endpoint: '', configured: true }
const bucket = { name: 'images', jurisdiction: 'default' } as R2Bucket
it.each([200, 403])('sends only metadata to the host and closes the upload after a %i response', async status => {
  const uploads: number[] = []
  const progress: number[] = []
  const ticket = { id: 'once', part_size: 3, urls: ['https://r2.example/a', 'https://r2.example/b'] }
  api.post.mockResolvedValueOnce({ data: ticket }).mockResolvedValueOnce({ data: { url: 'https://files.example/img' } })
  api.delete.mockResolvedValue({})
  vi.stubGlobal('XMLHttpRequest', class {
    status = status
    upload = { onprogress: (_e: {loaded: number}) => {} }
    onloadend = () => {}
    open(method: string, url: string) { expect(method).toBe('PUT'); expect(url.startsWith('https://r2.example/')).toBe(true) }
    send(blob: Blob) { uploads.push(blob.size); this.upload.onprogress({loaded: blob.size}); this.onloadend() }
  })
  const result = uploadR2(account, bucket, new File(['12345'], 'img'), n => progress.push(n), new AbortController().signal)
  if (status === 200) {
    expect(await result).toBe('https://files.example/img')
    expect(uploads).toEqual([3, 2])
    expect(progress).toEqual([60, 99, 100])
    expect(api.post).toHaveBeenLastCalledWith('/admin/r2-buckets/uploads/once')
  } else {
    await expect(result).rejects.toEqual({ reason: 'R2_TRANSFER' })
    expect(api.delete).toHaveBeenCalledWith('/admin/r2-buckets/uploads/once')
  }
  expect(api.post.mock.calls[0][1]).toEqual({account_id:'account',bucket:'images',jurisdiction:'default',name:'img',size:5})
  expect(ticket.urls).toHaveLength(0)
})
