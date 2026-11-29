import type { ReactNode } from 'react'
import { locales, useI18n, type Locale } from '../i18n'
import type { Health, Role } from '../types'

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
  const { t } = useI18n()
  return loading ? <p className="muted">{t('app.loading')}</p> : null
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

export function HealthBadge({ health }: { health: Health }) {
  const { t, formatTime } = useI18n()
  const label = ['healthy', 'unhealthy', 'unknown'].includes(health.status)
    ? t(`health.${health.status}`)
    : health.status
  return (
    <span className={`badge badge-${health.status}`} title={health.message || formatTime(health.checked_at)}>
      <span className="dot" />
      {label}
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

/** LocaleSelect lets the user switch the UI language. */
export function LocaleSelect() {
  const { t, locale, setLocale } = useI18n()
  return (
    <select
      className="locale-select"
      aria-label={t('locale.label')}
      value={locale}
      onChange={(e) => setLocale(e.target.value as Locale)}
    >
      {locales.map((l) => (
        <option key={l.code} value={l.code} lang={l.code}>
          {l.name}
        </option>
      ))}
    </select>
  )
}
