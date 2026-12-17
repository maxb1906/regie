import { Link } from 'react-router-dom'
import type { Machine } from '@/app/registry'
import { useAuth } from '@/app/auth'
import { useApi } from '@/lib/hooks'
import { Badge, Button, Empty, ErrorBox, KV, Notice, Panel, useAction } from '@/components/ui'
import { oemActions, runOEM, type OEMAction } from './common'

const statuses: Record<string, string> = { success: 'réussi', failed: 'échec', timeout: 'délai dépassé', cancelled: 'annulé', expired: 'expiré', running: 'en cours', pending: 'en attente' }
const fmt = (d: string) => new Date(d).toLocaleString('fr-BE')

/** Onglet « Pilotes et BIOS » (postes Windows). */
export default function MachineOEM({ machine }: { machine: Machine }) {
  const m = machine as any
  const { can } = useAuth()
  const r = useApi<any>(`/api/machines/${m.id}/oemupdate`, { interval: 30000 })
  const { run, busy } = useAction()
  const act = (a: OEMAction) =>
    run(async () => {
      await runOEM(a, { machine_ids: [m.id] })
      setTimeout(r.reload, 3000)
    }, `${oemActions[a]} : demandé`)
  const s = r.data
  const actions = can('patch.approve') && (
    <div className="row">
      {!s?.tool_installed && s?.vendor && <Button icon="download" busy={busy} onClick={() => act('install_tool')}>{oemActions.install_tool}</Button>}
      {!s && <Button busy={busy} onClick={() => act('status')}>{oemActions.status}</Button>}
      {s?.tool_installed && <Button icon="search" busy={busy} onClick={() => act('scan')}>{oemActions.scan}</Button>}
      {s?.tool_installed && <Button variant="primary" icon="play" busy={busy} onClick={() => act('apply')}>{oemActions.apply}</Button>}
    </div>
  )
  if (r.error) return <ErrorBox error={r.error} />
  return (
    <Panel title="Pilotes et BIOS (outil du constructeur)">
      <div className="stack">
        {!s ? (
          <Empty title="État inconnu">Lancez une vérification : l’agent détecte le constructeur et l’outil (Dell Command Update, HP Image Assistant, Lenovo System Update).</Empty>
        ) : !s.vendor ? (
          <Notice>Constructeur « {s.manufacturer || 'inconnu'} » : pas d’outil pris en charge. Seuls Dell, HP et Lenovo le sont.</Notice>
        ) : (
          <>
            <KV
              items={[
                ['Machine', `${s.manufacturer} ${s.model}`],
                ['Outil', <>{s.tool} {s.tool_installed ? <Badge tone="ok">installé</Badge> : <Badge tone="warn">absent</Badge>}</>],
                ['Mises à jour', s.available < 0 ? <span className="muted">non analysé</span> : s.available === 0 ? <Badge tone="ok">à jour</Badge> : <Badge tone="warn">{s.available} disponible(s)</Badge>],
                ['Dernière action', <>{oemActions[s.last_action as OEMAction] ?? s.last_action} — {statuses[s.last_status] ?? s.last_status} · {fmt(s.checked_at)} {s.last_job_id && <Link to={`/jobs/${s.last_job_id}`}>job</Link>}</>],
              ]}
            />
            {s.reboot_required && <Notice tone="warn">Redémarrage nécessaire pour terminer l’installation (non forcé par Régie).</Notice>}
            {s.updates?.length > 0 && (
              <table className="table">
                <thead><tr><th>Mise à jour</th><th>Version</th><th>Type</th><th>Urgence</th></tr></thead>
                <tbody>
                  {s.updates.map((u: any, i: number) => (
                    <tr key={i}><td>{u.name}</td><td>{u.version}</td><td>{u.category}</td><td>{u.urgency}</td></tr>
                  ))}
                </tbody>
              </table>
            )}
          </>
        )}
        {actions}
        <p className="muted small">L’installation ne redémarre jamais le poste. Les mises à jour BIOS sur portable demandent le secteur ; BitLocker est suspendu par l’outil lui-même.</p>
      </div>
    </Panel>
  )
}
