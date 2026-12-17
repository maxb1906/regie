import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, qs, type Paged } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable, Pager } from '@/components/DataTable'
import { Badge, Button, Check, ErrorBox, Field, Input, Modal, PageHeader, Panel, SearchBox, Select, Textarea, useAction } from '@/components/ui'
import { ImportCSV } from './common'

export function ContactForm({ contact, onClose, onSaved }: { contact?: any; onClose: () => void; onSaved: (id: string) => void }) {
  const sites = useApi<any[]>('/api/sites')
  const [v, setV] = useState<any>(contact ?? { name: '', email: '', phone: '', department: '', job_title: '', username: '', site_id: '', notes: '', active: true })
  const { run, busy } = useAction()
  const set = (k: string, x: any) => setV((o: any) => ({ ...o, [k]: x }))
  return (
    <Modal
      title={contact ? `Modifier ${contact.name}` : 'Nouveau contact'}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!v.name?.trim()}
            onClick={() =>
              run(async () => {
                const body = { name: v.name, email: v.email, phone: v.phone, department: v.department, job_title: v.job_title, username: v.username, site_id: v.site_id ?? '', notes: v.notes, active: v.active }
                const r = contact ? await api.put(`/api/cmdb/contacts/${contact.id}`, body) : await api.post('/api/cmdb/contacts', body)
                onSaved(r.id ?? contact?.id)
                onClose()
              }, 'Contact enregistré')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="form-grid">
        <Field label="Nom">
          <Input value={v.name} onChange={(e) => set('name', e.target.value)} autoFocus />
        </Field>
        <Field label="E-mail" hint="Sert d’identifiant sur le portail">
          <Input type="email" value={v.email} onChange={(e) => set('email', e.target.value)} />
        </Field>
        <Field label="Téléphone">
          <Input value={v.phone} onChange={(e) => set('phone', e.target.value)} />
        </Field>
        <Field label="Service">
          <Input value={v.department} onChange={(e) => set('department', e.target.value)} />
        </Field>
        <Field label="Fonction">
          <Input value={v.job_title} onChange={(e) => set('job_title', e.target.value)} />
        </Field>
        <Field label="Identifiant Windows / LDAP" hint="Permet de reconnaître l’utilisateur habituel d’un poste">
          <Input value={v.username} onChange={(e) => set('username', e.target.value)} />
        </Field>
        <Field label="Site">
          <Select value={v.site_id ?? ''} onChange={(e) => set('site_id', e.target.value)} options={[{ value: '', label: '—' }, ...(sites.data ?? []).map((s) => ({ value: s.id, label: s.name }))]} />
        </Field>
        <div className="field">
          <Check label="Actif" checked={v.active} onChange={(x) => set('active', x)} hint="Un contact inactif perd son accès au portail" />
        </div>
        <Field label="Notes" wide>
          <Textarea value={v.notes} onChange={(e) => set('notes', e.target.value)} />
        </Field>
      </div>
    </Modal>
  )
}

export default function ContactsPage() {
  const { can } = useAuth()
  const nav = useNavigate()
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [inactive, setInactive] = useState(false)
  const [portal, setPortal] = useState(false)
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [importing, setImporting] = useState(false)
  const r = useApi<Paged<any>>(`/api/cmdb/contacts${qs({ q: dq, inactive: inactive ? '1' : '', portal: portal ? '1' : '', page, per_page: 50 })}`)
  const write = can('cmdb.write')
  return (
    <div className="page">
      <PageHeader
        title="Contacts"
        subtitle="Utilisateurs du parc : propriétaires de CI et demandeurs du portail."
        actions={
          <>
            <Button icon="download" onClick={() => (window.location.href = '/api/cmdb/contacts/export.csv')}>
              Exporter
            </Button>
            {write && (
              <>
                <Button icon="upload" onClick={() => setImporting(true)}>
                  Importer
                </Button>
                <Button variant="primary" icon="plus" onClick={() => setCreating(true)}>
                  Nouveau contact
                </Button>
              </>
            )}
          </>
        }
      />
      <Panel flush>
        <div className="panel-body toolbar">
          <SearchBox value={q} onChange={(v) => { setQ(v); setPage(1) }} placeholder="Nom, e-mail, service, identifiant" />
          <Check label="Inclure les inactifs" checked={inactive} onChange={setInactive} />
          <Check label="Accès portail" checked={portal} onChange={setPortal} />
        </div>
        <ErrorBox error={r.error} />
        <DataTable
          dense
          rows={r.data?.items ?? []}
          rowKey={(c) => c.id}
          onRowClick={(c) => nav(`/cmdb/contacts/${c.id}`)}
          empty={r.loading ? 'Chargement…' : 'Aucun contact.'}
          columns={[
            { key: 'name', label: 'Nom', render: (c) => <span className="cell-main">{c.name}</span> },
            { key: 'email', label: 'E-mail' },
            { key: 'department', label: 'Service' },
            { key: 'site_name', label: 'Site', render: (c) => c.site_name ?? '—' },
            {
              key: 'portal',
              label: 'Portail',
              render: (c) => (c.portal_enabled ? c.portal_active ? <Badge tone="ok">actif</Badge> : <Badge tone="info">invité</Badge> : ''),
            },
            { key: 'last_login', label: 'Dernière connexion', render: (c) => <span className="muted small">{c.last_login ? ago(c.last_login) : ''}</span> },
            { key: 'active', label: '', render: (c) => (c.anonymized ? <Badge>anonymisé</Badge> : !c.active ? <Badge>inactif</Badge> : '') },
          ]}
        />
        {r.data && <Pager page={page} perPage={r.data.per_page} total={r.data.total} onPage={setPage} />}
      </Panel>
      {creating && <ContactForm onClose={() => setCreating(false)} onSaved={(id) => nav(`/cmdb/contacts/${id}`)} />}
      {importing && (
        <ImportCSV
          url="/api/cmdb/contacts/import"
          title="Importer des contacts"
          help="Fichier CSV avec une colonne « nom » (ou name). Colonnes facultatives : email, telephone, service, fonction, identifiant, site. Un contact dont l’e-mail existe déjà est mis à jour."
          onClose={() => setImporting(false)}
          onDone={r.reload}
        />
      )}
    </div>
  )
}
