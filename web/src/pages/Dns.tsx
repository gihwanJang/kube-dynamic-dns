import { useState, type FormEvent } from 'react'
import { api, ApiError } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, Loading, PageHeader } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { useI18n } from '../i18n'
import { recordTypes, type List, type ProviderRecord, type RecordType, type SyncResult, type SyncStatus } from '../types'

// The marker sync looks for in a record comment. It is a fixed value, never translated.
const managedMarker = 'managed-by: kube-dynamic-dns'

export function DnsPage() {
  const { can } = useAuth()
  const { t } = useI18n()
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
        <PageHeader title={t('dns.title')} />
        <Card>
          <Empty>
            {t('dns.notConfigured.before')}
            <code>DNS_PROVIDER</code>
            {t('dns.notConfigured.after')}
          </Empty>
        </Card>
      </>
    )
  }

  const remove = (r: ProviderRecord) => {
    if (!confirm(t('dns.deleteConfirm', { name: r.name, type: r.type, content: r.content }))) return
    void del.run(async () => {
      await api.del(`/dns/records/${r.id}`)
      reload()
    })
  }

  return (
    <>
      <PageHeader
        title={t('dns.title')}
        actions={
          <>
            <button className="btn" onClick={reload}>
              {t('common.refresh')}
            </button>
            {can('editor') && (
              <button className="btn btn-primary" onClick={() => setEditing(editing ? null : 'new')}>
                {editing ? t('dns.close') : t('dns.newRecord')}
              </button>
            )}
          </>
        }
      >
        {t('dns.intro.before')}
        <code>{managedMarker}</code>
        {t('dns.intro.after')}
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
        <Card title={t('dns.recordsTitle')}>
          {records.data.items.length === 0 ? (
            <Empty>{t('dns.empty')}</Empty>
          ) : (
            <table>
              <thead>
                <tr>
                  <th>{t('dns.col.name')}</th>
                  <th>{t('dns.col.type')}</th>
                  <th>{t('dns.col.content')}</th>
                  <th>{t('dns.col.ttl')}</th>
                  <th>{t('dns.col.managed')}</th>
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
                    <td>{r.ttl === 1 ? t('dns.ttlAuto') : r.ttl}</td>
                    <td>
                      {r.comment?.includes(managedMarker) ? (
                        <span className="badge badge-healthy">{t('dns.managed')}</span>
                      ) : (
                        <span className="badge badge-unknown">{t('dns.manual')}</span>
                      )}
                    </td>
                    {can('editor') && (
                      <td className="right nowrap">
                        <button className="btn btn-ghost btn-sm" onClick={() => setEditing(r)}>
                          {t('common.edit')}
                        </button>
                        <button className="btn btn-ghost btn-sm text-danger" onClick={() => remove(r)} disabled={del.busy}>
                          {t('common.delete')}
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

/** Shows whether periodic sync is running well. While failing, it shows the last error as is. */
function SyncStatusCard({ status }: { status: SyncStatus }) {
  const { t, formatTime } = useI18n()
  const last = status.last_result
  let badge = { kind: 'healthy', label: t('health.healthy') }
  if (status.runs === 0) badge = { kind: 'unknown', label: t('dns.status.notRun') }
  else if (status.consecutive_failures > 0) badge = { kind: 'unhealthy', label: t('dns.status.failing', { count: status.consecutive_failures }) }

  return (
    <Card
      title={t('dns.status.title')}
      actions={
        <span className={`badge badge-${badge.kind}`}>
          <span className="dot" />
          {badge.label}
        </span>
      }
    >
      <ErrorBox error={status.last_error && t('dns.status.lastError', { error: status.last_error })} />
      {status.dry_run && (
        <p className="muted small">
          <code>SYNC_DRY_RUN</code>
          {t('dns.status.dryRun')}
        </p>
      )}
      <dl className="details">
        <dt>{t('dns.status.lastRun')}</dt>
        <dd>{formatTime(status.last_run_at)}</dd>
        <dt>{t('dns.status.lastSuccess')}</dt>
        <dd>{formatTime(status.last_success_at)}</dd>
        <dt>{t('dns.status.runs')}</dt>
        <dd>
          {t('dns.status.runsValue', { runs: status.runs, failures: status.failures })}{' '}
          <span className="muted small">{t('dns.status.sinceStart')}</span>
        </dd>
        <dt>{t('dns.status.lastResult')}</dt>
        <dd>
          {t('dns.changes', { count: last.changes })}
          {last.failed_changes > 0 && (
            <span className="text-danger"> ({t('dns.failedChanges', { count: last.failed_changes })})</span>
          )}
          {last.unmanaged > 0 && ` · ${t('dns.unmanaged', { count: last.unmanaged })}`}
          {last.fail_open.length > 0 && ` · ${t('dns.failOpen', { names: last.fail_open.join(', ') })}`}
        </dd>
      </dl>
    </Card>
  )
}

function SyncCard({ onApplied }: { onApplied: () => void }) {
  const { t } = useI18n()
  const [result, setResult] = useState<SyncResult>()
  const { busy, error, run } = useAction()

  const sync = (dryRun: boolean) => {
    if (!dryRun && !confirm(t('dns.sync.applyConfirm'))) return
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
      title={t('dns.sync.title')}
      actions={
        <>
          <button className="btn" onClick={() => sync(true)} disabled={busy}>
            {t('dns.sync.preview')}
          </button>
          <button className="btn btn-primary" onClick={() => sync(false)} disabled={busy}>
            {t('dns.sync.apply')}
          </button>
        </>
      }
    >
      <p className="muted small">{t('dns.sync.hint')}</p>
      <ErrorBox error={error} />
      {result && (
        <>
          <p>
            <strong>{result.dry_run ? t('dns.sync.plan') : t('dns.sync.applied')}</strong>:{' '}
            {t('dns.changes', { count: result.changes.length })}
            {result.fail_open.length > 0 && ` · ${t('dns.failOpen', { names: result.fail_open.join(', ') })}`}
          </p>
          {result.changes.length > 0 && (
            <table>
              <thead>
                <tr>
                  <th>{t('dns.sync.col.action')}</th>
                  <th>{t('dns.sync.col.record')}</th>
                  <th>{t('dns.sync.col.reason')}</th>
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
  const { t } = useI18n()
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
    <Card title={record ? t('dns.form.editTitle', { name: record.name }) : t('dns.newRecord')}>
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        <Field label={t('dns.col.name')}>
          <input value={name} onChange={(e) => setName(e.target.value)} required />
        </Field>
        <Field label={t('dns.col.type')}>
          <select value={type} onChange={(e) => setType(e.target.value as RecordType)}>
            {recordTypes.map((rt) => (
              <option key={rt}>{rt}</option>
            ))}
          </select>
        </Field>
        <Field label={t('dns.col.content')} hint={t('dns.form.contentHint')}>
          <input value={content} onChange={(e) => setContent(e.target.value)} required />
        </Field>
        <Field label={t('dns.form.ttl')} hint={t('dns.form.ttlHint')}>
          <input type="number" min={1} value={ttl} onChange={(e) => setTtl(Number(e.target.value))} required />
        </Field>
        <Field label={t('dns.form.comment')} hint={t('dns.form.commentHint')}>
          <input value={comment} onChange={(e) => setComment(e.target.value)} />
        </Field>
        <div className="form-actions">
          <button className="btn btn-primary" disabled={busy}>
            {record ? t('common.save') : t('common.create')}
          </button>
        </div>
      </form>
    </Card>
  )
}
