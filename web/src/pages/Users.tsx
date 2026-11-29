import { useState, type FormEvent } from 'react'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, ErrorBox, Field, Loading, PageHeader, RoleBadge } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { useI18n, type MessageKey } from '../i18n'
import { roles, type List, type Role, type User } from '../types'

const roleHelp: Record<Role, MessageKey> = {
  viewer: 'users.role.viewer',
  editor: 'users.role.editor',
  admin: 'users.role.admin',
}

export function UsersPage() {
  const { t, formatTime } = useI18n()
  const { user: me } = useAuth()
  const users = useResource(() => api.get<List<User>>('/users'), [])
  const action = useAction()
  const [creating, setCreating] = useState(false)

  const update = (u: User, body: Partial<{ role: Role; disabled: boolean; password: string }>) =>
    void action.run(async () => {
      await api.patch(`/users/${u.id}`, body)
      users.reload()
    })

  const resetPassword = (u: User) => {
    const password = prompt(t('users.resetPasswordPrompt', { name: u.username }))
    if (password) update(u, { password })
  }

  const remove = (u: User) => {
    if (!confirm(t('users.deleteConfirm', { name: u.username }))) return
    void action.run(async () => {
      await api.del(`/users/${u.id}`)
      users.reload()
    })
  }

  return (
    <>
      <PageHeader
        title={t('users.title')}
        actions={
          <button className="btn btn-primary" onClick={() => setCreating(!creating)}>
            {creating ? t('users.close') : t('users.new')}
          </button>
        }
      >
        {t('users.rolesLabel', { roles: roles.map((r) => `${r}(${t(roleHelp[r])})`).join(' · ') })}
      </PageHeader>
      {creating && (
        <NewUserForm
          onCreated={() => {
            setCreating(false)
            users.reload()
          }}
        />
      )}
      <ErrorBox error={users.error || action.error} />
      <Loading loading={users.loading && !users.data} />
      {users.data && (
        <Card>
          <table>
            <thead>
              <tr>
                <th>{t('users.col.user')}</th>
                <th>{t('users.col.role')}</th>
                <th>{t('users.col.status')}</th>
                <th>{t('users.col.created')}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {users.data.items.map((u) => {
                const self = u.id === me?.id
                return (
                  <tr key={u.id} className={u.disabled ? 'dimmed' : ''}>
                    <td className="strong">
                      {u.username} {self && <span className="muted small">{t('users.me')}</span>}
                    </td>
                    <td>
                      {self ? (
                        <RoleBadge role={u.role} />
                      ) : (
                        <select value={u.role} disabled={action.busy} onChange={(e) => update(u, { role: e.target.value as Role })}>
                          {roles.map((r) => (
                            <option key={r}>{r}</option>
                          ))}
                        </select>
                      )}
                    </td>
                    <td>
                      {u.disabled ? <span className="badge badge-unhealthy">{t('users.disabled')}</span> : <span className="badge badge-healthy">{t('users.enabled')}</span>}
                    </td>
                    <td className="muted small">{formatTime(u.created_at)}</td>
                    <td className="right nowrap">
                      {!self && (
                        <>
                          <button className="btn btn-ghost btn-sm" disabled={action.busy} onClick={() => update(u, { disabled: !u.disabled })}>
                            {u.disabled ? t('users.enable') : t('users.disable')}
                          </button>
                          <button className="btn btn-ghost btn-sm" disabled={action.busy} onClick={() => resetPassword(u)}>
                            {t('users.resetPassword')}
                          </button>
                          <button className="btn btn-ghost btn-sm text-danger" disabled={action.busy} onClick={() => remove(u)}>
                            {t('common.delete')}
                          </button>
                        </>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </Card>
      )}
    </>
  )
}

function NewUserForm({ onCreated }: { onCreated: () => void }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [role, setRole] = useState<Role>('viewer')
  const { t } = useI18n()
  const { busy, error, run } = useAction()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      await api.post('/users', { username, password, role })
      onCreated()
    })
  }

  return (
    <Card title={t('users.new')}>
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        <Field label={t('users.form.username')} hint={t('users.form.usernameHint')}>
          <input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="off" required />
        </Field>
        <Field label={t('users.form.password')} hint={t('users.form.passwordHint')}>
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" required />
        </Field>
        <Field label={t('users.form.role')} hint={t(roleHelp[role])}>
          <select value={role} onChange={(e) => setRole(e.target.value as Role)}>
            {roles.map((r) => (
              <option key={r}>{r}</option>
            ))}
          </select>
        </Field>
        <div className="form-actions">
          <button className="btn btn-primary" disabled={busy}>
            {t('common.create')}
          </button>
        </div>
      </form>
    </Card>
  )
}
