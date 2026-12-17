import { useState } from 'react'
import { api, setCSRF } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { Button, ErrorBox, Field, Input } from '@/components/ui'
import { useAuth } from './auth'

function Frame({ children }: { children: React.ReactNode }) {
  const general = useApi<any>('/api/settings/general')
  return (
    <div className="login">
      <div className="login-card">
        <div className="login-brand">
          <div className="login-lights" aria-hidden>
            <i />
            <i />
            <i />
          </div>
          <h1>{general.data?.org_name || 'Régie'}</h1>
          <p className="muted">Console d’administration du parc</p>
        </div>
        {children}
        {general.data?.banner && <p className="login-banner">{general.data.banner}</p>}
      </div>
    </div>
  )
}

export function Login() {
  const { refresh } = useAuth()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Error | null>(null)
  return (
    <Frame>
      <form
        className="stack"
        onSubmit={async (e) => {
          e.preventDefault()
          setBusy(true)
          setError(null)
          try {
            const r = await api.post('/api/auth/login', { username, password })
            setCSRF(r.csrf_token)
            await refresh()
          } catch (err) {
            setError(err as Error)
          } finally {
            setBusy(false)
          }
        }}
      >
        <Field label="Identifiant">
          <Input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" autoFocus required />
        </Field>
        <Field label="Mot de passe">
          <Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" required />
        </Field>
        <ErrorBox error={error} />
        <Button variant="primary" type="submit" busy={busy}>
          Se connecter
        </Button>
      </form>
    </Frame>
  )
}

export function MFA() {
  const { refresh, logout } = useAuth()
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Error | null>(null)
  return (
    <Frame>
      <form
        className="stack"
        onSubmit={async (e) => {
          e.preventDefault()
          setBusy(true)
          setError(null)
          try {
            await api.post('/api/auth/mfa', { code: code.trim() })
            await refresh()
          } catch (err) {
            setError(err as Error)
          } finally {
            setBusy(false)
          }
        }}
      >
        <p>Saisissez le code à 6 chiffres de votre application d’authentification, ou un code de secours.</p>
        <Field label="Code de vérification">
          <Input value={code} onChange={(e) => setCode(e.target.value)} inputMode="numeric" autoComplete="one-time-code" autoFocus required />
        </Field>
        <ErrorBox error={error} />
        <Button variant="primary" type="submit" busy={busy}>
          Valider
        </Button>
        <Button variant="ghost" type="button" onClick={logout}>
          Changer de compte
        </Button>
      </form>
    </Frame>
  )
}
