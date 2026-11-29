// Fake API server that intercepts fetch. Routes are registered as "METHOD /path" (without /api/v1 and the query).
//
//   const server = mockServer({ 'GET /records': { items: [] } })
//   server.on('POST /records', (req) => reply(201, { ...req.body, id: 'r1' }))
//
// A function value is called for every request and can pick the status code with reply(status, body).
// Returning undefined gives 204; any other value is a 200 JSON response.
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

/** An { error } response shaped like the server's. */
export const fail = (status: number, error: string) => new Reply(status, { error })

type Route = unknown

export interface MockServer {
  on: (key: string, route: Route) => void
  calls: Req[]
  unhandled: string[]
  /** Requests received, keyed by "METHOD /path". */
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

/** A Promise resolved manually later; used to assert in-flight states. */
export function deferred<T = unknown>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}
