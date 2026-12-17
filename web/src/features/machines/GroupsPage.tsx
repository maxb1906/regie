import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { PowerModal } from '@/features/power/PowerModal'
import { OEMModal } from '@/features/oemupdate/OEMGroupModal'
import { Button, Confirm, ErrorBox, Field, IconButton, Input, Modal, PageHeader, Panel, Select, Textarea, useAction } from '@/components/ui'

type Site = { id: string; name: string; description: string; groups: number; machines: number }
type Group = { id: string; site_id: string | null; site_name: string | null; name: string; description: string; require_remote_consent: boolean; machines: number; online: number }

function SiteModal({ site, onClose, onSaved }: { site?: Site; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState(site?.name ?? '')
  const [description, setDescription] = useState(site?.description ?? '')
  const { run, busy } = useAction()
  const save = () =>
    run(async () => {
      if (site) await api.put(`/api/sites/${site.id}`, { name, description })
      else await api.post('/api/sites', { name, description })
      onSaved()
      onClose()
    }, site ? 'Site enregistré' : 'Site créé')
  return (
    <Modal
      title={site ? 'Modifier le site' : 'Nouveau site'}
      onClose={onClose}
      size="sm"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={!name.trim()} onClick={save}>
            {site ? 'Enregistrer' : 'Créer le site'}
          </Button>
        </>
      }
    >
      <div className="stack">
        <Field label="Nom">
          <Input value={name} onChange={(e) => setName(e.target.value)} autoFocus />
        </Field>
        <Field label="Description">
          <Textarea value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
      </div>
    </Modal>
  )
}

function GroupModal({ group, sites, onClose, onSaved }: { group?: Group; sites: Site[]; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState({
    name: group?.name ?? '',
    description: group?.description ?? '',
    site_id: group?.site_id ?? '',
    require_remote_consent: false,
  })
  const { run, busy } = useAction()
  const save = () =>
    run(async () => {
      const body = { ...f, site_id: f.site_id || null }
      if (group) await api.put(`/api/groups/${group.id}`, body)
      else await api.post('/api/groups', body)
      onSaved()
      onClose()
    }, group ? 'Groupe enregistré' : 'Groupe créé')
  return (
    <Modal
      title={group ? 'Modifier le groupe' : 'Nouveau groupe'}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={!f.name.trim()} onClick={save}>
            {group ? 'Enregistrer' : 'Créer le groupe'}
          </Button>
        </>
      }
    >
      <div className="stack">
        <Field label="Nom">
          <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} autoFocus />
        </Field>
        <Field label="Site">
          <Select value={f.site_id} onChange={(e) => setF({ ...f, site_id: e.target.value })} options={[{ value: '', label: 'Aucun site' }, ...sites.map((s) => ({ value: s.id, label: s.name }))]} />
        </Field>
        <Field label="Description">
          <Textarea value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} />
        </Field>
      </div>
    </Modal>
  )
}

export default function GroupsPage() {
  const { can } = useAuth()
  const sites = useApi<Site[]>('/api/sites')
  const groups = useApi<Group[]>('/api/groups')
  const [siteModal, setSiteModal] = useState<Site | 'new' | null>(null)
  const [oem, setOem] = useState<Group | null>(null)
  const [power, setPower] = useState<Group | null>(null)
  const [groupModal, setGroupModal] = useState<Group | 'new' | null>(null)
  const [del, setDel] = useState<{ kind: 'site' | 'group'; id: string; name: string } | null>(null)
  const write = can('machines.write')
  const reload = () => {
    sites.reload()
    groups.reload()
  }

  return (
    <div className="page">
      <PageHeader
        title="Sites et groupes"
        subtitle="Les groupes organisent le parc et délimitent le périmètre des opérateurs. Un site regroupe des groupes (agence, bâtiment, client)."
        actions={
          write && (
            <>
              <Button icon="plus" onClick={() => setSiteModal('new')}>
                Nouveau site
              </Button>
              <Button variant="primary" icon="plus" onClick={() => setGroupModal('new')}>
                Nouveau groupe
              </Button>
            </>
          )
        }
      />
      <ErrorBox error={groups.error ?? sites.error} />
      <Panel flush title="Groupes">
        <DataTable
          rows={groups.data ?? []}
          rowKey={(g) => g.id}
          empty="Aucun groupe. Les machines enrôlées sans groupe restent visibles des administrateurs."
          columns={[
            {
              key: 'name',
              label: 'Groupe',
              sortable: true,
              render: (g) => (
                <div>
                  <Link className="cell-main link" to={`/machines?group_id=${g.id}`}>
                    {g.name}
                  </Link>
                  {g.description && <div className="cell-sub">{g.description}</div>}
                </div>
              ),
            },
            { key: 'site_name', label: 'Site', sortable: true, render: (g) => g.site_name ?? <span className="muted">—</span> },
            { key: 'machines', label: 'Machines', sortable: true, align: 'right' },
            { key: 'online', label: 'En ligne', sortable: true, align: 'right' },
            {
              key: 'actions',
              label: '',
              align: 'right',
              render: (g) =>
                (write || can('power.use') || can('patch.approve')) && (
                  <span className="row" style={{ justifyContent: 'flex-end' }}>
                    {can('patch.approve') && <IconButton icon="chip" label="Pilotes et BIOS du groupe" onClick={() => setOem(g)} />}
                    {can('power.use') && <IconButton icon="power" label="Alimentation du groupe" onClick={() => setPower(g)} />}
                    {write && <IconButton icon="edit" label="Modifier" onClick={() => setGroupModal(g)} />}
                    {write && <IconButton icon="trash" label="Supprimer" onClick={() => setDel({ kind: 'group', id: g.id, name: g.name })} />}
                  </span>
                ),
            },
          ]}
        />
      </Panel>
      <Panel flush title="Sites">
        <DataTable
          rows={sites.data ?? []}
          rowKey={(s) => s.id}
          empty="Aucun site."
          columns={[
            {
              key: 'name',
              label: 'Site',
              sortable: true,
              render: (s) => (
                <div>
                  <Link className="cell-main link" to={`/machines?site_id=${s.id}`}>
                    {s.name}
                  </Link>
                  {s.description && <div className="cell-sub">{s.description}</div>}
                </div>
              ),
            },
            { key: 'groups', label: 'Groupes', align: 'right', sortable: true },
            { key: 'machines', label: 'Machines', align: 'right', sortable: true },
            {
              key: 'actions',
              label: '',
              align: 'right',
              render: (s) =>
                write && (
                  <span className="row" style={{ justifyContent: 'flex-end' }}>
                    <IconButton icon="edit" label="Modifier" onClick={() => setSiteModal(s)} />
                    <IconButton icon="trash" label="Supprimer" onClick={() => setDel({ kind: 'site', id: s.id, name: s.name })} />
                  </span>
                ),
            },
          ]}
        />
      </Panel>
      {siteModal && <SiteModal site={siteModal === 'new' ? undefined : siteModal} onClose={() => setSiteModal(null)} onSaved={reload} />}
      {oem && <OEMModal targets={{ group_ids: [oem.id] }} title={oem.name} onClose={() => setOem(null)} />}
      {power && <PowerModal targets={{ group_ids: [power.id] }} title={power.name} onClose={() => setPower(null)} />}
      {groupModal && <GroupModal group={groupModal === 'new' ? undefined : groupModal} sites={sites.data ?? []} onClose={() => setGroupModal(null)} onSaved={reload} />}
      {del && (
        <Confirm
          title={del.kind === 'site' ? 'Supprimer le site' : 'Supprimer le groupe'}
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/${del.kind === 'site' ? 'sites' : 'groups'}/${del.id}`)
            reload()
          }}
        >
          {del.kind === 'site'
            ? `Le site « ${del.name} » sera supprimé ; ses groupes seront conservés sans site.`
            : `Le groupe « ${del.name} » sera supprimé ; ses machines resteront dans le parc, sans groupe.`}
        </Confirm>
      )}
    </div>
  )
}
