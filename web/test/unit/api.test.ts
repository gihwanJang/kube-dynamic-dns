import { describe, expect, it, vi } from 'vitest'
import { api, ApiError, query, request, setCsrfToken, setUnauthorizedHandler } from '../../src/api'
import { fail, mockServer, reply } from './server'

describe('request', () => {
  it('sends GET under /api/v1 without the CSRF header', async () => {
    setCsrfToken('tok')
    const server = mockServer({ 'GET /records': { items: [] } })
    await expect(api.get('/records')).resolves.toEqual({ items: [] })
    expect(server.calls[0].headers).toEqual({})
  })

  it('sends a JSON body and the CSRF header for non-GET requests', async () => {
    setCsrfToken('tok')
    const server = mockServer({ 'POST /records': reply(201, { id: 'r1' }), 'PUT /x': {}, 'PATCH /y': {} })
    await api.post('/records', { name: 'a' })
    await api.put('/x', { a: 1 })
    await api.patch('/y', { b: 2 })
    expect(server.calls[0].headers).toEqual({ 'Content-Type': 'application/json', 'X-CSRF-Token': 'tok' })
    expect(server.calls.map((c) => c.body)).toEqual([{ name: 'a' }, { a: 1 }, { b: 2 }])
  })

  it('omits Content-Type without a body and the CSRF header without a token', async () => {
    setCsrfToken(undefined)
    const server = mockServer({ 'DELETE /records/r1': undefined })
    await expect(api.del('/records/r1')).resolves.toBeUndefined()
    expect(server.calls[0].headers).toEqual({})
    expect(server.calls[0].body).toBeUndefined()
  })

  it('throws ApiError with the server message and code', async () => {
    mockServer({ 'GET /records/x': fail(404, 'record not found') })
    const err = await request('GET', '/records/x').catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 404, message: 'record not found', code: undefined })
    mockServer({ 'GET /records/y': reply(404, { error: 'record not found', code: 'not_found' }) })
    await expect(request('GET', '/records/y')).rejects.toMatchObject({ status: 404, code: 'not_found' })
  })

  it('uses the status text when the error body is not JSON', async () => {
    mockServer({ 'GET /boom': new Response('oops', { status: 502, statusText: 'Bad Gateway' }) })
    await expect(api.get('/boom')).rejects.toMatchObject({ status: 502, message: 'Bad Gateway' })
  })

  it('calls the registered handler on 401 (except for login and /auth/me)', async () => {
    const handler = vi.fn()
    setUnauthorizedHandler(handler)
    mockServer({
      'GET /records': fail(401, 'authentication required'),
      'POST /auth/login': fail(401, 'invalid username or password'),
      'GET /auth/me': fail(401, 'authentication required'),
      'GET /forbidden': fail(403, 'forbidden'),
    })
    await expect(api.post('/auth/login', {})).rejects.toThrow('invalid username or password')
    await expect(api.get('/auth/me')).rejects.toThrow()
    await expect(api.get('/forbidden')).rejects.toThrow('forbidden')
    expect(handler).not.toHaveBeenCalled()
    await expect(api.get('/records')).rejects.toThrow()
    expect(handler).toHaveBeenCalledOnce()
  })
})

it('does nothing on 401 when no handler is registered', async () => {
  vi.resetModules()
  const fresh = await import('../../src/api')
  mockServer({ 'GET /records': fail(401, 'authentication required') })
  await expect(fresh.api.get('/records')).rejects.toMatchObject({ status: 401 })
})

describe('query', () => {
  it('builds a query string without empty values', () => {
    expect(query({ kind: 'record.created', actor: '', subject_id: undefined, limit: 100 })).toBe('?kind=record.created&limit=100')
    expect(query({ a: '' })).toBe('')
  })
})
