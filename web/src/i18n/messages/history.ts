// Messages for the history page.
import type { Dict } from './dict'

export const en = {
  'history.title': 'History',
  'history.intro':
    'Changes to records, targets, health status, DNS sync, and users. Events without an actor were made by the reconcile loop.',
  'history.filter.kind': 'Kind',
  'history.filter.actor': 'Actor',
  'history.filter.actorPlaceholder': 'Username',
  'history.filter.subject': 'Subject ID',
  'history.filter.subjectPlaceholder': 'UUID or provider ID',
  'history.filter.limit': 'Count',
  'history.empty': 'No history yet.',
  'history.col.time': 'Time',
  'history.col.kind': 'Kind',
  'history.col.subject': 'Subject',
  'history.col.message': 'Details',
  'history.col.actor': 'Actor',
  'history.system': 'System',
} as const

export const ko: Dict<typeof en> = {
  'history.title': '이력',
  'history.intro': '레코드·타겟·헬스 상태·DNS 동기화·사용자 변경 기록입니다. 작업자가 비어 있으면 주기 작업이 한 일입니다.',
  'history.filter.kind': '종류',
  'history.filter.actor': '작업자',
  'history.filter.actorPlaceholder': '사용자 이름',
  'history.filter.subject': '대상 ID',
  'history.filter.subjectPlaceholder': 'UUID 또는 벤더 ID',
  'history.filter.limit': '개수',
  'history.empty': '이력이 없습니다.',
  'history.col.time': '시각',
  'history.col.kind': '종류',
  'history.col.subject': '대상',
  'history.col.message': '내용',
  'history.col.actor': '작업자',
  'history.system': '시스템',
}
