import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, HealthBadge, Loading, PageHeader, formatTime } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { recordTypes, type DNSRecord, type List, type RecordType } from '../types'

export function RecordsPage() {
  const { can } = useAuth()
  const records = useResource(() => api.get<List<DNSRecord>>('/records'), [])
  const [creating, setCreating] = useState(false)

  return (
    <>
      <PageHeader
        title="레코드"
        actions={
          can('editor') && (
            <button className="btn btn-primary" onClick={() => setCreating(!creating)}>
              {creating ? '닫기' : '새 레코드'}
            </button>
          )
        }
      >
        이 서비스가 관리하는 DNS 레코드입니다. A/AAAA 레코드는 연결된 타겟 중 비정상이 아닌 IP로 DNS 벤더에 동기화됩니다.
      </PageHeader>
      {creating && <NewRecordForm />}
      <ErrorBox error={records.error} />
      <Loading loading={records.loading && !records.data} />
      {records.data && (
        <Card>
          {records.data.items.length === 0 ? (
            <Empty>레코드가 없습니다.</Empty>
          ) : (
            <table>
              <thead>
                <tr>
                  <th>이름</th>
                  <th>타입</th>
                  <th>TTL</th>
                  <th>타겟</th>
                  <th>수정</th>
                </tr>
              </thead>
              <tbody>
                {records.data.items.map((r) => (
                  <tr key={r.id}>
                    <td>
                      <Link to={`/records/${r.id}`} className="strong">
                        {r.name}
                      </Link>
                      {r.value && <div className="muted small">{r.value}</div>}
                    </td>
                    <td>
                      <span className="tag">{r.type}</span>
                    </td>
                    <td>{r.ttl}</td>
                    <td>
                      <div className="chips">
                        {r.targets.length === 0 && <span className="muted">—</span>}
                        {r.targets.map((t) => (
                          <Link key={t.id} to={`/targets/${t.id}`} className="chip">
                            <code>{t.ip}</code>
                            <HealthBadge health={t.health} />
                          </Link>
                        ))}
                      </div>
                    </td>
                    <td className="muted small">{formatTime(r.updated_at)}</td>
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

function NewRecordForm() {
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [type, setType] = useState<RecordType>('A')
  const [value, setValue] = useState('')
  const [ttl, setTtl] = useState(300)
  const { busy, error, run } = useAction()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      const r = await api.post<DNSRecord>('/records', { name, type, value, ttl })
      navigate(`/records/${r.id}`)
    })
  }

  return (
    <Card title="새 레코드">
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        <Field label="이름">
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder="api.example.com" required />
        </Field>
        <Field label="타입">
          <select value={type} onChange={(e) => setType(e.target.value as RecordType)}>
            {recordTypes.map((t) => (
              <option key={t}>{t}</option>
            ))}
          </select>
        </Field>
        <Field label="값" hint="CNAME 대상 등 타입별 부가 정보 (A/AAAA는 비움)">
          <input value={value} onChange={(e) => setValue(e.target.value)} />
        </Field>
        <Field label="TTL (초)">
          <input type="number" min={1} value={ttl} onChange={(e) => setTtl(Number(e.target.value))} required />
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
