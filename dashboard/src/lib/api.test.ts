import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from './api'

describe('requests API query filters', () => {
  afterEach(() => vi.restoreAllMocks())

  it('sends query filters to /admin/requests', async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({
      items: [],
      total: 0,
      limit: 50,
      offset: 0,
    }), {
      status: 200,
      headers: { 'content-type': 'application/json' },
    })))
    vi.stubGlobal('fetch', fetchMock)

    await api.metrics.requests({ query: 'timeout', limit: 50, offset: 0 })

    const requestedUrl = String(fetchMock.mock.calls[0]?.[0])
    expect(requestedUrl).toContain('/admin/requests?')
    expect(new URL(requestedUrl, 'http://localhost').searchParams.get('query')).toBe('timeout')
  })

  it('sends route mode and client name filters to /admin/requests', async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({
      items: [],
      total: 0,
      limit: 50,
      offset: 0,
    }), {
      status: 200,
      headers: { 'content-type': 'application/json' },
    })))
    vi.stubGlobal('fetch', fetchMock)

    await api.metrics.requests({ router_mode: 'smart', client_name: 'demo-client', limit: 50, offset: 0 })

    const requestedUrl = String(fetchMock.mock.calls[0]?.[0])
    const params = new URL(requestedUrl, 'http://localhost').searchParams
    expect(params.get('router_mode')).toBe('smart')
    expect(params.get('client_name')).toBe('demo-client')
  })

  it('omits only sentinel client_id values', async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({
      items: [],
      total: 0,
      limit: 50,
      offset: 0,
    }), {
      status: 200,
      headers: { 'content-type': 'application/json' },
    })))
    vi.stubGlobal('fetch', fetchMock)

    await api.metrics.requests({ client_id: 'all', limit: 50, offset: 0 })

    const requestedUrl = String(fetchMock.mock.calls[0]?.[0])
    expect(new URL(requestedUrl, 'http://localhost').searchParams.has('client_id')).toBe(false)

    await api.metrics.requests({ client_id: '550e8400-e29b-41d4-a716-446655440000', limit: 50, offset: 0 })

    const validRequestedUrl = String(fetchMock.mock.calls[1]?.[0])
    expect(new URL(validRequestedUrl, 'http://localhost').searchParams.get('client_id')).toBe('550e8400-e29b-41d4-a716-446655440000')

    await api.metrics.requests({ client_id: 'not-a-uuid', limit: 50, offset: 0 })

    const invalidRequestedUrl = String(fetchMock.mock.calls[2]?.[0])
    expect(new URL(invalidRequestedUrl, 'http://localhost').searchParams.get('client_id')).toBe('not-a-uuid')
  })
})
