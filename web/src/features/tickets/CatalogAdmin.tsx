import { useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, Confirm, Field, IconButton, Input, Modal, PageHeader, Panel, Select, Textarea, useAction } from '@/components/ui'
import { ContactPicker, priorityLabel, useTicketUsers } from '@/components/itsm'

const formTypes = [
  { value: 'text', label: 'Texte' },
  { value: 'textarea', label: 'Texte long' },
  { value: 'number', label: 'Nombre' },
  { value: 'date', label: 'Date' },
  { value: 'select', label: 'Liste' },
  { value: 'bool', label: 'Oui / non' },
  { value: 'my_machine', label: 'Poste du demandeur' },
]

const blank = {
  name: '',
  description: '',
  category: '',
  form: [],
  requires_approval: false,
  approver_ids: [],
  queue_id: null,
  priority: 3,
  tasks: [],
  action: {},
  portal_visible: true,
  enabled: true,
  position: 100,
}

function ItemForm({ item, onClose, onSaved }: { item?: any; onClose: () => void; onSaved: () => void }) {
  const queues = useApi<any[]>('/api/tickets/queues')
  const users = useTicketUsers()
  const apps = useApi<any>('/api/catalog/apps')
  const [v, setV] = useState<any>(() => {
    const x = item ? { ...item } : { ...blank }
    x.form = (x.form ?? []).map((f: any) => ({ ...f, optionsText: (f.options ?? []).join(', ') }))
    return x
  })
  const { run, busy } = useAction()
  const set = (k: string, x: any) => setV((o: any) => ({ ...o, [k]: x }))
  const setField = (i: number, k: string, x: any) => set('form', v.form.map((f: any, j: number) => (j === i ? { ...f, [k]: x } : f)))
  const appList: any[] = Array.isArray(apps.data) ? apps.data : apps.data?.items ?? []
  const save = () =>
    run(async () => {
      const body = {
        name: v.name,
        description: v.description,
        category: v.category,
        form: v.form.map(({ optionsText, ...f }: any) => ({ ...f, options: f.type === 'select' ? String(optionsText ?? '').split(',').map((s: string) => s.trim()).filter(Boolean) : undefined })),
        requires_approval: v.requires_approval,
        approver_ids: v.approver_ids ?? [],
        queue_id: v.queue_id || null,
        priority: Number(v.priority),
        tasks: (v.tasks ?? []).filter((t: any) => t.title?.trim()),
        action: v.action?.kind ? v.action : {},
        portal_visible: v.portal_visible,
        enabled: v.enabled,
        position: Number(v.position),
      }
      if (item) await api.put(`/api/tickets/catalog/${item.id}`, body)
      else await api.post('/api/tickets/catalog', body)
      onSaved()
      onClose()
    }, 'Élément enregistré')
  return (
    <Modal
      title={item ? `Modifier « ${item.name} »` : 'Nouvel élément du catalogue'}
      size="xl"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={!v.name.trim()} onClick={save}>
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="stack">
        <div className="form-grid">
          <Field label="Nom">
            <Input value={v.name} onChange={(e) => set('name', e.target.value)} />
          </Field>
          <Field label="Catégorie">
            <Input value={v.category} onChange={(e) => set('category', e.target.value)} placeholder="Matériel, Accès, Logiciel…" />
          </Field>
          <Field label="Description" wide>
            <Textarea value={v.description} onChange={(e) => set('description', e.target.value)} />
          </Field>
          <Field label="File de traitement">
            <Select value={v.queue_id ?? ''} onChange={(e) => set('queue_id', e.target.value)} options={[{ value: '', label: 'File par défaut' }, ...(queues.data ?? []).map((q) => ({ value: q.id, label: q.name }))]} />
          </Field>
          <Field label="Priorité">
            <Select value={String(v.priority)} onChange={(e) => set('priority', Number(e.target.value))} options={[1, 2, 3, 4].map((p) => ({ value: String(p), label: priorityLabel[p] }))} />
          </Field>
          <Field label="Ordre d’affichage">
            <Input type="number" value={v.position} onChange={(e) => set('position', e.target.value)} />
          </Field>
          <div className="field">
            <Check label="Visible sur le portail" checked={v.portal_visible} onChange={(x) => set('portal_visible', x)} />
            <Check label="Actif" checked={v.enabled} onChange={(x) => set('enabled', x)} />
          </div>
        </div>

        <h3>Formulaire</h3>
        {v.form.length === 0 && <p className="muted small">Aucun champ : la demande ne contiendra que sa description.</p>}
        {v.form.map((f: any, i: number) => (
          <div key={i} className="row" style={{ alignItems: 'flex-end' }}>
            <Field label="Libellé">
              <Input value={f.label} onChange={(e) => setField(i, 'label', e.target.value)} />
            </Field>
            <Field label="Clé">
              <Input value={f.key} onChange={(e) => setField(i, 'key', e.target.value)} placeholder="auto" style={{ maxWidth: 120 }} />
            </Field>
            <Field label="Type">
              <Select value={f.type} onChange={(e) => setField(i, 'type', e.target.value)} options={formTypes} />
            </Field>
            {f.type === 'select' && (
              <Field label="Valeurs (virgules)">
                <Input value={f.optionsText ?? ''} onChange={(e) => setField(i, 'optionsText', e.target.value)} />
              </Field>
            )}
            <Field label="Aide">
              <Input value={f.help ?? ''} onChange={(e) => setField(i, 'help', e.target.value)} />
            </Field>
            <Check label="Obligatoire" checked={!!f.required} onChange={(x) => setField(i, 'required', x)} />
            <IconButton icon="trash" label="Retirer" onClick={() => set('form', v.form.filter((_: any, j: number) => j !== i))} />
          </div>
        ))}
        <div>
          <Button icon="plus" onClick={() => set('form', [...v.form, { key: '', label: '', type: 'text' }])}>
            Ajouter un champ
          </Button>
        </div>

        <h3>Approbation</h3>
        <Check label="Approbation requise avant traitement" checked={v.requires_approval} onChange={(x) => set('requires_approval', x)} />
        {v.requires_approval && (
          <Field label="Approbateurs" hint="Un seul accord suffit. Aucun coché : les techniciens pouvant traiter les tickets.">
            <div className="chips">
              {(users.data ?? []).map((u: any) => (
                <Check
                  key={u.id}
                  label={u.display_name || u.username}
                  checked={(v.approver_ids ?? []).includes(u.id)}
                  onChange={(x) => set('approver_ids', x ? [...(v.approver_ids ?? []), u.id] : v.approver_ids.filter((y: string) => y !== u.id))}
                />
              ))}
            </div>
          </Field>
        )}

        <h3>Tâches créées à chaque demande</h3>
        {(v.tasks ?? []).map((t: any, i: number) => (
          <div key={i} className="row" style={{ alignItems: 'flex-end' }}>
            <Field label="Tâche">
              <Input value={t.title} onChange={(e) => set('tasks', v.tasks.map((x: any, j: number) => (j === i ? { ...x, title: e.target.value } : x)))} />
            </Field>
            <Field label="File">
              <Select
                value={t.queue_id ?? ''}
                onChange={(e) => set('tasks', v.tasks.map((x: any, j: number) => (j === i ? { ...x, queue_id: e.target.value || undefined } : x)))}
                options={[{ value: '', label: 'Celle de la demande' }, ...(queues.data ?? []).map((q) => ({ value: q.id, label: q.name }))]}
              />
            </Field>
            <IconButton icon="trash" label="Retirer" onClick={() => set('tasks', v.tasks.filter((_: any, j: number) => j !== i))} />
          </div>
        ))}
        <div>
          <Button icon="plus" onClick={() => set('tasks', [...(v.tasks ?? []), { title: '' }])}>
            Ajouter une tâche
          </Button>
        </div>

        <h3>Action automatique</h3>
        <div className="form-grid">
          <Field label="Après approbation">
            <Select
              value={v.action?.kind ?? ''}
              onChange={(e) => set('action', e.target.value ? { ...v.action, kind: e.target.value } : {})}
              options={[
                { value: '', label: 'Aucune (traitement manuel)' },
                { value: 'deploy_app', label: 'Déployer une application du catalogue' },
              ]}
            />
          </Field>
          {v.action?.kind === 'deploy_app' && (
            <Field label="Application" hint="Le formulaire doit contenir un champ « Poste du demandeur »">
              <Select value={v.action.app_id ?? ''} onChange={(e) => set('action', { ...v.action, app_id: e.target.value })} options={[{ value: '', label: '—' }, ...appList.map((a) => ({ value: a.id, label: `${a.name} ${a.version ?? ''}` }))]} />
            </Field>
          )}
        </div>
      </div>
    </Modal>
  )
}

export default function CatalogAdmin() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/tickets/catalog')
  const [edit, setEdit] = useState<any>(null)
  const [del, setDel] = useState<any>(null)
  const [order, setOrder] = useState<any>(null)
  return (
    <div className="page">
      <PageHeader
        title="Catalogue de demandes"
        subtitle="Services que les utilisateurs peuvent demander depuis le portail, avec leur formulaire, leur approbation et leurs tâches."
        actions={
          <Button variant="primary" icon="plus" onClick={() => setEdit({})}>
            Nouvel élément
          </Button>
        }
      />
      <Panel flush>
        <DataTable
          rows={r.data ?? []}
          rowKey={(i) => i.id}
          onRowClick={(i) => setEdit(i)}
          empty="Le catalogue est vide."
          columns={[
            { key: 'name', label: 'Élément', render: (i) => <span><span className="cell-main">{i.name}</span><div className="cell-sub">{i.description}</div></span> },
            { key: 'category', label: 'Catégorie' },
            { key: 'form', label: 'Champs', align: 'right', render: (i) => i.form.length },
            { key: 'requires_approval', label: 'Approbation', render: (i) => (i.requires_approval ? <Badge tone="warn">oui</Badge> : 'non') },
            { key: 'action', label: 'Automatisation', render: (i) => (i.action?.kind === 'deploy_app' ? <Badge tone="info">déploiement</Badge> : '') },
            { key: 'portal_visible', label: 'Portail', render: (i) => (i.portal_visible ? 'visible' : <span className="muted">masqué</span>) },
            { key: 'enabled', label: '', render: (i) => !i.enabled && <Badge>inactif</Badge> },
            {
              key: 'act',
              label: '',
              align: 'right',
              render: (i) => (
                <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }} onClick={(e) => e.stopPropagation()}>
                  {can('tickets.write') && i.enabled && (
                    <Button variant="ghost" onClick={() => setOrder(i)}>
                      Commander
                    </Button>
                  )}
                  <IconButton icon="trash" label="Supprimer" onClick={() => setDel(i)} />
                </span>
              ),
            },
          ]}
        />
      </Panel>
      {edit && <ItemForm item={edit.id ? edit : undefined} onClose={() => setEdit(null)} onSaved={r.reload} />}
      {order && <OrderForUser item={order} onClose={() => setOrder(null)} />}
      {del && (
        <Confirm title="Supprimer l’élément" danger confirmLabel="Supprimer" onClose={() => setDel(null)} onConfirm={() => api.del(`/api/tickets/catalog/${del.id}`).then(r.reload)}>
          « {del.name} » sera supprimé, ou seulement désactivé s’il a déjà été demandé.
        </Confirm>
      )}
    </div>
  )
}

/** Commande d'un élément au nom d'un utilisateur (saisie par un technicien). */
function OrderForUser({ item, onClose }: { item: any; onClose: () => void }) {
  const [requester, setRequester] = useState<{ id: string; name: string } | null>(null)
  const [data, setData] = useState<Record<string, any>>({})
  const machines = useApi<any[]>(requester ? `/api/cmdb/contacts/${requester.id}` : null)
  const { run, busy } = useAction()
  const cis = ((machines.data as any)?.cis ?? []).filter((c: any) => c.machine_id && c.owner_contact_id === requester?.id)
  return (
    <Modal
      title={`Commander « ${item.name} »`}
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          busy={busy}
          disabled={!requester}
          onClick={() =>
            run(() => api.post(`/api/tickets/catalog/${item.id}/order`, { requester_contact_id: requester!.id, form_data: data }), 'Demande créée').then((t: any) => {
              if (t) window.location.href = `/tickets/${t.id}`
            })
          }
        >
          Commander
        </Button>
      }
    >
      <div className="stack">
        <Field label="Pour le compte de">
          <ContactPicker value={requester} onChange={setRequester} />
        </Field>
        {item.form.map((f: any) => (
          <Field key={f.key} label={f.label + (f.required ? ' *' : '')} hint={f.help}>
            {f.type === 'textarea' ? (
              <Textarea value={data[f.key] ?? ''} onChange={(e) => setData({ ...data, [f.key]: e.target.value })} />
            ) : f.type === 'select' ? (
              <Select value={data[f.key] ?? ''} onChange={(e) => setData({ ...data, [f.key]: e.target.value })} options={[{ value: '', label: '—' }, ...f.options.map((o: string) => ({ value: o, label: o }))]} />
            ) : f.type === 'bool' ? (
              <Check label="Oui" checked={!!data[f.key]} onChange={(x) => setData({ ...data, [f.key]: x })} />
            ) : f.type === 'my_machine' ? (
              <Select value={data[f.key] ?? ''} onChange={(e) => setData({ ...data, [f.key]: e.target.value })} options={[{ value: '', label: requester ? '—' : 'Choisissez d’abord le demandeur' }, ...cis.map((c: any) => ({ value: c.id, label: c.name }))]} />
            ) : (
              <Input type={f.type === 'number' ? 'number' : f.type === 'date' ? 'date' : 'text'} value={data[f.key] ?? ''} onChange={(e) => setData({ ...data, [f.key]: f.type === 'number' ? Number(e.target.value) : e.target.value })} />
            )}
          </Field>
        ))}
      </div>
    </Modal>
  )
}