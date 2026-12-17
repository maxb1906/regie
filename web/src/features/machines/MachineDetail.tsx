import { Suspense, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago, osLabel } from '@/lib/format'
import { allMachineTabs, type Machine } from '@/app/registry'
import { useAuth } from '@/app/auth'
import { Badge, Button, Confirm, ErrorBox, Field, Loading, Modal, OnlineDot, Select, Tabs, Textarea, useAction } from '@/components/ui'

export interface MachineFull {
  machine: Machine
  inventory: any
  inventory_at: string | null
  cert_not_after: string | null
}

function EditModal({ m, onClose, onSaved }: { m: Machine; onClose: () => void; onSaved: () => void }) {
  const groups = useApi<any[]>('/api/groups')
  const [group, setGroup] = useState(m.group_id ?? '')
  const [notes, setNotes] = useState(m.notes ?? '')
  const { run, busy } = useAction()
  return (
    <Modal
      title={`Modifier ${m.hostname}`}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            onClick={() =>
              run(async () => {
                await api.put(`/api/machines/${m.id}`, { group_id: group || null, notes })
                onSaved()
                onClose()
              }, 'Machine enregistrée')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="stack">
        <Field label="Groupe">
          <Select
            value={group}
            onChange={(e) => setGroup(e.target.value)}
            options={[{ value: '', label: 'Sans groupe' }, ...(groups.data ?? []).map((g) => ({ value: g.id, label: `${g.site_name ? g.site_name + ' › ' : ''}${g.name}` }))]}
          />
        </Field>
        <Field label="Notes" hint="Visibles par tous les opérateurs ayant accès à la machine.">
          <Textarea value={notes} onChange={(e) => setNotes(e.target.value)} />
        </Field>
      </div>
    </Modal>
  )
}

export default function MachineDetail() {
  const { id } = useParams()
  const navigate = useNavigate()
  const { can } = useAuth()
  const [params, setParams] = useSearchParams()
  const r = useApi<MachineFull>(`/api/machines/${id}`, { interval: 30000 })
  const [edit, setEdit] = useState(false)
  const [confirm, setConfirm] = useState<'revoke' | 'delete' | null>(null)
  const { run, busy } = useAction()

  if (r.error) return <ErrorBox error={r.error} onRetry={r.reload} />
  if (!r.data) return <Loading />
  const m = r.data.machine
  const tabs = allMachineTabs.filter((t) => can(t.perm) && (!t.os || t.os.includes(m.os)))
  const tab = tabs.find((t) => t.id === params.get('tab')) ?? tabs[0]
  const Tab = tab.component

  return (
    <div className="page">
      <div className="page-header">
        <div>
          <p className="small">
            <Link className="link" to="/machines">
              Machines
            </Link>
            {m.group_name && <span className="muted"> › {m.group_name}</span>}
          </p>
          <div className="machine-title">
            <h1>{m.hostname}</h1>
            <OnlineDot online={m.online} />
            {m.revoked && <Badge tone="bad">Certificat révoqué</Badge>}
          </div>
          <div className="machine-meta">
            <span>
              {m.os_name || osLabel[m.os]} {m.os_version}
            </span>
            <span className="mono">{m.ip}</span>
            {m.logged_user && <span>Session : {m.logged_user}</span>}
            <span>{m.online ? 'Connectée' : `Vue ${ago(m.last_seen)}`}</span>
            <span>Agent {m.agent_version}</span>
          </div>
        </div>
        <div className="page-actions">
          {can('machines.write') && (
            <>
              <Button
                icon="refresh"
                busy={busy}
                disabled={!m.online}
                onClick={() => run(() => api.post(`/api/machines/${m.id}/inventory/refresh`), 'Inventaire demandé, il sera à jour dans quelques secondes')}
              >
                Actualiser l’inventaire
              </Button>
              <Button icon="edit" onClick={() => setEdit(true)}>
                Modifier
              </Button>
              {!m.revoked && (
                <Button variant="ghost" onClick={() => setConfirm('revoke')}>
                  Révoquer
                </Button>
              )}
              <Button variant="ghost" icon="trash" onClick={() => setConfirm('delete')}>
                Supprimer
              </Button>
            </>
          )}
        </div>
      </div>

      <Tabs tabs={tabs.map((t) => ({ id: t.id, label: t.label }))} value={tab.id} onChange={(v) => setParams({ tab: v }, { replace: true })} />
      <Suspense fallback={<Loading />}>
        <Tab machine={m} key={tab.id} />
      </Suspense>

      {edit && <EditModal m={m} onClose={() => setEdit(false)} onSaved={r.reload} />}
      {confirm === 'revoke' && (
        <Confirm
          title="Révoquer le certificat de l’agent"
          confirmLabel="Révoquer"
          danger
          typed={m.hostname}
          onClose={() => setConfirm(null)}
          onConfirm={async () => {
            await api.post(`/api/machines/${m.id}/revoke`)
            r.reload()
          }}
        >
          L’agent sera déconnecté immédiatement et ne pourra plus se reconnecter. Pour le réutiliser, il faudra le réenrôler avec un nouveau jeton.
        </Confirm>
      )}
      {confirm === 'delete' && (
        <Confirm
          title="Supprimer la machine"
          confirmLabel="Supprimer"
          danger
          typed={m.hostname}
          onClose={() => setConfirm(null)}
          onConfirm={async () => {
            await api.del(`/api/machines/${m.id}`)
            navigate('/machines')
          }}
        >
          L’inventaire, les métriques et l’historique de cette machine seront effacés et son certificat révoqué. Le journal d’audit est conservé. L’agent installé sur la machine n’est pas désinstallé.
        </Confirm>
      )}
    </div>
  )
}
