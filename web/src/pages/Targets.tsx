import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, HealthBadge, Loading, PageHeader } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { useI18n } from '../i18n'
import { sourceKinds, type List, type SourceKind, type Target } from '../types'

export function TargetsPage() {
  const { can } = useAuth()
  const { t, formatTime } = useI18n()
  const targets = useResource(() => api.get<List<Target>>('/targets'), [])
  const [creating, setCreating] = useState(false)

  return (
    <>
      <PageHeader
        title={t('targets.title')}
        actions={
          <>
            <button className="btn" onClick={targets.reload}>
              {t('common.refresh')}
            </button>
            {can('editor') && (
              <button className="btn btn-primary" onClick={() => setCreating(!creating)}>
                {creating ? t('targets.close') : t('targets.new')}
              </button>
            )}
          </>
        }
      >
        {t('targets.intro')}
      </PageHeader>
      {creating && <NewTargetForm />}
      <ErrorBox error={targets.error} />
      <Loading loading={targets.loading && !targets.data} />
      {targets.data && (
        <Card>
          {targets.data.items.length === 0 ? (
            <Empty>{t('targets.empty')}</Empty>
          ) : (
            <table>
              <thead>
                <tr>
                  <th>IP</th>
                  <th>{t('targets.col.status')}</th>
                  <th>{t('targets.col.healthCheck')}</th>
                  <th>{t('targets.col.source')}</th>
                  <th>{t('targets.col.lastCheck')}</th>
                </tr>
              </thead>
              <tbody>
                {targets.data.items.map((target) => (
                  <tr key={target.id}>
                    <td>
                      <Link to={`/targets/${target.id}`}>
                        <code className="strong">{target.ip}</code>
                      </Link>
                    </td>
                    <td>
                      <HealthBadge health={target.health} />
                      {target.health.message && <div className="small text-danger">{target.health.message}</div>}
                    </td>
                    <td className="small">
                      {target.health_check ? (
                        <code>
                          {target.health_check.kind}:{target.health_check.port}
                          {target.health_check.path ?? ''}
                        </code>
                      ) : (
                        <span className="muted">{t('common.none')}</span>
                      )}
                    </td>
                    <td className="muted small">
                      {target.source_kind}
                      {target.source_id && ` · ${target.source_id}`}
                    </td>
                    <td className="muted small">{formatTime(target.health.checked_at)}</td>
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
  const { t } = useI18n()
  const [ip, setIp] = useState('')
  const [sourceKind, setSourceKind] = useState<SourceKind>('external')
  const [sourceId, setSourceId] = useState('')
  const { busy, error, run } = useAction()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      const created = await api.post<Target>('/targets', { ip, source_kind: sourceKind, source_id: sourceId })
      navigate(`/targets/${created.id}`)
    })
  }

  return (
    <Card title={t('targets.new')}>
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        <Field label="IP" hint={t('targets.form.ipHint')}>
          <input value={ip} onChange={(e) => setIp(e.target.value)} placeholder="203.0.113.10" required />
        </Field>
        <Field label={t('targets.form.source')}>
          <select value={sourceKind} onChange={(e) => setSourceKind(e.target.value as SourceKind)}>
            {sourceKinds.map((k) => (
              <option key={k}>{k}</option>
            ))}
          </select>
        </Field>
        <Field label={t('targets.form.sourceId')} hint={t('targets.form.sourceIdHint')}>
          <input value={sourceId} onChange={(e) => setSourceId(e.target.value)} />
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
