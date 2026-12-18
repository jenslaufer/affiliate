import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('../api/client.js', () => ({ api: { GET: vi.fn() } }))
import { api } from '../api/client.js'
import { useMeStore } from './me.js'

beforeEach(() => {
  vi.clearAllMocks()
  setActivePinia(createPinia())
})

describe('useMeStore', () => {
  it('loads /v1/me and derives admin and status', async () => {
    api.GET.mockResolvedValue({ data: { partner: { status: 'applied' }, is_admin: true, current_terms_version: 'v1' } })
    const store = useMeStore()
    expect(store.partnerStatus).toBe('none')
    await store.load()
    expect(api.GET).toHaveBeenCalledWith('/v1/me')
    expect(store.partnerStatus).toBe('applied')
    expect(store.isAdmin).toBe(true)
  })

  it('throws the problem body when the call fails', async () => {
    api.GET.mockResolvedValue({ error: { code: 'internal' } })
    await expect(useMeStore().load()).rejects.toEqual({ code: 'internal' })
  })
})
