import { render } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { App } from '../../src/App'
import { AuthProvider } from '../../src/auth'
import { I18nProvider } from '../../src/i18n'
import type { Role } from '../../src/types'
import { session, syncStatus } from './fixtures'
import { fail, mockServer } from './server'

/**
 * renderApp renders the real app (router, auth, and i18n included) at path.
 * With a role it starts signed in with that role; with null it starts signed out.
 * The sidebar checks the sync status on every page, so a healthy status is served by default.
 * The server default locale is Korean unless GET /config is overridden, so the UI renders in Korean.
 */
export function renderApp(path: string, role: Role | null, routes: Record<string, unknown> = {}) {
  const server = mockServer({
    'GET /auth/me': role ? session(role) : fail(401, 'authentication required'),
    'GET /dns/status': syncStatus(),
    'GET /config': { default_locale: 'ko', locales: ['en', 'ko'] },
    ...routes,
  })
  const user = userEvent.setup()
  const view = render(
    <MemoryRouter initialEntries={[path]}>
      <AuthProvider>
        <I18nProvider>
          <App />
        </I18nProvider>
      </AuthProvider>
    </MemoryRouter>,
  )
  return { server, user, ...view }
}
