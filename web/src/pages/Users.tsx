import { useState, type FormEvent } from 'react'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, ErrorBox, Field, Loading, PageHeader, RoleBadge, formatTime } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { roles, type List, type Role, type User } from '../types'

const roleHelp: Record<Role, string> = {
  viewer: '조회만',
  editor: '레코드·타겟·헬스체크·DNS 변경, 동기화',
  admin: '사용자 관리 포함 전체',
}

export function UsersPage() {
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
    const password = prompt(`${u.username}의 새 비밀번호 (8자 이상). 이 사용자의 로그인 세션은 모두 끊깁니다.`)
    if (password) update(u, { password })
  }

  const remove = (u: User) => {
    if (!confirm(`사용자 ${u.username}을(를) 삭제할까요? API 토큰도 함께 삭제됩니다.`)) return
    void action.run(async () => {
      await api.del(`/users/${u.id}`)
      users.reload()
    })
  }

  return (
    <>
      <PageHeader
        title="사용자"
        actions={
          <button className="btn btn-primary" onClick={() => setCreating(!creating)}>
            {creating ? '닫기' : '새 사용자'}
          </button>
        }
      >
        역할: {roles.map((r) => `${r}(${roleHelp[r]})`).join(' · ')}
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
                <th>사용자</th>
                <th>역할</th>
                <th>상태</th>
                <th>생성</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {users.data.items.map((u) => {
                const self = u.id === me?.id
                return (
                  <tr key={u.id} className={u.disabled ? 'dimmed' : ''}>
                    <td className="strong">
                      {u.username} {self && <span className="muted small">(나)</span>}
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
                      {u.disabled ? <span className="badge badge-unhealthy">비활성</span> : <span className="badge badge-healthy">활성</span>}
                    </td>
                    <td className="muted small">{formatTime(u.created_at)}</td>
                    <td className="right nowrap">
                      {!self && (
                        <>
                          <button className="btn btn-ghost btn-sm" disabled={action.busy} onClick={() => update(u, { disabled: !u.disabled })}>
                            {u.disabled ? '활성화' : '비활성화'}
                          </button>
                          <button className="btn btn-ghost btn-sm" disabled={action.busy} onClick={() => resetPassword(u)}>
                            비밀번호 재설정
                          </button>
                          <button className="btn btn-ghost btn-sm text-danger" disabled={action.busy} onClick={() => remove(u)}>
                            삭제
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
  const { busy, error, run } = useAction()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      await api.post('/users', { username, password, role })
      onCreated()
    })
  }

  return (
    <Card title="새 사용자">
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        <Field label="사용자 이름" hint="3–32자, 영문 소문자·숫자·. _ -">
          <input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="off" required />
        </Field>
        <Field label="비밀번호" hint="8자 이상">
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" required />
        </Field>
        <Field label="역할" hint={roleHelp[role]}>
          <select value={role} onChange={(e) => setRole(e.target.value as Role)}>
            {roles.map((r) => (
              <option key={r}>{r}</option>
            ))}
          </select>
        </Field>
        <div className="form-actions">
          <button className="btn btn-primary" disabled={busy}>
            만들기
          </button>
        </div>
      </form>
    </Card>
  )
}
