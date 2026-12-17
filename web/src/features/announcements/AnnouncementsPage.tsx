import { useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Button, Check, ErrorBox, Field, IconButton, Input, Modal, PageHeader, Panel, Select, Textarea, useAction } from '@/components/ui'
import { CIPicker } from '@/components/itsm'
import { KindBadge, StateBadge, When } from './common'

function toLocal(v?: string | null) {
  if (!v) return ''
  const d = new Date(v)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

function Editor({ a, onClose, onDone }: { a: any | null; onClose: () => void; onDone: () => void }) {
  const [v, setV] = useState({
    kind: a?.kind ?? 'outage',
    title: a?.title ?? '',
    body: a?.body ?? '',
    starts_at: toLocal(a?.starts_at ?? new Date().toISOString()),
    ends_at: toLocal(a?.ends_at),
    published: a?.published ?? true,
    cis: (a?.cis ?? []) as { id: string; name: string }[],
  })
  const { run, busy } = useAction()
  const save = () =>
    run(
      () => {
        const body = {
          kind: v.kind,
          title: v.title,
          body: v.body,
          starts_at: v.starts_at ? new Date(v.starts_at).toISOString() : null,
          ends_at: v.ends_at ? new Date(v.ends_at).toISOString() : null,
          published: v.published,
          ci_ids: v.cis.map((c) => c.id),
        }
        return a ? api.put(`/api/announcements/${a.id}`, body) : api.post('/api/announcements', body)
      },
      'Annonce enregistrée',
    ).then((x) => {
      if (x) {
        onDone()
        onClose()
      }
    })
  return (
    <Modal
      title={a ? 'Modifier l’annonce' : 'Nouvelle annonce'}
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} disabled={!v.title.trim()} onClick={save}>
          Enregistrer
        </Button>
      }
    >
      <div className="stack">
        <Field label="Type">
          <Select
            value={v.kind}
            onChange={(e) => setV({ ...v, kind: e.target.value })}
            options={[
              { value: 'outage', label: 'Panne en cours' },
              { value: 'maintenance', label: 'Maintenance prévue' },
              { value: 'info', label: 'Information' },
            ]}
          />
        </Field>
        <Field label="Titre">
          <Input value={v.title} onChange={(e) => setV({ ...v, title: e.target.value })} maxLength={200} autoFocus placeholder="Ex. : messagerie indisponible" />
        </Field>
        <Field label="Message" hint="Ce que les utilisateurs doivent savoir ou faire">
          <Textarea rows={4} value={v.body} onChange={(e) => setV({ ...v, body: e.target.value })} />
        </Field>
        <div className="form-grid">
          <Field label="Début">
            <Input type="datetime-local" value={v.starts_at} onChange={(e) => setV({ ...v, starts_at: e.target.value })} />
          </Field>
          <Field label="Fin" hint="Vide : jusqu’à ce que vous la terminiez">
            <Input type="datetime-local" value={v.ends_at} onChange={(e) => setV({ ...v, ends_at: e.target.value })} />
          </Field>
        </div>
        <Field label="Services concernés (CMDB)">
          <CIPicker value={null} exclude={v.cis.map((c) => c.id)} onChange={(c) => c && setV({ ...v, cis: [...v.cis, { id: c.id, name: c.name }] })} />
        </Field>
        {v.cis.map((c) => (
          <div key={c.id} className="row">
            <span>{c.name}</span>
            <span className="spacer" />
            <IconButton icon="close" label="Retirer" onClick={() => setV({ ...v, cis: v.cis.filter((x) => x.id !== c.id) })} />
          </div>
        ))}
        <Check label="Publiée" hint="Visible sur le portail pendant sa période (dès maintenant pour une maintenance)" checked={v.published} onChange={(p) => setV({ ...v, published: p })} />
      </div>
    </Modal>
  )
}

export default function AnnouncementsPage() {
  const { can } = useAuth()
  const [all, setAll] = useState(false)
  const r = useApi<any[]>(`/api/announcements${all ? '' : '?filter=current'}`, { interval: 60000 })
  const [edit, setEdit] = useState<any | null | undefined>(undefined)
  const { run } = useAction()
  const write = can('announcements.write')
  const end = (a: any) =>
    run(
      () => api.put(`/api/announcements/${a.id}`, { kind: a.kind, title: a.title, body: a.body, starts_at: a.starts_at, ends_at: new Date().toISOString(), published: a.published, ci_ids: a.cis.map((c: any) => c.id) }),
      'Annonce terminée',
    ).then(r.reload)
  return (
    <div className="page">
      <PageHeader
        title="Annonces"
        subtitle="Pannes en cours et maintenances prévues, affichées sur le portail des utilisateurs."
        actions={
          write && (
            <Button variant="primary" icon="plus" onClick={() => setEdit(null)}>
              Nouvelle annonce
            </Button>
          )
        }
      />
      <Panel flush>
        <div className="panel-body toolbar">
          <Check label="Afficher aussi les annonces terminées et les brouillons" checked={all} onChange={setAll} />
        </div>
        <ErrorBox error={r.error} onRetry={r.reload} />
        <DataTable
          rows={r.data ?? []}
          rowKey={(a: any) => a.id}
          empty={r.loading ? 'Chargement…' : 'Aucune annonce en cours.'}
          columns={[
            { key: 'kind', label: 'Type', render: (a: any) => <KindBadge kind={a.kind} /> },
            {
              key: 'title',
              label: 'Annonce',
              render: (a: any) => (
                <span>
                  <span className="cell-main">{a.title}</span>
                  <div className="cell-sub">
                    <When a={a} />
                    {a.cis.length > 0 && ` · ${a.cis.map((c: any) => c.name).join(', ')}`}
                  </div>
                </span>
              ),
            },
            { key: 'state', label: 'État', render: (a: any) => <StateBadge state={a.state} /> },
            {
              key: 'actions',
              label: '',
              render: (a: any) =>
                write && (
                  <span className="row">
                    {a.state === 'active' && <Button onClick={() => end(a)}>Terminer</Button>}
                    <IconButton icon="edit" label="Modifier" onClick={() => setEdit(a)} />
                    <IconButton icon="trash" label="Supprimer" onClick={() => confirm('Supprimer cette annonce ?') && run(() => api.del(`/api/announcements/${a.id}`), 'Annonce supprimée').then(r.reload)} />
                  </span>
                ),
            },
          ]}
        />
      </Panel>
      {edit !== undefined && <Editor a={edit} onClose={() => setEdit(undefined)} onDone={r.reload} />}
    </div>
  )
}
