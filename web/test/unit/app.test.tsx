import { render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useAuth } from '../../src/auth'
import { record, session, syncStatus } from './fixtures'
import { renderApp } from './render'
import { deferred, fail } from './server'

const records = { 'GET /records': { items: [] } }

describe('로그인', () => {
  it('세션을 확인하는 동안 불러오는 중을 보여 준다', async () => {
    const me = deferred()
    renderApp('/', null, { 'GET /auth/me': () => me.promise })
    expect(screen.getByText('불러오는 중…')).toBeInTheDocument()
    me.resolve(fail(401, 'authentication required'))
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
  })

  it('로그인하면 CSRF 토큰을 기억하고 레코드 화면으로 간다', async () => {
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

  it('로그인에 실패하면 오류를 보여 준다', async () => {
    const { user } = renderApp('/', null, { 'POST /auth/login': fail(401, 'invalid username or password') })
    await user.type(await screen.findByLabelText('사용자 이름'), 'x')
    await user.type(screen.getByLabelText('비밀번호'), 'y')
    await user.click(screen.getByRole('button', { name: '로그인' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid username or password')
  })

  it('세션 확인이 401이 아닌 이유로 실패하면 콘솔에 남기고 로그인 화면을 보여 준다', async () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {})
    renderApp('/', null, { 'GET /auth/me': fail(500, 'internal error') })
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
    expect(log).toHaveBeenCalledOnce()
  })
})

describe('레이아웃과 라우팅', () => {
  it('admin에게만 사용자 메뉴를 보여 준다', async () => {
    renderApp('/', 'admin', records)
    expect(await screen.findByRole('link', { name: '사용자' })).toHaveAttribute('href', '/users')
    expect(screen.getByRole('link', { name: /admin/ })).toHaveAttribute('href', '/account')
  })

  it('admin이 아니면 /users에서 레코드로 돌려보낸다', async () => {
    renderApp('/users', 'editor', records)
    expect(await screen.findByRole('heading', { name: '레코드' })).toBeInTheDocument()
  })

  it('모르는 경로는 레코드로 돌려보낸다', async () => {
    renderApp('/nope', 'viewer', records)
    expect(await screen.findByRole('heading', { name: '레코드' })).toBeInTheDocument()
  })

  it('메뉴로 화면을 옮겨 다닌다', async () => {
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

  it('동기화가 실패 중이면 어느 화면에서든 DNS 벤더 메뉴에 경고를 띄우고, 화면을 옮길 때 다시 확인한다', async () => {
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

  it('DNS 벤더가 설정되지 않았으면 메뉴 경고 없이 넘어간다', async () => {
    const { server } = renderApp('/records', 'viewer', { ...records, 'GET /dns/status': fail(503, 'dns provider is not configured') })
    await screen.findByRole('heading', { name: '레코드' })
    await waitFor(() => expect(server.requests('GET /dns/status')).toHaveLength(1))
    expect(screen.queryByRole('img', { name: '동기화 실패' })).not.toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('로그아웃하면 로그인 화면으로 돌아간다', async () => {
    const { user, server } = renderApp('/', 'viewer', { ...records, 'POST /auth/logout': undefined })
    await user.click(await screen.findByRole('button', { name: '로그아웃' }))
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
    expect(server.requests('POST /auth/logout')[0].headers['X-CSRF-Token']).toBe('csrf-viewer')
  })

  it('로그아웃 요청이 실패해도 로그아웃 상태가 된다', async () => {
    const { user } = renderApp('/', 'viewer', { ...records, 'POST /auth/logout': fail(500, 'internal error') })
    await user.click(await screen.findByRole('button', { name: '로그아웃' }))
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
  })

  it('세션이 만료되어 API가 401을 주면 로그인 화면으로 간다', async () => {
    const { user, server } = renderApp('/', 'viewer', { ...records, 'GET /targets': fail(401, 'session expired') })
    await screen.findByRole('heading', { name: '레코드' })
    server.on('GET /records', { items: [record()] })
    await user.click(screen.getByRole('link', { name: '타겟' }))
    expect(await screen.findByRole('button', { name: '로그인' })).toBeInTheDocument()
  })
})

describe('useAuth', () => {
  it('AuthProvider 밖에서 쓰면 오류를 던진다', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    function Bare() {
      useAuth()
      return null
    }
    expect(() => render(<Bare />)).toThrow('useAuth must be used inside AuthProvider')
  })
})

describe('main', () => {
  it('#root에 앱을 띄운다', async () => {
    document.body.innerHTML = '<div id="root"></div>'
    const { mockServer } = await import('./server')
    mockServer({ 'GET /auth/me': fail(401, 'authentication required') })
    await import('../../src/main')
    await waitFor(() => expect(document.querySelector('.login')).not.toBeNull())
  })
})
