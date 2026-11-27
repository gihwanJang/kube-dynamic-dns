import { useState, type FormEvent } from 'react'
import { api, ApiError } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, Loading, PageHeader, formatTime } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { recordTypes, type List, type ProviderRecord, type RecordType, type SyncResult, type SyncStatus } from '../types'

const managedMarker = 'managed-by: kube-dynamic-dns'

export function DnsPage() {
  const { can } = useAuth()
  const [notConfigured, setNotConfigured] = useState(false)
  const records = useResource(
    () =>
      api.get<List<ProviderRecord>>('/dns/records').catch((err) => {
        if (err instanceof ApiError && err.status === 503) setNotConfigured(true)
        throw err
      }),
    [],
  )
  const status = useResource(() => api.get<SyncStatus>('/dns/status'), [])
  const [editing, setEditing] = useState<ProviderRecord | 'new' | null>(null)
  const del = useAction()
  const reload = () => {
    records.reload()
    status.reload()
  }

  if (notConfigured) {
    return (
      <>
        <PageHeader title="DNS 벤더" />
        <Card>
          <Empty>
            DNS 벤더가 설정되지 않았습니다. 서버에 <code>CLOUDFLARE_API_TOKEN</code>과 <code>CLOUDFLARE_ZONE_ID</code>를 설정하세요.
          </Empty>
        </Card>
      </>
    )
  }

  const remove = (r: ProviderRecord) => {
    if (!confirm(`벤더 레코드 ${r.name} (${r.type} ${r.content})를 삭제할까요?`)) return
    void del.run(async () => {
      await api.del(`/dns/records/${r.id}`)
      reload()
    })
  }

  return (
    <>
      <PageHeader
        title="DNS 벤더"
        actions={
          <>
            <button className="btn" onClick={reload}>
              새로고침
            </button>
            {can('editor') && (
              <button className="btn btn-primary" onClick={() => setEditing(editing ? null : 'new')}>
                {editing ? '닫기' : '새 벤더 레코드'}
              </button>
            )}
          </>
        }
      >
        Cloudflare에 실제로 있는 레코드입니다. 동기화는 관리 표시(<code>{managedMarker}</code>)가 있는 레코드만 지웁니다.
      </PageHeader>
      {status.data && <SyncStatusCard status={status.data} />}
      {can('editor') && <SyncCard onApplied={reload} />}
      {editing && (
        <ProviderRecordForm
          record={editing === 'new' ? undefined : editing}
          onDone={() => {
            setEditing(null)
            reload()
          }}
        />
      )}
      <ErrorBox error={records.error || status.error || del.error} />
      <Loading loading={records.loading && !records.data} />
      {records.data && (
        <Card title="벤더 레코드">
          {records.data.items.length === 0 ? (
            <Empty>레코드가 없습니다.</Empty>
          ) : (
            <table>
              <thead>
                <tr>
                  <th>이름</th>
                  <th>타입</th>
                  <th>내용</th>
                  <th>TTL</th>
                  <th>관리</th>
                  {can('editor') && <th />}
                </tr>
              </thead>
              <tbody>
                {records.data.items.map((r) => (
                  <tr key={r.id}>
                    <td className="strong">{r.name}</td>
                    <td>
                      <span className="tag">{r.type}</span>
                    </td>
                    <td>
                      <code>{r.content}</code>
                    </td>
                    <td>{r.ttl === 1 ? 'auto' : r.ttl}</td>
                    <td>
                      {r.comment?.includes(managedMarker) ? (
                        <span className="badge badge-healthy">동기화</span>
                      ) : (
                        <span className="badge badge-unknown">수동</span>
                      )}
                    </td>
                    {can('editor') && (
                      <td className="right nowrap">
                        <button className="btn btn-ghost btn-sm" onClick={() => setEditing(r)}>
                          수정
                        </button>
                        <button className="btn btn-ghost btn-sm text-danger" onClick={() => remove(r)} disabled={del.busy}>
                          삭제
                        </button>
                      </td>
                    )}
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

/** 주기 동기화가 잘 돌고 있는지 보여 준다. 실패 중이면 마지막 오류를 그대로 보여 준다. */
function SyncStatusCard({ status }: { status: SyncStatus }) {
  const last = status.last_result
  let badge = { kind: 'healthy', label: '정상' }
  if (status.runs === 0) badge = { kind: 'unknown', label: '아직 실행 전' }
  else if (status.consecutive_failures > 0) badge = { kind: 'unhealthy', label: `실패 (연속 ${status.consecutive_failures}회)` }

  return (
    <Card
      title="동기화 상태"
      actions={
        <span className={`badge badge-${badge.kind}`}>
          <span className="dot" />
          {badge.label}
        </span>
      }
    >
      <ErrorBox error={status.last_error && `마지막 동기화 실패: ${status.last_error}`} />
      {status.dry_run && (
        <p className="muted small">
          <code>SYNC_DRY_RUN</code>이 켜져 있어 변경을 계산만 하고 적용하지 않습니다.
        </p>
      )}
      <dl className="details">
        <dt>마지막 실행</dt>
        <dd>{formatTime(status.last_run_at)}</dd>
        <dt>마지막 성공</dt>
        <dd>{formatTime(status.last_success_at)}</dd>
        <dt>실행 횟수</dt>
        <dd>
          {status.runs}회 (실패 {status.failures}회) <span className="muted small">서버 시작 이후</span>
        </dd>
        <dt>마지막 결과</dt>
        <dd>
          변경 {last.changes}건
          {last.failed_changes > 0 && <span className="text-danger"> (실패 {last.failed_changes}건)</span>}
          {last.unmanaged > 0 && ` · 건드리지 않은 수동 레코드 ${last.unmanaged}건`}
          {last.fail_open.length > 0 && ` · 모든 타겟이 비정상이라 유지: ${last.fail_open.join(', ')}`}
        </dd>
      </dl>
    </Card>
  )
}

function SyncCard({ onApplied }: { onApplied: () => void }) {
  const [result, setResult] = useState<SyncResult>()
  const { busy, error, run } = useAction()

  const sync = (dryRun: boolean) => {
    if (!dryRun && !confirm('지금 DNS 벤더에 변경을 적용할까요?')) return
    void run(async () => {
      try {
        setResult(await api.post<SyncResult>(`/dns/sync${dryRun ? '?dry_run=true' : ''}`))
      } finally {
        if (!dryRun) onApplied()
      }
    })
  }

  return (
    <Card
      title="동기화"
      actions={
        <>
          <button className="btn" onClick={() => sync(true)} disabled={busy}>
            미리 보기
          </button>
          <button className="btn btn-primary" onClick={() => sync(false)} disabled={busy}>
            지금 적용
          </button>
        </>
      }
    >
      <p className="muted small">주기 작업이 헬스체크 직후 자동으로 동기화합니다. 여기서는 바로 확인하거나 적용할 수 있습니다.</p>
      <ErrorBox error={error} />
      {result && (
        <>
          <p>
            <strong>{result.dry_run ? '계획' : '적용 결과'}</strong>: 변경 {result.changes.length}건
            {result.fail_open.length > 0 && ` · 모든 타겟이 비정상이라 유지: ${result.fail_open.join(', ')}`}
          </p>
          {result.changes.length > 0 && (
            <table>
              <thead>
                <tr>
                  <th>작업</th>
                  <th>레코드</th>
                  <th>사유</th>
                </tr>
              </thead>
              <tbody>
                {result.changes.map((c, i) => (
                  <tr key={i}>
                    <td>
                      <span className={`tag tag-${c.action}`}>{c.action}</span>
                    </td>
                    <td>
                      {c.record.name} {c.record.type} <code>{c.record.content}</code>
                    </td>
                    <td className="small">
                      {c.reason}
                      {c.error && <div className="text-danger">{c.error}</div>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </>
      )}
    </Card>
  )
}

function ProviderRecordForm({ record, onDone }: { record?: ProviderRecord; onDone: () => void }) {
  const [name, setName] = useState(record?.name ?? '')
  const [type, setType] = useState<RecordType>(record?.type ?? 'A')
  const [content, setContent] = useState(record?.content ?? '')
  const [ttl, setTtl] = useState(record?.ttl ?? 300)
  const [comment, setComment] = useState(record?.comment ?? '')
  const { busy, error, run } = useAction()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const body = { name, type, content, ttl, comment }
    void run(async () => {
      if (record) await api.put(`/dns/records/${record.id}`, body)
      else await api.post('/dns/records', body)
      onDone()
    })
  }

  return (
    <Card title={record ? `벤더 레코드 수정: ${record.name}` : '새 벤더 레코드'}>
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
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
        <Field label="내용" hint="A/AAAA는 IP, CNAME은 대상 도메인">
          <input value={content} onChange={(e) => setContent(e.target.value)} required />
        </Field>
        <Field label="TTL (초)" hint="1 = 자동">
          <input type="number" min={1} value={ttl} onChange={(e) => setTtl(Number(e.target.value))} required />
        </Field>
        <Field label="메모" hint="관리 표시를 넣으면 동기화가 관리합니다">
          <input value={comment} onChange={(e) => setComment(e.target.value)} />
        </Field>
        <div className="form-actions">
          <button className="btn btn-primary" disabled={busy}>
            {record ? '저장' : '만들기'}
          </button>
        </div>
      </form>
    </Card>
  )
}
