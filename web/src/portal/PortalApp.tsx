// Portail utilisateur (v1.1) : application distincte de la console, servie sous /portal.
// Session propre (cookie regie_portal), jeton CSRF propre, aucun accès aux routes de la console.
import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { BrowserRouter, Link, NavLink, Navigate, Route, Routes, useNavigate, useSearchParams } from 'react-router-dom'
import { api, onUnauthorized, setCSRF } from '@/lib/api'
import { Button, ErrorBox, Field, Input, Loading, ToastProvider } from '@/components/ui'
import { Account } from './Account'
import { CatalogList, CatalogOrder } from './Catalog'
import { Equipment } from './Equipment'
import { Home, NewIncident, TicketList, TicketView } from './Tickets'
import { HelpArticle, HelpList } from './Kb'
import { PortalAnnouncements } from './Announcements'

// Thème : même préférence que la console, sans importer la console (registre des fonctionnalités).
function useTheme() {
  useEffect(() => {
    try {
      const t = JSON.parse(localStorage.getItem('regie.theme') ?? '"auto"')
      if (t === 'light' || t === 'dark') document.documentElement.setAttribute('data-theme', t)
    } catch {
      // préférence illisible : thème du système
    }
  }, [])
}

export interface PortalMe {
  contact: { id: string; name: string; email: string; totp_enabled: boolean }
  mfa_setup_required: boolean
  title: string
  welcome: string
}

type State = { status: 'loading' } | { status: 'anonymous' } | { status: 'mfa' } | { status: 'ready'; me: PortalMe }

const Ctx = createContext<{ state: State; refresh: () => Promise<void>; logout: () => Promise<void> }>({
  state: { status: 'loading' },
  refresh: async () => {},
  logout: async () => {},
})

export const usePortal = () => useContext(Ctx)

function Provider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<State>({ status: 'loading' })
  const refresh = useCallback(async () => {
    try {
      const me = await api.get<PortalMe & { csrf: string }>('/api/portal/me')
      setCSRF(me.csrf)
      setState({ status: 'ready', me })
    } catch (e: any) {
      setState(e?.code === 'mfa_required' ? { status: 'mfa' } : { status: 'anonymous' })
    }
  }, [])
  useEffect(() => {
    refresh()
    return onUnauthorized(() => setState((s) => (s.status === 'ready' ? { status: 'anonymous' } : s)))
  }, [refresh])
  const logout = useCallback(async () => {
    try {
      await api.post('/api/portal/logout')
    } finally {
      setState({ status: 'anonymous' })
    }
  }, [])
  return <Ctx.Provider value={{ state, refresh, logout }}>{children}</Ctx.Provider>
}

function Brand({ title }: { title?: string }) {
  return (
    <div className="portal-brand">
      <svg width="28" height="28" viewBox="0 0 32 32" aria-hidden>
        <rect width="32" height="32" rx="7" fill="var(--rideau-2)" />
        <circle cx="10" cy="12" r="3.2" fill="var(--projecteur)" />
        <circle cx="22" cy="12" r="3.2" fill="var(--scene)" />
        <rect x="7" y="19" width="18" height="3" rx="1.5" fill="#fff" />
      </svg>
      <span>{title || 'Support informatique'}</span>
    </div>
  )
}

function useInfo() {
  const [info, setInfo] = useState<{ enabled: boolean; title: string; welcome: string } | null>(null)
  useEffect(() => {
    api.get('/api/portal/info').then(setInfo).catch(() => setInfo({ enabled: false, title: '', welcome: '' }))
  }, [])
  return info
}

function AuthCard({ children, title }: { children: ReactNode; title: string }) {
  const info = useInfo()
  return (
    <div className="portal-auth">
      <div className="portal-auth-card">
        <Brand title={info?.title} />
        <h1>{title}</h1>
        {info && !info.enabled ? <p className="muted">Le portail n’est pas ouvert pour le moment. Contactez le support par téléphone ou par e-mail.</p> : children}
      </div>
    </div>
  )
}

function Login() {
  const { refresh } = usePortal()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [err, setErr] = useState<Error | null>(null)
  const [busy, setBusy] = useState(false)
  const [forgot, setForgot] = useState(false)
  const [sent, setSent] = useState(false)
  if (forgot)
    return (
      <AuthCard title="Mot de passe oublié">
        {sent ? (
          <p>Si un compte correspond à cette adresse, un lien de réinitialisation vient d’être envoyé. Il est valable une heure.</p>
        ) : (
          <form
            className="stack"
            onSubmit={async (e) => {
              e.preventDefault()
              setBusy(true)
              try {
                await api.post('/api/portal/forgot', { email })
                setSent(true)
              } catch (x) {
                setErr(x as Error)
              } finally {
                setBusy(false)
              }
            }}
          >
            <Field label="Adresse e-mail">
              <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoFocus required autoComplete="email" />
            </Field>
            <ErrorBox error={err} />
            <Button variant="primary" busy={busy} type="submit">
              Recevoir un lien
            </Button>
          </form>
        )}
        <button className="link" onClick={() => { setForgot(false); setSent(false) }}>
          Retour à la connexion
        </button>
      </AuthCard>
    )
  return (
    <AuthCard title="Connexion">
      <form
        className="stack"
        onSubmit={async (e) => {
          e.preventDefault()
          setBusy(true)
          setErr(null)
          try {
            const r = await api.post('/api/portal/login', { email, password })
            setCSRF(r.csrf)
            await refresh()
          } catch (x) {
            setErr(x as Error)
          } finally {
            setBusy(false)
          }
        }}
      >
        <Field label="Adresse e-mail">
          <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoFocus required autoComplete="username" />
        </Field>
        <Field label="Mot de passe">
          <Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" />
        </Field>
        <ErrorBox error={err} />
        <Button variant="primary" busy={busy} type="submit">
          Se connecter
        </Button>
      </form>
      <button className="link" onClick={() => setForgot(true)}>
        Mot de passe oublié ?
      </button>
      <p className="muted small">Pas encore de compte ? Le support vous envoie une invitation par e-mail.</p>
    </AuthCard>
  )
}

function MFA() {
  const { refresh, logout } = usePortal()
  const [code, setCode] = useState('')
  const [err, setErr] = useState<Error | null>(null)
  const [busy, setBusy] = useState(false)
  return (
    <AuthCard title="Vérification en deux étapes">
      <form
        className="stack"
        onSubmit={async (e) => {
          e.preventDefault()
          setBusy(true)
          try {
            const r = await api.post('/api/portal/mfa', { code })
            setCSRF(r.csrf)
            await refresh()
          } catch (x) {
            setErr(x as Error)
          } finally {
            setBusy(false)
          }
        }}
      >
        <Field label="Code à 6 chiffres de votre application d’authentification">
          <Input inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, '').slice(0, 6))} autoFocus />
        </Field>
        <ErrorBox error={err} />
        <Button variant="primary" busy={busy} type="submit" disabled={code.length !== 6}>
          Valider
        </Button>
      </form>
      <button className="link" onClick={logout}>
        Annuler
      </button>
    </AuthCard>
  )
}

function Reset() {
  const [sp] = useSearchParams()
  const nav = useNavigate()
  const [pw, setPw] = useState('')
  const [pw2, setPw2] = useState('')
  const [err, setErr] = useState<Error | null>(null)
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState(false)
  const token = sp.get('token') ?? ''
  return (
    <AuthCard title="Choisir un mot de passe">
      {done ? (
        <div className="stack">
          <p>Votre mot de passe est enregistré.</p>
          <Button variant="primary" onClick={() => nav('/', { replace: true })}>
            Se connecter
          </Button>
        </div>
      ) : (
        <form
          className="stack"
          onSubmit={async (e) => {
            e.preventDefault()
            if (pw !== pw2) return setErr(new Error('Les deux mots de passe diffèrent'))
            setBusy(true)
            setErr(null)
            try {
              await api.post('/api/portal/reset', { token, password: pw })
              setDone(true)
            } catch (x) {
              setErr(x as Error)
            } finally {
              setBusy(false)
            }
          }}
        >
          <p className="muted small">12 caractères minimum, avec au moins trois types parmi minuscules, majuscules, chiffres et symboles.</p>
          <Field label="Nouveau mot de passe">
            <Input type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="new-password" autoFocus />
          </Field>
          <Field label="Confirmation">
            <Input type="password" value={pw2} onChange={(e) => setPw2(e.target.value)} autoComplete="new-password" />
          </Field>
          <ErrorBox error={err} />
          <Button variant="primary" busy={busy} type="submit" disabled={!token || pw.length < 12}>
            Enregistrer
          </Button>
          {!token && <p className="muted small">Lien incomplet : utilisez le lien reçu par e-mail.</p>}
        </form>
      )}
    </AuthCard>
  )
}

function Shell({ me, children }: { me: PortalMe; children: ReactNode }) {
  const { logout } = usePortal()
  useTheme()
  return (
    <div className="portal">
      <header className="portal-top">
        <Link to="/" className="portal-home">
          <Brand title={me.title} />
        </Link>
        <nav className="portal-nav" aria-label="Navigation">
          <NavLink to="/" end>
            Accueil
          </NavLink>
          <NavLink to="/tickets">Mes demandes</NavLink>
          <NavLink to="/catalog">Catalogue</NavLink>
          <NavLink to="/help">Aide</NavLink>
          <NavLink to="/equipment">Mon matériel</NavLink>
          <NavLink to="/account">Mon compte</NavLink>
        </nav>
        <span className="portal-user">
          {me.contact.name}
          <button className="link" onClick={logout}>
            Se déconnecter
          </button>
        </span>
      </header>
      <main className="portal-main">
        <PortalAnnouncements />
        {children}
      </main>
    </div>
  )
}

function Gate() {
  const { state, refresh } = usePortal()
  if (state.status === 'loading') return <Loading label="Connexion…" />
  if (state.status === 'mfa') return <MFA />
  if (state.status === 'anonymous')
    return (
      <Routes>
        <Route path="/reset" element={<Reset />} />
        <Route path="*" element={<Login />} />
      </Routes>
    )
  const me = state.me
  if (me.mfa_setup_required)
    return (
      <Shell me={me}>
        <Account me={me} forced onChange={refresh} />
      </Shell>
    )
  return (
    <Shell me={me}>
      <Routes>
        <Route path="/" element={<Home me={me} />} />
        <Route path="/tickets" element={<TicketList />} />
        <Route path="/tickets/new" element={<NewIncident />} />
        <Route path="/tickets/:id" element={<TicketView />} />
        <Route path="/help" element={<HelpList />} />
        <Route path="/help/:id" element={<HelpArticle />} />
        <Route path="/catalog" element={<CatalogList />} />
        <Route path="/catalog/:id" element={<CatalogOrder />} />
        <Route path="/equipment" element={<Equipment />} />
        <Route path="/account" element={<Account me={me} onChange={refresh} />} />
        <Route path="/reset" element={<Navigate to="/" replace />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Shell>
  )
}

export function PortalApp() {
  return (
    <BrowserRouter basename="/portal">
      <ToastProvider>
        <Provider>
          <Gate />
        </Provider>
      </ToastProvider>
    </BrowserRouter>
  )
}
