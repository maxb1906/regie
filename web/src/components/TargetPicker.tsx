import { useEffect, useState } from 'react'
import { qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { Check, SearchBox, Tabs } from './ui'
import { Icon } from './Icon'

/** Cibles d'une action (même structure que core.Targets côté serveur). */
export interface Targets {
  machine_ids?: string[]
  group_ids?: string[]
  site_ids?: string[]
  all?: boolean
}

export function targetsEmpty(t: Targets) {
  return !t.all && !t.machine_ids?.length && !t.group_ids?.length && !t.site_ids?.length
}

export function describeTargets(t: Targets | undefined | null) {
  if (!t) return '—'
  if (t.all) return 'Tout le parc'
  const parts: string[] = []
  if (t.machine_ids?.length) parts.push(`${t.machine_ids.length} machine(s)`)
  if (t.group_ids?.length) parts.push(`${t.group_ids.length} groupe(s)`)
  if (t.site_ids?.length) parts.push(`${t.site_ids.length} site(s)`)
  return parts.join(', ') || 'Aucune cible'
}

type Mode = 'machines' | 'groups' | 'sites' | 'all'

/** Sélecteur de cibles : machines, groupes, sites ou tout le parc. */
export function TargetPicker({ value, onChange, allowAll = true }: { value: Targets; onChange: (t: Targets) => void; allowAll?: boolean }) {
  const initial: Mode = value.all ? 'all' : value.group_ids?.length ? 'groups' : value.site_ids?.length ? 'sites' : 'machines'
  const [mode, setMode] = useState<Mode>(initial)
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [names, setNames] = useState<Record<string, string>>({})
  const machines = useApi<any>(mode === 'machines' ? `/api/machines${qs({ q: dq, per_page: 40 })}` : null)
  const groups = useApi<any[]>(mode === 'groups' ? '/api/groups' : null)
  const sites = useApi<any[]>(mode === 'sites' ? '/api/sites' : null)

  // Noms des machines déjà sélectionnées (édition d'un objet existant).
  const preIds = value.machine_ids ?? []
  const pre = useApi<any>(preIds.length && !Object.keys(names).length ? `/api/machines${qs({ ids: preIds.join(','), per_page: 500 })}` : null)
  useEffect(() => {
    if (pre.data?.items) setNames(Object.fromEntries(pre.data.items.map((m: any) => [m.id, m.hostname])))
  }, [pre.data])

  const toggle = (key: 'machine_ids' | 'group_ids' | 'site_ids', id: string, on: boolean, label?: string) => {
    const cur = new Set(value[key] ?? [])
    if (on) cur.add(id)
    else cur.delete(id)
    if (label) setNames((n) => ({ ...n, [id]: label }))
    onChange({ [key]: [...cur] })
  }

  const tabs: { id: Mode; label: string }[] = [
    { id: 'machines', label: 'Machines' },
    { id: 'groups', label: 'Groupes' },
    { id: 'sites', label: 'Sites' },
  ]
  if (allowAll) tabs.push({ id: 'all', label: 'Tout le parc' })

  return (
    <div className="target-picker">
      <Tabs
        tabs={tabs}
        value={mode}
        onChange={(m) => {
          setMode(m)
          onChange(m === 'all' ? { all: true } : {})
        }}
      />
      {mode === 'machines' && (
        <>
          {!!value.machine_ids?.length && (
            <div className="chips">
              {value.machine_ids.map((id) => (
                <button key={id} className="chip" onClick={() => toggle('machine_ids', id, false)} title="Retirer">
                  {names[id] ?? id.slice(0, 8)} <Icon name="close" size={12} />
                </button>
              ))}
            </div>
          )}
          <SearchBox value={q} onChange={setQ} placeholder="Nom, IP, utilisateur…" />
          <div className="pick-list">
            {(machines.data?.items ?? []).map((m: any) => (
              <Check
                key={m.id}
                label={
                  <span className="pick-row">
                    <span className={`dot dot-${m.online ? 'ok' : 'muted'}`} /> {m.hostname} <span className="muted">{m.group_name ?? ''}</span>
                  </span>
                }
                checked={!!value.machine_ids?.includes(m.id)}
                onChange={(on) => toggle('machine_ids', m.id, on, m.hostname)}
              />
            ))}
            {machines.data?.items?.length === 0 && <p className="muted">Aucune machine trouvée.</p>}
          </div>
        </>
      )}
      {mode === 'groups' && (
        <div className="pick-list">
          {(groups.data ?? []).map((g: any) => (
            <Check
              key={g.id}
              label={
                <span className="pick-row">
                  {g.name} <span className="muted">{g.site_name ?? ''} · {g.machines} machine(s)</span>
                </span>
              }
              checked={!!value.group_ids?.includes(g.id)}
              onChange={(on) => toggle('group_ids', g.id, on)}
            />
          ))}
          {groups.data?.length === 0 && <p className="muted">Aucun groupe. Créez-en dans Parc › Sites et groupes.</p>}
        </div>
      )}
      {mode === 'sites' && (
        <div className="pick-list">
          {(sites.data ?? []).map((s: any) => (
            <Check
              key={s.id}
              label={
                <span className="pick-row">
                  {s.name} <span className="muted">{s.machines} machine(s)</span>
                </span>
              }
              checked={!!value.site_ids?.includes(s.id)}
              onChange={(on) => toggle('site_ids', s.id, on)}
            />
          ))}
          {sites.data?.length === 0 && <p className="muted">Aucun site.</p>}
        </div>
      )}
      {mode === 'all' && <p className="muted">L’action s’appliquera à toutes les machines de votre périmètre, y compris celles enrôlées plus tard pour les politiques et règles.</p>}
    </div>
  )
}
