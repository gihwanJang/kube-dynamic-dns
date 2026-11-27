import { screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { user as makeUser } from './fixtures'
import { renderApp } from './render'
import { fail, reply } from './server'

const me = makeUser('admin')
const bob = makeUser('editor', { id: 'u-bob', username: 'bob' })
const carol = makeUser('viewer', { id: 'u-carol', username: 'carol', disabled: true })

describe('사용자', () => {
  it('자신은 역할을 바꾸거나 지울 수 없다', async () => {
    renderApp('/users', 'admin', { 'GET /users': { items: [me, bob, carol] } })
    const self = (await screen.findByText('(나)')).closest('tr')!
    expect(within(self).queryByRole('combobox')).not.toBeInTheDocument()
    expect(within(self).queryByRole('button')).not.toBeInTheDocument()
    const c = screen.getByText('carol').closest('tr')!
    expect(c).toHaveClass('dimmed')
    expect(within(c).getByText('비활성')).toBeInTheDocument()
    expect(within(c).getByRole('button', { name: '활성화' })).toBeInTheDocument()
  })

  it('불러오지 못하면 오류를 보여 준다', async () => {
    renderApp('/users', 'admin', { 'GET /users': fail(500, 'internal error') })
    expect(await screen.findByRole('alert')).toHaveTextContent('internal error')
  })

  it('역할·활성 상태·비밀번호를 바꾸고 사용자를 지운다', async () => {
    vi.spyOn(window, 'prompt').mockReturnValueOnce(null).mockReturnValue('new-password')
    vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
    const { user, server } = renderApp('/users', 'admin', {
      'GET /users': { items: [me, bob] },
      'PATCH /users/u-bob': (req: { body: object }) => ({ ...bob, ...req.body }),
      'DELETE /users/u-bob': fail(409, 'cannot delete the last admin'),
    })
    const row = (await screen.findByText('bob')).closest('tr')!
    await user.selectOptions(within(row).getByRole('combobox'), 'admin')
    await user.click(within(row).getByRole('button', { name: '비활성화' }))
    await user.click(within(row).getByRole('button', { name: '비밀번호 재설정' }))
    await user.click(within(row).getByRole('button', { name: '비밀번호 재설정' }))
    await vi.waitFor(() => expect(server.requests('PATCH /users/u-bob')).toHaveLength(3))
    expect(server.requests('PATCH /users/u-bob').map((r) => r.body)).toEqual([
      { role: 'admin' },
      { disabled: true },
      { password: 'new-password' },
    ])

    await user.click(within(row).getByRole('button', { name: '삭제' }))
    expect(server.requests('DELETE /users/u-bob')).toHaveLength(0)
    await user.click(within(row).getByRole('button', { name: '삭제' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('cannot delete the last admin')
    server.on('DELETE /users/u-bob', undefined)
    server.on('GET /users', { items: [me] })
    await user.click(within(row).getByRole('button', { name: '삭제' }))
    await vi.waitFor(() => expect(screen.queryByText('bob')).not.toBeInTheDocument())
  })

  it('새 사용자를 만든다', async () => {
    const { user, server } = renderApp('/users', 'admin', {
      'GET /users': { items: [me] },
      'POST /users': fail(409, 'user already exists'),
    })
    await user.click(await screen.findByRole('button', { name: '새 사용자' }))
    expect(screen.getByText('조회만')).toBeInTheDocument()
    await user.type(screen.getByLabelText(/^사용자 이름/), 'dave')
    await user.type(screen.getByLabelText(/^비밀번호/), 'password-1')
    await user.selectOptions(screen.getByLabelText(/^역할/), 'editor')
    expect(screen.getByText('레코드·타겟·헬스체크·DNS 변경, 동기화')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '만들기' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('user already exists')

    server.on('POST /users', (req: { body: { username: string } }) => reply(201, makeUser('editor', { id: 'u-dave', username: req.body.username })))
    server.on('GET /users', { items: [me, makeUser('editor', { id: 'u-dave', username: 'dave' })] })
    await user.click(screen.getByRole('button', { name: '만들기' }))
    expect(await screen.findByText('dave')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '만들기' })).not.toBeInTheDocument()
    expect(server.requests('POST /users')[1].body).toEqual({ username: 'dave', password: 'password-1', role: 'editor' })

    await user.click(screen.getByRole('button', { name: '새 사용자' }))
    await user.click(screen.getByRole('button', { name: '닫기' }))
    expect(screen.queryByLabelText(/^사용자 이름/)).not.toBeInTheDocument()
  })
})
