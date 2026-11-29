import { useState } from 'react'
import { api, query } from '../api'
import { Card, Empty, ErrorBox, Field, Loading, PageHeader } from '../components/ui'
import { useResource } from '../hooks'
import { useI18n } from '../i18n'
import { eventKinds, type Event, type List } from '../types'

export function HistoryPage() {
  const { t, formatTime } = useI18n()
  const [kind, setKind] = useState('')
  const [actor, setActor] = useState('')
  const [subject, setSubject] = useState('')
  const [limit, setLimit] = useState(100)
  const events = useResource(
    () => api.get<List<Event>>('/history' + query({ kind, actor, subject_id: subject, limit })),
    [kind, actor, subject, limit],
  )

  return (
    <>
      <PageHeader
        title={t('history.title')}
        actions={
          <button className="btn" onClick={events.reload}>
            {t('common.refresh')}
          </button>
        }
      >
        {t('history.intro')}
      </PageHeader>
      <Card>
        <div className="filters">
          <Field label={t('history.filter.kind')}>
            <select value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="">{t('common.all')}</option>
              {eventKinds.map((k) => (
                <option key={k}>{k}</option>
              ))}
            </select>
          </Field>
          <Field label={t('history.filter.actor')}>
            <input
              value={actor}
              onChange={(e) => setActor(e.target.value.trim())}
              placeholder={t('history.filter.actorPlaceholder')}
            />
          </Field>
          <Field label={t('history.filter.subject')}>
            <input
              value={subject}
              onChange={(e) => setSubject(e.target.value.trim())}
              placeholder={t('history.filter.subjectPlaceholder')}
            />
          </Field>
          <Field label={t('history.filter.limit')}>
            <select value={limit} onChange={(e) => setLimit(Number(e.target.value))}>
              {[50, 100, 500, 1000].map((n) => (
                <option key={n}>{n}</option>
              ))}
            </select>
          </Field>
        </div>
        <ErrorBox error={events.error} />
        <Loading loading={events.loading && !events.data} />
        {events.data &&
          (events.data.items.length === 0 ? (
            <Empty>{t('history.empty')}</Empty>
          ) : (
            <table>
              <thead>
                <tr>
                  <th>{t('history.col.time')}</th>
                  <th>{t('history.col.kind')}</th>
                  <th>{t('history.col.subject')}</th>
                  <th>{t('history.col.message')}</th>
                  <th>{t('history.col.actor')}</th>
                </tr>
              </thead>
              <tbody>
                {events.data.items.map(({ actor, ...e }) => (
                  <tr key={e.id}>
                    <td className="nowrap small">{formatTime(e.occurred_at)}</td>
                    <td>
                      <button className="link tag" onClick={() => setKind(e.kind)}>
                        {e.kind}
                      </button>
                    </td>
                    <td>
                      <button className="link" title={e.subject_id} onClick={() => setSubject(e.subject_id)}>
                        {e.subject || e.subject_id}
                      </button>
                    </td>
                    <td className="small">
                      {e.message}
                      {e.error && <div className="text-danger">{e.error}</div>}
                    </td>
                    <td className="small">
                      {actor ? (
                        <button className="link" onClick={() => setActor(actor)}>
                          {actor}
                        </button>
                      ) : (
                        <span className="muted">{t('history.system')}</span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          ))}
      </Card>
    </>
  )
}
