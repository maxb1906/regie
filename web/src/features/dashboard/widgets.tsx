import { createContext, useContext } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { ago, osLabel, plural } from '@/lib/format'
import { Empty, Loading, Panel } from '@/components/ui'
import { useAuth } from '@/app/auth'

/** Données de /api/dashboard partagées par les widgets intégrés (un seul appel). */
export const DashboardData = createContext<{ s: any; machines: Lamp[]; alerts: any[] } | null>(null)
const useData = () => useContext(DashboardData)

interface Lamp {
  id: string
  hostname: string
  online: boolean
  group_name: string | null
  last_seen: string | null
}

/** Plan de feu : chaque machine est un projecteur, regroupé par groupe. */
export function Plot() {
  const d = useData()
  const navigate = useNavigate()
  const { can } = useAuth()
  if (!d) return <Loading />
  const { machines, alerts } = d
  if (d.s.machines.total === 0)
    return (
      <Panel>
        <Empty title="Aucune machine enrôlée" action={can('agents.enroll') ? <Link className="btn btn-primary" to="/agents">Installer l’agent sur une machine</Link> : undefined}>
          Créez un jeton d’enrôlement puis lancez la commande d’installation sur chaque poste ou serveur.
        </Empty>
      </Panel>
    )
  const sev: Record<string, string> = {}
  for (const a of alerts) {
    if (!a.machine_id) continue
    if (a.severity === 'critical' || sev[a.machine_id] !== 'bad') sev[a.machine_id] = a.severity === 'critical' ? 'bad' : 'warn'
  }
  const groups = new Map<string, Lamp[]>()
  for (const m of machines) {
    const g = m.group_name ?? 'Sans groupe'
    if (!groups.has(g)) groups.set(g, [])
    groups.get(g)!.push(m)
  }
  const online = machines.filter((m) => m.online).length
  return (
    <section className="plot" aria-label="Plan de feu du parc">
      <div className="plot-head">
        <h2>
          {online} sur {plural(machines.length, 'machine', 'machines')} en ligne
        </h2>
        <div className="plot-legend">
          <span>
            <i className="lamp on" style={{ width: 12, height: 12 }} /> en ligne
          </span>
          <span>
            <i className="lamp warn" style={{ width: 12, height: 12, animation: 'none' }} /> alerte
          </span>
          <span>
            <i className="lamp bad" style={{ width: 12, height: 12, animation: 'none' }} /> alerte critique
          </span>
          <span>
            <i className="lamp" style={{ width: 12, height: 12 }} /> hors ligne
          </span>
        </div>
      </div>
      <div className={`plot-groups${machines.length > 150 ? ' dense' : ''}`}>
        {[...groups.entries()].map(([g, list]) => (
          <div key={g} className="plot-group" style={{ flexGrow: list.length }}>
            <h3>
              {g}
              <span>
                {list.filter((m) => m.online).length}/{list.length}
              </span>
            </h3>
            <div className="lamps">
              {list.map((m) => {
                const state = sev[m.id] ?? (m.online ? 'on' : '')
                return (
                  <button
                    key={m.id}
                    className={`lamp ${state}`}
                    title={`${m.hostname} — ${m.online ? 'en ligne' : `hors ligne, vu ${ago(m.last_seen)}`}${sev[m.id] ? ', alerte ouverte' : ''}`}
                    aria-label={m.hostname}
                    onClick={() => navigate(`/machines/${m.id}`)}
                    style={{ padding: 0, cursor: 'pointer' }}
                  />
                )
              })}
            </div>
          </div>
        ))}
      </div>
    </section>
  )
}

function Figure({ value, label, to, tone }: { value: number | string; label: string; to?: string; tone?: 'bad' | 'warn' }) {
  const cls = `figure ${tone && Number(value) > 0 ? `figure-${tone}` : ''}`
  const body = (
    <>
      <div className="figure-value">{typeof value === 'number' ? value.toLocaleString('fr-FR') : value}</div>
      <div className="figure-label">{label}</div>
    </>
  )
  return to ? (
    <Link to={to} className={cls}>
      {body}
    </Link>
  ) : (
    <div className={cls}>{body}</div>
  )
}

export function Figures() {
  const d = useData()
  if (!d) return <Loading />
  const s = d.s
  return (
    <div className="figures" style={{ marginBottom: 0 }}>
      <Figure value={s.alerts.critical} label="Alertes critiques" to="/alerts" tone="bad" />
      <Figure value={s.alerts.warning} label="Alertes à surveiller" to="/alerts" tone="warn" />
      <Figure value={s.machines.offline} label="Machines hors ligne" to="/machines?online=false" />
      <Figure value={s.patches.machines_missing} label="Machines avec mises à jour en attente" to="/patches" tone="warn" />
      <Figure value={s.patches.reboot_pending} label="Redémarrages en attente" to="/patches" />
      <Figure value={s.policies.non_compliant} label="Politiques non conformes" to="/config" tone="warn" />
      <Figure value={s.jobs_24h.failed} label="Jobs en échec (24 h)" to="/jobs?status=failed" tone="bad" />
    </div>
  )
}

export function Disks() {
  const d = useData()
  if (!d) return <Loading />
  return (
    <Panel title="Disques presque pleins">
      {d.s.disk_full.length ? (
        <ul className="list-plain">
          {d.s.disk_full.map((m: any) => (
            <li key={m.id}>
              <Link className="link" to={`/machines/${m.id}`}>
                {m.hostname}
              </Link>
              <strong>{Math.round(m.value)} %</strong>
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">Aucun disque au-delà de 85 %.</p>
      )}
    </Panel>
  )
}

export function Absent() {
  const d = useData()
  if (!d) return <Loading />
  return (
    <Panel title="Absentes depuis plus de 7 jours">
      {d.s.offline_long.length ? (
        <ul className="list-plain">
          {d.s.offline_long.map((m: any) => (
            <li key={m.id}>
              <Link className="link" to={`/machines/${m.id}`}>
                {m.hostname}
              </Link>
              <span className="muted">{Math.floor(m.value)} jours</span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">Toutes les machines se sont manifestées cette semaine.</p>
      )}
    </Panel>
  )
}

export function Breakdown() {
  const d = useData()
  if (!d) return <Loading />
  const s = d.s
  return (
    <Panel title="Répartition">
      <ul className="list-plain">
        {Object.entries(s.by_os as Record<string, number>).map(([os, n]) => (
          <li key={os}>
            <span>{osLabel[os] ?? os}</span>
            <strong>{n}</strong>
          </li>
        ))}
        <li>
          <span>Jobs réussis (24 h)</span>
          <strong>{s.jobs_24h.success}</strong>
        </li>
        <li>
          <span>Jobs en cours</span>
          <strong>{s.jobs_24h.running}</strong>
        </li>
      </ul>
    </Panel>
  )
}
