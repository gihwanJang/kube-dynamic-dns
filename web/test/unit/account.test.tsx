import { screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { now, token } from './fixtures'
import { renderApp } from './render'
import { fail, reply } from './server'

const noTokens = { 'GET /auth/tokens': { items: [] } }

describe('비밀번호 변경', () => {
  it('새 비밀번호 두 개가 다르면 보내지 않는다', async () => {
    const { user, server } = renderApp('/account', 'editor', noTokens)
    await user.type(await screen.findByLabelText('현재 비밀번호'), 'old-password')
    await user.type(screen.getByLabelText(/^새 비밀번호8자/), 'new-password')
    await user.type(screen.getByLabelText('새 비밀번호 확인'), 'other-password')
    await user.click(screen.getByRole('button', { name: '변경' }))
    expect(screen.getByRole('alert')).toHaveTextContent('새 비밀번호가 서로 다릅니다.')
    expect(server.requests('PUT /auth/password')).toHaveLength(0)
  })

  it('바꾸면 입력을 비우고 안내를 보여 준다', async () => {
    const { user, server } = renderApp('/account', 'editor', { ...noTokens, 'PUT /auth/password': fail(400, 'current password is incorrect') })
    expect(await screen.findByRole('heading', { name: '내 계정' })).toBeInTheDocument()
    // 비밀번호 관리자를 위한 숨은 사용자 이름 칸
    expect(document.querySelector('input[autocomplete="username"]')).toHaveValue('editor')

    await user.type(screen.getByLabelText('현재 비밀번호'), 'wrong')
    await user.type(screen.getByLabelText(/^새 비밀번호8자/), 'new-password')
    await user.type(screen.getByLabelText('새 비밀번호 확인'), 'new-password')
    await user.click(screen.getByRole('button', { name: '변경' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('current password is incorrect')

    server.on('PUT /auth/password', undefined)
    await user.click(screen.getByRole('button', { name: '변경' }))
    expect(await screen.findByText(/비밀번호를 바꿨습니다/)).toBeInTheDocument()
    expect(screen.getByLabelText('현재 비밀번호')).toHaveValue('')
    expect(server.requests('PUT /auth/password')[1].body).toEqual({ current_password: 'wrong', new_password: 'new-password' })
  })
})

describe('API 토큰', () => {
  it('토큰 목록을 보여 준다', async () => {
    renderApp('/account', 'editor', {
      'GET /auth/tokens': { items: [token(), token({ id: 'k2', name: 'cron', last_used_at: now, expires_at: now })] },
    })
    const ci = (await screen.findByText('ci')).closest('tr')!
    expect(within(ci).getByText('없음')).toBeInTheDocument()
    expect(within(ci).getByText('—')).toBeInTheDocument()
    expect(within(screen.getByText('cron').closest('tr')!).queryByText('없음')).not.toBeInTheDocument()
  })

  it('토큰이 없거나 목록을 불러오지 못하면 알려 준다', async () => {
    const { unmount } = renderApp('/account', 'editor', noTokens)
    expect(await screen.findByText('발급한 토큰이 없습니다.')).toBeInTheDocument()
    unmount()
    renderApp('/account', 'editor', { 'GET /auth/tokens': fail(500, 'internal error') })
    expect(await screen.findByRole('alert')).toHaveTextContent('internal error')
  })

  it('토큰을 발급하면 원문을 한 번 보여 주고 복사할 수 있다', async () => {
    const { user, server } = renderApp('/account', 'editor', {
      ...noTokens,
      'POST /auth/tokens': fail(400, 'invalid expires_in'),
    })
    await user.type(await screen.findByPlaceholderText(/토큰 이름/), 'github-actions')
    await user.click(screen.getByRole('button', { name: '발급' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid expires_in')

    server.on('POST /auth/tokens', reply(201, { token: token({ name: 'github-actions' }), secret: 'kdd_secret-value' }))
    await user.selectOptions(screen.getByRole('combobox'), '만료 없음')
    await user.click(screen.getByRole('button', { name: '발급' }))
    expect(await screen.findByText('kdd_secret-value')).toBeInTheDocument()
    expect(screen.getByPlaceholderText(/토큰 이름/)).toHaveValue('')
    // 만료 없음이면 expires_in을 보내지 않는다
    expect(server.requests('POST /auth/tokens').map((r) => r.body)).toEqual([
      { name: 'github-actions', expires_in: '2160h' },
      { name: 'github-actions' },
    ])

    await user.click(screen.getByRole('button', { name: '복사' }))
    await expect(navigator.clipboard.readText()).resolves.toBe('kdd_secret-value')
    await user.click(screen.getByRole('button', { name: '닫기' }))
    expect(screen.queryByText('kdd_secret-value')).not.toBeInTheDocument()
  })

  it('클립보드를 쓸 수 없는 환경에서도 복사 버튼이 오류를 내지 않는다', async () => {
    const { user, server } = renderApp('/account', 'editor', {
      ...noTokens,
      'POST /auth/tokens': reply(201, { token: token(), secret: 'kdd_x' }),
    })
    await user.type(await screen.findByPlaceholderText(/토큰 이름/), 'x')
    await user.click(screen.getByRole('button', { name: '발급' }))
    await screen.findByText('kdd_x')
    vi.spyOn(navigator, 'clipboard', 'get').mockReturnValue(undefined as unknown as Clipboard)
    await user.click(screen.getByRole('button', { name: '복사' }))
    expect(server.unhandled).toEqual([])
  })

  it('확인을 받은 뒤에만 토큰을 폐기한다', async () => {
    vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
    const { user, server } = renderApp('/account', 'editor', {
      'GET /auth/tokens': { items: [token()] },
      'DELETE /auth/tokens/k1': undefined,
    })
    await user.click(await screen.findByRole('button', { name: '폐기' }))
    expect(server.requests('DELETE /auth/tokens/k1')).toHaveLength(0)
    server.on('GET /auth/tokens', { items: [] })
    await user.click(screen.getByRole('button', { name: '폐기' }))
    expect(await screen.findByText('발급한 토큰이 없습니다.')).toBeInTheDocument()
  })
})
