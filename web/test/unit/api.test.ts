import { describe, expect, it, vi } from 'vitest'
import { api, ApiError, errorMessage, query, request, setCsrfToken, setUnauthorizedHandler } from '../../src/api'
import { fail, mockServer, reply } from './server'

describe('request', () => {
  it('GET은 /api/v1 아래로 보내고 CSRF 헤더를 붙이지 않는다', async () => {
    setCsrfToken('tok')
    const server = mockServer({ 'GET /records': { items: [] } })
    await expect(api.get('/records')).resolves.toEqual({ items: [] })
    expect(server.calls[0].headers).toEqual({})
  })

  it('GET이 아니면 JSON 본문과 CSRF 헤더를 보낸다', async () => {
    setCsrfToken('tok')
    const server = mockServer({ 'POST /records': reply(201, { id: 'r1' }), 'PUT /x': {}, 'PATCH /y': {} })
    await api.post('/records', { name: 'a' })
    await api.put('/x', { a: 1 })
    await api.patch('/y', { b: 2 })
    expect(server.calls[0].headers).toEqual({ 'Content-Type': 'application/json', 'X-CSRF-Token': 'tok' })
    expect(server.calls.map((c) => c.body)).toEqual([{ name: 'a' }, { a: 1 }, { b: 2 }])
  })

  it('본문이 없으면 Content-Type을, CSRF 토큰이 없으면 헤더를 빼고 보낸다', async () => {
    setCsrfToken(undefined)
    const server = mockServer({ 'DELETE /records/r1': undefined })
    await expect(api.del('/records/r1')).resolves.toBeUndefined()
    expect(server.calls[0].headers).toEqual({})
    expect(server.calls[0].body).toBeUndefined()
  })

  it('오류 응답은 서버가 준 메시지로 ApiError를 던진다', async () => {
    mockServer({ 'GET /records/x': fail(404, 'record not found') })
    const err = await request('GET', '/records/x').catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 404, message: 'record not found' })
  })

  it('오류 본문이 JSON이 아니면 상태 문구를 쓴다', async () => {
    mockServer({ 'GET /boom': new Response('oops', { status: 502, statusText: 'Bad Gateway' }) })
    await expect(api.get('/boom')).rejects.toMatchObject({ status: 502, message: 'Bad Gateway' })
  })

  it('401이면 등록된 처리기를 부른다 (로그인·내 정보 조회는 제외)', async () => {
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

it('처리기를 등록하지 않았으면 401에도 아무 일도 하지 않는다', async () => {
  vi.resetModules()
  const fresh = await import('../../src/api')
  mockServer({ 'GET /records': fail(401, 'authentication required') })
  await expect(fresh.api.get('/records')).rejects.toMatchObject({ status: 401 })
})

describe('query', () => {
  it('빈 값은 빼고 쿼리 문자열을 만든다', () => {
    expect(query({ kind: 'record.created', actor: '', subject_id: undefined, limit: 100 })).toBe('?kind=record.created&limit=100')
    expect(query({ a: '' })).toBe('')
  })
})

describe('errorMessage', () => {
  it('Error면 메시지를, 아니면 문자열로 바꾼 값을 돌려준다', () => {
    expect(errorMessage(new Error('x'))).toBe('x')
    expect(errorMessage('plain')).toBe('plain')
  })
})
