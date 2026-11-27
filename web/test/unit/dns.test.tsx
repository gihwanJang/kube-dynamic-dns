import { screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { SyncResult } from '../../src/types'
import { providerRecord } from './fixtures'
import { renderApp } from './render'
import { fail, reply } from './server'

const managed = providerRecord({ comment: 'managed-by: kube-dynamic-dns' })
const manual = providerRecord({ id: 'p2', name: 'mail.example.com', type: 'MX', content: 'mx.example.com', ttl: 1 })

describe('DNS 벤더', () => {
  it('벤더가 설정되지 않았으면 안내만 보여 준다', async () => {
    renderApp('/dns', 'editor', { 'GET /dns/records': fail(503, 'dns provider is not configured') })
    expect(await screen.findByText(/DNS 벤더가 설정되지 않았습니다/)).toBeInTheDocument()
    expect(screen.queryByText('동기화')).not.toBeInTheDocument()
  })

  it('viewer는 레코드를 읽기만 한다', async () => {
    renderApp('/dns', 'viewer', { 'GET /dns/records': { items: [managed, manual] } })
    const row = (await screen.findByText('mail.example.com')).closest('tr')!
    expect(within(row).getByText('auto')).toBeInTheDocument()
    expect(within(row).getByText('수동')).toBeInTheDocument()
    expect(within(screen.getByText('api.example.com').closest('tr')!).getByText('동기화')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '수정' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '미리 보기' })).not.toBeInTheDocument()
  })

  it('비어 있거나 불러오지 못하면 알려 준다', async () => {
    const { unmount } = renderApp('/dns', 'viewer', { 'GET /dns/records': { items: [] } })
    expect(await screen.findByText('레코드가 없습니다.')).toBeInTheDocument()
    unmount()
    renderApp('/dns', 'viewer', { 'GET /dns/records': fail(502, 'cloudflare: bad gateway') })
    expect(await screen.findByRole('alert')).toHaveTextContent('cloudflare: bad gateway')
  })

  it('editor는 벤더 레코드를 만들고 고치고 지운다', async () => {
    vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
    const { user, server } = renderApp('/dns', 'editor', {
      'GET /dns/records': { items: [manual] },
      'POST /dns/records': fail(400, 'invalid content'),
      'PUT /dns/records/p2': (req: { body: object }) => ({ ...manual, ...req.body }),
      'DELETE /dns/records/p2': fail(500, 'delete failed'),
    })
    await user.click(await screen.findByRole('button', { name: '새로고침' }))
    await vi.waitFor(() => expect(server.requests('GET /dns/records')).toHaveLength(2))

    // 만들기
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

    // 고치기: 기존 값이 채워져 있다
    await user.click(screen.getByRole('button', { name: '수정' }))
    expect(screen.getByRole('heading', { name: '벤더 레코드 수정: mail.example.com' })).toBeInTheDocument()
    expect(screen.getByLabelText(/^내용/)).toHaveValue('mx.example.com')
    expect(screen.getByLabelText(/^메모/)).toHaveValue('')
    await user.clear(screen.getByLabelText(/^내용/))
    await user.type(screen.getByLabelText(/^내용/), 'mx2.example.com')
    await user.click(screen.getByRole('button', { name: '저장' }))
    await vi.waitFor(() => expect(server.requests('PUT /dns/records/p2')).toHaveLength(1))
    expect(server.requests('PUT /dns/records/p2')[0].body).toMatchObject({ content: 'mx2.example.com', ttl: 1 })

    // 닫기 버튼
    await user.click(screen.getByRole('button', { name: '새 벤더 레코드' }))
    await user.click(screen.getByRole('button', { name: '닫기' }))
    expect(screen.queryByRole('heading', { name: '새 벤더 레코드' })).not.toBeInTheDocument()

    // 지우기
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(server.requests('DELETE /dns/records/p2')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('delete failed')
    server.on('DELETE /dns/records/p2', undefined)
    server.on('GET /dns/records', { items: [] })
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(await screen.findByText('레코드가 없습니다.')).toBeInTheDocument()
  })

  it('동기화를 미리 보고 적용한다', async () => {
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

  it('변경이 없으면 표를 그리지 않고, 적용에 실패해도 목록을 다시 불러온다', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const { user, server } = renderApp('/dns', 'editor', {
      'GET /dns/records': { items: [] },
      'POST /dns/sync': { dry_run: true, changes: [], unmanaged: [], fail_open: [] },
    })
    await user.click(await screen.findByRole('button', { name: '미리 보기' }))
    expect(await screen.findByText(/변경 0건/)).toBeInTheDocument()
    expect(screen.queryByRole('columnheader', { name: '사유' })).not.toBeInTheDocument()

    server.on('POST /dns/sync', fail(502, 'sync failed'))
    await user.click(screen.getByRole('button', { name: '지금 적용' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('sync failed')
    await vi.waitFor(() => expect(server.requests('GET /dns/records')).toHaveLength(2))
  })
})
