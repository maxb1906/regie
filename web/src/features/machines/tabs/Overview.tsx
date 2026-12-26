import type { Machine } from '@/app/registry'
import { bytes, date, dateTime } from '@/lib/format'
import { Badge, ErrorBox, KV, Loading, Meter, Notice, Panel } from '@/components/ui'
import { useMachineFull } from '../useMachine'

function yesNo(v: boolean | null | undefined, good = true) {
  if (v == null) return <span className="muted">inconnu</span>
  return <Badge tone={v === good ? 'ok' : 'bad'}>{v ? 'Activé' : 'Désactivé'}</Badge>
}

/** Une valeur par ligne : une liste de comptes séparés par des virgules se coupe n’importe où. */
function lines(v: string[] | null | undefined) {
  return v?.length ? v.map((x) => <div key={x}>{x}</div>) : null
}

const encLabel: Record<string, [string, 'ok' | 'bad' | 'warn' | 'muted']> = {
  on: ['Chiffré', 'ok'],
  off: ['Non chiffré', 'bad'],
  partial: ['Partiel', 'warn'],
  unknown: ['Inconnu', 'muted'],
}

export default function Overview({ machine }: { machine: Machine }) {
  const r = useMachineFull(machine.id)
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data) return <Loading />
  const inv = r.data.inventory
  if (!inv) return <Notice>L’agent n’a pas encore envoyé d’inventaire. Il arrive en général dans la minute qui suit la connexion.</Notice>
  const hw = inv.hardware ?? {}
  const os = inv.os ?? {}
  const sec = inv.security ?? {}
  const enc = encLabel[sec.disk_encryption ?? 'unknown'] ?? encLabel.unknown

  return (
    <div className="grid-sheet">
      <Panel title="Matériel">
        <KV
          items={[
            ['Fabricant', hw.manufacturer],
            ['Modèle', hw.model],
            ['Numéro de série', hw.serial && <span className="mono">{hw.serial}</span>],
            ['Processeur', `${hw.cpu_model ?? ''} (${hw.cpu_cores} cœurs, ${hw.cpu_threads} threads)`],
            ['Mémoire', bytes(hw.memory_bytes)],
            ['BIOS', hw.bios],
            ['Type', hw.is_virtual ? 'Machine virtuelle' : 'Machine physique'],
          ]}
        />
      </Panel>
      <Panel title="Système">
        <KV
          items={[
            ['Système', `${os.name ?? ''} ${os.version ?? ''}`],
            ['Build', os.build],
            ['Noyau', os.kernel],
            ['Architecture', os.arch],
            ['Domaine', inv.domain],
            ['Installé le', date(os.install_date)],
            ['Démarré le', dateTime(os.boot_time)],
            ['Sessions ouvertes', lines(inv.logged_users)],
            ['Inventaire du', dateTime(r.data.inventory_at)],
            ['Certificat agent valide jusqu’au', date(r.data.cert_not_after)],
          ]}
        />
      </Panel>
      <Panel title="Sécurité">
        <KV
          items={[
            [
              'Antivirus',
              sec.antivirus?.length ? (
                <div className="stack" style={{ gap: 4 }}>
                  {sec.antivirus.map((a: any) => (
                    <span key={a.name} className="row">
                      {a.name} {a.enabled ? <Badge tone={a.up_to_date ? 'ok' : 'warn'}>{a.up_to_date ? 'À jour' : 'Signatures anciennes'}</Badge> : <Badge tone="bad">Désactivé</Badge>}
                    </span>
                  ))}
                </div>
              ) : (
                <span className="muted">aucun détecté</span>
              ),
            ],
            ['Pare-feu', yesNo(sec.firewall_enabled)],
            ['Chiffrement du disque', <Badge tone={enc[1]}>{enc[0]}</Badge>],
            ['Mises à jour automatiques', yesNo(sec.auto_update)],
            ['Redémarrage en attente', sec.pending_reboot ? <Badge tone="warn">Oui</Badge> : 'Non'],
            ['Administrateurs locaux', lines(inv.local_admins)],
          ]}
        />
      </Panel>
      <Panel title="Disques">
        <div className="table-wrap">
        <table className="table table-dense">
          <thead>
            <tr>
              <th>Volume</th>
              <th>Taille</th>
              <th>Libre</th>
              <th>Occupation</th>
            </tr>
          </thead>
          <tbody>
            {(inv.disks ?? []).map((d: any) => (
              <tr key={d.mount}>
                <td>
                  <span className="mono">{d.mount}</span> <span className="muted small">{d.fs_type}</span>
                </td>
                <td className="nowrap">{bytes(d.total_bytes)}</td>
                <td className="nowrap">{bytes(d.free_bytes)}</td>
                <td>
                  <Meter value={d.used_pct} warn={85} bad={95} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      </Panel>
      <Panel title="Réseau" className="span-all">
        <div className="table-wrap">
        <table className="table table-dense">
          <thead>
            <tr>
              <th>Interface</th>
              <th>Adresses</th>
              <th>MAC</th>
            </tr>
          </thead>
          <tbody>
            {(inv.network ?? []).map((n: any) => (
              <tr key={n.name}>
                <td>{n.name}</td>
                <td className="mono nowrap">{n.ips?.length ? n.ips.map((ip: string) => <div key={ip}>{ip}</div>) : '—'}</td>
                <td className="mono nowrap">{n.mac || '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      </Panel>
      {machine.notes && (
        <Panel title="Notes">
          <p style={{ whiteSpace: 'pre-wrap' }}>{machine.notes}</p>
        </Panel>
      )}
    </div>
  )
}
