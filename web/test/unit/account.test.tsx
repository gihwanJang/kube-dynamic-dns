import { screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { now, token } from './fixtures'
import { renderApp } from './render'
import { fail, reply } from './server'

const noTokens = { 'GET /auth/tokens': { items: [] } }

describe('Change password', () => {
  it('does not submit when the two new passwords differ', async () => {
    const { user, server } = renderApp('/account', 'editor', noTokens)
    await user.type(await screen.findByLabelText('현재 비밀번호'), 'old-password')
    await user.type(screen.getByLabelText(/^새 비밀번호8자/), 'new-password')
    await user.type(screen.getByLabelText('새 비밀번호 확인'), 'other-password')
    await user.click(screen.getByRole('button', { name: '변경' }))
    expect(screen.getByRole('alert')).toHaveTextContent('새 비밀번호가 서로 다릅니다.')
    expect(server.requests('PUT /auth/password')).toHaveLength(0)
  })

  it('clears the inputs and shows a notice after changing', async () => {
    const { user, server } = renderApp('/account', 'editor', { ...noTokens, 'PUT /auth/password': fail(400, 'current password is incorrect') })
    expect(await screen.findByRole('heading', { name: '내 계정' })).toBeInTheDocument()
    // Hidden username field for password managers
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

describe('API tokens', () => {
  it('lists tokens', async () => {
    renderApp('/account', 'editor', {
      'GET /auth/tokens': { items: [token(), token({ id: 'k2', name: 'cron', last_used_at: now, expires_at: now })] },
    })
    const ci = (await screen.findByText('ci')).closest('tr')!
    expect(within(ci).getByText('없음')).toBeInTheDocument()
    expect(within(ci).getByText('—')).toBeInTheDocument()
    expect(within(screen.getByText('cron').closest('tr')!).queryByText('없음')).not.toBeInTheDocument()
  })

  it('tells you when there are no tokens or the list fails to load', async () => {
    const { unmount } = renderApp('/account', 'editor', noTokens)
    expect(await screen.findByText('발급한 토큰이 없습니다.')).toBeInTheDocument()
    unmount()
    renderApp('/account', 'editor', { 'GET /auth/tokens': fail(500, 'internal error') })
    expect(await screen.findByRole('alert')).toHaveTextContent('internal error')
  })

  it('shows the secret once after issuing and lets you copy it', async () => {
    const { user, server } = renderApp('/account', 'editor', {
      ...noTokens,
      'POST /auth/tokens': fail(400, 'invalid expires_in'),
    })
    await user.type(await screen.findByPlaceholderText(/토큰 이름/), 'github-actions')
    await user.click(screen.getByRole('button', { name: '발급' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid expires_in')

    server.on('POST /auth/tokens', reply(201, { token: token({ name: 'github-actions' }), secret: 'kdd_secret-value' }))
    await user.selectOptions(screen.getByRole('option', { name: '만료 없음' }).closest('select')!, '만료 없음')
    await user.click(screen.getByRole('button', { name: '발급' }))
    expect(await screen.findByText('kdd_secret-value')).toBeInTheDocument()
    expect(screen.getByPlaceholderText(/토큰 이름/)).toHaveValue('')
    // With no expiry, expires_in is not sent
    expect(server.requests('POST /auth/tokens').map((r) => r.body)).toEqual([
      { name: 'github-actions', expires_in: '2160h' },
      { name: 'github-actions' },
    ])

    await user.click(screen.getByRole('button', { name: '복사' }))
    await expect(navigator.clipboard.readText()).resolves.toBe('kdd_secret-value')
    await user.click(screen.getByRole('button', { name: '닫기' }))
    expect(screen.queryByText('kdd_secret-value')).not.toBeInTheDocument()
  })

  it('copy does not fail when the clipboard is unavailable', async () => {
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

  it('revokes a token only after confirmation', async () => {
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

describe('Account in English', () => {
  it('renders in English', async () => {
    renderApp('/account', 'editor', { 'GET /config': { default_locale: 'en', locales: ['en', 'ko'] }, ...noTokens })
    expect(await screen.findByRole('heading', { name: 'My account' })).toBeInTheDocument()
    expect(screen.getByLabelText('Current password')).toBeInTheDocument()
    expect(await screen.findByText('You have not issued any tokens.')).toBeInTheDocument()
    expect(screen.getByText('Authorization: Bearer <token>')).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Never expires' })).toBeInTheDocument()
  })
})
