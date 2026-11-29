import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, HealthBadge, Loading, PageHeader } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { useI18n } from '../i18n'
import { recordTypes, type DNSRecord, type List, type RecordType, type Target } from '../types'

/** Whether ip can be linked to an A/AAAA record (A ↔ IPv4, AAAA ↔ IPv6). */
function compatible(type: RecordType, ip: string): boolean {
  return ip.includes(':') === (type === 'AAAA')
}

export function RecordDetailPage() {
  const { id = '' } = useParams()
  const { can } = useAuth()
  const { t } = useI18n()
  const navigate = useNavigate()
  const record = useResource(() => api.get<DNSRecord>(`/records/${id}`), [id])
  const del = useAction()

  const remove = () => {
    if (!record.data || !confirm(t('records.deleteConfirm', { name: record.data.name }))) return
    void del.run(async () => {
      await api.del(`/records/${id}`)
      navigate('/records')
    })
  }

  const r = record.data
  return (
    <>
      <PageHeader
        title={r?.name ?? t('records.title')}
        actions={
          can('editor') &&
          r && (
            <button className="btn btn-danger" onClick={remove} disabled={del.busy}>
              {t('common.delete')}
            </button>
          )
        }
      >
        <Link to="/records">{t('records.backToList')}</Link>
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
  const { t, formatTime } = useI18n()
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
    <Card title={t('records.settings')}>
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        <fieldset disabled={readOnly} className="contents">
          <Field label={t('records.field.name')}>
            <input value={name} onChange={(e) => setName(e.target.value)} required />
          </Field>
          <Field label={t('records.field.type')}>
            <select value={type} onChange={(e) => setType(e.target.value as RecordType)}>
              {recordTypes.map((rt) => (
                <option key={rt}>{rt}</option>
              ))}
            </select>
          </Field>
          <Field label={t('records.field.value')}>
            <input value={value} onChange={(e) => setValue(e.target.value)} />
          </Field>
          <Field label={t('records.field.ttl')}>
            <input type="number" min={1} value={ttl} onChange={(e) => setTtl(Number(e.target.value))} required />
          </Field>
        </fieldset>
        <div className="form-actions">
          <span className="muted small">
            {t('records.timestamps', { created: formatTime(record.created_at), updated: formatTime(record.updated_at) })}
          </span>
          {!readOnly && (
            <button className="btn btn-primary" disabled={busy}>
              {t('common.save')}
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
  const { t } = useI18n()
  const { busy, error, run } = useAction()

  const linked = new Set(record.targets.map((tg) => tg.id))
  const candidates = (all.data?.items ?? []).filter((tg) => !linked.has(tg.id) && compatible(record.type, tg.ip))

  const link = (targetId: string) => run(() => api.put(`/records/${record.id}/targets/${targetId}`)).then((ok) => ok && onChange())
  const unlink = (targetId: string) => run(() => api.del(`/records/${record.id}/targets/${targetId}`)).then((ok) => ok && onChange())

  const addIp = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      const created = await api.post<Target>('/targets', { ip: newIp })
      await api.put(`/records/${record.id}/targets/${created.id}`)
      setNewIp('')
      onChange()
    })
  }

  return (
    <Card title={t('records.targets.title', { count: record.targets.length })}>
      <ErrorBox error={error} />
      {record.targets.length === 0 ? (
        <Empty>{t('records.targets.empty')}</Empty>
      ) : (
        <table>
          <thead>
            <tr>
              <th>{t('records.targets.col.ip')}</th>
              <th>{t('records.targets.col.status')}</th>
              <th>{t('records.targets.col.serving')}</th>
              <th>{t('records.targets.col.source')}</th>
              {!readOnly && <th />}
            </tr>
          </thead>
          <tbody>
            {record.targets.map((tg) => (
              <tr key={tg.id}>
                <td>
                  <Link to={`/targets/${tg.id}`}>
                    <code>{tg.ip}</code>
                  </Link>
                </td>
                <td>
                  <HealthBadge health={tg.health} />
                </td>
                <td>
                  {tg.serving ? t('records.targets.serving') : <span className="text-danger">{t('records.targets.excluded')}</span>}
                </td>
                <td className="muted small">
                  {tg.source_kind}
                  {tg.source_id && ` · ${tg.source_id}`}
                </td>
                {!readOnly && (
                  <td className="right">
                    <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => void unlink(tg.id)}>
                      {t('records.targets.unlink')}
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
              <option value="">{t('records.targets.selectExisting')}</option>
              {candidates.map((tg) => (
                <option key={tg.id} value={tg.id}>
                  {tg.ip} ({tg.health.status})
                </option>
              ))}
            </select>
            <button
              className="btn"
              disabled={!selected || busy}
              onClick={() => void link(selected).then(() => setSelected(''))}
            >
              {t('records.targets.link')}
            </button>
          </div>
          <form className="inline-form" onSubmit={addIp}>
            <input
              value={newIp}
              onChange={(e) => setNewIp(e.target.value)}
              placeholder={record.type === 'A' ? t('records.targets.newIpv4') : t('records.targets.newIpv6')}
              required
            />
            <button className="btn" disabled={busy}>
              {t('records.targets.addIp')}
            </button>
          </form>
        </div>
      )}
    </Card>
  )
}
