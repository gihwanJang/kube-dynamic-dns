import { screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { record, target } from './fixtures'
import { renderApp } from './render'
import { fail, reply } from './server'

describe('레코드 목록', () => {
  it('레코드와 연결된 타겟의 상태를 보여 준다', async () => {
    renderApp('/records', 'viewer', {
      'GET /records': {
        items: [
          record({ targets: [target(), target({ id: 't2', ip: '203.0.113.11', health: { status: 'unhealthy' } })] }),
          record({ id: 'r2', name: 'www.example.com', type: 'CNAME', value: 'api.example.com' }),
        ],
      },
    })
    const row = (await screen.findByRole('link', { name: 'api.example.com' })).closest('tr')!
    expect(within(row).getByRole('link', { name: /203\.0\.113\.10/ })).toHaveAttribute('href', '/targets/t1')
    expect(within(row).getByText('비정상')).toBeInTheDocument()
    const cname = screen.getByRole('link', { name: 'www.example.com' }).closest('tr')!
    expect(within(cname).getByText('—')).toBeInTheDocument()
    expect(within(cname).getByText('api.example.com')).toBeInTheDocument()
    // viewer는 만들 수 없다
    expect(screen.queryByRole('button', { name: '새 레코드' })).not.toBeInTheDocument()
  })

  it('비어 있거나 불러오지 못하면 알려 준다', async () => {
    const { unmount } = renderApp('/records', 'viewer', { 'GET /records': { items: [] } })
    expect(await screen.findByText('레코드가 없습니다.')).toBeInTheDocument()
    unmount()
    renderApp('/records', 'viewer', { 'GET /records': fail(500, 'internal error') })
    expect(await screen.findByRole('alert')).toHaveTextContent('internal error')
  })

  it('editor는 레코드를 만들고 상세 화면으로 이동한다', async () => {
    const { user, server } = renderApp('/records', 'editor', {
      'GET /records': { items: [] },
      'POST /records': fail(400, 'invalid name'),
      'GET /records/r9': record({ id: 'r9', name: 'mail.example.com', type: 'MX' }),
    })
    await user.click(await screen.findByRole('button', { name: '새 레코드' }))
    await user.type(screen.getByLabelText('이름'), 'bad name')
    await user.click(screen.getByRole('button', { name: '만들기' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid name')

    server.on('POST /records', (req: { body: object }) => reply(201, record({ id: 'r9', ...req.body })))
    await user.clear(screen.getByLabelText('이름'))
    await user.type(screen.getByLabelText('이름'), 'mail.example.com')
    await user.selectOptions(screen.getByLabelText('타입'), 'MX')
    await user.type(screen.getByLabelText(/^값/), '10 mx.example.com')
    await user.clear(screen.getByLabelText('TTL (초)'))
    await user.type(screen.getByLabelText('TTL (초)'), '60')
    await user.click(screen.getByRole('button', { name: '만들기' }))

    expect(await screen.findByRole('heading', { name: 'mail.example.com' })).toBeInTheDocument()
    expect(server.requests('POST /records')[1].body).toEqual({ name: 'mail.example.com', type: 'MX', value: '10 mx.example.com', ttl: 60 })
  })

  it('새 레코드 양식을 닫을 수 있다', async () => {
    const { user } = renderApp('/records', 'editor', { 'GET /records': { items: [] } })
    await user.click(await screen.findByRole('button', { name: '새 레코드' }))
    await user.click(screen.getByRole('button', { name: '닫기' }))
    expect(screen.queryByLabelText('이름')).not.toBeInTheDocument()
  })
})

describe('레코드 상세', () => {
  const linked = target({ source_kind: 'k8s_node', source_id: 'node-1', serving: false, health: { status: 'unhealthy' } })

  it('viewer는 읽기만 한다', async () => {
    renderApp('/records/r1', 'viewer', {
      'GET /records/r1': record({ targets: [linked] }),
      'GET /targets': { items: [] },
    })
    expect(await screen.findByRole('heading', { name: 'api.example.com' })).toBeInTheDocument()
    expect(screen.getByLabelText('이름')).toBeDisabled()
    expect(screen.queryByRole('button', { name: '저장' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '삭제' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '연결 해제' })).not.toBeInTheDocument()
    expect(screen.getByText('제외')).toBeInTheDocument()
    expect(screen.getByText('k8s_node · node-1')).toBeInTheDocument()
  })

  it('불러오지 못하면 오류를 보여 준다', async () => {
    renderApp('/records/x', 'viewer', { 'GET /records/x': fail(404, 'record not found') })
    expect(await screen.findByRole('alert')).toHaveTextContent('record not found')
    expect(screen.getByRole('heading', { name: '레코드' })).toBeInTheDocument()
  })

  it('A/AAAA가 아니면 타겟 카드를 보여 주지 않는다', async () => {
    renderApp('/records/r1', 'editor', { 'GET /records/r1': record({ type: 'CNAME', value: 'x.example.com' }) })
    expect(await screen.findByLabelText('값')).toHaveValue('x.example.com')
    expect(screen.queryByRole('heading', { name: /^타겟 \(/ })).not.toBeInTheDocument()
  })

  it('editor는 설정을 저장한다', async () => {
    const { user, server } = renderApp('/records/r1', 'editor', {
      'GET /records/r1': record(),
      'GET /targets': { items: [] },
      'PUT /records/r1': fail(409, 'record already exists'),
    })
    const name = await screen.findByLabelText('이름')
    await user.clear(name)
    await user.type(name, 'api2.example.com')
    await user.selectOptions(screen.getByLabelText('타입'), 'AAAA')
    await user.type(screen.getByLabelText('값'), 'v')
    await user.clear(screen.getByLabelText('TTL (초)'))
    await user.type(screen.getByLabelText('TTL (초)'), '120')
    await user.click(screen.getByRole('button', { name: '저장' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('record already exists')

    server.on('PUT /records/r1', (req: { body: object }) => record(req.body))
    server.on('GET /records/r1', record({ name: 'api2.example.com', type: 'AAAA', ttl: 120 }))
    await user.click(screen.getByRole('button', { name: '저장' }))
    expect(await screen.findByRole('heading', { name: 'api2.example.com' })).toBeInTheDocument()
    expect(server.requests('PUT /records/r1')[1].body).toEqual({ name: 'api2.example.com', type: 'AAAA', value: 'v', ttl: 120 })
    expect(screen.getByPlaceholderText(/새 IPv6/)).toBeInTheDocument()
  })

  it('확인을 받은 뒤에만 삭제하고 목록으로 돌아간다', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
    const { user, server } = renderApp('/records/r1', 'editor', {
      'GET /records/r1': record(),
      'GET /targets': { items: [] },
      'DELETE /records/r1': fail(500, 'internal error'),
      'GET /records': { items: [] },
    })
    await user.click(await screen.findByRole('button', { name: '삭제' }))
    expect(server.requests('DELETE /records/r1')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('internal error')
    server.on('DELETE /records/r1', undefined)
    await user.click(screen.getByRole('button', { name: '삭제' }))
    expect(await screen.findByText('레코드가 없습니다.')).toBeInTheDocument()
    expect(confirm).toHaveBeenCalledTimes(3)
  })

  it('타겟을 연결·해제하고 새 IP를 추가한다', async () => {
    const v4 = target({ id: 't2', ip: '203.0.113.20' })
    const v6 = target({ id: 't3', ip: '2001:db8::1' })
    const { user, server } = renderApp('/records/r1', 'editor', {
      'GET /records/r1': record({ targets: [target()] }),
      'GET /targets': { items: [target(), v4, v6] },
      'PUT /records/r1/targets/t2': undefined,
      'DELETE /records/r1/targets/t1': fail(500, 'unlink failed'),
      'POST /targets': (req: { body: { ip: string } }) => reply(201, target({ id: 't4', ip: req.body.ip })),
      'PUT /records/r1/targets/t4': undefined,
    })
    expect(await screen.findByText('타겟 (1)')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '203.0.113.10' })).toHaveAttribute('href', '/targets/t1')

    // 후보에는 연결되지 않은 IPv4만 나온다
    await screen.findByRole('option', { name: '203.0.113.20 (healthy)' })
    const select = screen.getByRole('combobox', { name: '' })
    const options = within(select).getAllByRole('option').map((o) => o.textContent)
    expect(options).toEqual(['기존 타겟 선택…', '203.0.113.20 (healthy)'])
    expect(screen.getByRole('button', { name: '연결' })).toBeDisabled()

    await user.selectOptions(select, 't2')
    await user.click(screen.getByRole('button', { name: '연결' }))
    await vi.waitFor(() => expect(server.requests('PUT /records/r1/targets/t2')).toHaveLength(1))
    expect(select).toHaveValue('')

    await user.click(screen.getByRole('button', { name: '연결 해제' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('unlink failed')

    server.on('DELETE /records/r1/targets/t1', undefined)
    await user.click(screen.getByRole('button', { name: '연결 해제' }))
    await vi.waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())

    await user.type(screen.getByPlaceholderText(/새 IPv4/), '198.51.100.7')
    await user.click(screen.getByRole('button', { name: 'IP 추가' }))
    await vi.waitFor(() => expect(server.requests('PUT /records/r1/targets/t4')).toHaveLength(1))
    expect(server.requests('POST /targets')[0].body).toEqual({ ip: '198.51.100.7' })
    expect(screen.getByPlaceholderText(/새 IPv4/)).toHaveValue('')
  })

  it('연결된 타겟이 없으면 안내를 보여 준다', async () => {
    renderApp('/records/r1', 'editor', {
      'GET /records/r1': record({ type: 'AAAA' }),
      'GET /targets': { items: [target(), target({ id: 't3', ip: '2001:db8::1' })] },
    })
    expect(await screen.findByText(/연결된 타겟이 없습니다/)).toBeInTheDocument()
    expect(await screen.findByRole('option', { name: '2001:db8::1 (healthy)' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /203\.0\.113\.10/ })).not.toBeInTheDocument()
  })
})
