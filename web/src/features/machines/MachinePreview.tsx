import { Link } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { ago, bytes, dateTime, osLabel } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Copyable, Drawer, ErrorBox, KV, Loading, Meter, OnlineDot } from '@/components/ui'
import type { MachineFull } from './MachineDetail'

/** Aperçu d'une machine dans le tiroir latéral (1.5.1). */
export function MachinePreview({ id, onClose }: { id: string; onClose: () => void }) {
  const { can } = useAuth()
  const r = useApi<MachineFull>(`/api/machines/${id}`, { interval: 30000 })
  const m = r.data?.machine
  const inv = r.data?.inventory
  const disks: any[] = inv?.disks ?? []
  return (
    <Drawer
      title={m?.hostname ?? 'Machine'}
      subtitle={m && <span className="row"><OnlineDot online={m.online} /> <span>{m.os_name || osLabel[m.os] || m.os}</span>{m.group_name && <span className="muted">· {m.group_name}</span>}</span>}
      href={`/machines/${id}`}
      onClose={onClose}
    >
      {!r.data && !r.error && <Loading />}
      <ErrorBox error={r.error} onRetry={r.reload} />
      {m && (
        <div className="stack">
          <div className="row">
            <Link className="btn btn-default" to={`/machines/${id}`}>Fiche complète</Link>
            {can('remote.use') && (
              <Link className="btn btn-default" to={`/machines/${id}?tab=remote`}>
                Prise en main
              </Link>
            )}
            {can('tickets.write') && (
              <Link className="btn btn-default" to={`/machines/${id}?tab=tickets`}>
                Tickets
              </Link>
            )}
          </div>
          <KV
            items={[
              ['Adresse IP', m.ip ? <Copyable text={m.ip} /> : null],
              ['Utilisateur', m.logged_user],
              ['Site', m.site_name],
              ['Modèle', [m.manufacturer, m.model].filter(Boolean).join(' ')],
              ['Numéro de série', m.serial ? <Copyable text={m.serial} /> : null],
              ['Agent', m.agent_version && <span className="mono">{m.agent_version}</span>],
              ['Vu', m.online ? 'maintenant' : m.last_seen ? <span title={dateTime(m.last_seen)}>{ago(m.last_seen)}</span> : 'jamais'],
              ['Processeur', <Meter value={m.cpu_pct} />],
              ['Mémoire', <Meter value={m.mem_pct} />],
            ]}
          />
          {disks.length > 0 && (
            <section>
              <h3 className="drawer-section">Disques</h3>
              <KV
                items={disks.slice(0, 6).map((d: any) => [
                  <span className="mono">{d.mount}</span>,
                  <span className="row" style={{ gap: 8 }}>
                    <Meter value={d.used_pct} />
                    <span className="muted small">{bytes(d.total_bytes)}</span>
                  </span>,
                ])}
              />
            </section>
          )}
          {m.notes && (
            <section>
              <h3 className="drawer-section">Notes</h3>
              <p style={{ whiteSpace: 'pre-wrap' }}>{m.notes}</p>
            </section>
          )}
        </div>
      )}
    </Drawer>
  )
}
