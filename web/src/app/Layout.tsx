import { Suspense, useEffect, useState, type ReactNode } from 'react'
import { Link, NavLink, matchRoutes, useLocation, useNavigate } from 'react-router-dom'
import { Icon } from '@/components/Icon'
import { useStored } from '@/lib/hooks'
import { useAuth } from './auth'
import { matchNav } from './modules'
import { allBanners, allNav, allRoutes, modules, type Module } from './registry'

export function useTheme() {
  const [theme, setTheme] = useStored<'light' | 'dark' | 'auto'>('regie.theme', 'auto')
  useEffect(() => {
    const root = document.documentElement
    if (theme === 'auto') root.removeAttribute('data-theme')
    else root.setAttribute('data-theme', theme)
  }, [theme])
  return [theme, setTheme] as const
}

const href = (path: string) => `/${path}`
const routeTable = allRoutes.map((r) => ({ path: href(r.path), perm: r.perm }))

/** Fait défiler horizontalement la rangée parente pour montrer `el`, sans toucher au défilement de la page. */
function revealInRow(el: HTMLElement) {
  const row = el.parentElement
  if (!row) return
  const r = row.getBoundingClientRect()
  const e = el.getBoundingClientRect()
  if (e.left < r.left) row.scrollLeft += e.left - r.left - 16
  else if (e.right > r.right) row.scrollLeft += e.right - r.right + 16
}

export function Layout({ children }: { children: ReactNode }) {
  const { user, can, logout } = useAuth()
  const [theme, setTheme] = useTheme()
  const [q, setQ] = useState('')
  // Dernière adresse visitée dans chaque module (chemin + recherche).
  const [lastPage, setLastPage] = useStored<Partial<Record<Module, string>>>('regie.lastPage', {})
  const navigate = useNavigate()
  const loc = useLocation()

  const visibleNav = allNav.filter((n) => can(n.perm))
  const current = matchNav(visibleNav, loc.pathname)
  const activeModule = current?.module
  const pages = activeModule ? visibleNav.filter((n) => n.module === activeModule) : []
  const visibleModules = modules.filter((m) => visibleNav.some((n) => n.module === m.id))

  useEffect(() => {
    if (!activeModule) return
    const here = loc.pathname + loc.search
    setLastPage((prev) => (prev[activeModule] === here ? prev : { ...prev, [activeModule]: here }))
  }, [activeModule, loc.pathname, loc.search, setLastPage])

  // Écran étroit : les rangées défilent horizontalement ; amener l'onglet et la page actifs en vue.
  useEffect(() => {
    document.querySelectorAll<HTMLElement>('.module-tab.active, .subnav-link.active').forEach(revealInRow)
  }, [loc.pathname])

  /**
   * Adresse d'un onglet : la dernière page vue du module si elle reste
   * accessible, sinon sa première page. L'onglet déjà actif ramène à la
   * première page du module.
   */
  const moduleTarget = (id: Module) => {
    const items = visibleNav.filter((n) => n.module === id)
    const last = lastPage[id]
    const lastPath = last?.split('?')[0] ?? ''
    // La page mémorisée doit toujours exister et être permise (le navigateur peut servir à plusieurs comptes).
    const route = matchRoutes(routeTable, lastPath)?.[0]?.route
    if (id !== activeModule && last && route && can(route.perm) && matchNav(items, lastPath)) return last
    return href(items[0].path)
  }

  const dark = theme === 'dark' || (theme === 'auto' && window.matchMedia('(prefers-color-scheme: dark)').matches)

  return (
    <div className="shell">
      <a href="#main" className="skip">
        Aller au contenu
      </a>
      <header className="masthead">
        <div className="topbar">
          <Link to="/" className="brand" aria-label="Régie, tableau de bord">
            <svg width="28" height="28" viewBox="0 0 32 32" aria-hidden>
              <rect width="32" height="32" rx="7" fill="var(--rideau-2)" />
              <circle cx="10" cy="12" r="3.2" fill="var(--projecteur)" />
              <circle cx="22" cy="12" r="3.2" fill="var(--scene)" />
              <rect x="7" y="19" width="18" height="3" rx="1.5" fill="currentColor" />
            </svg>
            <span>Régie</span>
          </Link>
          <form
            className="global-search"
            role="search"
            onSubmit={(e) => {
              e.preventDefault()
              if (q.trim()) navigate(`/machines?q=${encodeURIComponent(q.trim())}`)
            }}
          >
            <Icon name="search" size={16} />
            <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Chercher une machine, une IP, un utilisateur, un logiciel…" aria-label="Recherche" />
          </form>
          <div className="topbar-right">
            <button className="icon-btn" aria-label={dark ? 'Thème clair' : 'Thème sombre'} title={dark ? 'Thème clair' : 'Thème sombre'} onClick={() => setTheme(dark ? 'light' : 'dark')}>
              <Icon name={dark ? 'sun' : 'moon'} />
            </button>
            <NavLink to="/account" className="user-chip" title="Mon compte">
              <span className="avatar" aria-hidden>
                {(user?.display_name || user?.username || '?').slice(0, 1).toUpperCase()}
              </span>
              <span className="user-name">{user?.display_name || user?.username}</span>
            </NavLink>
            <button className="icon-btn" aria-label="Se déconnecter" title="Se déconnecter" onClick={logout}>
              <Icon name="logout" />
            </button>
          </div>
        </div>
        <nav className="module-tabs" aria-label="Modules">
          {visibleModules.map((m) => {
            const active = m.id === activeModule
            return (
              <Link key={m.id} to={moduleTarget(m.id)} className={`module-tab ${active ? 'active' : ''}`} aria-current={active ? 'page' : undefined}>
                <Icon name={m.icon} size={17} />
                <span>{m.label}</span>
              </Link>
            )
          })}
        </nav>
      </header>
      {pages.length > 1 && (
        <nav className="subnav" aria-label="Pages du module">
          {pages.map((n) => {
            const active = n === current
            return (
              <Link key={n.path} to={href(n.path)} className={`subnav-link ${active ? 'active' : ''}`} aria-current={active ? 'page' : undefined}>
                <Icon name={n.icon} size={16} />
                <span>{n.label}</span>
              </Link>
            )
          })}
        </nav>
      )}
      <main id="main" className="content">
        {allBanners
          .filter((b) => !b.perm || can(b.perm))
          .map((b) => (
            <Suspense key={b.id} fallback={null}>
              <b.component />
            </Suspense>
          ))}
        {children}
      </main>
    </div>
  )
}
