import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { api, onUnauthorized, setCSRF } from '@/lib/api'

export interface User {
  id: string
  username: string
  display_name: string
  role: string
  permissions: string[]
  all_groups: boolean
  group_ids: string[]
}

export type AuthState =
  | { status: 'loading' }
  | { status: 'anonymous' }
  | { status: 'mfa' }
  | { status: 'ready'; user: User; totpEnabled: boolean; mfaSetupRequired: boolean }

interface AuthCtx {
  state: AuthState
  refresh: () => Promise<void>
  logout: () => Promise<void>
  /** Une liste vaut pour « l’une de ces permissions ». */
  can: (perm?: string | string[]) => boolean
  user: User | null
}

const Ctx = createContext<AuthCtx | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<AuthState>({ status: 'loading' })

  const refresh = useCallback(async () => {
    try {
      const me = await api.get('/api/auth/me')
      if (me.csrf_token) setCSRF(me.csrf_token)
      if (me.authenticated) {
        setState({ status: 'ready', user: me.user, totpEnabled: me.totp_enabled, mfaSetupRequired: me.mfa_setup_required })
      } else if (me.mfa_required) {
        setState({ status: 'mfa' })
      } else {
        setState({ status: 'anonymous' })
      }
    } catch {
      setState({ status: 'anonymous' })
    }
  }, [])

  useEffect(() => {
    refresh()
    return onUnauthorized(() => setState((s) => (s.status === 'ready' ? { status: 'anonymous' } : s)))
  }, [refresh])

  const logout = useCallback(async () => {
    try {
      await api.post('/api/auth/logout')
    } finally {
      setState({ status: 'anonymous' })
    }
  }, [])

  const value = useMemo<AuthCtx>(() => {
    const user = state.status === 'ready' ? state.user : null
    const can = (perm?: string | string[]): boolean => {
      if (!perm) return true
      if (!user) return false
      if (Array.isArray(perm)) return perm.some((p) => can(p))
      return user.permissions.includes('*') || user.permissions.includes(perm)
    }
    return { state, refresh, logout, can, user }
  }, [state, refresh, logout])

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

export function useAuth() {
  const c = useContext(Ctx)
  if (!c) throw new Error('AuthProvider manquant')
  return c
}
