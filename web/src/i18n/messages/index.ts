// Message tables for every locale. Each page area keeps its own file; this module merges them.
// English is the source of truth: a key missing from another locale is a type error.
import type { Locale } from '../locale'
import * as account from './account'
import * as common from './common'
import * as dns from './dns'
import * as history from './history'
import * as records from './records'
import * as targets from './targets'
import * as users from './users'

export const en = { ...common.en, ...history.en, ...records.en, ...targets.en, ...dns.en, ...users.en, ...account.en }

export type MessageKey = keyof typeof en

export const messages: Record<Locale, Record<MessageKey, string>> = {
  en,
  ko: { ...common.ko, ...history.ko, ...records.ko, ...targets.ko, ...dns.ko, ...users.ko, ...account.ko },
}
