import { useState, type FormEvent } from 'react'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, PageHeader, RoleBadge } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { useI18n, type MessageKey } from '../i18n'
import type { APIToken, List } from '../types'

export function AccountPage() {
  const { t } = useI18n()
  // App renders pages only after sign-in
  const user = useAuth().user!
  return (
    <>
      <PageHeader title={t('account.title')}>
        {user.username} <RoleBadge role={user.role} />
      </PageHeader>
      <div className="stack">
        <PasswordCard username={user.username} />
        <TokensCard />
      </div>
    </>
  )
}

function PasswordCard({ username }: { username: string }) {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirmNext, setConfirmNext] = useState('')
  const [done, setDone] = useState(false)
  const { t } = useI18n()
  const { busy, error, setError, run } = useAction()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setDone(false)
    if (next !== confirmNext) {
      setError(t('account.password.mismatch'))
      return
    }
    void run(async () => {
      await api.put('/auth/password', { current_password: current, new_password: next })
      setCurrent('')
      setNext('')
      setConfirmNext('')
      setDone(true)
    })
  }

  return (
    <Card title={t('account.password.title')}>
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        {done && <div className="alert alert-ok">{t('account.password.done')}</div>}
        {/* So password managers know which account this is */}
        <input type="text" autoComplete="username" value={username} readOnly hidden />
        <Field label={t('account.password.current')}>
          <input type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} required />
        </Field>
        <Field label={t('account.password.new')} hint={t('account.password.newHint')}>
          <input type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} required />
        </Field>
        <Field label={t('account.password.confirm')}>
          <input type="password" autoComplete="new-password" value={confirmNext} onChange={(e) => setConfirmNext(e.target.value)} required />
        </Field>
        <div className="form-actions">
          <button className="btn btn-primary" disabled={busy}>
            {t('account.password.submit')}
          </button>
        </div>
      </form>
    </Card>
  )
}

const expiries: { label: MessageKey; value: string }[] = [
  { label: 'account.tokens.expiry.never', value: '' },
  { label: 'account.tokens.expiry.30d', value: '720h' },
  { label: 'account.tokens.expiry.90d', value: '2160h' },
  { label: 'account.tokens.expiry.1y', value: '8760h' },
]

function TokensCard() {
  const { t, formatTime } = useI18n()
  const tokens = useResource(() => api.get<List<APIToken>>('/auth/tokens'), [])
  const [name, setName] = useState('')
  const [expiresIn, setExpiresIn] = useState('2160h')
  const [secret, setSecret] = useState('')
  const { busy, error, run } = useAction()

  const create = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      const res = await api.post<{ token: APIToken; secret: string }>('/auth/tokens', { name, expires_in: expiresIn || undefined })
      setSecret(res.secret)
      setName('')
      tokens.reload()
    })
  }

  const revoke = (tok: APIToken) => {
    if (!confirm(t('account.tokens.revokeConfirm', { name: tok.name }))) return
    void run(async () => {
      await api.del(`/auth/tokens/${tok.id}`)
      tokens.reload()
    })
  }

  return (
    <Card title={t('account.tokens.title')}>
      <p className="muted small">
        {t('account.tokens.introBefore')}
        <code>{t('account.tokens.introHeader')}</code>
        {t('account.tokens.introAfter')}
      </p>
      <ErrorBox error={error || tokens.error} />
      {secret && (
        <div className="alert alert-ok secret">
          <div>{t('account.tokens.secretNotice')}</div>
          <code>{secret}</code>
          <div>
            <button className="btn btn-sm" onClick={() => void navigator.clipboard?.writeText(secret)}>
              {t('account.tokens.copy')}
            </button>{' '}
            <button className="btn btn-ghost btn-sm" onClick={() => setSecret('')}>
              {t('account.tokens.close')}
            </button>
          </div>
        </div>
      )}
      <form className="inline-form" onSubmit={create}>
        <input value={name} onChange={(e) => setName(e.target.value)} placeholder={t('account.tokens.namePlaceholder')} maxLength={64} required />
        <select value={expiresIn} onChange={(e) => setExpiresIn(e.target.value)}>
          {expiries.map((x) => (
            <option key={x.label} value={x.value}>
              {t(x.label)}
            </option>
          ))}
        </select>
        <button className="btn btn-primary" disabled={busy}>
          {t('account.tokens.issue')}
        </button>
      </form>
      {tokens.data &&
        (tokens.data.items.length === 0 ? (
          <Empty>{t('account.tokens.empty')}</Empty>
        ) : (
          <table>
            <thead>
              <tr>
                <th>{t('account.tokens.col.name')}</th>
                <th>{t('account.tokens.col.token')}</th>
                <th>{t('account.tokens.col.lastUsed')}</th>
                <th>{t('account.tokens.col.expires')}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {tokens.data.items.map((tok) => (
                <tr key={tok.id}>
                  <td className="strong">{tok.name}</td>
                  <td>
                    <code>{tok.hint}</code>
                  </td>
                  <td className="small muted">{formatTime(tok.last_used_at)}</td>
                  <td className="small muted">{tok.expires_at ? formatTime(tok.expires_at) : t('common.none')}</td>
                  <td className="right">
                    <button className="btn btn-ghost btn-sm text-danger" onClick={() => revoke(tok)} disabled={busy}>
                      {t('account.tokens.revoke')}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        ))}
    </Card>
  )
}
