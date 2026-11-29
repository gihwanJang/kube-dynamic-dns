import type { APIToken, DNSRecord, Event, ProviderRecord, Role, Session, SyncStatus, Target, User } from '../../src/types'

export const now = '2026-11-24T01:02:03Z'

export function user(role: Role, over: Partial<User> = {}): User {
  return { id: `u-${role}`, username: role, role, disabled: false, created_at: now, updated_at: now, ...over }
}

export function session(role: Role): Session {
  return { user: user(role), auth_method: 'session', csrf_token: `csrf-${role}`, expires_at: now }
}

export function target(over: Partial<Target> = {}): Target {
  return {
    id: 't1',
    ip: '203.0.113.10',
    source_kind: 'external',
    source_id: '',
    created_at: now,
    health: { status: 'healthy', checked_at: now },
    serving: true,
    ...over,
  }
}

export function record(over: Partial<DNSRecord> = {}): DNSRecord {
  return { id: 'r1', name: 'api.example.com', type: 'A', value: '', ttl: 300, created_at: now, updated_at: now, targets: [], ...over }
}

export function providerRecord(over: Partial<ProviderRecord> = {}): ProviderRecord {
  return { id: 'p1', name: 'api.example.com', type: 'A', content: '203.0.113.10', ttl: 300, ...over }
}

export function event(over: Partial<Event> = {}): Event {
  return { id: 'e1', kind: 'record.created', subject_id: 'r1', subject: 'api.example.com', occurred_at: now, ...over }
}

export function token(over: Partial<APIToken> = {}): APIToken {
  return { id: 'k1', user_id: 'u-editor', name: 'ci', hint: 'kdd_abcd…', created_at: now, ...over }
}

/** Sync status of a healthy, running sync. */
export function syncStatus(over: Partial<SyncStatus> = {}): SyncStatus {
  return {
    dry_run: false,
    runs: 12,
    failures: 0,
    consecutive_failures: 0,
    last_run_at: now,
    last_success_at: now,
    last_result: { changes: 0, failed_changes: 0, unmanaged: 0, fail_open: [] },
    ...over,
  }
}
