import { useState } from 'react'
import type { Machine } from '@/app/registry'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Empty, ErrorBox, Loading, Notice, Panel, useAction } from '@/components/ui'
import { categoryLabel, Decision, InstallModal } from './common'
import { MachineCves } from './cves'

export default function MachinePatches({ machine }: { machine: Machine }) {
  const { can } = useAuth()
  const r = useApi<any>(`/api/machines/${machine.id}/patches`)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [install, setInstall] = useState<{ ids?: string[]; label: string } | null>(null)
  const { run, busy } = useAction()
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data) return <Loading />
  const d = r.data
  const missing: any[] = d.missing ?? []
  const approve = can('patch.approve')
  return (
    <div className="stack">
      {d.pending_reboot && <Notice tone="warn">Un redémarrage est en attente pour terminer l’installation de mises à jour.</Notice>}
      <Panel
        flush
        title={d.scanned_at ? `Logiciels : ${missing.length} mise(s) à jour manquante(s)` : 'Logiciels'}
        actions={
          <>
            <span className="muted small">{d.scanned_at ? `Recherche du ${dateTime(d.scanned_at)} (${d.source})` : 'Jamais recherché'}</span>
            {approve && (
              <Button icon="refresh" busy={busy} disabled={!machine.online} onClick={() => run(() => api.post('/api/patches/scan', { targets: { machine_ids: [machine.id] } }), 'Recherche lancée ; résultat dans quelques minutes')}>
                Rechercher
              </Button>
            )}
            {approve && selected.size > 0 && (
              <Button variant="primary" onClick={() => setInstall({ ids: [...selected], label: `${selected.size} mise(s) à jour sélectionnée(s) sur ${machine.hostname}.` })}>
                Installer la sélection
              </Button>
            )}
            {approve && selected.size === 0 && missing.length > 0 && (
              <Button variant="primary" onClick={() => setInstall({ label: `Toutes les mises à jour approuvées manquantes sur ${machine.hostname}.` })}>
                Installer les approuvées
              </Button>
            )}
          </>
        }
      >
        {missing.length === 0 ? (
          <Empty title={d.scanned_at ? 'Système à jour' : 'Pas encore de recherche'}>{d.scanned_at ? 'Aucune mise à jour manquante lors de la dernière recherche.' : 'La première recherche a lieu 10 minutes après la connexion de l’agent.'}</Empty>
        ) : (
          <DataTable
            dense
            rows={missing}
            rowKey={(p) => p.id}
            selectable={approve}
            selected={selected}
            onSelect={setSelected}
            columns={[
              {
                key: 'title',
                label: 'Mise à jour',
                sortable: true,
                render: (p) => (
                  <div>
                    <div>{p.title}</div>
                    {p.kb && <div className="cell-sub">{p.kb}</div>}
                  </div>
                ),
              },
              { key: 'category', label: 'Catégorie', sortable: true, render: (p) => categoryLabel[p.category] ?? p.category },
              { key: 'severity', label: 'Sévérité', render: (p) => p.severity || <span className="muted">—</span> },
              { key: 'reboot', label: 'Redémarrage', render: (p) => (p.reboot ? <Badge tone="warn">Requis</Badge> : '') },
              { key: 'decision', label: 'Décision', render: (p) => <Decision d={p.decision} /> },
              { key: 'first_seen', label: 'Détectée', render: (p) => <span className="muted">{dateTime(p.first_seen)}</span> },
            ]}
          />
        )}
      </Panel>
      <MachineCves machine={machine} />
      {install && <InstallModal targets={{ machine_ids: [machine.id] }} ids={install.ids} label={install.label} onClose={() => { setInstall(null); r.reload() }} />}
    </div>
  )
}
