import { NavLink, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { api } from './api'
import { useAuth } from './auth'
import { LocaleSelect, RoleBadge } from './components/ui'
import { useResource } from './hooks'
import { useI18n } from './i18n'
import { AccountPage } from './pages/Account'
import { DnsPage } from './pages/Dns'
import { HistoryPage } from './pages/History'
import { LoginPage } from './pages/Login'
import { RecordDetailPage } from './pages/RecordDetail'
import { RecordsPage } from './pages/Records'
import { TargetDetailPage } from './pages/TargetDetail'
import { TargetsPage } from './pages/Targets'
import { UsersPage } from './pages/Users'
import type { SyncStatus } from './types'

export function App() {
  const { user, loading, logout, can } = useAuth()
  const { t } = useI18n()

  if (loading) return <div className="splash">{t('app.loading')}</div>
  if (!user) return <LoginPage />

  return (
    <div className="layout">
      <aside className="sidebar">
        <div className="brand">
          <img src="/favicon.svg" alt="" width={24} height={24} />
          <span>kube-dynamic-dns</span>
        </div>
        <nav>
          <NavLink to="/records">{t('nav.records')}</NavLink>
          <NavLink to="/targets">{t('nav.targets')}</NavLink>
          <DnsNavLink />
          <NavLink to="/history">{t('nav.history')}</NavLink>
          {can('admin') && <NavLink to="/users">{t('nav.users')}</NavLink>}
        </nav>
        <div className="sidebar-footer">
          <NavLink to="/account" className="account-link">
            <span>{user.username}</span>
            <RoleBadge role={user.role} />
          </NavLink>
          <LocaleSelect />
          <button className="btn btn-ghost btn-sm" onClick={() => void logout()}>
            {t('nav.logout')}
          </button>
        </div>
      </aside>
      <main className="content">
        <Routes>
          <Route path="/" element={<Navigate to="/records" replace />} />
          <Route path="/records" element={<RecordsPage />} />
          <Route path="/records/:id" element={<RecordDetailPage />} />
          <Route path="/targets" element={<TargetsPage />} />
          <Route path="/targets/:id" element={<TargetDetailPage />} />
          <Route path="/dns" element={<DnsPage />} />
          <Route path="/history" element={<HistoryPage />} />
          <Route path="/users" element={can('admin') ? <UsersPage /> : <Navigate to="/records" replace />} />
          <Route path="/account" element={<AccountPage />} />
          <Route path="*" element={<Navigate to="/records" replace />} />
        </Routes>
      </main>
    </div>
  )
}

/**
 * DnsNavLink is the DNS provider menu item. When the last sync failed it shows a warning, visible from every page.
 * The status is checked again on every navigation. Lookup failures (e.g. 503 when no provider is configured) show nothing.
 */
function DnsNavLink() {
  const { t } = useI18n()
  const { pathname } = useLocation()
  const status = useResource(() => api.get<SyncStatus>('/dns/status').catch(() => undefined), [pathname])
  const failing = (status.data?.consecutive_failures ?? 0) > 0
  return (
    <NavLink to="/dns">
      {t('nav.dns')}
      {failing && (
        <span className="nav-alert" role="img" aria-label={t('nav.syncFailedLabel')} title={t('nav.syncFailedTitle')}>
          !
        </span>
      )}
    </NavLink>
  )
}
