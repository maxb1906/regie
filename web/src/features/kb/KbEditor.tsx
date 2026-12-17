import { useEffect, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { Button, Check, ErrorBox, Field, IconButton, Input, Loading, PageHeader, Panel, Select, Tabs, Textarea, useAction } from '@/components/ui'
import { CIPicker } from '@/components/itsm'
import { Markdown } from '@/components/Markdown'

interface Form {
  kind: string
  title: string
  body: string
  symptoms: string
  cause: string
  workaround: string
  ke_status: string
  category: string
  tags: string
  public: boolean
  status: string
  cis: { id: string; name: string }[]
}

const empty = (kind: string): Form => ({ kind, title: '', body: '', symptoms: '', cause: '', workaround: '', ke_status: 'open', category: '', tags: '', public: false, status: 'draft', cis: [] })

/** Zone Markdown avec onglet d'aperçu. */
function MdField({ label, hint, value, onChange, rows = 8 }: { label: string; hint?: string; value: string; onChange: (v: string) => void; rows?: number }) {
  const [tab, setTab] = useState<'edit' | 'preview'>('edit')
  return (
    <Field label={label} hint={hint} wide>
      <Tabs tabs={[{ id: 'edit', label: 'Texte' }, { id: 'preview', label: 'Aperçu' }]} value={tab} onChange={setTab} />
      {tab === 'edit' ? (
        <Textarea rows={rows} value={value} onChange={(e) => onChange(e.target.value)} className="mono-soft" />
      ) : (
        <div className="md-preview">{value.trim() ? <Markdown source={value} /> : <p className="muted">Rien à afficher.</p>}</div>
      )}
    </Field>
  )
}

export default function KbEditor() {
  const { id } = useParams()
  const [sp] = useSearchParams()
  const nav = useNavigate()
  const existing = useApi<any>(id ? `/api/kb/${id}` : null)
  const settings = useApi<any>('/api/tickets/settings')
  const [f, setF] = useState<Form | null>(id ? null : empty(sp.get('kind') === 'known_error' ? 'known_error' : 'article'))
  const { run, busy } = useAction()
  useEffect(() => {
    if (!existing.data) return
    const a = existing.data.article
    setF({ ...a, tags: a.tags.join(', '), cis: existing.data.cis.map((c: any) => ({ id: c.id, name: c.name })) })
  }, [existing.data])
  if (existing.error) return <ErrorBox error={existing.error} />
  if (!f) return <Loading />
  const set = (p: Partial<Form>) => setF({ ...f, ...p })
  const ke = f.kind === 'known_error'
  const save = () =>
    run(async () => {
      const body = {
        kind: f.kind,
        title: f.title,
        body: f.body,
        symptoms: f.symptoms,
        cause: f.cause,
        workaround: f.workaround,
        ke_status: f.ke_status,
        category: f.category,
        tags: f.tags.split(',').map((t) => t.trim()).filter(Boolean),
        public: f.public,
        status: f.status,
        ci_ids: f.cis.map((c) => c.id),
      }
      return id ? api.put(`/api/kb/${id}`, body) : api.post('/api/kb', body)
    }, 'Article enregistré').then((a: any) => a && nav(`/kb/${a.id}`))
  return (
    <div className="page">
      <PageHeader
        title={id ? `Modifier ${existing.data?.article.ref ?? ''}` : ke ? 'Nouvelle erreur connue' : 'Nouvel article'}
        subtitle="Mise en forme : # titre, **gras**, *italique*, `code`, listes - ou 1., [lien](https://…), blocs ``` ."
        actions={
          <>
            <Button onClick={() => nav(id ? `/kb/${id}` : '/kb')}>Annuler</Button>
            <Button variant="primary" busy={busy} disabled={!f.title.trim()} onClick={save}>
              Enregistrer
            </Button>
          </>
        }
      />
      <div className="ticket-layout">
        <Panel>
          <div className="stack">
            <Field label="Titre" wide>
              <Input value={f.title} onChange={(e) => set({ title: e.target.value })} maxLength={200} autoFocus placeholder={ke ? 'Ex. : VPN coupé toutes les 10 minutes' : 'Ex. : Réinitialiser le profil Outlook'} />
            </Field>
            <MdField label="Symptômes" hint={ke ? 'Ce que voit l’utilisateur : sert aux suggestions' : 'Facultatif : ce que voit l’utilisateur'} value={f.symptoms} onChange={(v) => set({ symptoms: v })} rows={4} />
            {ke && <MdField label="Cause" value={f.cause} onChange={(v) => set({ cause: v })} rows={3} />}
            {ke && <MdField label="Contournement" hint="Ce que le technicien ou l’utilisateur peut faire en attendant" value={f.workaround} onChange={(v) => set({ workaround: v })} rows={4} />}
            <MdField label={ke ? 'Solution définitive' : 'Solution ou procédure'} value={f.body} onChange={(v) => set({ body: v })} rows={12} />
          </div>
        </Panel>
        <div className="stack">
          <Panel title="Publication">
            <div className="stack">
              <Field label="Type">
                <Select value={f.kind} onChange={(e) => set({ kind: e.target.value })} options={[{ value: 'article', label: 'Article' }, { value: 'known_error', label: 'Erreur connue' }]} />
              </Field>
              {ke && (
                <Field label="État">
                  <Select value={f.ke_status} onChange={(e) => set({ ke_status: e.target.value })} options={[{ value: 'open', label: 'Ouverte' }, { value: 'fixed', label: 'Corrigée' }]} />
                </Field>
              )}
              <Field label="Statut">
                <Select value={f.status} onChange={(e) => set({ status: e.target.value })} options={[{ value: 'draft', label: 'Brouillon' }, { value: 'published', label: 'Publié' }]} />
              </Field>
              <Check label="Visible sur le portail" hint="Proposé aux utilisateurs qui ouvrent un ticket (une fois publié)" checked={f.public} onChange={(v) => set({ public: v })} />
              <Field label="Catégorie">
                <Select value={f.category} onChange={(e) => set({ category: e.target.value })} options={[{ value: '', label: 'Aucune' }, ...((settings.data?.categories ?? []) as string[]).map((c) => ({ value: c, label: c }))]} />
              </Field>
              <Field label="Mots-clés" hint="Séparés par des virgules">
                <Input value={f.tags} onChange={(e) => set({ tags: e.target.value })} />
              </Field>
            </div>
          </Panel>
          <Panel title="CI concernés">
            <div className="stack">
              <CIPicker value={null} exclude={f.cis.map((c) => c.id)} onChange={(c) => c && set({ cis: [...f.cis, { id: c.id, name: c.name }] })} />
              {f.cis.map((c) => (
                <div key={c.id} className="row">
                  <span>{c.name}</span>
                  <span className="spacer" />
                  <IconButton icon="close" label="Retirer" onClick={() => set({ cis: f.cis.filter((x) => x.id !== c.id) })} />
                </div>
              ))}
            </div>
          </Panel>
        </div>
      </div>
    </div>
  )
}
