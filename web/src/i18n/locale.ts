// Supported UI locales and how the active one is chosen.

export type Locale = 'en' | 'ko'

/** Supported locales, with each locale's name written in that language (for the language picker). */
export const locales: { code: Locale; name: string }[] = [
  { code: 'en', name: 'English' },
  { code: 'ko', name: '한국어' },
]

export const fallbackLocale: Locale = 'en'

/** Key under which the language picked before login is remembered in this browser. */
export const storageKey = 'kdd.locale'

/** isLocale reports whether s is a supported locale code. */
export function isLocale(s: unknown): s is Locale {
  return locales.some((l) => l.code === s)
}

/** matchLocale maps a BCP 47 tag such as "ko-KR" to a supported locale, or undefined. */
export function matchLocale(tag: string | undefined): Locale | undefined {
  const base = tag?.toLowerCase().split('-')[0]
  return isLocale(base) ? base : undefined
}

export interface LocaleSources {
  /** The signed-in user's saved preference ("" or undefined when not set). */
  user?: string
  /** The language picked in this browser before signing in. */
  stored?: string | null
  /** The server's DEFAULT_LOCALE ("" means "follow the browser"). */
  server?: string
  /** navigator.languages */
  browser?: readonly string[]
}

/**
 * resolveLocale picks the UI locale. The first supported value wins:
 * user preference → browser-stored choice → server default → browser languages → English.
 */
export function resolveLocale(src: LocaleSources): Locale {
  for (const candidate of [src.user, src.stored ?? undefined, src.server]) {
    const l = matchLocale(candidate)
    if (l) return l
  }
  for (const tag of src.browser ?? []) {
    const l = matchLocale(tag)
    if (l) return l
  }
  return fallbackLocale
}

export function readStoredLocale(): string | null {
  try {
    return localStorage.getItem(storageKey)
  } catch {
    return null
  }
}

export function writeStoredLocale(locale: Locale) {
  try {
    localStorage.setItem(storageKey, locale)
  } catch {
    // Storage can be unavailable (private mode, blocked site data); the choice then lasts for this page only.
  }
}
