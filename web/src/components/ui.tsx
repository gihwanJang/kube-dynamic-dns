import type { ReactNode } from 'react'
import type { Health, Role } from '../types'

export function formatTime(s?: string): string {
  if (!s) return '—'
  return new Date(s).toLocaleString()
}

export function PageHeader({ title, actions, children }: { title: string; actions?: ReactNode; children?: ReactNode }) {
  return (
    <header className="page-header">
      <div>
        <h1>{title}</h1>
        {children && <p className="muted">{children}</p>}
      </div>
      {actions && <div className="actions">{actions}</div>}
    </header>
  )
}

export function ErrorBox({ error }: { error?: string }) {
  if (!error) return null
  return (
    <div className="alert alert-error" role="alert">
      {error}
    </div>
  )
}

export function Loading({ loading }: { loading: boolean }) {
  return loading ? <p className="muted">불러오는 중…</p> : null
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="empty">{children}</p>
}

export function Card({ title, actions, children }: { title?: string; actions?: ReactNode; children: ReactNode }) {
  return (
    <section className="card">
      {(title || actions) && (
        <div className="card-header">
          {title && <h2>{title}</h2>}
          {actions && <div className="actions">{actions}</div>}
        </div>
      )}
      {children}
    </section>
  )
}

const healthLabel: Record<string, string> = { healthy: '정상', unhealthy: '비정상', unknown: '미확인' }

export function HealthBadge({ health }: { health: Health }) {
  return (
    <span className={`badge badge-${health.status}`} title={health.message || formatTime(health.checked_at)}>
      <span className="dot" />
      {healthLabel[health.status] ?? health.status}
    </span>
  )
}

export function RoleBadge({ role }: { role: Role }) {
  return <span className={`badge badge-role-${role}`}>{role}</span>
}

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </label>
  )
}
