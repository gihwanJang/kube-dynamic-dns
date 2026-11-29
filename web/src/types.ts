// These types mirror the schemas in api/openapi.yaml.

export type Role = 'admin' | 'editor' | 'viewer'
export type RecordType = 'A' | 'AAAA' | 'CNAME' | 'MX' | 'TXT' | 'SRV' | 'NS' | 'PTR'
export type SourceKind = 'k8s_node' | 'load_balancer' | 'external'
export type HealthCheckKind = 'http' | 'https' | 'tcp' | 'grpc'
export type HealthStatus = 'unknown' | 'healthy' | 'unhealthy'

export const recordTypes: RecordType[] = ['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'SRV', 'NS', 'PTR']
export const sourceKinds: SourceKind[] = ['external', 'k8s_node', 'load_balancer']
export const roles: Role[] = ['viewer', 'editor', 'admin']

export interface User {
  id: string
  username: string
  role: Role
  disabled: boolean
  /** UI language saved by the user ("" when not set; the server default or browser language applies). */
  locale?: string
  created_at: string
  updated_at: string
}

export interface Session {
  user: User
  auth_method: 'session' | 'token'
  csrf_token?: string
  expires_at?: string
}

export interface HealthCheck {
  kind: HealthCheckKind
  port: number
  path?: string
  expected_status?: number
  host?: string
  service?: string
  tls?: boolean
  insecure_skip_verify?: boolean
  timeout?: string
}

export interface Health {
  status: HealthStatus
  checked_at?: string
  message?: string
}

export interface Target {
  id: string
  ip: string
  source_kind: SourceKind
  source_id: string
  created_at: string
  health_check?: HealthCheck
  health: Health
  serving: boolean
}

export interface DNSRecord {
  id: string
  name: string
  type: RecordType
  value: string
  ttl: number
  created_at: string
  updated_at: string
  targets: Target[]
}

export interface ProviderRecord {
  id: string
  name: string
  type: RecordType
  content: string
  ttl: number
  comment?: string
}

export interface SyncChange {
  action: 'create' | 'update' | 'delete'
  record: ProviderRecord
  reason: string
  error?: string
}

export interface SyncResult {
  dry_run: boolean
  changes: SyncChange[]
  unmanaged: ProviderRecord[]
  fail_open: string[]
}

/** SyncStatus is the sync run status (GET /dns/status). It resets when the server restarts. */
export interface SyncStatus {
  dry_run: boolean
  runs: number
  failures: number
  consecutive_failures: number
  last_run_at?: string
  last_success_at?: string
  last_error?: string
  last_result: { changes: number; failed_changes: number; unmanaged: number; fail_open: string[] }
}

export interface Event {
  id: string
  kind: string
  subject_id: string
  subject: string
  message?: string
  error?: string
  actor?: string
  occurred_at: string
}

export interface APIToken {
  id: string
  user_id: string
  name: string
  hint: string
  created_at: string
  last_used_at?: string
  expires_at?: string
}

export interface List<T> {
  items: T[]
}

export const eventKinds = [
  'record.created', 'record.updated', 'record.deleted',
  'target.created', 'target.deleted', 'target.health_check_changed', 'target.health_changed',
  'link.created', 'link.removed', 'link.replaced',
  'dns.created', 'dns.updated', 'dns.deleted',
  'user.created', 'user.updated', 'user.deleted', 'user.password_changed',
  'auth.login', 'auth.login_failed', 'token.created', 'token.revoked',
]
