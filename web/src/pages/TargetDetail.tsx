import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, HealthBadge, Loading, PageHeader, formatTime } from '../components/ui'
import { useAction, useResource } from '../hooks'
import type { DNSRecord, Health, HealthCheck, HealthCheckKind, List, Target } from '../types'

export function TargetDetailPage() {
  const { id = '' } = useParams()
  const { can } = useAuth()
  const navigate = useNavigate()
  const target = useResource(() => api.get<Target>(`/targets/${id}`), [id])
  const records = useResource(() => api.get<List<DNSRecord>>(`/targets/${id}/records`), [id])
  const del = useAction()

  const remove = () => {
    if (!target.data || !confirm(`타겟 ${target.data.ip}을(를) 삭제할까요? 연결된 레코드에서도 빠집니다.`)) return
    void del.run(async () => {
      await api.del(`/targets/${id}`)
      navigate('/targets')
    })
  }

  const t = target.data
  return (
    <>
      <PageHeader
        title={t?.ip ?? '타겟'}
        actions={
          can('editor') &&
          t && (
            <button className="btn btn-danger" onClick={remove} disabled={del.busy}>
              삭제
            </button>
          )
        }
      >
        <Link to="/targets">← 타겟 목록</Link>
      </PageHeader>
      <ErrorBox error={target.error || del.error} />
      <Loading loading={target.loading && !t} />
      {t && (
        <div className="stack">
          <Card title="상태">
            <dl className="details">
              <dt>헬스</dt>
              <dd>
                <HealthBadge health={t.health} />
                {t.health.message && <span className="small text-danger"> {t.health.message}</span>}
              </dd>
              <dt>DNS 포함</dt>
              <dd>{t.serving ? '예' : '아니오 (비정상)'}</dd>
              <dt>마지막 검사</dt>
              <dd>{formatTime(t.health.checked_at)}</dd>
              <dt>출처</dt>
              <dd>
                {t.source_kind}
                {t.source_id && ` · ${t.source_id}`}
              </dd>
              <dt>생성</dt>
              <dd>{formatTime(t.created_at)}</dd>
            </dl>
          </Card>
          <HealthCheckCard target={t} onChange={target.reload} readOnly={!can('editor')} />
          <Card title="연결된 레코드">
            <ErrorBox error={records.error} />
            {records.data &&
              (records.data.items.length === 0 ? (
                <Empty>이 타겟을 쓰는 레코드가 없습니다.</Empty>
              ) : (
                <ul className="plain-list">
                  {records.data.items.map((r) => (
                    <li key={r.id}>
                      <Link to={`/records/${r.id}`}>{r.name}</Link> <span className="tag">{r.type}</span>
                    </li>
                  ))}
                </ul>
              ))}
          </Card>
        </div>
      )}
    </>
  )
}

const kinds: HealthCheckKind[] = ['tcp', 'http', 'https', 'grpc']

function HealthCheckCard({ target, onChange, readOnly }: { target: Target; onChange: () => void; readOnly: boolean }) {
  const [spec, setSpec] = useState<HealthCheck>(target.health_check ?? { kind: 'tcp', port: 443 })
  const [result, setResult] = useState<Health>()
  const { busy, error, run } = useAction()

  useEffect(() => setSpec(target.health_check ?? { kind: 'tcp', port: 443 }), [target])

  const set = <K extends keyof HealthCheck>(key: K, value: HealthCheck[K]) => setSpec((s) => ({ ...s, [key]: value }))
  const isHttp = spec.kind === 'http' || spec.kind === 'https'
  const isGrpc = spec.kind === 'grpc'
  const usesTls = spec.kind === 'https' || (isGrpc && spec.tls)

  const save = (e: FormEvent) => {
    e.preventDefault()
    // 방식에 맞지 않는 필드는 보내지 않는다 (서버가 400으로 거부)
    const body: HealthCheck = { kind: spec.kind, port: spec.port, host: spec.host || undefined, timeout: spec.timeout || undefined }
    if (isHttp) {
      body.path = spec.path || undefined
      body.expected_status = spec.expected_status || undefined
    }
    if (isGrpc) {
      body.service = spec.service || undefined
      body.tls = spec.tls || undefined
    }
    if (usesTls) body.insecure_skip_verify = spec.insecure_skip_verify || undefined
    void run(async () => {
      await api.put(`/targets/${target.id}/health-check`, body)
      setResult(undefined)
      onChange()
    })
  }

  const clear = () =>
    void run(async () => {
      await api.del(`/targets/${target.id}/health-check`)
      onChange()
    })

  const check = () =>
    void run(async () => {
      setResult(await api.post<Health>(`/targets/${target.id}/health-check/run`))
      onChange()
    })

  return (
    <Card
      title="헬스체크"
      actions={
        !readOnly &&
        target.health_check && (
          <button className="btn" onClick={check} disabled={busy}>
            지금 검사
          </button>
        )
      }
    >
      <ErrorBox error={error} />
      {result && (
        <div className={`alert ${result.status === 'healthy' ? 'alert-ok' : 'alert-error'}`}>
          검사 결과: <HealthBadge health={result} /> {result.message} — DNS 반영은 다음 주기 동기화 때 됩니다.
        </div>
      )}
      {!target.health_check && <p className="muted">헬스체크가 없으면 항상 DNS에 포함됩니다.</p>}
      <form className="form-grid" onSubmit={save}>
        <fieldset disabled={readOnly} className="contents">
          <Field label="방식">
            <select value={spec.kind} onChange={(e) => set('kind', e.target.value as HealthCheckKind)}>
              {kinds.map((k) => (
                <option key={k}>{k}</option>
              ))}
            </select>
          </Field>
          <Field label="포트">
            <input type="number" min={1} max={65535} value={spec.port} onChange={(e) => set('port', Number(e.target.value))} required />
          </Field>
          {isHttp && (
            <>
              <Field label="경로" hint="기본 /">
                <input value={spec.path ?? ''} onChange={(e) => set('path', e.target.value)} placeholder="/healthz" />
              </Field>
              <Field label="기대 응답 코드" hint="비우면 200–399">
                <input
                  type="number"
                  min={100}
                  max={599}
                  value={spec.expected_status ?? ''}
                  onChange={(e) => set('expected_status', e.target.value ? Number(e.target.value) : undefined)}
                />
              </Field>
            </>
          )}
          {isGrpc && (
            <Field label="서비스" hint="비우면 서버 전체">
              <input value={spec.service ?? ''} onChange={(e) => set('service', e.target.value)} />
            </Field>
          )}
          {spec.kind !== 'tcp' && (
            <Field label="Host" hint="Host 헤더·SNI (Istio Gateway 등)">
              <input value={spec.host ?? ''} onChange={(e) => set('host', e.target.value)} placeholder="api.example.com" />
            </Field>
          )}
          <Field label="제한 시간" hint="예: 3s, 500ms (기본 5s)">
            <input value={spec.timeout ?? ''} onChange={(e) => set('timeout', e.target.value)} placeholder="5s" />
          </Field>
          {isGrpc && (
            <label className="check">
              <input type="checkbox" checked={!!spec.tls} onChange={(e) => set('tls', e.target.checked)} /> TLS 사용
            </label>
          )}
          {usesTls && (
            <label className="check">
              <input
                type="checkbox"
                checked={!!spec.insecure_skip_verify}
                onChange={(e) => set('insecure_skip_verify', e.target.checked)}
              />{' '}
              인증서 검증 생략
            </label>
          )}
        </fieldset>
        {!readOnly && (
          <div className="form-actions">
            {target.health_check && (
              <button type="button" className="btn btn-ghost" onClick={clear} disabled={busy}>
                헬스체크 해제
              </button>
            )}
            <button className="btn btn-primary" disabled={busy}>
              저장
            </button>
          </div>
        )}
      </form>
    </Card>
  )
}
