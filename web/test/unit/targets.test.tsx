import { screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { HealthCheck } from '../../src/types'
import { record, target } from './fixtures'
import { renderApp } from './render'
import { fail, reply } from './server'

describe('Targets list', () => {
  it('shows status and health check method', async () => {
    const { user, server } = renderApp('/targets', 'viewer', {
      'GET /targets': {
        items: [
          target({ health_check: { kind: 'http', port: 80, path: '/healthz' }, source_kind: 'k8s_node', source_id: 'node-1' }),
          target({ id: 't2', ip: '203.0.113.11', health: { status: 'unhealthy', message: 'timeout' }, health_check: { kind: 'tcp', port: 443 } }),
          target({ id: 't3', ip: '203.0.113.12', health: { status: 'unknown' } }),
        ],
      },
    })
    const first = (await screen.findByRole('link', { name: '203.0.113.10' })).closest('tr')!
    expect(within(first).getByText('http:80/healthz')).toBeInTheDocument()
    expect(within(first).getByText('k8s_node · node-1')).toBeInTheDocument()
    const second = screen.getByRole('link', { name: '203.0.113.11' }).closest('tr')!
    expect(within(second).getByText('tcp:443')).toBeInTheDocument()
    expect(within(second).getByText('timeout')).toBeInTheDocument()
    const third = screen.getByRole('link', { name: '203.0.113.12' }).closest('tr')!
    expect(within(third).getByText('없음')).toBeInTheDocument()
    expect(within(third).getByText('—')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '새 타겟' })).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '새로고침' }))
    await vi.waitFor(() => expect(server.requests('GET /targets')).toHaveLength(2))
  })

  it('reports an empty list or a load failure', async () => {
    const { unmount } = renderApp('/targets', 'viewer', { 'GET /targets': { items: [] } })
    expect(await screen.findByText('타겟이 없습니다.')).toBeInTheDocument()
    unmount()
    renderApp('/targets', 'viewer', { 'GET /targets': fail(500, 'internal error') })
    expect(await screen.findByRole('alert')).toHaveTextContent('internal error')
  })

  it('lets an editor create a target and opens its detail page', async () => {
    const { user, server } = renderApp('/targets', 'editor', {
      'GET /targets': { items: [] },
      'POST /targets': fail(400, 'invalid ip'),
      'GET /targets/t9': target({ id: 't9', ip: '198.51.100.9' }),
      'GET /targets/t9/records': { items: [] },
    })
    await user.click(await screen.findByRole('button', { name: '새 타겟' }))
    await user.type(screen.getByLabelText(/^IP/), 'nope')
    await user.click(screen.getByRole('button', { name: '만들기' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid ip')

    server.on('POST /targets', (req: { body: object }) => reply(201, target({ id: 't9', ...req.body })))
    await user.clear(screen.getByLabelText(/^IP/))
    await user.type(screen.getByLabelText(/^IP/), '198.51.100.9')
    await user.selectOptions(screen.getByLabelText('출처'), 'load_balancer')
    await user.type(screen.getByLabelText(/^출처 ID/), 'lb-1')
    await user.click(screen.getByRole('button', { name: '만들기' }))
    expect(await screen.findByRole('heading', { name: '198.51.100.9' })).toBeInTheDocument()
    expect(server.requests('POST /targets')[1].body).toEqual({ ip: '198.51.100.9', source_kind: 'load_balancer', source_id: 'lb-1' })
  })

  it('can close the new target form', async () => {
    const { user } = renderApp('/targets', 'editor', { 'GET /targets': { items: [] } })
    await user.click(await screen.findByRole('button', { name: '새 타겟' }))
    await user.click(screen.getByRole('button', { name: '닫기' }))
    expect(screen.queryByLabelText(/^IP/)).not.toBeInTheDocument()
  })
})


/** Target routes where GET returns the health check saved with PUT. */
function statefulTarget() {
  let current = target()
  return {
    'GET /targets/t1': () => current,
    'GET /targets/t1/records': { items: [] },
    'PUT /targets/t1/health-check': (req: { body: HealthCheck }) => (current = target({ health_check: req.body })),
  }
}

describe('Target detail', () => {
  const routes = (t = target(), records: unknown = { items: [] }) => ({
    [`GET /targets/${t.id}`]: t,
    [`GET /targets/${t.id}/records`]: records,
  })

  it('shows a viewer the status and linked records read-only', async () => {
    renderApp('/targets/t1', 'viewer', routes(
      target({ serving: false, source_id: 'node-1', health: { status: 'unhealthy', message: 'refused' }, health_check: { kind: 'tcp', port: 443 } }),
      { items: [record()] },
    ))
    expect(await screen.findByRole('heading', { name: '203.0.113.10' })).toBeInTheDocument()
    expect(screen.getByText('아니오 (비정상)')).toBeInTheDocument()
    expect(screen.getByText('refused')).toBeInTheDocument()
    expect(screen.getByText('external · node-1')).toBeInTheDocument()
    expect(await screen.findByRole('link', { name: 'api.example.com' })).toHaveAttribute('href', '/records/r1')
    expect(screen.getByLabelText('포트')).toBeDisabled()
    for (const name of ['삭제', '저장', '지금 검사', '헬스체크 해제']) {
      expect(screen.queryByRole('button', { name })).not.toBeInTheDocument()
    }
  })

  it('shows an error when loading fails', async () => {
    renderApp('/targets/x', 'viewer', { 'GET /targets/x': fail(404, 'target not found'), 'GET /targets/x/records': fail(404, 'target not found') })
    expect(await screen.findByRole('alert')).toHaveTextContent('target not found')
    expect(screen.getByRole('heading', { name: '타겟' })).toBeInTheDocument()
  })

  it('shows an error in the records card when linked records fail to load', async () => {
    renderApp('/targets/t1', 'viewer', routes(target(), fail(500, 'records failed')))
    expect(await screen.findByRole('alert')).toHaveTextContent('records failed')
    expect(screen.getByText('예')).toBeInTheDocument()
    expect(screen.getByText('헬스체크가 없으면 항상 DNS에 포함됩니다.')).toBeInTheDocument()
  })

  it('deletes only after confirmation and returns to the list', async () => {
    vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
    const { user, server } = renderApp('/targets/t1', 'editor', {
      ...routes(),
      'DELETE /targets/t1': fail(500, 'internal error'),
      'GET /targets': { items: [] },
    })
    await user.click(await screen.findByRole('button', { name: '삭제' }))
    expect(server.requests('DELETE /targets/t1')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('internal error')
    server.on('DELETE /targets/t1', undefined)
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(await screen.findByText('타겟이 없습니다.')).toBeInTheDocument()
  })

  it('sends only the fields that apply to an HTTP health check', async () => {
    const ok = statefulTarget()
    const { user, server } = renderApp('/targets/t1', 'editor', {
      ...ok,
      'PUT /targets/t1/health-check': fail(400, 'invalid port'),
    })
    expect(await screen.findByLabelText('방식')).toHaveValue('tcp')
    expect(screen.queryByLabelText(/^Host/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '헬스체크 해제' })).not.toBeInTheDocument()

    await user.selectOptions(screen.getByLabelText('방식'), 'https')
    await user.clear(screen.getByLabelText('포트'))
    await user.type(screen.getByLabelText('포트'), '8443')
    await user.type(screen.getByLabelText(/^경로/), '/ready')
    await user.type(screen.getByLabelText(/^기대 응답 코드/), '204')
    await user.type(screen.getByLabelText(/^Host/), 'api.example.com')
    await user.type(screen.getByLabelText(/^제한 시간/), '2s')
    await user.click(screen.getByLabelText('인증서 검증 생략'))
    await user.click(screen.getByRole('button', { name: '저장' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid port')

    server.on('PUT /targets/t1/health-check', ok['PUT /targets/t1/health-check'])
    await user.click(screen.getByRole('button', { name: '저장' }))
    await vi.waitFor(() => expect(server.requests('PUT /targets/t1/health-check')).toHaveLength(2))
    expect(server.requests('PUT /targets/t1/health-check')[1].body).toEqual({
      kind: 'https',
      port: 8443,
      path: '/ready',
      expected_status: 204,
      host: 'api.example.com',
      timeout: '2s',
      insecure_skip_verify: true,
    })

    // Once the reload after saving finishes, 'Check now' appears
    await screen.findByRole('button', { name: '지금 검사' })
    // A cleared expected status is not sent. Switching to http drops the TLS fields.
    await user.clear(screen.getByLabelText(/^기대 응답 코드/))
    await user.selectOptions(screen.getByLabelText('방식'), 'http')
    expect(screen.queryByLabelText('인증서 검증 생략')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '저장' }))
    await vi.waitFor(() => expect(server.requests('PUT /targets/t1/health-check')).toHaveLength(3))
    expect(server.requests('PUT /targets/t1/health-check')[2].body).toEqual({
      kind: 'http',
      port: 8443,
      path: '/ready',
      host: 'api.example.com',
      timeout: '2s',
    })
  })

  it('does not send empty fields', async () => {
    const { user, server } = renderApp('/targets/t1', 'editor', statefulTarget())
    await user.selectOptions(await screen.findByLabelText('방식'), 'https')
    await user.click(screen.getByRole('button', { name: '저장' }))
    await vi.waitFor(() => expect(server.requests('PUT /targets/t1/health-check')).toHaveLength(1))
    expect(server.requests('PUT /targets/t1/health-check')[0].body).toEqual({ kind: 'https', port: 443 })
  })

  it('sends service and TLS settings for a gRPC health check', async () => {
    const { user, server } = renderApp('/targets/t1', 'editor', statefulTarget())
    await user.selectOptions(await screen.findByLabelText('방식'), 'grpc')
    await user.type(screen.getByLabelText(/^서비스/), 'grpc.health.v1.Health')
    expect(screen.queryByLabelText('인증서 검증 생략')).not.toBeInTheDocument()
    await user.click(screen.getByLabelText('TLS 사용'))
    await user.click(screen.getByLabelText('인증서 검증 생략'))
    await user.click(screen.getByRole('button', { name: '저장' }))
    await vi.waitFor(() => expect(server.requests('PUT /targets/t1/health-check')).toHaveLength(1))
    expect(server.requests('PUT /targets/t1/health-check')[0].body).toEqual({
      kind: 'grpc',
      port: 443,
      service: 'grpc.health.v1.Health',
      tls: true,
      insecure_skip_verify: true,
    })

    await screen.findByRole('button', { name: '지금 검사' })
    // Turning TLS off also drops the certificate option
    await user.click(screen.getByLabelText('TLS 사용'))
    await user.clear(screen.getByLabelText(/^서비스/))
    await user.click(screen.getByRole('button', { name: '저장' }))
    await vi.waitFor(() => expect(server.requests('PUT /targets/t1/health-check')).toHaveLength(2))
    expect(server.requests('PUT /targets/t1/health-check')[1].body).toEqual({ kind: 'grpc', port: 443 })
  })

  it('runs a health check on demand, shows the result, and can remove it', async () => {
    const t = target({ health_check: { kind: 'tcp', port: 443 } })
    const { user, server } = renderApp('/targets/t1', 'editor', {
      ...routes(t),
      'POST /targets/t1/health-check/run': { status: 'unhealthy', message: 'connection refused' },
      'DELETE /targets/t1/health-check': undefined,
    })
    await user.click(await screen.findByRole('button', { name: '지금 검사' }))
    const result = await screen.findByText(/검사 결과/)
    expect(result).toHaveClass('alert-error')
    expect(result).toHaveTextContent('connection refused')

    server.on('POST /targets/t1/health-check/run', { status: 'healthy' })
    await user.click(screen.getByRole('button', { name: '지금 검사' }))
    await vi.waitFor(() => expect(screen.getByText(/검사 결과/)).toHaveClass('alert-ok'))

    server.on('GET /targets/t1', target())
    await user.click(screen.getByRole('button', { name: '헬스체크 해제' }))
    expect(await screen.findByText('헬스체크가 없으면 항상 DNS에 포함됩니다.')).toBeInTheDocument()
    expect(server.requests('DELETE /targets/t1/health-check')).toHaveLength(1)
  })
})

describe('Targets in English', () => {
  const en = { 'GET /config': { default_locale: 'en', locales: ['en', 'ko'] } }

  it('renders the list and detail pages with English messages', async () => {
    const { unmount } = renderApp('/targets', 'editor', { ...en, 'GET /targets': { items: [] } })
    expect(await screen.findByText('No targets yet.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'New target' })).toBeInTheDocument()
    unmount()

    renderApp('/targets/t1', 'viewer', { ...en, 'GET /targets/t1': target(), 'GET /targets/t1/records': { items: [] } })
    expect(await screen.findByText('Without a health check, the target is always included in DNS.')).toBeInTheDocument()
    expect(screen.getByText('No records use this target.')).toBeInTheDocument()
    expect(screen.getByLabelText('Port')).toBeDisabled()
  })
})
