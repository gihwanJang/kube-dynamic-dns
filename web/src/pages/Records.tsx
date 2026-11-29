import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { Card, Empty, ErrorBox, Field, HealthBadge, Loading, PageHeader } from '../components/ui'
import { useAction, useResource } from '../hooks'
import { useI18n } from '../i18n'
import { recordTypes, type DNSRecord, type List, type RecordType } from '../types'

export function RecordsPage() {
  const { can } = useAuth()
  const { t, formatTime } = useI18n()
  const records = useResource(() => api.get<List<DNSRecord>>('/records'), [])
  const [creating, setCreating] = useState(false)

  return (
    <>
      <PageHeader
        title={t('records.title')}
        actions={
          can('editor') && (
            <button className="btn btn-primary" onClick={() => setCreating(!creating)}>
              {creating ? t('records.close') : t('records.new')}
            </button>
          )
        }
      >
        {t('records.intro')}
      </PageHeader>
      {creating && <NewRecordForm />}
      <ErrorBox error={records.error} />
      <Loading loading={records.loading && !records.data} />
      {records.data && (
        <Card>
          {records.data.items.length === 0 ? (
            <Empty>{t('records.empty')}</Empty>
          ) : (
            <table>
              <thead>
                <tr>
                  <th>{t('records.col.name')}</th>
                  <th>{t('records.col.type')}</th>
                  <th>{t('records.col.ttl')}</th>
                  <th>{t('records.col.targets')}</th>
                  <th>{t('records.col.updated')}</th>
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
                        {r.targets.map((tg) => (
                          <Link key={tg.id} to={`/targets/${tg.id}`} className="chip">
                            <code>{tg.ip}</code>
                            <HealthBadge health={tg.health} />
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
  const { t } = useI18n()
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
    <Card title={t('records.new')}>
      <form className="form-grid" onSubmit={submit}>
        <ErrorBox error={error} />
        <Field label={t('records.field.name')}>
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder="api.example.com" required />
        </Field>
        <Field label={t('records.field.type')}>
          <select value={type} onChange={(e) => setType(e.target.value as RecordType)}>
            {recordTypes.map((rt) => (
              <option key={rt}>{rt}</option>
            ))}
          </select>
        </Field>
        <Field label={t('records.field.value')} hint={t('records.field.valueHint')}>
          <input value={value} onChange={(e) => setValue(e.target.value)} />
        </Field>
        <Field label={t('records.field.ttl')}>
          <input type="number" min={1} value={ttl} onChange={(e) => setTtl(Number(e.target.value))} required />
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
