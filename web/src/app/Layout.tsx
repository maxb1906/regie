import { Suspense, useEffect, useState, type ReactNode } from 'react'
import { Link, NavLink, matchRoutes, useLocation } from 'react-router-dom'
import { Icon } from '@/components/Icon'
import { CommandPalette } from '@/components/CommandPalette'
import { useApi, useStored } from '@/lib/hooks'
import { useLive } from '@/lib/live'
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

function Logo() {
  return (
    <svg width="26" height="26" viewBox="0 0 32 32" aria-hidden>
      <rect width="32" height="32" rx="7" fill="var(--accent)" />
      <circle cx="10.5" cy="12" r="3" fill="var(--accent-ink)" />
      <circle cx="21.5" cy="12" r="3" fill="var(--accent-ink)" opacity="0.7" />
      <rect x="7" y="19" width="18" height="3" rx="1.5" fill="var(--accent-ink)" />
    </svg>
  )
}

/**
 * Coquille de la console (1.5.1) : barre latérale par module, repliable en
 * icônes seules (les pages s'ouvrent alors en menu flottant), barre du haut avec
 * fil d'Ariane et palette de commandes (Ctrl+K).
 */
export function Layout({ children }: { children: ReactNode }) {
  const { user, can, logout } = useAuth()
  const [theme, setTheme] = useTheme()
  const [collapsed, setCollapsed] = useStored<boolean>('regie.sideCollapsed', false)
  const [openSections, setOpenSections] = useStored<Partial<Record<Module, boolean>>>('regie.sideOpen', {})
  const [mobileOpen, setMobileOpen] = useState(false)
  const [palette, setPalette] = useState(false)
  // Dernière adresse visitée dans chaque module (chemin + recherche).
  const [lastPage, setLastPage] = useStored<Partial<Record<Module, string>>>('regie.lastPage', {})
  const loc = useLocation()
  const version = useApi<{ version: string }>('/api/version')
  useLive(!!user)

  const visibleNav = allNav.filter((n) => can(n.perm))
  const current = matchNav(visibleNav, loc.pathname)
  const activeModule = current?.module
  const visibleModules = modules.filter((m) => visibleNav.some((n) => n.module === m.id))

  useEffect(() => {
    if (!activeModule) return
    const here = loc.pathname + loc.search
    setLastPage((prev) => (prev[activeModule] === here ? prev : { ...prev, [activeModule]: here }))
  }, [activeModule, loc.pathname, loc.search, setLastPage])

  useEffect(() => setMobileOpen(false), [loc.pathname])

  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setPalette((p) => !p)
      }
    }
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [])

  /** Dernière page vue du module si elle reste accessible, sinon sa première page. */
  const moduleTarget = (id: Module) => {
    const items = visibleNav.filter((n) => n.module === id)
    const last = lastPage[id]
    const lastPath = last?.split('?')[0] ?? ''
    const route = matchRoutes(routeTable, lastPath)?.[0]?.route
    if (last && route && can(route.perm) && matchNav(items, lastPath)) return last
    return href(items[0].path)
  }

  const dark = theme === 'dark' || (theme === 'auto' && window.matchMedia('(prefers-color-scheme: dark)').matches)
  const toggleTheme = () => setTheme(dark ? 'light' : 'dark')
  const moduleLabel = modules.find((m) => m.id === activeModule)?.label

  return (
    <div className={`shell ${collapsed ? 'side-collapsed' : ''} ${mobileOpen ? 'side-open' : ''}`}>
      <a href="#main" className="skip">
        Aller au contenu
      </a>
      <aside className="sidebar" aria-label="Navigation">
        <div className="side-brand">
          <Link to="/" className="brand" aria-label="Régie, tableau de bord">
            <Logo />
            <span>Régie</span>
          </Link>
        </div>
        <nav className="side-scroll" aria-label="Modules">
          {visibleModules.map((m) => {
            const pages = visibleNav.filter((n) => n.module === m.id)
            const isCurrent = m.id === activeModule
            const open = isCurrent || !!openSections[m.id]
            if (pages.length === 1) {
              const p = pages[0]
              return (
                <div key={m.id} className={`side-section ${isCurrent ? 'current' : ''}`}>
                  <Link to={href(p.path)} className="side-head" title={collapsed ? m.label : undefined} aria-current={isCurrent ? 'page' : undefined}>
                    <Icon name={m.icon} size={18} />
                    <span className="label">{m.label}</span>
                  </Link>
                </div>
              )
            }
            return (
              <div key={m.id} className={`side-section ${isCurrent ? 'current' : ''} ${open ? 'open' : ''}`}>
                {collapsed ? (
                  <Link to={moduleTarget(m.id)} className="side-head" aria-label={m.label}>
                    <Icon name={m.icon} size={18} />
                  </Link>
                ) : (
                  <button type="button" className="side-head" aria-expanded={open} onClick={() => setOpenSections((s) => ({ ...s, [m.id]: !open }))}>
                    <Icon name={m.icon} size={18} />
                    <span className="label">{m.label}</span>
                    <Icon name="chevron" size={15} className="chev" />
                  </button>
                )}
                <div className="side-links">
                  <span className="side-flyout-title">{m.label}</span>
                  {pages.map((n) => {
                    const active = n === current
                    return (
                      <Link key={n.path} to={href(n.path)} className={`side-link ${active ? 'active' : ''}`} aria-current={active ? 'page' : undefined}>
                        <Icon name={n.icon} size={16} />
                        <span>{n.label}</span>
                      </Link>
                    )
                  })}
                </div>
              </div>
            )
          })}
        </nav>
        <div className="side-foot">
          <button
            className="icon-btn side-collapse-btn"
            aria-label={collapsed ? 'Déplier la barre latérale' : 'Replier la barre latérale'}
            title={collapsed ? 'Déplier' : 'Replier'}
            onClick={() => setCollapsed(!collapsed)}
          >
            <Icon name={collapsed ? 'expand' : 'collapse'} size={17} />
          </button>
          {version.data?.version && <span className="side-version">v{version.data.version}</span>}
        </div>
      </aside>
      <div className="side-scrim" onClick={() => setMobileOpen(false)} aria-hidden />
      <div className="main-col">
        <header className="topbar">
          <button className="icon-btn side-toggle-mobile" aria-label="Menu" onClick={() => setMobileOpen(true)}>
            <Icon name="menu" />
          </button>
          <div className="crumbs">
            {moduleLabel && current && moduleLabel !== current.label ? (
              <>
                <span>{moduleLabel}</span>
                <Icon name="chevron" size={13} />
                <strong>{current.label}</strong>
              </>
            ) : (
              <strong>{current?.label ?? (loc.pathname === '/account' ? 'Mon compte' : '')}</strong>
            )}
          </div>
          <button type="button" className="palette-trigger" onClick={() => setPalette(true)} aria-keyshortcuts="Control+K">
            <Icon name="search" size={15} />
            <span>Chercher une IP, un poste, un ticket…</span>
            <kbd>Ctrl K</kbd>
          </button>
          <div className="topbar-right">
            <button className="icon-btn" aria-label={dark ? 'Thème clair' : 'Thème sombre'} title={dark ? 'Thème clair' : 'Thème sombre'} onClick={toggleTheme}>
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
        </header>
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
      <CommandPalette open={palette} onClose={() => setPalette(false)} onToggleTheme={toggleTheme} />
    </div>
  )
}
