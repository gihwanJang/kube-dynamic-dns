import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, HealthBadge, Loading, PageHeader, formatTime } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { recordTypes, type DNSRecord, type List, type RecordType, type Target } from '../types'

/** A/AAAA 레코드에 연결할 수 있는 IP인지 (A ↔ IPv4, AAAA ↔ IPv6) */
function compatible(type: RecordType, ip: string): boolean {
  return ip.includes(':') === (type === 'AAAA')
}

export function RecordDetailPage() {
  const { id = '' } = useParams()
  const { can } = useAuth()
  const navigate = useNavigate()
  const record = useResource(() => api.get<DNSRecord>(`/records/${id}`), [id])
  const del = useAction()

  const remove = () => {
    if (!record.data || !confirm(`레코드 ${record.data.name}을(를) 삭제할까요? DNS 벤더에서도 다음 동기화 때 지워집니다.`)) return
    void del.run(async () => {
      await api.del(`/records/${id}`)
      navigate('/records')
    })
  }

  const r = record.data
  return (
    <>
      <PageHeader
        title={r?.name ?? '레코드'}
        actions={
          can('editor') &&
          r && (
            <button className="btn btn-danger" onClick={remove} disabled={del.busy}>
              삭제
            </button>
          )
        }
      >
        <Link to="/records">← 레코드 목록</Link>
      </PageHeader>
      <ErrorBox error={record.error || del.error} />
      <Loading loading={record.loading && !r} />
      {r && (
        <div className="stack">
          <RecordForm record={r} onSaved={record.reload} readOnly={!can('editor')} />
          {(r.type === 'A' || r.type === 'AAAA') && <LinkedTargets record={r} onChange={record.reload} readOnly={!can('editor')} />}
        </div>
      )}
    </>
  )
}

function RecordForm({ record, onSaved, readOnly }: { record: DNSRecord; onSaved: () => void; readOnly: boolean }) {
  const [name, setName] = useState(record.name)
  const [type, setType] = useState<RecordType>(record.type)
  const [value, setValue] = useState(record.value)
  const [ttl, setTtl] = useState(record.ttl)
  const { busy, error, run } = useAction()

  useEffect(() => {
    setName(record.name)
    setType(record.type)
    setValue(record.value)
    setTtl(record.ttl)
  }, [record])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      await api.put(`/records/${record.id}`, { name, type, value, ttl })
      onSaved()
    })
  }

  return (
    <Card title="설정">
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        <fieldset disabled={readOnly} className="contents">
          <Field label="이름">
            <input value={name} onChange={(e) => setName(e.target.value)} required />
          </Field>
          <Field label="타입">
            <select value={type} onChange={(e) => setType(e.target.value as RecordType)}>
              {recordTypes.map((t) => (
                <option key={t}>{t}</option>
              ))}
            </select>
          </Field>
          <Field label="값">
            <input value={value} onChange={(e) => setValue(e.target.value)} />
          </Field>
          <Field label="TTL (초)">
            <input type="number" min={1} value={ttl} onChange={(e) => setTtl(Number(e.target.value))} required />
          </Field>
        </fieldset>
        <div className="form-actions">
          <span className="muted small">
            생성 {formatTime(record.created_at)} · 수정 {formatTime(record.updated_at)}
          </span>
          {!readOnly && (
            <button className="btn btn-primary" disabled={busy}>
              저장
            </button>
          )}
        </div>
      </form>
    </Card>
  )
}

function LinkedTargets({ record, onChange, readOnly }: { record: DNSRecord; onChange: () => void; readOnly: boolean }) {
  const all = useResource(() => api.get<List<Target>>('/targets'), [record.targets.length])
  const [selected, setSelected] = useState('')
  const [newIp, setNewIp] = useState('')
  const { busy, error, run } = useAction()

  const linked = new Set(record.targets.map((t) => t.id))
  const candidates = (all.data?.items ?? []).filter((t) => !linked.has(t.id) && compatible(record.type, t.ip))

  const link = (targetId: string) => run(() => api.put(`/records/${record.id}/targets/${targetId}`)).then((ok) => ok && onChange())
  const unlink = (targetId: string) => run(() => api.del(`/records/${record.id}/targets/${targetId}`)).then((ok) => ok && onChange())

  const addIp = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      const t = await api.post<Target>('/targets', { ip: newIp })
      await api.put(`/records/${record.id}/targets/${t.id}`)
      setNewIp('')
      onChange()
    })
  }

  return (
    <Card title={`타겟 (${record.targets.length})`}>
      <ErrorBox error={error} />
      {record.targets.length === 0 ? (
        <Empty>연결된 타겟이 없습니다. 타겟이 없으면 DNS 벤더에 이 레코드가 만들어지지 않습니다.</Empty>
      ) : (
        <table>
          <thead>
            <tr>
              <th>IP</th>
              <th>상태</th>
              <th>DNS 포함</th>
              <th>출처</th>
              {!readOnly && <th />}
            </tr>
          </thead>
          <tbody>
            {record.targets.map((t) => (
              <tr key={t.id}>
                <td>
                  <Link to={`/targets/${t.id}`}>
                    <code>{t.ip}</code>
                  </Link>
                </td>
                <td>
                  <HealthBadge health={t.health} />
                </td>
                <td>{t.serving ? '예' : <span className="text-danger">제외</span>}</td>
                <td className="muted small">
                  {t.source_kind}
                  {t.source_id && ` · ${t.source_id}`}
                </td>
                {!readOnly && (
                  <td className="right">
                    <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => void unlink(t.id)}>
                      연결 해제
                    </button>
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {!readOnly && (
        <div className="inline-forms">
          <div className="inline-form">
            <select value={selected} onChange={(e) => setSelected(e.target.value)}>
              <option value="">기존 타겟 선택…</option>
              {candidates.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.ip} ({t.health.status})
                </option>
              ))}
            </select>
            <button
              className="btn"
              disabled={!selected || busy}
              onClick={() => void link(selected).then(() => setSelected(''))}
            >
              연결
            </button>
          </div>
          <form className="inline-form" onSubmit={addIp}>
            <input
              value={newIp}
              onChange={(e) => setNewIp(e.target.value)}
              placeholder={record.type === 'A' ? '새 IPv4 (예: 203.0.113.10)' : '새 IPv6 (예: 2001:db8::1)'}
              required
            />
            <button className="btn" disabled={busy}>
              IP 추가
            </button>
          </form>
        </div>
      )}
    </Card>
  )
}
