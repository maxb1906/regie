import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, qs, type Paged } from '@/lib/api'
import { useDebounced } from '@/lib/hooks'
import { useAuth } from '@/app/auth'
import { allNav, modules } from '@/app/registry'
import { Icon, type IconName } from './Icon'

// Palette de commandes (1.5.1) : Ctrl+K partout dans la console. Une IP, un nom
// de poste, une référence de ticket, un CI ou un utilisateur, sans la souris.

interface Item {
  id: string
  group: string
  icon: IconName
  label: ReactNode
  sub?: ReactNode
  text: string
  go: () => void
}

const norm = (s: string) =>
  s
    .toLowerCase()
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')

export function CommandPalette({ open, onClose, onToggleTheme }: { open: boolean; onClose: () => void; onToggleTheme: () => void }) {
  const { can } = useAuth()
  const nav = useNavigate()
  const [q, setQ] = useState('')
  const dq = useDebounced(q.trim(), 200)
  const [found, setFound] = useState<Item[]>([])
  const [searching, setSearching] = useState(false)
  const [cursor, setCursor] = useState(0)
  const ref = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (open && !d.open) {
      d.showModal()
      setQ('')
      setFound([])
      setCursor(0)
      window.setTimeout(() => input.current?.focus(), 0)
    } else if (!open && d.open) d.close()
  }, [open])

  const go = (path: string) => () => {
    onClose()
    nav(path)
  }

  // Pages et actions : filtrées sur place.
  const local = useMemo<Item[]>(() => {
    const modLabel = Object.fromEntries(modules.map((m) => [m.id, m.label]))
    const pages: Item[] = allNav
      .filter((n) => can(n.perm))
      .map((n) => ({ id: `page:${n.path}`, group: 'Pages', icon: n.icon, label: n.label, sub: modLabel[n.module], text: `${n.label} ${modLabel[n.module]}`, go: go(`/${n.path}`) }))
    const actions: Item[] = [
      ...(can('tickets.write') ? [{ id: 'act:ticket', group: 'Actions', icon: 'plus' as IconName, label: 'Nouveau ticket', text: 'nouveau ticket incident creer', go: go('/tickets?new=incident') }] : []),
      ...(can('cmdb.write') ? [{ id: 'act:ci', group: 'Actions', icon: 'plus' as IconName, label: 'Nouveau CI', text: 'nouveau ci cmdb creer', go: go('/cmdb?new=1') }] : []),
      {
        id: 'act:theme',
        group: 'Actions',
        icon: 'moon' as IconName,
        label: 'Basculer le thème clair / sombre',
        text: 'theme sombre clair dark light',
        go: () => {
          onToggleTheme()
          onClose()
        },
      },
      { id: 'act:account', group: 'Actions', icon: 'user' as IconName, label: 'Mon compte', text: 'mon compte profil mot de passe mfa', go: go('/account') },
    ]
    const needle = norm(q.trim())
    const all = [...actions, ...pages]
    if (!needle) return all.slice(0, 12)
    return all.filter((i) => norm(i.text).includes(needle)).slice(0, 10)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q, can])

  // Données : machines, tickets, CI, contacts, selon les droits.
  useEffect(() => {
    if (!open || dq.length < 2) {
      setFound([])
      return
    }
    let live = true
    setSearching(true)
    const jobs: Promise<Item[]>[] = []
    const get = <T,>(url: string) => api.get<Paged<T>>(url).then((r) => r.items ?? []).catch(() => [] as T[])
    if (can('machines.read'))
      jobs.push(
        get<any>(`/api/machines${qs({ q: dq, per_page: 6 })}`).then((xs) =>
          xs.map((m) => ({
            id: `m:${m.id}`,
            group: 'Machines',
            icon: 'machines' as IconName,
            label: (
              <>
                <span className={`dot ${m.online ? 'dot-ok' : 'dot-muted'}`} aria-label={m.online ? 'en ligne' : 'hors ligne'} /> {m.hostname}
              </>
            ),
            sub: <span className="mono">{[m.ip, m.logged_user].filter(Boolean).join(' · ')}</span>,
            text: m.hostname,
            go: go(`/machines/${m.id}`),
          })),
        ),
      )
    if (can('tickets.read'))
      jobs.push(
        get<any>(`/api/tickets${qs({ q: dq, status: 'all', type: 'incident,request,change', per_page: 6 })}`).then((xs) =>
          xs.map((t) => ({
            id: `t:${t.id}`,
            group: 'Tickets',
            icon: 'ticket' as IconName,
            label: (
              <>
                <span className="mono">{t.ref}</span> {t.title}
              </>
            ),
            sub: t.requester_name,
            text: t.title,
            go: go(`/tickets/${t.id}`),
          })),
        ),
      )
    if (can('cmdb.read')) {
      jobs.push(
        get<any>(`/api/cmdb/cis${qs({ q: dq, per_page: 6 })}`).then((xs) =>
          xs.map((c) => ({
            id: `c:${c.id}`,
            group: 'CMDB',
            icon: 'cmdb' as IconName,
            label: c.name,
            sub: <span className="mono">{[c.ref, c.ip, c.serial].filter(Boolean).join(' · ')}</span>,
            text: c.name,
            go: go(`/cmdb/ci/${c.id}`),
          })),
        ),
      )
      jobs.push(
        get<any>(`/api/cmdb/contacts${qs({ q: dq, per_page: 5 })}`).then((xs) =>
          xs.map((c) => ({
            id: `u:${c.id}`,
            group: 'Utilisateurs',
            icon: 'contacts' as IconName,
            label: c.name,
            sub: [c.email, c.department].filter(Boolean).join(' · '),
            text: c.name,
            go: go(`/cmdb/contacts/${c.id}`),
          })),
        ),
      )
    }
    Promise.all(jobs).then((rs) => {
      if (!live) return
      setFound(rs.flat())
      setSearching(false)
    })
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dq, open, can])

  const items = useMemo(() => [...found, ...local], [found, local])
  useEffect(() => setCursor(0), [q])
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
  }, [cursor])

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setCursor((c) => Math.min(items.length - 1, c + 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setCursor((c) => Math.max(0, c - 1))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      items[cursor]?.go()
    }
  }

  let lastGroup = ''
  return (
    <dialog
      ref={ref}
      className="palette"
      aria-label="Palette de commandes"
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
      onClick={(e) => e.target === ref.current && onClose()}
    >
      <div className="palette-box" onKeyDown={onKey}>
        <div className="palette-input">
          <Icon name="search" size={18} />
          <input
            ref={input}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="IP, poste, ticket (INC-1042), CI, utilisateur, page…"
            aria-label="Rechercher"
            role="combobox"
            aria-expanded="true"
            aria-controls="palette-list"
            aria-activedescendant={items[cursor] ? `pal-${cursor}` : undefined}
          />
          {searching && <span className="spinner" aria-hidden />}
          <kbd>Échap</kbd>
        </div>
        <div className="palette-list" id="palette-list" role="listbox" ref={list}>
          {items.length === 0 && <p className="palette-empty">{dq.length >= 2 && !searching ? 'Aucun résultat.' : 'Tapez au moins deux caractères.'}</p>}
          {items.map((it, i) => {
            const head = it.group !== lastGroup ? it.group : null
            lastGroup = it.group
            return (
              <div key={it.id}>
                {head && <div className="palette-group">{head}</div>}
                <div
                  id={`pal-${i}`}
                  role="option"
                  aria-selected={i === cursor}
                  className="palette-item"
                  onMouseMove={() => setCursor(i)}
                  onClick={() => it.go()}
                >
                  <Icon name={it.icon} size={16} />
                  <span className="palette-label">{it.label}</span>
                  {it.sub && <span className="palette-sub">{it.sub}</span>}
                </div>
              </div>
            )
          })}
        </div>
        <div className="palette-foot">
          <span>
            <kbd>↑</kbd> <kbd>↓</kbd> naviguer
          </span>
          <span>
            <kbd>Entrée</kbd> ouvrir
          </span>
          <span>
            <kbd>Ctrl</kbd> <kbd>K</kbd> partout
          </span>
        </div>
      </div>
    </dialog>
  )
}
