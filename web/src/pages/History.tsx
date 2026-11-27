import { useState } from 'react'
import { api, query } from '../api'
import { Card, Empty, ErrorBox, Field, Loading, PageHeader, formatTime } from '../components/ui'
import { useResource } from '../hooks'
import { eventKinds, type Event, type List } from '../types'

export function HistoryPage() {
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
      <PageHeader title="이력" actions={<button className="btn" onClick={events.reload}>새로고침</button>}>
        레코드·타겟·헬스 상태·DNS 동기화·사용자 변경 기록입니다. 작업자가 비어 있으면 주기 작업이 한 일입니다.
      </PageHeader>
      <Card>
        <div className="filters">
          <Field label="종류">
            <select value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="">전체</option>
              {eventKinds.map((k) => (
                <option key={k}>{k}</option>
              ))}
            </select>
          </Field>
          <Field label="작업자">
            <input value={actor} onChange={(e) => setActor(e.target.value.trim())} placeholder="사용자 이름" />
          </Field>
          <Field label="대상 ID">
            <input value={subject} onChange={(e) => setSubject(e.target.value.trim())} placeholder="UUID 또는 벤더 ID" />
          </Field>
          <Field label="개수">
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
            <Empty>이력이 없습니다.</Empty>
          ) : (
            <table>
              <thead>
                <tr>
                  <th>시각</th>
                  <th>종류</th>
                  <th>대상</th>
                  <th>내용</th>
                  <th>작업자</th>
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
                        <span className="muted">시스템</span>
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
