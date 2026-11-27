// fetch를 가로채는 가짜 API 서버. 라우트는 "METHOD /path" (/api/v1 제외, 쿼리 제외)로 등록한다.
//
//   const server = mockServer({ 'GET /records': { items: [] } })
//   server.on('POST /records', (req) => reply(201, { ...req.body, id: 'r1' }))
//
// 값이 함수면 요청마다 호출하고, reply(status, body)로 상태 코드를 정할 수 있다.
// undefined를 돌려주면 204, 그 밖의 값은 200 JSON이다.
import { vi } from 'vitest'

export interface Req {
  method: string
  path: string
  query: URLSearchParams
  body: any // eslint-disable-line @typescript-eslint/no-explicit-any
  headers: Record<string, string>
}

export class Reply {
  constructor(
    readonly status: number,
    readonly body?: unknown,
  ) {}
}

export const reply = (status: number, body?: unknown) => new Reply(status, body)

/** 서버가 내는 것과 같은 { error } 오류 응답 */
export const fail = (status: number, error: string) => new Reply(status, { error })

type Route = unknown

export interface MockServer {
  on: (key: string, route: Route) => void
  calls: Req[]
  unhandled: string[]
  /** key("METHOD /path")로 들어온 요청들 */
  requests: (key: string) => Req[]
}

let server: MockServer | undefined

export const current = () => server

export function mockServer(routes: Record<string, Route> = {}): MockServer {
  const table = new Map(Object.entries(routes))
  const calls: Req[] = []
  const unhandled: string[] = []

  const fetchMock = vi.fn(async (input: string, init: RequestInit = {}) => {
    const url = new URL(input, 'http://localhost')
    const req: Req = {
      method: init.method ?? 'GET',
      path: url.pathname.replace(/^\/api\/v1/, ''),
      query: url.searchParams,
      body: typeof init.body === 'string' ? JSON.parse(init.body) : undefined,
      headers: (init.headers ?? {}) as Record<string, string>,
    }
    calls.push(req)
    const key = `${req.method} ${req.path}`
    if (!table.has(key)) {
      unhandled.push(key)
      return json(404, { error: `no route: ${key}` })
    }
    let out = table.get(key)
    if (typeof out === 'function') out = await out(req)
    if (out instanceof Response) return out
    if (out instanceof Reply) return out.body === undefined ? new Response(null, { status: out.status }) : json(out.status, out.body)
    if (out === undefined) return new Response(null, { status: 204 })
    return json(200, out)
  })
  vi.stubGlobal('fetch', fetchMock)

  server = {
    on: (key, route) => void table.set(key, route),
    calls,
    unhandled,
    requests: (key) => calls.filter((c) => `${c.method} ${c.path}` === key),
  }
  return server
}

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

/** 나중에 직접 끝낼 수 있는 Promise. 진행 중 상태를 확인할 때 쓴다. */
export function deferred<T = unknown>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}
