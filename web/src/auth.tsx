import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { api, ApiError, setCsrfToken, setUnauthorizedHandler } from './api'
import type { Role, Session, User } from './types'

const rank: Record<Role, number> = { viewer: 1, editor: 2, admin: 3 }

interface AuthState {
  user: User | null
  loading: boolean
  login: (username: string, password: string) => Promise<void>
  logout: () => Promise<void>
  /** 현재 사용자가 role 이상인지 */
  can: (role: Role) => boolean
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
        // 서버 쪽 세션이 이미 끊겼어도(만료, 네트워크 오류) 화면은 로그아웃 상태로 돌린다
        await api.post('/auth/logout').catch(() => {})
        apply(null)
      },
      can: (role) => user !== null && rank[user.role] >= rank[role],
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
