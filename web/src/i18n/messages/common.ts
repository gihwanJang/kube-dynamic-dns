// Messages shared across the app: layout, sign-in, common components, and API errors.
import type { Dict } from './dict'

export const en = {
  'app.loading': 'Loading…',
  'nav.records': 'Records',
  'nav.targets': 'Targets',
  'nav.dns': 'DNS provider',
  'nav.history': 'History',
  'nav.users': 'Users',
  'nav.syncFailedLabel': 'Sync failed',
  'nav.syncFailedTitle': 'The last DNS sync failed',
  'nav.logout': 'Log out',

  'locale.label': 'Language',

  'login.username': 'Username',
  'login.password': 'Password',
  'login.submit': 'Log in',
  'login.submitting': 'Logging in…',

  'common.refresh': 'Refresh',
  'common.cancel': 'Cancel',
  'common.save': 'Save',
  'common.saving': 'Saving…',
  'common.delete': 'Delete',
  'common.edit': 'Edit',
  'common.add': 'Add',
  'common.create': 'Create',
  'common.creating': 'Creating…',
  'common.none': 'None',
  'common.all': 'All',
  'common.back': 'Back',

  'health.healthy': 'Healthy',
  'health.unhealthy': 'Unhealthy',
  'health.unknown': 'Unknown',

  // Generic messages for the error codes returned by the API (see api/openapi.yaml, Error.code).
  'error.invalid_argument': 'Invalid input',
  'error.unauthenticated': 'Authentication failed',
  'error.forbidden': 'You do not have permission',
  'error.not_found': 'Not found',
  'error.conflict': 'Conflict with the current state',
  'error.no_health_check': 'This target has no health check configured',
  'error.too_many_attempts': 'Too many attempts. Try again later',
  'error.unsupported_media_type': 'Unsupported request format',
  'error.provider_not_configured': 'No DNS provider is configured',
  'error.upstream': 'The DNS provider returned an error',
  'error.internal': 'Internal server error',
} as const

export const ko: Dict<typeof en> = {
  'app.loading': '불러오는 중…',
  'nav.records': '레코드',
  'nav.targets': '타겟',
  'nav.dns': 'DNS 벤더',
  'nav.history': '이력',
  'nav.users': '사용자',
  'nav.syncFailedLabel': '동기화 실패',
  'nav.syncFailedTitle': '마지막 DNS 동기화가 실패했습니다',
  'nav.logout': '로그아웃',

  'locale.label': '언어',

  'login.username': '사용자 이름',
  'login.password': '비밀번호',
  'login.submit': '로그인',
  'login.submitting': '로그인 중…',

  'common.refresh': '새로고침',
  'common.cancel': '취소',
  'common.save': '저장',
  'common.saving': '저장 중…',
  'common.delete': '삭제',
  'common.edit': '수정',
  'common.add': '추가',
  'common.create': '만들기',
  'common.creating': '만드는 중…',
  'common.none': '없음',
  'common.all': '전체',
  'common.back': '뒤로',

  'health.healthy': '정상',
  'health.unhealthy': '비정상',
  'health.unknown': '미확인',

  'error.invalid_argument': '입력값이 올바르지 않습니다',
  'error.unauthenticated': '인증에 실패했습니다',
  'error.forbidden': '권한이 없습니다',
  'error.not_found': '찾을 수 없습니다',
  'error.conflict': '현재 상태와 충돌합니다',
  'error.no_health_check': '이 타겟에는 헬스체크가 설정되어 있지 않습니다',
  'error.too_many_attempts': '시도가 너무 많습니다. 잠시 후 다시 시도하세요',
  'error.unsupported_media_type': '지원하지 않는 요청 형식입니다',
  'error.provider_not_configured': 'DNS 벤더가 설정되지 않았습니다',
  'error.upstream': 'DNS 벤더가 오류를 반환했습니다',
  'error.internal': '서버 내부 오류',
}
