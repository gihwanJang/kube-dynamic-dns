import { NavLink, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { api } from './api'
import { useAuth } from './auth'
import { RoleBadge } from './components/ui'
import { useResource } from './hooks'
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

  if (loading) return <div className="splash">불러오는 중…</div>
  if (!user) return <LoginPage />

  return (
    <div className="layout">
      <aside className="sidebar">
        <div className="brand">
          <img src="/favicon.svg" alt="" width={24} height={24} />
          <span>kube-dynamic-dns</span>
        </div>
        <nav>
          <NavLink to="/records">레코드</NavLink>
          <NavLink to="/targets">타겟</NavLink>
          <DnsNavLink />
          <NavLink to="/history">이력</NavLink>
          {can('admin') && <NavLink to="/users">사용자</NavLink>}
        </nav>
        <div className="sidebar-footer">
          <NavLink to="/account" className="account-link">
            <span>{user.username}</span>
            <RoleBadge role={user.role} />
          </NavLink>
          <button className="btn btn-ghost btn-sm" onClick={() => void logout()}>
            로그아웃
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
 * DNS 벤더 메뉴. 마지막 동기화가 실패한 상태면 어느 화면에서든 보이도록 경고 표시를 붙인다.
 * 화면을 옮길 때마다 현황을 다시 확인한다. 벤더 미설정(503) 등 조회 실패는 표시 없이 넘어간다.
 */
function DnsNavLink() {
  const { pathname } = useLocation()
  const status = useResource(() => api.get<SyncStatus>('/dns/status').catch(() => undefined), [pathname])
  const failing = (status.data?.consecutive_failures ?? 0) > 0
  return (
    <NavLink to="/dns">
      DNS 벤더
      {failing && (
        <span className="nav-alert" role="img" aria-label="동기화 실패" title="마지막 DNS 동기화가 실패했습니다">
          !
        </span>
      )}
    </NavLink>
  )
}
