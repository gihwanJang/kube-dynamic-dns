import { screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { SyncResult } from '../../src/types'
import { now, providerRecord, syncStatus } from './fixtures'
import { renderApp } from './render'
import { fail, reply } from './server'

const managed = providerRecord({ comment: 'managed-by: kube-dynamic-dns' })
const manual = providerRecord({ id: 'p2', name: 'mail.example.com', type: 'MX', content: 'mx.example.com', ttl: 1 })

describe('DNS provider page', () => {
  it('shows only a notice when no provider is configured', async () => {
    renderApp('/dns', 'editor', { 'GET /dns/records': fail(503, 'dns provider is not configured') })
    expect(await screen.findByText(/DNS 벤더가 설정되지 않았습니다/)).toBeInTheDocument()
    expect(screen.queryByText('동기화')).not.toBeInTheDocument()
  })

  it('lets a viewer only read records', async () => {
    renderApp('/dns', 'viewer', { 'GET /dns/records': { items: [managed, manual] } })
    const row = (await screen.findByText('mail.example.com')).closest('tr')!
    expect(within(row).getByText('auto')).toBeInTheDocument()
    expect(within(row).getByText('수동')).toBeInTheDocument()
    expect(within(screen.getByText('api.example.com').closest('tr')!).getByText('동기화')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '수정' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '미리 보기' })).not.toBeInTheDocument()
  })

  it('reports an empty list or a load failure', async () => {
    const { unmount } = renderApp('/dns', 'viewer', { 'GET /dns/records': { items: [] } })
    expect(await screen.findByText('레코드가 없습니다.')).toBeInTheDocument()
    unmount()
    renderApp('/dns', 'viewer', { 'GET /dns/records': fail(502, 'cloudflare: bad gateway') })
    expect(await screen.findByRole('alert')).toHaveTextContent('cloudflare: bad gateway')
  })

  it('lets an editor create, update, and delete provider records', async () => {
    vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
    const { user, server } = renderApp('/dns', 'editor', {
      'GET /dns/records': { items: [manual] },
      'POST /dns/records': fail(400, 'invalid content'),
      'PUT /dns/records/p2': (req: { body: object }) => ({ ...manual, ...req.body }),
      'DELETE /dns/records/p2': fail(500, 'delete failed'),
    })
    await user.click(await screen.findByRole('button', { name: '새로고침' }))
    await vi.waitFor(() => expect(server.requests('GET /dns/records')).toHaveLength(2))

    // Create
    await user.click(screen.getByRole('button', { name: '새 벤더 레코드' }))
    await user.type(screen.getByLabelText('이름'), 'txt.example.com')
    await user.selectOptions(screen.getByLabelText('타입'), 'TXT')
    await user.type(screen.getByLabelText(/^내용/), 'hello')
    await user.clear(screen.getByLabelText(/^TTL/))
    await user.type(screen.getByLabelText(/^TTL/), '1')
    await user.type(screen.getByLabelText(/^메모/), 'note')
    await user.click(screen.getByRole('button', { name: '만들기' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid content')
    server.on('POST /dns/records', (req: { body: object }) => reply(201, { id: 'p3', ...req.body }))
    await user.click(screen.getByRole('button', { name: '만들기' }))
    await vi.waitFor(() => expect(screen.queryByRole('button', { name: '만들기' })).not.toBeInTheDocument())
    expect(server.requests('POST /dns/records')[1].body).toEqual({ name: 'txt.example.com', type: 'TXT', content: 'hello', ttl: 1, comment: 'note' })

    // Edit: the form is prefilled with the current values
    await user.click(screen.getByRole('button', { name: '수정' }))
    expect(screen.getByRole('heading', { name: '벤더 레코드 수정: mail.example.com' })).toBeInTheDocument()
    expect(screen.getByLabelText(/^내용/)).toHaveValue('mx.example.com')
    expect(screen.getByLabelText(/^메모/)).toHaveValue('')
    await user.clear(screen.getByLabelText(/^내용/))
    await user.type(screen.getByLabelText(/^내용/), 'mx2.example.com')
    await user.click(screen.getByRole('button', { name: '저장' }))
    await vi.waitFor(() => expect(server.requests('PUT /dns/records/p2')).toHaveLength(1))
    expect(server.requests('PUT /dns/records/p2')[0].body).toMatchObject({ content: 'mx2.example.com', ttl: 1 })

    // Close button
    await user.click(screen.getByRole('button', { name: '새 벤더 레코드' }))
    await user.click(screen.getByRole('button', { name: '닫기' }))
    expect(screen.queryByRole('heading', { name: '새 벤더 레코드' })).not.toBeInTheDocument()

    // Delete
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(server.requests('DELETE /dns/records/p2')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('delete failed')
    server.on('DELETE /dns/records/p2', undefined)
    server.on('GET /dns/records', { items: [] })
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(await screen.findByText('레코드가 없습니다.')).toBeInTheDocument()
  })

  it('previews and applies a sync', async () => {
    const plan: SyncResult = {
      dry_run: true,
      changes: [{ action: 'create', record: managed, reason: 'missing in provider' }],
      unmanaged: [],
      fail_open: ['api.example.com'],
    }
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
    const { user, server } = renderApp('/dns', 'editor', {
      'GET /dns/records': { items: [] },
      'POST /dns/sync': (req: { query: URLSearchParams }) =>
        req.query.get('dry_run') === 'true'
          ? plan
          : { ...plan, dry_run: false, fail_open: [], changes: [{ ...plan.changes[0], error: 'rate limited' }] },
    })
    await user.click(await screen.findByRole('button', { name: '미리 보기' }))
    expect(await screen.findByText('계획')).toBeInTheDocument()
    expect(screen.getByText(/모든 타겟이 비정상이라 유지: api\.example\.com/)).toBeInTheDocument()
    expect(screen.getByText('missing in provider')).toBeInTheDocument()
    expect(server.requests('GET /dns/records')).toHaveLength(1)

    await user.click(screen.getByRole('button', { name: '지금 적용' }))
    expect(confirm).toHaveBeenCalledOnce()
    expect(server.requests('POST /dns/sync')).toHaveLength(1)

    await user.click(screen.getByRole('button', { name: '지금 적용' }))
    expect(await screen.findByText('적용 결과')).toBeInTheDocument()
    expect(screen.getByText('rate limited')).toBeInTheDocument()
    expect(screen.queryByText(/모든 타겟이 비정상/)).not.toBeInTheDocument()
    await vi.waitFor(() => expect(server.requests('GET /dns/records')).toHaveLength(2))
  })

  it('skips the table without changes and reloads the list even when applying fails', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const { user, server } = renderApp('/dns', 'editor', {
      'GET /dns/records': { items: [] },
      'POST /dns/sync': { dry_run: true, changes: [], unmanaged: [], fail_open: [] },
    })
    await user.click(await screen.findByRole('button', { name: '미리 보기' }))
    expect((await screen.findByText('계획')).closest('p')).toHaveTextContent('변경 0건')
    expect(screen.queryByRole('columnheader', { name: '사유' })).not.toBeInTheDocument()

    server.on('POST /dns/sync', fail(502, 'sync failed'))
    await user.click(screen.getByRole('button', { name: '지금 적용' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('sync failed')
    await vi.waitFor(() => expect(server.requests('GET /dns/records')).toHaveLength(2))
  })

  it('shows the sync status to viewers too', async () => {
    renderApp('/dns', 'viewer', { 'GET /dns/records': { items: [] } })
    const card = (await screen.findByRole('heading', { name: '동기화 상태' })).closest('section')!
    expect(within(card).getByText('정상')).toBeInTheDocument()
    expect(within(card).getByText(/12회 \(실패 0회\)/)).toBeInTheDocument()
    expect(within(card).getByText('변경 0건')).toBeInTheDocument()
    expect(within(card).getAllByText(new Date(now).toLocaleString('ko'))).toHaveLength(2)
    expect(within(card).queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.queryByRole('img', { name: '동기화 실패' })).not.toBeInTheDocument()
  })

  it('shows the last error and a menu warning while sync is failing', async () => {
    renderApp('/dns', 'viewer', {
      'GET /dns/records': { items: [] },
      'GET /dns/status': syncStatus({
        dry_run: true,
        failures: 3,
        consecutive_failures: 3,
        last_success_at: undefined,
        last_error: 'cloudflare GET dns_records: status 401: 10000: Authentication error',
        last_result: { changes: 2, failed_changes: 1, unmanaged: 4, fail_open: ['api.example.com/A'] },
      }),
    })
    const card = (await screen.findByRole('heading', { name: '동기화 상태' })).closest('section')!
    expect(within(card).getByText('실패 (연속 3회)')).toBeInTheDocument()
    expect(within(card).getByRole('alert')).toHaveTextContent('마지막 동기화 실패: cloudflare GET dns_records: status 401')
    expect(within(card).getByText(/적용하지 않습니다/)).toBeInTheDocument()
    expect(within(card).getByText('—')).toBeInTheDocument() // never succeeded
    const result = within(card).getByText('마지막 결과').nextElementSibling!
    expect(result).toHaveTextContent('변경 2건 (실패 1건) · 건드리지 않은 수동 레코드 4건 · 모든 타겟이 비정상이라 유지: api.example.com/A')
    expect(await screen.findByRole('img', { name: '동기화 실패' })).toBeInTheDocument()
  })

  it('reports when sync has not run yet or the status cannot be loaded', async () => {
    const { user, server } = renderApp('/dns', 'viewer', {
      'GET /dns/records': { items: [] },
      'GET /dns/status': syncStatus({ runs: 0, last_run_at: undefined, last_success_at: undefined }),
    })
    const card = (await screen.findByRole('heading', { name: '동기화 상태' })).closest('section')!
    expect(within(card).getByText('아직 실행 전')).toBeInTheDocument()
    expect(within(card).getAllByText('—')).toHaveLength(2)

    // Refresh reloads the status too. On failure it shows the error but keeps the last status it received.
    server.on('GET /dns/status', fail(500, 'internal server error'))
    await user.click(screen.getByRole('button', { name: '새로고침' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('internal server error')
    expect(screen.getByText('아직 실행 전')).toBeInTheDocument()
  })

  it('renders in English', async () => {
    renderApp('/dns', 'viewer', {
      'GET /config': { default_locale: 'en', locales: ['en', 'ko'] },
      'GET /dns/records': { items: [managed, manual] },
    })
    expect(await screen.findByRole('heading', { name: 'Provider records' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Sync status' })).toBeInTheDocument()
    expect(screen.getByText('Manual')).toBeInTheDocument()
    expect(screen.getByText('managed-by: kube-dynamic-dns')).toBeInTheDocument()
    expect(screen.getByText(/12 \(0 failed\)/)).toBeInTheDocument()
  })

  it('explains the missing provider in English', async () => {
    renderApp('/dns', 'viewer', {
      'GET /config': { default_locale: 'en', locales: ['en', 'ko'] },
      'GET /dns/records': fail(503, 'dns provider is not configured'),
    })
    expect(await screen.findByText(/No DNS provider is configured\. Set/)).toHaveTextContent(
      'No DNS provider is configured. Set DNS_PROVIDER (cloudflare, route53, google, azure) and the provider-specific settings on the server.',
    )
  })
})
