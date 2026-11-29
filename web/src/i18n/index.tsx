// UI internationalization: the active locale, message lookup, and locale-aware formatting.
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { api, ApiError } from '../api'
import { useAuth } from '../auth'
import { readStoredLocale, resolveLocale, writeStoredLocale, type Locale } from './locale'
import { messages, type MessageKey } from './messages'

export { locales, type Locale } from './locale'
export type { MessageKey } from './messages'

export type Vars = Record<string, string | number>

export interface I18n {
  locale: Locale
  /** setLocale switches the UI language and remembers it (in the user's account when signed in). */
  setLocale: (locale: Locale) => void
  /** t returns the message for key in the active locale, replacing {name} placeholders with vars. */
  t: (key: MessageKey, vars?: Vars) => string
  /** formatTime formats an RFC 3339 timestamp for the active locale ("—" when empty). */
  formatTime: (s?: string) => string
  /** formatError turns an error into a message for the user (localized for API errors with a code). */
  formatError: (err: unknown) => string
}

/** PublicConfig is the response of GET /config. */
export interface PublicConfig {
  default_locale: string
  locales: string[]
}

export function translate(locale: Locale, key: MessageKey, vars?: Vars): string {
  const text = messages[locale][key]
  if (!vars) return text
  return text.replace(/\{(\w+)\}/g, (m, name: string) => (name in vars ? String(vars[name]) : m))
}

export function formatTime(s: string | undefined, locale?: Locale): string {
  if (!s) return '—'
  return new Date(s).toLocaleString(locale)
}

export function formatError(err: unknown, locale: Locale): string {
  if (err instanceof ApiError && err.code) {
    const key = `error.${err.code}`
    if (key in messages[locale]) {
      const title = translate(locale, key as MessageKey)
      return err.code === 'internal' || !err.message ? title : `${title}: ${err.message}`
    }
  }
  return err instanceof Error ? err.message : String(err)
}

function staticI18n(locale: Locale, setLocale: (l: Locale) => void = () => {}): I18n {
  return {
    locale,
    setLocale,
    t: (key, vars) => translate(locale, key, vars),
    formatTime: (s) => formatTime(s, locale),
    formatError: (err) => formatError(err, locale),
  }
}

// Outside I18nProvider (e.g. hook unit tests) the UI is English and the locale cannot change.
const I18nContext = createContext<I18n>(staticI18n('en'))

/**
 * I18nProvider resolves the UI locale (see resolveLocale) and provides it to the app.
 * It loads the server default from GET /config first, so the first screen is already in the right language.
 * Must be rendered inside AuthProvider, because a signed-in user's saved preference wins.
 */
export function I18nProvider({ children }: { children: ReactNode }) {
  const { user, saveLocale } = useAuth()
  const [serverDefault, setServerDefault] = useState<string>()
  const [stored, setStored] = useState(readStoredLocale)
  const [ready, setReady] = useState(false)

  useEffect(() => {
    api
      .get<PublicConfig>('/config')
      .then((c) => setServerDefault(c.default_locale))
      // An older server without /config, or a network error: fall back to the browser language.
      .catch(() => {})
      .finally(() => setReady(true))
  }, [])

  const locale = resolveLocale({ user: user?.locale, stored, server: serverDefault, browser: navigator.languages })

  useEffect(() => {
    document.documentElement.lang = locale
  }, [locale])

  const setLocale = useCallback(
    (next: Locale) => {
      writeStoredLocale(next)
      setStored(next)
      if (user) void saveLocale(next)
    },
    [user, saveLocale],
  )

  const value = useMemo(() => staticI18n(locale, setLocale), [locale, setLocale])
  if (!ready) return <div className="splash" aria-busy="true" />
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n(): I18n {
  return useContext(I18nContext)
}
