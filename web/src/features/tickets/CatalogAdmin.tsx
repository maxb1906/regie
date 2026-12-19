// Catalogue de demandes : éléments, éditeur de formulaire, brouillon et publication.
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { useApi } from '@/lib/hooks'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { CatalogForm, formError, formPayload, ValueInput, type FormField } from '@/components/fields'
import { ContactPicker, useTicketConfig, useTicketUsers } from '@/components/itsm'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Loading, Modal, PageHeader, Panel, Select, Tabs, Textarea, useAction } from '@/components/ui'
import { ConfigProvider, useConfig } from '@/features/ticketconfig/state'
import { fieldTypeLabel, slug, type Approval } from '@/features/ticketconfig/model'
import { Group, Multi, none, Num, Sortable } from '@/features/ticketconfig/parts'
import { ApprovalEditor, boolValues, CondEditor } from '@/features/ticketconfig/logic'
import '@/features/ticketconfig/ticketconfig.css'

interface Item {
  id: string
  name: string
  description: string
  category: string
  form: FormField[]
  requires_approval: boolean
  approver_ids: string[]
  queue_id: string | null
  priority: number
  tasks: { title: string; queue_id?: string }[]
  action: { kind?: string; app_id?: string }
  portal_visible: boolean
  enabled: boolean
  position: number
  workflow_key: string
  approval?: Approval
  draft?: Item
  draft_by?: string
  draft_at?: string
}

const formTypes = ['text', 'textarea', 'number', 'date', 'datetime', 'select', 'multiselect', 'bool', 'my_machine', 'section']
const blankItem: Item = { id: '', name: '', description: '', category: '', form: [], requires_approval: false, approver_ids: [], queue_id: null, priority: 0, tasks: [], action: {}, portal_visible: true, enabled: true, position: 100, workflow_key: '' }

function ItemForm({ item, canPublish, onClose, onSaved }: { item?: Item; canPublish: boolean; onClose: () => void; onSaved: () => void }) {
  const cfg = useTicketConfig()
  const { model } = useConfig()
  const queues = useApi<any[]>('/api/tickets/queues')
  const users = useTicketUsers()
  const apps = useApi<any>('/api/catalog/apps')
  const [v, setV] = useState<Item>(() => ({ ...blankItem, ...(item?.draft ?? item) }))
  const [tab, setTab] = useState<'general' | 'form' | 'process' | 'preview'>('general')
  const { run, busy } = useAction()
  const set = (p: Partial<Item>) => setV((o) => ({ ...o, ...p }))
  const appList: any[] = Array.isArray(apps.data) ? apps.data : (apps.data?.items ?? [])
  const queueOpts = (queues.data ?? []).map((q) => ({ value: q.id, label: q.name }))
  const userOpts = (users.data ?? []).map((u: any) => ({ value: u.id, label: u.display_name || u.username }))
  const body = () => {
    const { id: _i, draft: _d, draft_by: _b, draft_at: _a, ...x } = v
    return { ...x, tasks: v.tasks.filter((t) => t.title?.trim()), action: v.action?.kind ? v.action : {}, approval: v.requires_approval && v.approval?.steps.length ? v.approval : undefined }
  }
  const save = (publish: boolean) =>
    run(async () => {
      const base = `/api/tickets/catalog${item ? `/${item.id}` : ''}${publish ? '' : '/draft'}`
      if (item) await api.put(base, body())
      else await api.post(base, body())
      onSaved()
      onClose()
    }, publish ? 'Élément publié' : 'Brouillon enregistré')
  return (
    <Modal
      title={item ? `Modifier « ${v.name} »` : 'Nouvel élément du catalogue'}
      size="xl"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant={canPublish ? 'default' : 'primary'} busy={busy} disabled={!v.name.trim()} onClick={() => save(false)}>
            Enregistrer le brouillon
          </Button>
          {canPublish && (
            <Button variant="primary" busy={busy} disabled={!v.name.trim()} onClick={() => save(true)}>
              Publier
            </Button>
          )}
        </>
      }
    >
      <div className="stack">
        {item?.draft && (
          <p className="muted small">
            Vous modifiez le brouillon de {item.draft_by || '—'}, {ago(item.draft_at)}. La version publiée reste en service.
          </p>
        )}
        <Tabs tabs={[{ id: 'general', label: 'Présentation' }, { id: 'form', label: `Formulaire (${v.form.filter((f) => f.type !== 'section').length})` }, { id: 'process', label: 'Traitement' }, { id: 'preview', label: 'Aperçu' }]} value={tab} onChange={setTab} />
        {tab === 'general' && (
          <div className="form-grid">
            <Field label="Nom">
              <Input value={v.name} onChange={(e) => set({ name: e.target.value })} />
            </Field>
            <Field label="Catégorie">
              <Input value={v.category} onChange={(e) => set({ category: e.target.value })} placeholder="Matériel, Accès, Logiciel…" />
            </Field>
            <Field label="Description" wide>
              <Textarea value={v.description} onChange={(e) => set({ description: e.target.value })} />
            </Field>
            <Field label="Ordre d’affichage">
              <Num max={9999} value={v.position} onChange={(position) => set({ position })} />
            </Field>
            <div className="field">
              <Check label="Visible sur le portail" checked={v.portal_visible} onChange={(portal_visible) => set({ portal_visible })} />
              <Check label="Actif" checked={v.enabled} onChange={(enabled) => set({ enabled })} />
            </div>
          </div>
        )}
        {tab === 'form' && <FormEditor form={v.form} saved={new Set((item?.form ?? []).map((f) => f.key))} onChange={(form) => set({ form })} />}
        {tab === 'process' && (
          <>
            <div className="form-grid">
              <Field label="File de traitement">
                <Select value={v.queue_id ?? ''} onChange={(e) => set({ queue_id: e.target.value || null })} options={[none('Selon le routage'), ...queueOpts]} />
              </Field>
              <Field label="Priorité">
                <Select value={String(v.priority || '')} onChange={(e) => set({ priority: Number(e.target.value) })} options={[...(v.priority ? [] : [none('Celle de la matrice')]), ...(cfg?.priorities ?? []).filter((p) => !p.archived).map((p, i) => ({ value: String(i + 1), label: `${p.short} — ${p.label}` }))]} />
              </Field>
              <Field label="Workflow">
                <Select value={v.workflow_key ?? ''} onChange={(e) => set({ workflow_key: e.target.value })} options={[none('Celui des demandes'), ...Object.entries(model.workflow).map(([value, w]) => ({ value, label: w.label }))]} />
              </Field>
            </div>
            <h3>Approbation</h3>
            <Check label="Approbation requise avant traitement" checked={v.requires_approval} onChange={(requires_approval) => set({ requires_approval })} />
            {v.requires_approval && (
              <>
                <Check
                  label="Étapes propres à cet élément"
                  hint="Plusieurs étapes, quorum, délai, responsable du demandeur"
                  checked={!!v.approval}
                  onChange={(x) => set({ approval: x ? { steps: [{ label: 'Approbation', approvers: [], rule: 'one', veto: true }] } : undefined })}
                />
                {v.approval ? (
                  <ApprovalEditor value={v.approval} onChange={(approval) => set({ approval })} />
                ) : (
                  <Group label="Approbateurs" hint="Un seul accord suffit. Personne : ceux que prévoit le workflow">
                    <Multi value={v.approver_ids} options={userOpts} placeholder="Un compte…" onChange={(l) => set({ approver_ids: l ?? [] })} />
                  </Group>
                )}
              </>
            )}
            <h3>Tâches créées à chaque demande</h3>
            <Sortable
              items={v.tasks}
              rowKey={(_, i) => String(i)}
              onChange={(tasks) => set({ tasks })}
              render={(t, i) => {
                const setT = (p: Partial<typeof t>) => set({ tasks: v.tasks.map((x, j) => (j === i ? { ...x, ...p } : x)) })
                return (
                  <div className="row nowrap">
                    <Input aria-label="Tâche" placeholder="Tâche" value={t.title} onChange={(e) => setT({ title: e.target.value })} />
                    <Select aria-label="File de la tâche" value={t.queue_id ?? ''} onChange={(e) => setT({ queue_id: e.target.value || undefined })} options={[none('File de la demande'), ...queueOpts]} />
                    <IconButton icon="trash" label="Retirer la tâche" onClick={() => set({ tasks: v.tasks.filter((_, j) => j !== i) })} />
                  </div>
                )
              }}
            />
            <div>
              <Button icon="plus" onClick={() => set({ tasks: [...v.tasks, { title: '' }] })}>
                Ajouter une tâche
              </Button>
            </div>
            <h3>Action automatique</h3>
            <div className="form-grid">
              <Field label="Après approbation">
                <Select value={v.action?.kind ?? ''} onChange={(e) => set({ action: e.target.value ? { ...v.action, kind: e.target.value } : {} })} options={[none('Aucune (traitement manuel)'), { value: 'deploy_app', label: 'Déployer une application du catalogue' }]} />
              </Field>
              {v.action?.kind === 'deploy_app' && (
                <Field label="Application" hint="Le formulaire doit contenir un champ « Poste du demandeur »">
                  <Select value={v.action.app_id ?? ''} onChange={(e) => set({ action: { ...v.action, app_id: e.target.value } })} options={[none(), ...appList.map((a) => ({ value: a.id, label: `${a.name} ${a.version ?? ''}` }))]} />
                </Field>
              )}
            </div>
          </>
        )}
        {tab === 'preview' && <FormPreview item={v} />}
      </div>
    </Modal>
  )
}

/** Éditeur de formulaire : liste des champs à gauche, réglages du champ choisi à droite. */
function FormEditor({ form, saved, onChange }: { form: FormField[]; saved: Set<string>; onChange: (f: FormField[]) => void }) {
  const [at, setAt] = useState(0)
  const i = Math.min(at, form.length - 1)
  const f = form[i]
  const set = (p: Partial<FormField>) => onChange(form.map((x, j) => (j === i ? { ...x, ...p } : x)))
  const add = (type: string) => {
    const label = type === 'section' ? 'Nouvelle section' : 'Nouveau champ'
    onChange([...form, { key: slug(label, form.map((x) => x.key)), label, type }])
    setAt(form.length)
  }
  const before = form.slice(0, Math.max(i, 0)).filter((x) => x.type !== 'section' && x.type !== 'my_machine')
  const facts = {
    options: before.map((x) => ({ value: x.key, label: x.label })),
    values: (k: string) => {
      const x = before.find((y) => y.key === k)
      if (x?.type === 'bool') return boolValues
      return x?.options?.length ? x.options.map((o) => ({ value: o, label: o })) : undefined
    },
  }
  const textual = f && ['text', 'textarea'].includes(f.type)
  const bound = (k: 'min' | 'max', label: string) => (
    <Field label={label}>
      <Input type="number" value={f[k] ?? ''} onChange={(e) => set({ [k]: e.target.value === '' ? undefined : Number(e.target.value) })} />
    </Field>
  )
  return (
    <div className="items">
      <div className="items-side">
        <Sortable
          items={form}
          rowKey={(_, n) => String(n)}
          onChange={(l) => {
            onChange(l)
            setAt(Math.max(0, l.indexOf(f)))
          }}
          render={(x, n) => (
            <button type="button" className={`item-row ${n === i ? 'active' : ''}`} aria-current={n === i} onClick={() => setAt(n)}>
              <span className="item-label">{x.type === 'section' ? <strong>{x.label}</strong> : x.label || '(sans nom)'}</span>
              {x.required && <span title="Obligatoire">*</span>}
              {x.show_if && <Badge>si</Badge>}
            </button>
          )}
        />
        {!form.length && <p className="muted small items-empty">Aucun champ : la demande ne contiendra que le nom de l’élément.</p>}
        <div className="row">
          <Button icon="plus" onClick={() => add('text')}>
            Champ
          </Button>
          <Button icon="plus" onClick={() => add('section')}>
            Section
          </Button>
        </div>
      </div>
      <div className="items-main">
        {!f && <p className="muted">Ajoutez un champ pour commencer.</p>}
        {f && (
          <div className="stack">
            <div className="form-grid">
              <Field label="Libellé">
                <Input
                  value={f.label}
                  onChange={(e) => {
                    const label = e.target.value
                    if (saved.has(f.key)) return set({ label })
                    // Champ neuf : sa clé suit son libellé, dans les conditions des champs suivants aussi.
                    const key = slug(label, form.filter((_, j) => j !== i).map((x) => x.key))
                    onChange(form.map((x, j) => (j === i ? { ...x, label, key } : x.show_if ? { ...x, show_if: rekey(x.show_if, f.key, key) } : x)))
                  }}
                />
              </Field>
              <Field label="Type">
                <Select value={f.type} onChange={(e) => set({ type: e.target.value, default: undefined, options: ['select', 'multiselect'].includes(e.target.value) ? (f.options ?? []) : undefined, min: undefined, max: undefined, max_length: undefined, pattern: undefined, pattern_help: undefined })} options={formTypes.map((value) => ({ value, label: fieldTypeLabel[value] ?? value }))} />
              </Field>
              <Field label="Aide" wide>
                <Input value={f.help ?? ''} onChange={(e) => set({ help: e.target.value || undefined })} />
              </Field>
            </div>
            {(f.type === 'select' || f.type === 'multiselect') && (
              <Group label="Choix proposés">
                <Multi value={f.options} options={[]} free="Un choix, puis Entrée" onChange={(options) => set({ options: options ?? [] })} />
              </Group>
            )}
            {f.type !== 'section' && <Check label={f.type === 'bool' ? 'Doit être coché' : 'Obligatoire'} checked={!!f.required} onChange={(x) => set({ required: x || undefined })} />}
            {f.type === 'number' && (
              <div className="form-grid">
                {bound('min', 'Minimum')}
                {bound('max', 'Maximum')}
              </div>
            )}
            {textual && (
              <div className="form-grid">
                <Field label="Exemple affiché dans le champ">
                  <Input value={f.placeholder ?? ''} onChange={(e) => set({ placeholder: e.target.value || undefined })} />
                </Field>
                <Field label="Longueur maximale" hint="0 : sans limite">
                  <Num max={20000} value={f.max_length ?? 0} onChange={(n) => set({ max_length: n || undefined })} />
                </Field>
                <Field label="Format exigé" hint="Expression régulière ; par exemple [0-9]{4} pour quatre chiffres">
                  <Input value={f.pattern ?? ''} onChange={(e) => set({ pattern: e.target.value || undefined })} />
                </Field>
                {f.pattern && (
                  <Field label="Message si le format est faux">
                    <Input value={f.pattern_help ?? ''} placeholder="quatre chiffres attendus" onChange={(e) => set({ pattern_help: e.target.value || undefined })} />
                  </Field>
                )}
              </div>
            )}
            {f.type !== 'section' && f.type !== 'my_machine' && (
              <Group label="Valeur par défaut">
                <ValueInput f={f} value={f.default} onChange={(x) => set({ default: x === '' || x === null || x === false || (Array.isArray(x) && !x.length) ? undefined : x })} />
              </Group>
            )}
            {(before.length > 0 || f.show_if) && (
              <Group label="Afficher seulement si" hint="D’après les champs placés avant celui-ci">
                <CondEditor value={f.show_if} facts={facts} onChange={(show_if) => set({ show_if })} empty="Toujours affiché." />
              </Group>
            )}
            <div className="row items-foot">
              <Button variant="ghost" icon="trash" onClick={() => onChange(form.filter((_, j) => j !== i))}>
                Retirer
              </Button>
              <span className="muted small">
                Clé : <code>{f.key}</code>
              </span>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}

function rekey(c: any, from: string, to: string): any {
  if (!c) return c
  return {
    ...c,
    ...(c.field === from ? { field: to } : {}),
    ...(c.all ? { all: c.all.map((x: any) => rekey(x, from, to)) } : {}),
    ...(c.any ? { any: c.any.map((x: any) => rekey(x, from, to)) } : {}),
    ...(c.not ? { not: rekey(c.not, from, to) } : {}),
  }
}

function FormPreview({ item }: { item: Item }) {
  const [data, setData] = useState<Record<string, any>>({})
  const problem = formError(item.form, data)
  return (
    <div className="preview-card stack">
      <h3>{item.name || 'Sans nom'}</h3>
      {item.description && <p>{item.description}</p>}
      <CatalogForm form={item.form} data={data} onChange={setData} extra={{ my_machine: () => <Select disabled options={[none('Les postes du demandeur')]} /> }} />
      {item.requires_approval && <p className="muted small">Cette demande sera transmise à un responsable pour accord.</p>}
      <p className="muted small">{problem ? `Envoi bloqué : ${problem}.` : 'Le formulaire peut être envoyé.'}</p>
    </div>
  )
}

export default function CatalogAdmin() {
  const { can } = useAuth()
  const r = useApi<Item[]>('/api/tickets/catalog')
  const [edit, setEdit] = useState<{ item?: Item } | null>(null)
  const [del, setDel] = useState<Item | null>(null)
  const [order, setOrder] = useState<Item | null>(null)
  const [drop, setDrop] = useState<Item | null>(null)
  const { run } = useAction()
  const canPublish = can(['settings.admin', 'tickets.config.publish'])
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
      <ErrorBox error={r.error} onRetry={r.reload} />
      <Panel flush>
        <DataTable
          rows={r.data ?? []}
          rowKey={(i) => i.id}
          onRowClick={(item) => setEdit({ item })}
          empty="Le catalogue est vide."
          columns={[
            { key: 'name', label: 'Élément', render: (i) => <span><span className="cell-main">{i.name}</span><div className="cell-sub">{i.description}</div></span> },
            { key: 'category', label: 'Catégorie' },
            { key: 'form', label: 'Champs', align: 'right', render: (i) => i.form.filter((f) => f.type !== 'section').length },
            { key: 'requires_approval', label: 'Approbation', render: (i) => (i.requires_approval ? <Badge tone="warn">oui</Badge> : 'non') },
            { key: 'action', label: 'Automatisation', render: (i) => (i.action?.kind === 'deploy_app' ? <Badge tone="info">déploiement</Badge> : '') },
            { key: 'portal_visible', label: 'Portail', render: (i) => (i.portal_visible ? 'visible' : <span className="muted">masqué</span>) },
            {
              key: 'enabled',
              label: 'État',
              render: (i) => (
                <span className="row nowrap">
                  {i.enabled ? 'en service' : <Badge>inactif</Badge>}
                  {i.draft && <Badge tone="info">brouillon</Badge>}
                </span>
              ),
            },
            {
              key: 'act',
              label: '',
              align: 'right',
              render: (i) => (
                <span className="row nowrap" style={{ justifyContent: 'flex-end' }} onClick={(e) => e.stopPropagation()}>
                  {i.draft && canPublish && (
                    <Button onClick={() => run(() => api.post(`/api/tickets/catalog/${i.id}/publish`).then(() => r.reload()), 'Élément publié')}>Publier</Button>
                  )}
                  {i.draft && (
                    <Button variant="ghost" onClick={() => setDrop(i)}>
                      Abandonner le brouillon
                    </Button>
                  )}
                  {can('tickets.write') && i.enabled && (
                    <Button variant="ghost" onClick={() => setOrder(i)}>
                      Commander
                    </Button>
                  )}
                  {canPublish && <IconButton icon="trash" label={`Supprimer ${i.name}`} onClick={() => setDel(i)} />}
                </span>
              ),
            },
          ]}
        />
      </Panel>
      {edit && (
        <ConfigProvider
          fallback={(e) => (
            <Modal title="Élément du catalogue" onClose={() => setEdit(null)}>
              {e ? <ErrorBox error={e} /> : <Loading />}
            </Modal>
          )}
        >
          <ItemForm key={edit.item?.id ?? 'new'} item={edit.item} canPublish={canPublish} onClose={() => setEdit(null)} onSaved={r.reload} />
        </ConfigProvider>
      )}
      {order && <OrderForUser item={order} onClose={() => setOrder(null)} />}
      {drop && (
        <Confirm title="Abandonner le brouillon" danger confirmLabel="Abandonner" onClose={() => setDrop(null)} onConfirm={() => api.del(`/api/tickets/catalog/${drop.id}/draft`).then(r.reload)}>
          Les modifications non publiées de « {drop.name || drop.draft?.name} » seront perdues.
        </Confirm>
      )}
      {del && (
        <Confirm title="Supprimer l’élément" danger confirmLabel="Supprimer" onClose={() => setDel(null)} onConfirm={() => api.del(`/api/tickets/catalog/${del.id}`).then(r.reload)}>
          « {del.name} » sera supprimé, ou seulement désactivé s’il a déjà été demandé.
        </Confirm>
      )}
    </div>
  )
}

/** Commande d'un élément au nom d'un utilisateur (saisie par un technicien). */
function OrderForUser({ item, onClose }: { item: Item; onClose: () => void }) {
  const nav = useNavigate()
  const [requester, setRequester] = useState<{ id: string; name: string } | null>(null)
  const [data, setData] = useState<Record<string, any>>({})
  const contact = useApi<any>(requester ? `/api/cmdb/contacts/${requester.id}` : null)
  const { run, busy } = useAction()
  const cis = (contact.data?.cis ?? []).filter((c: any) => c.machine_id && c.owner_contact_id === requester?.id)
  const problem = requester ? formError(item.form, data) : 'Choisissez le demandeur'
  return (
    <Modal
      title={`Commander « ${item.name} »`}
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          busy={busy}
          disabled={!!problem}
          title={problem || undefined}
          onClick={() => run(() => api.post(`/api/tickets/catalog/${item.id}/order`, { requester_contact_id: requester!.id, form_data: formPayload(item.form, data) }), 'Demande créée').then((t: any) => t && nav(`/tickets/${t.id}`))}
        >
          Commander
        </Button>
      }
    >
      <div className="stack">
        <Field label="Pour le compte de">
          <ContactPicker value={requester} onChange={setRequester} />
        </Field>
        <CatalogForm
          form={item.form}
          data={data}
          onChange={setData}
          extra={{ my_machine: (v, set) => <Select value={v ?? ''} onChange={(e) => set(e.target.value)} options={[none(requester ? '—' : 'Choisissez d’abord le demandeur'), ...cis.map((c: any) => ({ value: c.id, label: c.name }))]} /> }}
        />
      </div>
    </Modal>
  )
}
