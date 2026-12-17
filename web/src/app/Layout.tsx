import { Suspense, useEffect, useState, type ReactNode } from 'react'
import { NavLink, useLocation, useNavigate } from 'react-router-dom'
import { Icon } from '@/components/Icon'
import { useStored } from '@/lib/hooks'
import { useAuth } from './auth'
import { allBanners, allNav, sections } from './registry'

export function useTheme() {
  const [theme, setTheme] = useStored<'light' | 'dark' | 'auto'>('regie.theme', 'auto')
  useEffect(() => {
    const root = document.documentElement
    if (theme === 'auto') root.removeAttribute('data-theme')
    else root.setAttribute('data-theme', theme)
  }, [theme])
  return [theme, setTheme] as const
}

export function Layout({ children }: { children: ReactNode }) {
  const { user, can, logout } = useAuth()
  const [theme, setTheme] = useTheme()
  const [menu, setMenu] = useState(false)
  const [q, setQ] = useState('')
  const navigate = useNavigate()
  const loc = useLocation()

  useEffect(() => setMenu(false), [loc.pathname])

  const dark = theme === 'dark' || (theme === 'auto' && window.matchMedia('(prefers-color-scheme: dark)').matches)

  return (
    <div className={`shell ${menu ? 'menu-open' : ''}`}>
      <a href="#main" className="skip">
        Aller au contenu
      </a>
      <aside className="sidebar">
        <div className="brand">
          <svg width="30" height="30" viewBox="0 0 32 32" aria-hidden>
            <rect width="32" height="32" rx="7" fill="var(--rideau-2)" />
            <circle cx="10" cy="12" r="3.2" fill="var(--projecteur)" />
            <circle cx="22" cy="12" r="3.2" fill="var(--scene)" />
            <rect x="7" y="19" width="18" height="3" rx="1.5" fill="currentColor" />
          </svg>
          <span>Régie</span>
        </div>
        <nav aria-label="Navigation principale">
          {sections.map((s) => {
            const items = allNav.filter((n) => n.section === s.id && can(n.perm))
            if (!items.length) return null
            return (
              <div key={s.id} className="nav-section">
                <p className="nav-title">{s.label}</p>
                {items.map((n) => (
                  <NavLink key={n.path} to={`/${n.path}`} end={n.path === ''} className="nav-link">
                    <Icon name={n.icon} />
                    <span>{n.label}</span>
                  </NavLink>
                ))}
              </div>
            )
          })}
        </nav>
      </aside>
      <div className="main-col">
        <header className="topbar">
          <button className="icon-btn menu-btn" aria-label="Menu" onClick={() => setMenu(!menu)}>
            <Icon name="menu" />
          </button>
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
      {menu && <div className="scrim" onClick={() => setMenu(false)} />}
    </div>
  )
}
