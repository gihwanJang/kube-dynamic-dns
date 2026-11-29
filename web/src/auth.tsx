import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { api, ApiError, setCsrfToken, setUnauthorizedHandler } from './api'
import type { Locale } from './i18n/locale'
import type { Role, Session, User } from './types'

const rank: Record<Role, number> = { viewer: 1, editor: 2, admin: 3 }

interface AuthState {
  user: User | null
  loading: boolean
  login: (username: string, password: string) => Promise<void>
  logout: () => Promise<void>
  /** can reports whether the current user has role or a higher one. */
  can: (role: Role) => boolean
  /** saveLocale stores the signed-in user's UI language in their account. */
  saveLocale: (locale: Locale) => Promise<void>
}

const AuthContext = createContext<AuthState | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [loading, setLoading] = useState(true)

  const apply = useCallback((s: Session | null) => {
    setCsrfToken(s?.csrf_token)
    setUser(s?.user ?? null)
  }, [])

  useEffect(() => {
    setUnauthorizedHandler(() => apply(null))
    api
      .get<Session>('/auth/me')
      .then(apply)
      .catch((err) => {
        if (!(err instanceof ApiError && err.status === 401)) console.error(err)
        apply(null)
      })
      .finally(() => setLoading(false))
  }, [apply])

  const value = useMemo<AuthState>(
    () => ({
      user,
      loading,
      login: async (username, password) => apply(await api.post<Session>('/auth/login', { username, password })),
      logout: async () => {
        // Show the logged-out state even if the server-side session is already gone (expired, network error).
        await api.post('/auth/logout').catch(() => {})
        apply(null)
      },
      can: (role) => user !== null && rank[user.role] >= rank[role],
      saveLocale: async (locale) => {
        // Switch immediately; if saving fails the choice still applies in this browser.
        setUser((u) => u && { ...u, locale })
        await api.put<User>('/auth/locale', { locale }).catch((err) => console.error(err))
      },
    }),
    [user, loading, apply],
  )
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth(): AuthState {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth must be used inside AuthProvider')
  return ctx
}
