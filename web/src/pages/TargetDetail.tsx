import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, HealthBadge, Loading, PageHeader } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { useI18n } from '../i18n'
import type { DNSRecord, Health, HealthCheck, HealthCheckKind, List, Target } from '../types'

export function TargetDetailPage() {
  const { id = '' } = useParams()
  const { can } = useAuth()
  const { t, formatTime } = useI18n()
  const navigate = useNavigate()
  const target = useResource(() => api.get<Target>(`/targets/${id}`), [id])
  const records = useResource(() => api.get<List<DNSRecord>>(`/targets/${id}/records`), [id])
  const del = useAction()

  const remove = () => {
    if (!target.data || !confirm(t('targets.detail.deleteConfirm', { ip: target.data.ip }))) return
    void del.run(async () => {
      await api.del(`/targets/${id}`)
      navigate('/targets')
    })
  }

  const current = target.data
  return (
    <>
      <PageHeader
        title={current?.ip ?? t('targets.title')}
        actions={
          can('editor') &&
          current && (
            <button className="btn btn-danger" onClick={remove} disabled={del.busy}>
              {t('common.delete')}
            </button>
          )
        }
      >
        <Link to="/targets">{t('targets.detail.backToList')}</Link>
      </PageHeader>
      <ErrorBox error={target.error || del.error} />
      <Loading loading={target.loading && !current} />
      {current && (
        <div className="stack">
          <Card title={t('targets.detail.status')}>
            <dl className="details">
              <dt>{t('targets.detail.health')}</dt>
              <dd>
                <HealthBadge health={current.health} />
                {current.health.message && <span className="small text-danger"> {current.health.message}</span>}
              </dd>
              <dt>{t('targets.detail.serving')}</dt>
              <dd>{current.serving ? t('targets.detail.servingYes') : t('targets.detail.servingNo')}</dd>
              <dt>{t('targets.detail.lastCheck')}</dt>
              <dd>{formatTime(current.health.checked_at)}</dd>
              <dt>{t('targets.detail.source')}</dt>
              <dd>
                {current.source_kind}
                {current.source_id && ` · ${current.source_id}`}
              </dd>
              <dt>{t('targets.detail.created')}</dt>
              <dd>{formatTime(current.created_at)}</dd>
            </dl>
          </Card>
          <HealthCheckCard target={current} onChange={target.reload} readOnly={!can('editor')} />
          <Card title={t('targets.detail.records')}>
            <ErrorBox error={records.error} />
            {records.data &&
              (records.data.items.length === 0 ? (
                <Empty>{t('targets.detail.noRecords')}</Empty>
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
  const { t } = useI18n()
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
    // Don't send fields that don't apply to the method (the server rejects them with 400)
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
      title={t('targets.hc.title')}
      actions={
        !readOnly &&
        target.health_check && (
          <button className="btn" onClick={check} disabled={busy}>
            {t('targets.hc.runNow')}
          </button>
        )
      }
    >
      <ErrorBox error={error} />
      {result && (
        <div className={`alert ${result.status === 'healthy' ? 'alert-ok' : 'alert-error'}`}>
          {t('targets.hc.resultLabel')} <HealthBadge health={result} /> {result.message} {t('targets.hc.resultNote')}
        </div>
      )}
      {!target.health_check && <p className="muted">{t('targets.hc.none')}</p>}
      <form className="form-grid" onSubmit={save}>
        <fieldset disabled={readOnly} className="contents">
          <Field label={t('targets.hc.kind')}>
            <select value={spec.kind} onChange={(e) => set('kind', e.target.value as HealthCheckKind)}>
              {kinds.map((k) => (
                <option key={k}>{k}</option>
              ))}
            </select>
          </Field>
          <Field label={t('targets.hc.port')}>
            <input type="number" min={1} max={65535} value={spec.port} onChange={(e) => set('port', Number(e.target.value))} required />
          </Field>
          {isHttp && (
            <>
              <Field label={t('targets.hc.path')} hint={t('targets.hc.pathHint')}>
                <input value={spec.path ?? ''} onChange={(e) => set('path', e.target.value)} placeholder="/healthz" />
              </Field>
              <Field label={t('targets.hc.expectedStatus')} hint={t('targets.hc.expectedStatusHint')}>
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
            <Field label={t('targets.hc.service')} hint={t('targets.hc.serviceHint')}>
              <input value={spec.service ?? ''} onChange={(e) => set('service', e.target.value)} />
            </Field>
          )}
          {spec.kind !== 'tcp' && (
            <Field label={t('targets.hc.host')} hint={t('targets.hc.hostHint')}>
              <input value={spec.host ?? ''} onChange={(e) => set('host', e.target.value)} placeholder="api.example.com" />
            </Field>
          )}
          <Field label={t('targets.hc.timeout')} hint={t('targets.hc.timeoutHint')}>
            <input value={spec.timeout ?? ''} onChange={(e) => set('timeout', e.target.value)} placeholder="5s" />
          </Field>
          {isGrpc && (
            <label className="check">
              <input type="checkbox" checked={!!spec.tls} onChange={(e) => set('tls', e.target.checked)} /> {t('targets.hc.tls')}
            </label>
          )}
          {usesTls && (
            <label className="check">
              <input
                type="checkbox"
                checked={!!spec.insecure_skip_verify}
                onChange={(e) => set('insecure_skip_verify', e.target.checked)}
              />{' '}
              {t('targets.hc.insecureSkipVerify')}
            </label>
          )}
        </fieldset>
        {!readOnly && (
          <div className="form-actions">
            {target.health_check && (
              <button type="button" className="btn btn-ghost" onClick={clear} disabled={busy}>
                {t('targets.hc.clear')}
              </button>
            )}
            <button className="btn btn-primary" disabled={busy}>
              {t('common.save')}
            </button>
          </div>
        )}
      </form>
    </Card>
  )
}
