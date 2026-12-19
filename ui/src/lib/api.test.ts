import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from './api'

describe('requests', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('mark all read carries the search, so only its matches are read', async () => {
    const fetch = vi.fn(async () => new Response('{"ids":[]}', { headers: { 'Content-Type': 'application/json' } }))
    vi.stubGlobal('fetch', fetch)
    await api.markAllRead({ q: 'duo' }, '9')
    await api.markAllRead({ feed: 3 }, '9')
    const bodies = fetch.mock.calls.map((c) => JSON.parse((c as unknown as [string, RequestInit])[1].body as string))
    expect(bodies[0]).toEqual({ q: 'duo', before: '9' })
    expect(bodies[1]).toEqual({ feed: '3', before: '9' })
  })

  it('signs in with an access code and deletes the account with proof', async () => {
    const fetch = vi.fn(async () => new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetch)
    await api.loginWithCode('appreview', 'k7mq-3xhz')
    await api.deleteAccount('appreview', { code: 'k7mq-3xhz' })
    await api.admin.createAccessCode(4, 'App Review', 90)
    const calls = fetch.mock.calls.map((c) => {
      const [url, init] = c as unknown as [string, RequestInit]
      return [init.method, url, JSON.parse(init.body as string)]
    })
    expect(calls[0]).toEqual(['POST', '/api/v1/session', { username: 'appreview', code: 'k7mq-3xhz' }])
    expect(calls[1]).toEqual(['DELETE', '/api/v1/account', { username: 'appreview', code: 'k7mq-3xhz' }])
    expect(calls[2]).toEqual(['POST', '/api/v1/admin/access-codes', { userId: 4, note: 'App Review', days: 90 }])
  })
})
