import { render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useAuth } from '../../src/auth'
import { record, session, syncStatus } from './fixtures'
import { renderApp } from './render'
import { deferred, fail } from './server'

const records = { 'GET /records': { items: [] } }

describe('login', () => {
  it('shows a loading state while checking the session', async () => {
    const me = deferred()
    renderApp('/', null, { 'GET /auth/me': () => me.promise })
    expect(await screen.findByText('불러오는 중…')).toBeInTheDocument()
    me.resolve(fail(401, 'authentication required'))
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
  })

  it('remembers the CSRF token after login and opens the records page', async () => {
    const login = deferred()
    const { user, server } = renderApp('/', null, { 'POST /auth/login': () => login.promise, ...records, 'POST /records': {} })
    await user.type(await screen.findByLabelText('사용자 이름'), 'editor')
    await user.type(screen.getByLabelText('비밀번호'), 'pw')
    await user.click(screen.getByRole('button', { name: '로그인' }))
    expect(screen.getByRole('button', { name: '로그인 중…' })).toBeDisabled()
    login.resolve(session('editor'))

    expect(await screen.findByRole('heading', { name: '레코드' })).toBeInTheDocument()
    expect(server.requests('POST /auth/login')[0].body).toEqual({ username: 'editor', password: 'pw' })
    expect(screen.queryByRole('link', { name: '사용자' })).not.toBeInTheDocument()
  })

  it('shows an error when login fails', async () => {
    const { user } = renderApp('/', null, { 'POST /auth/login': fail(401, 'invalid username or password') })
    await user.type(await screen.findByLabelText('사용자 이름'), 'x')
    await user.type(screen.getByLabelText('비밀번호'), 'y')
    await user.click(screen.getByRole('button', { name: '로그인' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid username or password')
  })

  it('logs a non-401 session check failure and shows the login page', async () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {})
    renderApp('/', null, { 'GET /auth/me': fail(500, 'internal error') })
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
    expect(log).toHaveBeenCalledOnce()
  })
})

describe('layout and routing', () => {
  it('shows the users menu only to admins', async () => {
    renderApp('/', 'admin', records)
    expect(await screen.findByRole('link', { name: '사용자' })).toHaveAttribute('href', '/users')
    expect(screen.getByRole('link', { name: /admin/ })).toHaveAttribute('href', '/account')
  })

  it('redirects non-admins from /users to records', async () => {
    renderApp('/users', 'editor', records)
    expect(await screen.findByRole('heading', { name: '레코드' })).toBeInTheDocument()
  })

  it('redirects unknown paths to records', async () => {
    renderApp('/nope', 'viewer', records)
    expect(await screen.findByRole('heading', { name: '레코드' })).toBeInTheDocument()
  })

  it('navigates between pages with the menu', async () => {
    const { user } = renderApp('/records', 'viewer', {
      ...records,
      'GET /targets': { items: [] },
      'GET /history': { items: [] },
      'GET /auth/tokens': { items: [] },
    })
    await user.click(await screen.findByRole('link', { name: '타겟' }))
    expect(await screen.findByRole('heading', { name: '타겟' })).toBeInTheDocument()
    await user.click(screen.getByRole('link', { name: '이력' }))
    expect(await screen.findByRole('heading', { name: '이력' })).toBeInTheDocument()
    await user.click(screen.getByRole('link', { name: /viewer/ }))
    expect(await screen.findByRole('heading', { name: '내 계정' })).toBeInTheDocument()
  })

  it('flags the DNS menu on every page while sync is failing and rechecks on navigation', async () => {
    const { user, server } = renderApp('/records', 'viewer', {
      ...records,
      'GET /targets': { items: [] },
      'GET /dns/status': syncStatus({ consecutive_failures: 2, last_error: 'Authentication error' }),
    })
    expect(await screen.findByRole('img', { name: '동기화 실패' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /DNS 벤더/ })).toHaveAttribute('href', '/dns')

    server.on('GET /dns/status', syncStatus())
    await user.click(screen.getByRole('link', { name: '타겟' }))
    await waitFor(() => expect(screen.queryByRole('img', { name: '동기화 실패' })).not.toBeInTheDocument())
    expect(server.requests('GET /dns/status')).toHaveLength(2)
  })

  it('shows no menu warning when no DNS provider is configured', async () => {
    const { server } = renderApp('/records', 'viewer', { ...records, 'GET /dns/status': fail(503, 'dns provider is not configured') })
    await screen.findByRole('heading', { name: '레코드' })
    await waitFor(() => expect(server.requests('GET /dns/status')).toHaveLength(1))
    expect(screen.queryByRole('img', { name: '동기화 실패' })).not.toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('returns to the login page after logout', async () => {
    const { user, server } = renderApp('/', 'viewer', { ...records, 'POST /auth/logout': undefined })
    await user.click(await screen.findByRole('button', { name: '로그아웃' }))
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
    expect(server.requests('POST /auth/logout')[0].headers['X-CSRF-Token']).toBe('csrf-viewer')
  })

  it('logs out even if the logout request fails', async () => {
    const { user } = renderApp('/', 'viewer', { ...records, 'POST /auth/logout': fail(500, 'internal error') })
    await user.click(await screen.findByRole('button', { name: '로그아웃' }))
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
  })

  it('goes to the login page when the API returns 401 for an expired session', async () => {
    const { user, server } = renderApp('/', 'viewer', { ...records, 'GET /targets': fail(401, 'session expired') })
    await screen.findByRole('heading', { name: '레코드' })
    server.on('GET /records', { items: [record()] })
    await user.click(screen.getByRole('link', { name: '타겟' }))
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
  })
})

describe('useAuth', () => {
  it('throws outside AuthProvider', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    function Bare() {
      useAuth()
      return null
    }
    expect(() => render(<Bare />)).toThrow('useAuth must be used inside AuthProvider')
  })
})

describe('main', () => {
  it('mounts the app on #root', async () => {
    document.body.innerHTML = '<div id="root"></div>'
    const { mockServer } = await import('./server')
    mockServer({ 'GET /auth/me': fail(401, 'authentication required'), 'GET /config': { default_locale: '', locales: ['en', 'ko'] } })
    await import('../../src/main')
    await waitFor(() => expect(document.querySelector('.login')).not.toBeNull())
  })
})
