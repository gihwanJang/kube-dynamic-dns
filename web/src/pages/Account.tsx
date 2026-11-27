import { useState, type FormEvent } from 'react'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, PageHeader, RoleBadge, formatTime } from '../components/ui'
import { useAction, useResource } from '../hooks'
import type { APIToken, List } from '../types'

export function AccountPage() {
  // App은 로그인한 뒤에만 페이지를 그린다
  const user = useAuth().user!
  return (
    <>
      <PageHeader title="내 계정">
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
  const { busy, error, setError, run } = useAction()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setDone(false)
    if (next !== confirmNext) {
      setError('새 비밀번호가 서로 다릅니다.')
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
    <Card title="비밀번호 변경">
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        {done && <div className="alert alert-ok">비밀번호를 바꿨습니다. 다른 곳의 로그인은 모두 끊겼습니다.</div>}
        {/* 비밀번호 관리자가 어느 계정인지 알 수 있도록 */}
        <input type="text" autoComplete="username" value={username} readOnly hidden />
        <Field label="현재 비밀번호">
          <input type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} required />
        </Field>
        <Field label="새 비밀번호" hint="8자 이상">
          <input type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} required />
        </Field>
        <Field label="새 비밀번호 확인">
          <input type="password" autoComplete="new-password" value={confirmNext} onChange={(e) => setConfirmNext(e.target.value)} required />
        </Field>
        <div className="form-actions">
          <button className="btn btn-primary" disabled={busy}>
            변경
          </button>
        </div>
      </form>
    </Card>
  )
}

const expiries = [
  { label: '만료 없음', value: '' },
  { label: '30일', value: '720h' },
  { label: '90일', value: '2160h' },
  { label: '1년', value: '8760h' },
]

function TokensCard() {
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

  const revoke = (t: APIToken) => {
    if (!confirm(`토큰 ${t.name}을(를) 폐기할까요? 이 토큰을 쓰는 자동화는 더 이상 동작하지 않습니다.`)) return
    void run(async () => {
      await api.del(`/auth/tokens/${t.id}`)
      tokens.reload()
    })
  }

  return (
    <Card title="API 토큰">
      <p className="muted small">
        자동화(CI, 스크립트)에서 <code>Authorization: Bearer &lt;토큰&gt;</code>으로 API를 호출할 때 씁니다. 토큰은 내 역할로 동작합니다.
      </p>
      <ErrorBox error={error || tokens.error} />
      {secret && (
        <div className="alert alert-ok secret">
          <div>새 토큰입니다. 지금만 볼 수 있으니 안전한 곳에 저장하세요.</div>
          <code>{secret}</code>
          <div>
            <button className="btn btn-sm" onClick={() => void navigator.clipboard?.writeText(secret)}>
              복사
            </button>{' '}
            <button className="btn btn-ghost btn-sm" onClick={() => setSecret('')}>
              닫기
            </button>
          </div>
        </div>
      )}
      <form className="inline-form" onSubmit={create}>
        <input value={name} onChange={(e) => setName(e.target.value)} placeholder="토큰 이름 (예: github-actions)" maxLength={64} required />
        <select value={expiresIn} onChange={(e) => setExpiresIn(e.target.value)}>
          {expiries.map((x) => (
            <option key={x.label} value={x.value}>
              {x.label}
            </option>
          ))}
        </select>
        <button className="btn btn-primary" disabled={busy}>
          발급
        </button>
      </form>
      {tokens.data &&
        (tokens.data.items.length === 0 ? (
          <Empty>발급한 토큰이 없습니다.</Empty>
        ) : (
          <table>
            <thead>
              <tr>
                <th>이름</th>
                <th>토큰</th>
                <th>마지막 사용</th>
                <th>만료</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {tokens.data.items.map((t) => (
                <tr key={t.id}>
                  <td className="strong">{t.name}</td>
                  <td>
                    <code>{t.hint}</code>
                  </td>
                  <td className="small muted">{formatTime(t.last_used_at)}</td>
                  <td className="small muted">{t.expires_at ? formatTime(t.expires_at) : '없음'}</td>
                  <td className="right">
                    <button className="btn btn-ghost btn-sm text-danger" onClick={() => revoke(t)} disabled={busy}>
                      폐기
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
