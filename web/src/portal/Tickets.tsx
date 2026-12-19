import { useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, upload } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { bytes, dateTime } from '@/lib/format'
import { ColorBadge } from '@/components/itsm'
import { blank, CustomFields, layoutFields, type CustomField, type FieldSection } from '@/components/fields'
import { Button, Check, Empty, ErrorBox, Field, Input, Loading, Panel, Select, Textarea, useAction } from '@/components/ui'
import type { PortalMe } from './PortalApp'
import { KbSuggestions } from './Kb'

export function Status({ t }: { t: any }) {
  return <ColorBadge color={t.status_color}>{t.status_label ?? t.status}</ColorBadge>
}

function TicketCards({ items, empty }: { items: any[]; empty: string }) {
  if (!items.length) return <p className="muted">{empty}</p>
  return (
    <ul className="portal-list">
      {items.map((t) => (
        <li key={t.id}>
          <Link to={`/tickets/${t.id}`} className="portal-card">
            <span className="portal-card-head">
              <span className="mono small muted">{t.ref}</span>
              <Status t={t} />
            </span>
            <strong>{t.title}</strong>
            <span className="muted small">
              {t.type_label} · mis à jour le {dateTime(t.updated_at)}
              {t.needs_reply && ' · une réponse de votre part est attendue'}
            </span>
          </Link>
        </li>
      ))}
    </ul>
  )
}

export function Home({ me }: { me: PortalMe }) {
  const r = useApi<any[]>('/api/portal/tickets')
  const waiting = (r.data ?? []).filter((t) => t.needs_reply || t.status_category === 'resolved')
  return (
    <div className="stack">
      <section className="portal-hero">
        <h1>Bonjour {me.contact.name.split(' ')[0]}</h1>
        <p>{me.welcome || 'Signalez un problème ou demandez un service : l’équipe informatique vous répond ici et par e-mail.'}</p>
        <div className="row">
          <Link className="btn btn-primary" to="/tickets/new">
            Signaler un problème
          </Link>
          <Link className="btn btn-default" to="/catalog">
            Faire une demande
          </Link>
        </div>
      </section>
      {waiting.length > 0 && (
        <Panel title="À votre attention">
          <TicketCards items={waiting} empty="" />
        </Panel>
      )}
      <Panel title="Mes demandes en cours" actions={<Link className="link" to="/tickets">Tout voir</Link>}>
        {r.loading ? <Loading /> : <TicketCards items={(r.data ?? []).slice(0, 8)} empty="Aucune demande en cours." />}
      </Panel>
    </div>
  )
}

export function TicketList() {
  const [closed, setClosed] = useState(false)
  const r = useApi<any[]>(`/api/portal/tickets${closed ? '?closed=1' : ''}`)
  return (
    <div className="stack">
      <div className="row">
        <h1 className="portal-h1">Mes demandes</h1>
        <span className="spacer" />
        <Check label="Inclure les demandes terminées" checked={closed} onChange={setClosed} />
        <Link className="btn btn-primary" to="/tickets/new">
          Signaler un problème
        </Link>
      </div>
      <ErrorBox error={r.error} />
      {r.loading ? <Loading /> : <TicketCards items={r.data ?? []} empty="Aucune demande." />}
    </div>
  )
}

type Level = { value: number; label: string }
interface PortalForm {
  types: { key: string; label: string; description: string }[]
  default_type: string
  impacts: Level[]
  urgencies: Level[]
  categories: { key: string; label: string; parent: string; types: string[] }[]
  fields: CustomField[]
  sections: FieldSection[]
}

/** Catégories proposées, avec le chemin de leurs parents visibles. */
function tree(cats: PortalForm['categories']) {
  const name = (k: string, depth = 0): string => {
    const x = cats.find((y) => y.key === k)
    if (!x) return ''
    const up = depth < 10 && x.parent ? name(x.parent, depth + 1) : ''
    return up ? `${up} › ${x.label}` : x.label
  }
  return cats.map((x) => ({ value: x.key, label: name(x.key) }))
}

export function NewIncident() {
  const nav = useNavigate()
  const cis = useApi<any[]>('/api/portal/cis')
  const form = useApi<PortalForm>('/api/portal/ticket-form')
  const [v, setV] = useState({ title: '', description: '', ci_id: '', impact: '', urgency: '', type: '', category: '' })
  const [custom, setCustom] = useState<Record<string, any>>({})
  const { run, busy } = useAction()
  if (form.loading && !form.data) return <Loading />
  if (!form.data) return <ErrorBox error={form.error} onRetry={form.reload} />
  const c = form.data
  const last = (l: Level[]) => String(l[l.length - 1]?.value ?? '')
  const impact = v.impact || last(c.impacts)
  const urgency = v.urgency || last(c.urgencies)
  const type = c.types.find((t) => t.key === (v.type || c.default_type))?.key ?? c.default_type
  const cats = c.categories.filter((x) => !x.types.length || x.types.includes(type))
  const category = cats.some((x) => x.key === v.category) ? v.category : ''
  const path: string[] = []
  for (let k: string | undefined = category; k && !path.includes(k); k = c.categories.find((x) => x.key === k)?.parent) path.push(k)
  const facts: Record<string, any> = { type, category: path, impact: Number(impact), urgency: Number(urgency), title: v.title, description: v.description, text: `${v.title}\n${v.description}`, source: 'portal' }
  for (const x of c.fields) facts[`cf.${x.key}`] = custom[x.key] ?? x.default
  const groups = layoutFields(c, type, path, facts)
  const fields = groups.flatMap((g) => g.fields)
  const missing = fields.some((x) => x.required && x.type !== 'bool' && blank(custom[x.key] ?? x.default))
  const send = () =>
    run(
      () =>
        api.post('/api/portal/tickets', {
          title: v.title, description: v.description, ci_id: v.ci_id, impact: Number(impact), urgency: Number(urgency), type, category,
          custom: Object.fromEntries(fields.map((x) => [x.key, custom[x.key] ?? x.default]).filter(([, x]) => !blank(x))),
        }),
      'Votre demande est enregistrée',
    ).then((t: any) => t && nav(`/tickets/${t.id}`))
  return (
    <div className="stack portal-narrow">
      <h1 className="portal-h1">Signaler un problème</h1>
      <Panel>
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault()
            send()
          }}
        >
          {c.types.length > 1 && (
            <Field label="De quoi s’agit-il ?">
              <Select value={type} onChange={(e) => setV({ ...v, type: e.target.value })} options={c.types.map((t) => ({ value: t.key, label: t.description ? `${t.label} — ${t.description}` : t.label }))} />
            </Field>
          )}
          <Field label="En quelques mots, que se passe-t-il ?">
            <Input value={v.title} onChange={(e) => setV({ ...v, title: e.target.value })} maxLength={200} required autoFocus placeholder="Ex. : l’imprimante du 2e étage n’imprime plus" />
          </Field>
          <Field label="Détails" hint="Message d’erreur, depuis quand, ce que vous avez essayé…">
            <Textarea rows={6} value={v.description} onChange={(e) => setV({ ...v, description: e.target.value })} />
          </Field>
          {cats.length > 0 && (
            <Field label="Sujet">
              <Select value={category} onChange={(e) => setV({ ...v, category: e.target.value })} options={[{ value: '', label: 'Je ne sais pas' }, ...tree(cats)]} />
            </Field>
          )}
          <CustomFields
            groups={groups}
            values={custom}
            onChange={(k, x) => setCustom((o) => ({ ...o, [k]: x }))}
            extra={{ ci: (x, set) => <Select value={x ?? ''} onChange={(e) => set(e.target.value)} options={[{ value: '', label: '—' }, ...(cis.data ?? []).map((i) => ({ value: i.id, label: i.name }))]} /> }}
          />
          <Field label="Équipement concerné">
            <Select value={v.ci_id} onChange={(e) => setV({ ...v, ci_id: e.target.value })} options={[{ value: '', label: 'Je ne sais pas / autre' }, ...(cis.data ?? []).map((c) => ({ value: c.id, label: `${c.name} (${c.class_label})` }))]} />
          </Field>
          <div className="form-grid">
            <Field label="Qui est touché ?">
              <Select value={impact} onChange={(e) => setV({ ...v, impact: e.target.value })} options={c.impacts.map((l) => ({ value: String(l.value), label: l.label }))} />
            </Field>
            <Field label="Est-ce bloquant ?">
              <Select value={urgency} onChange={(e) => setV({ ...v, urgency: e.target.value })} options={c.urgencies.map((l) => ({ value: String(l.value), label: l.label }))} />
            </Field>
          </div>
          <div className="row">
            <Button variant="primary" type="submit" busy={busy} disabled={!v.title.trim() || missing}>
              Envoyer
            </Button>
            <Link className="link" to="/">
              Annuler
            </Link>
          </div>
        </form>
      </Panel>
      <KbSuggestions text={`${v.title} ${v.description}`} />
    </div>
  )
}

async function download(url: string, name: string) {
  const res = await fetch(url, { credentials: 'same-origin' })
  if (!res.ok) throw new Error('Téléchargement impossible')
  const a = document.createElement('a')
  a.href = URL.createObjectURL(await res.blob())
  a.download = name
  a.click()
  window.setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}

export function TicketView() {
  const { id } = useParams()
  const r = useApi<any>(`/api/portal/tickets/${id}`)
  const [body, setBody] = useState('')
  const [pct, setPct] = useState<number | null>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  const { run, busy } = useAction()
  if (r.loading && !r.data) return <Loading />
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data) return <Empty title="Demande introuvable" />
  const { ticket: t, comments, attachments, cis } = r.data
  const fields: { label: string; value: string }[] = r.data.fields ?? []
  // La confirmation d'un ticket résolu a son propre bandeau.
  const moves: any[] = (r.data.transitions ?? []).filter((c: any) => c.allowed)
  const close = moves.find((c) => c.category === 'closed')
  const others = moves.filter((c) => t.status_category !== 'resolved' || c !== close)
  const move = (c: any) => run(() => api.post(`/api/portal/tickets/${t.id}/transition`, { transition: c.key }), 'C’est noté').then(r.reload)
  const open = t.status_category !== 'closed'
  const attach = (f: File) => {
    const fd = new FormData()
    fd.append('file', f)
    setPct(0)
    upload(`/api/portal/tickets/${t.id}/attachments`, fd, setPct)
      .then(r.reload)
      .catch((e) => alert(e.message))
      .finally(() => setPct(null))
  }
  return (
    <div className="stack portal-narrow">
      <Link className="link small" to="/tickets">
        ← Mes demandes
      </Link>
      <div>
        <span className="mono muted">{t.ref}</span> <Status t={t} />
        <h1 className="portal-h1">{t.title}</h1>
        <p className="muted small">
          {t.type_label}
          {t.catalog_item_name && ` « ${t.catalog_item_name} »`} · ouvert le {dateTime(t.created_at)}
          {t.assignee_name && ` · suivie par ${t.assignee_name}`}
        </p>
      </div>
      {t.status_purpose === 'approval' && <div className="alert alert-info">Votre demande attend l’accord d’un responsable avant d’être traitée.</div>}
      {others.length > 0 && (
        <div className="row">
          {others.map((c) => (
            <Button key={c.key} busy={busy} onClick={() => move(c)}>
              {c.label}
            </Button>
          ))}
        </div>
      )}
      {t.status_category === 'resolved' && (
        <div className="alert alert-ok">
          <span>
            Le support considère cette demande comme résolue{t.resolution ? ` : ${t.resolution}` : '.'} Si le problème persiste, répondez ci-dessous pour la rouvrir.
          </span>
          {close && (
            <Button busy={busy} onClick={() => run(() => api.post(`/api/portal/tickets/${t.id}/transition`, { transition: close.key }), 'Merci, la demande est close').then(r.reload)}>
              {close.key === 'confirm' ? 'Confirmer et clore' : close.label}
            </Button>
          )}
        </div>
      )}
      {t.description && (
        <Panel title="Description">
          <p style={{ whiteSpace: 'pre-wrap' }}>{t.description}</p>
          {cis.length > 0 && <p className="muted small">Équipement : {cis.map((c: any) => c.name).join(', ')}</p>}
        </Panel>
      )}
      {fields.length > 0 && (
        <Panel title="Informations complémentaires">
          <dl className="kv">
            {fields.map((x) => (
              <div key={x.label} className="kv-row">
                <dt>{x.label}</dt>
                <dd>{x.value}</dd>
              </div>
            ))}
          </dl>
        </Panel>
      )}
      <Panel title="Échanges">
        <div className="thread">
          {comments.length === 0 && <p className="muted">Pas encore de réponse du support.</p>}
          {comments.map((c: any) => (
            <div key={c.id} className={`msg msg-${c.kind} ${c.staff ? 'msg-staff' : 'msg-requester'}`}>
              <div className="msg-head">
                <strong>{c.kind === 'system' ? 'Suivi' : c.staff ? `${c.author} (support)` : 'Vous'}</strong>
                <span className="muted small">{dateTime(c.ts)}</span>
              </div>
              <div className="msg-body">{c.body}</div>
            </div>
          ))}
        </div>
        {attachments.length > 0 && (
          <div className="chips" style={{ marginTop: 12 }}>
            {attachments.map((a: any) => (
              <button key={a.id} className="chip" onClick={() => download(`/api/portal/tickets/${t.id}/attachments/${a.id}`, a.file_name)}>
                📎 {a.file_name} <span className="muted small">{bytes(a.size_bytes)}</span>
              </button>
            ))}
          </div>
        )}
        {open && (
          <div className="stack" style={{ marginTop: 16 }}>
            <Textarea rows={4} value={body} onChange={(e) => setBody(e.target.value)} placeholder="Votre message au support…" />
            <div className="row">
              <input ref={fileRef} type="file" hidden onChange={(e) => e.target.files?.[0] && attach(e.target.files[0])} />
              <Button icon="upload" busy={pct !== null} onClick={() => fileRef.current?.click()}>
                {pct !== null ? `${pct} %` : 'Joindre un fichier'}
              </Button>
              <span className="spacer" />
              <Button variant="primary" busy={busy} disabled={!body.trim()} onClick={() => run(() => api.post(`/api/portal/tickets/${t.id}/comments`, { body }), 'Message envoyé').then(() => { setBody(''); r.reload() })}>
                Envoyer
              </Button>
            </div>
          </div>
        )}
      </Panel>
    </div>
  )
}
