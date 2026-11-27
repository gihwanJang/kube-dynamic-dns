import { render } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { App } from '../../src/App'
import { AuthProvider } from '../../src/auth'
import type { Role } from '../../src/types'
import { session, syncStatus } from './fixtures'
import { fail, mockServer } from './server'

/**
 * 실제 앱(라우터·인증 포함)을 path에서 띄운다.
 * role을 주면 그 역할로 로그인된 상태, null이면 로그아웃 상태로 시작한다.
 * 사이드바가 어느 화면에서든 동기화 현황을 확인하므로, 기본으로 정상 현황을 응답한다.
 */
export function renderApp(path: string, role: Role | null, routes: Record<string, unknown> = {}) {
  const server = mockServer({
    'GET /auth/me': role ? session(role) : fail(401, 'authentication required'),
    'GET /dns/status': syncStatus(),
    ...routes,
  })
  const user = userEvent.setup()
  const view = render(
    <MemoryRouter initialEntries={[path]}>
      <AuthProvider>
        <App />
      </AuthProvider>
    </MemoryRouter>,
  )
  return { server, user, ...view }
}
