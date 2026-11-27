import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, HealthBadge, Loading, PageHeader, formatTime } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { sourceKinds, type List, type SourceKind, type Target } from '../types'

export function TargetsPage() {
  const { can } = useAuth()
  const targets = useResource(() => api.get<List<Target>>('/targets'), [])
  const [creating, setCreating] = useState(false)

  return (
    <>
      <PageHeader
        title="타겟"
        actions={
          <>
            <button className="btn" onClick={targets.reload}>
              새로고침
            </button>
            {can('editor') && (
              <button className="btn btn-primary" onClick={() => setCreating(!creating)}>
                {creating ? '닫기' : '새 타겟'}
              </button>
            )}
          </>
        }
      >
        레코드가 가리키는 공인 IP입니다. 헬스체크가 비정상인 타겟은 DNS에서 제외됩니다 (모두 비정상이면 전부 유지).
      </PageHeader>
      {creating && <NewTargetForm />}
      <ErrorBox error={targets.error} />
      <Loading loading={targets.loading && !targets.data} />
      {targets.data && (
        <Card>
          {targets.data.items.length === 0 ? (
            <Empty>타겟이 없습니다.</Empty>
          ) : (
            <table>
              <thead>
                <tr>
                  <th>IP</th>
                  <th>상태</th>
                  <th>헬스체크</th>
                  <th>출처</th>
                  <th>마지막 검사</th>
                </tr>
              </thead>
              <tbody>
                {targets.data.items.map((t) => (
                  <tr key={t.id}>
                    <td>
                      <Link to={`/targets/${t.id}`}>
                        <code className="strong">{t.ip}</code>
                      </Link>
                    </td>
                    <td>
                      <HealthBadge health={t.health} />
                      {t.health.message && <div className="small text-danger">{t.health.message}</div>}
                    </td>
                    <td className="small">
                      {t.health_check ? (
                        <code>
                          {t.health_check.kind}:{t.health_check.port}
                          {t.health_check.path ?? ''}
                        </code>
                      ) : (
                        <span className="muted">없음</span>
                      )}
                    </td>
                    <td className="muted small">
                      {t.source_kind}
                      {t.source_id && ` · ${t.source_id}`}
                    </td>
                    <td className="muted small">{formatTime(t.health.checked_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </Card>
      )}
    </>
  )
}

function NewTargetForm() {
  const navigate = useNavigate()
  const [ip, setIp] = useState('')
  const [sourceKind, setSourceKind] = useState<SourceKind>('external')
  const [sourceId, setSourceId] = useState('')
  const { busy, error, run } = useAction()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      const t = await api.post<Target>('/targets', { ip, source_kind: sourceKind, source_id: sourceId })
      navigate(`/targets/${t.id}`)
    })
  }

  return (
    <Card title="새 타겟">
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        <Field label="IP" hint="같은 IP가 이미 있으면 기존 타겟으로 이동합니다">
          <input value={ip} onChange={(e) => setIp(e.target.value)} placeholder="203.0.113.10" required />
        </Field>
        <Field label="출처">
          <select value={sourceKind} onChange={(e) => setSourceKind(e.target.value as SourceKind)}>
            {sourceKinds.map((k) => (
              <option key={k}>{k}</option>
            ))}
          </select>
        </Field>
        <Field label="출처 ID" hint="예: K8s 노드 이름">
          <input value={sourceId} onChange={(e) => setSourceId(e.target.value)} />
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
