import { useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, upload } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { bytes, dateTime } from '@/lib/format'
import { Badge, Button, Check, Empty, ErrorBox, Field, Input, Loading, Panel, Select, Textarea, useAction, type Tone } from '@/components/ui'
import type { PortalMe } from './PortalApp'
import { KbSuggestions } from './Kb'

const statusTone: Record<string, Tone> = {
  new: 'info',
  pending_approval: 'warn',
  in_progress: 'info',
  waiting_requester: 'warn',
  waiting_third: 'muted',
  resolved: 'ok',
  closed: 'muted',
  rejected: 'bad',
}

export function Status({ t }: { t: any }) {
  return <Badge tone={statusTone[t.status] ?? 'muted'}>{t.status_label ?? t.status}</Badge>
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
              {t.type === 'request' ? 'Demande' : 'Incident'} · mis à jour le {dateTime(t.updated_at)}
              {t.status === 'waiting_requester' && ' · une réponse de votre part est attendue'}
            </span>
          </Link>
        </li>
      ))}
    </ul>
  )
}

export function Home({ me }: { me: PortalMe }) {
  const r = useApi<any[]>('/api/portal/tickets')
  const waiting = (r.data ?? []).filter((t) => t.status === 'waiting_requester' || t.status === 'resolved')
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

const impacts = [
  { value: '3', label: 'Moi seul' },
  { value: '2', label: 'Mon équipe ou plusieurs personnes' },
  { value: '1', label: 'Toute l’organisation ou un service essentiel' },
]
const urgencies = [
  { value: '3', label: 'Je peux travailler autrement' },
  { value: '2', label: 'Mon travail est ralenti' },
  { value: '1', label: 'Je ne peux plus travailler' },
]

export function NewIncident() {
  const nav = useNavigate()
  const cis = useApi<any[]>('/api/portal/cis')
  const [v, setV] = useState({ title: '', description: '', ci_id: '', impact: '3', urgency: '3' })
  const { run, busy } = useAction()
  return (
    <div className="stack portal-narrow">
      <h1 className="portal-h1">Signaler un problème</h1>
      <Panel>
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault()
            run(() => api.post('/api/portal/tickets', { ...v, impact: Number(v.impact), urgency: Number(v.urgency) }), 'Votre demande est enregistrée').then((t: any) => t && nav(`/tickets/${t.id}`))
          }}
        >
          <Field label="En quelques mots, que se passe-t-il ?">
            <Input value={v.title} onChange={(e) => setV({ ...v, title: e.target.value })} maxLength={200} required autoFocus placeholder="Ex. : l’imprimante du 2e étage n’imprime plus" />
          </Field>
          <Field label="Détails" hint="Message d’erreur, depuis quand, ce que vous avez essayé…">
            <Textarea rows={6} value={v.description} onChange={(e) => setV({ ...v, description: e.target.value })} />
          </Field>
          <Field label="Équipement concerné">
            <Select value={v.ci_id} onChange={(e) => setV({ ...v, ci_id: e.target.value })} options={[{ value: '', label: 'Je ne sais pas / autre' }, ...(cis.data ?? []).map((c) => ({ value: c.id, label: `${c.name} (${c.class_label})` }))]} />
          </Field>
          <div className="form-grid">
            <Field label="Qui est touché ?">
              <Select value={v.impact} onChange={(e) => setV({ ...v, impact: e.target.value })} options={impacts} />
            </Field>
            <Field label="Est-ce bloquant ?">
              <Select value={v.urgency} onChange={(e) => setV({ ...v, urgency: e.target.value })} options={urgencies} />
            </Field>
          </div>
          <div className="row">
            <Button variant="primary" type="submit" busy={busy} disabled={!v.title.trim()}>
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
  const open = !['closed', 'rejected'].includes(t.status)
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
          {t.type === 'request' ? `Demande${t.catalog_item_name ? ` « ${t.catalog_item_name} »` : ''}` : 'Incident'} ouverte le {dateTime(t.created_at)}
          {t.assignee_name && ` · suivie par ${t.assignee_name}`}
        </p>
      </div>
      {t.status === 'pending_approval' && <div className="alert alert-info">Votre demande attend l’accord d’un responsable avant d’être traitée.</div>}
      {t.status === 'resolved' && (
        <div className="alert alert-ok">
          <span>
            Le support considère cette demande comme résolue{t.resolution ? ` : ${t.resolution}` : '.'} Si le problème persiste, répondez ci-dessous pour la rouvrir.
          </span>
          <Button busy={busy} onClick={() => run(() => api.post(`/api/portal/tickets/${t.id}/close`), 'Merci, la demande est close').then(r.reload)}>
            Confirmer et clore
          </Button>
        </div>
      )}
      {t.description && (
        <Panel title="Description">
          <p style={{ whiteSpace: 'pre-wrap' }}>{t.description}</p>
          {cis.length > 0 && <p className="muted small">Équipement : {cis.map((c: any) => c.name).join(', ')}</p>}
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
