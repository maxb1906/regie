// Barre d'un document : état du brouillon, enregistrement, publication, historique.
import { useEffect, useState } from 'react'
import { api, ApiError } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { Badge, Button, Check, Confirm, ErrorBox, Field, Input, Loading, Modal, Notice, useAction, useToast } from '@/components/ui'
import type { Change, DocInfo, Issue } from './model'
import { useConfig, useUnsaved, type DocState } from './state'

export const docName = (d: { domain: string; key?: string; label?: string }) => (d.domain === 'workflow' ? `Workflow « ${d.label || d.key} »` : (d.label ?? d.domain))

/** Libellé de l'élément en cause, cherché par sa clé dans le document. */
function nameOf(doc: any, key: string): string {
  if (!doc || typeof doc !== 'object') return ''
  for (const l of Object.values(doc)) {
    const x = Array.isArray(l) && l.find((y) => y?.key === key)
    if (x?.label) return x.label
  }
  return ''
}

export function Issues({ list, onPick, doc }: { list: Issue[]; onPick?: (i: Issue) => void; doc?: any }) {
  if (!list.length) return null
  const text = (i: Issue) => {
    const name = i.item ? nameOf(doc, i.item) : ''
    return name && !i.message.includes(name) ? `« ${name} » : ${i.message}` : i.message
  }
  const errors = list.filter((i) => i.level === 'error').length
  return (
    <div className={`alert alert-${errors ? 'bad' : 'warn'}`} role="status">
      <strong>{errors ? `${errors} problème${errors > 1 ? 's' : ''} à corriger avant la publication` : 'À vérifier'}</strong>
      <ul className="issues">
        {list.slice(0, 30).map((i, n) => (
          <li key={n}>
            {onPick && i.item ? (
              <button type="button" className="link-btn" onClick={() => onPick(i)}>
                {text(i)}
              </button>
            ) : (
              text(i)
            )}
          </li>
        ))}
        {list.length > 30 && <li>… et {list.length - 30} autres</li>}
      </ul>
    </div>
  )
}

const kinds: Record<Change['kind'], [string, string]> = { added: ['ajouté', 'ok'], removed: ['retiré', 'bad'], changed: ['modifié', 'info'], archived: ['archivé', 'warn'] }

export function Changes({ list, empty = 'Aucune différence.' }: { list: Change[]; empty?: string }) {
  const [all, setAll] = useState(false)
  if (!list.length) return <p className="muted small">{empty}</p>
  return (
    <div className="diff">
      {(all ? list : list.slice(0, 40)).map((c, i) => (
        <div key={i} className={`diff-row diff-${c.kind}`}>
          <Badge tone={kinds[c.kind][1] as any}>{kinds[c.kind][0]}</Badge>
          <div>
            <strong>{c.path}</strong>
            {c.kind === 'changed' ? (
              <div className="small">
                <del>{c.from || '(vide)'}</del> → <ins>{c.to || '(vide)'}</ins>
              </div>
            ) : (
              (c.to || c.from) && <div className="small muted">{c.to || c.from}</div>
            )}
          </div>
        </div>
      ))}
      {!all && list.length > 40 && (
        <button type="button" className="link-btn" onClick={() => setAll(true)}>
          Afficher les {list.length - 40} autres différences
        </button>
      )}
    </div>
  )
}

/** Publication groupée : un type et son nouveau workflow partent ensemble. */
export function PublishDialog({ first, onClose }: { first?: { domain: string; key: string }; onClose: () => void }) {
  const { docs } = useConfig()
  const unsaved = useUnsaved()
  const drafts = docs.filter((d) => d.draft_rev > 0)
  const id = (d: { domain: string; key: string }) => `${d.domain}/${d.key || '_'}`
  const [picked, setPicked] = useState<string[]>(() => (first ? [id(first)] : drafts.map(id)))
  const [comment, setComment] = useState('')
  const [check, setCheck] = useState<{ issues: Issue[]; docs: { domain: string; key: string; label: string; new: boolean; changes: Change[] }[] } | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const [busy, setBusy] = useState(false)
  const toast = useToast()
  const items = drafts.filter((d) => picked.includes(id(d))).map((d) => ({ domain: d.domain, key: d.key, rev: d.draft_rev }))
  const sig = JSON.stringify(items)
  useEffect(() => {
    let live = true
    setCheck(null)
    setError(null)
    if (!items.length) return
    api.post('/api/ticket-config/check', { items }).then((r) => live && setCheck(r)).catch((e) => live && setError(e))
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sig])
  const blocked = !check || check.issues.some((i) => i.level === 'error')
  const publish = async () => {
    setBusy(true)
    setError(null)
    try {
      await api.post('/api/ticket-config/publish', { items, comment })
      toast(items.length > 1 ? `${items.length} documents publiés` : 'Configuration publiée')
      onClose()
    } catch (e) {
      if (e instanceof ApiError && Array.isArray(e.body?.issues)) setCheck((c) => ({ docs: c?.docs ?? [], issues: e.body.issues }))
      setError(e as Error)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      title="Publier la configuration"
      size="lg"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={blocked} onClick={publish}>
            Publier
          </Button>
        </>
      }
    >
      <div className="stack">
        {drafts.length === 0 && <p className="muted">Aucun brouillon à publier.</p>}
        {drafts.length > 1 && (
          <fieldset className="plain-set">
            <legend>Brouillons à publier ensemble</legend>
            {drafts.map((d) => (
              <Check
                key={id(d)}
                label={docName(d)}
                hint={unsaved.has(id(d)) ? 'Des modifications non enregistrées ne seront pas publiées' : `Modifié par ${d.draft_by || '—'} ${ago(d.draft_at)}`}
                checked={picked.includes(id(d))}
                onChange={(x) => setPicked(x ? [...picked, id(d)] : picked.filter((y) => y !== id(d)))}
              />
            ))}
          </fieldset>
        )}
        <ErrorBox error={error} />
        {items.length > 0 && !check && !error && <Loading label="Contrôle du brouillon…" />}
        {check && (
          <>
            <Issues list={check.issues} />
            {check.docs.map((d) => (
              <section key={`${d.domain}/${d.key}`}>
                <h3>
                  {d.label} {d.new && <Badge tone="ok">nouveau</Badge>}
                </h3>
                {d.new ? <p className="muted small">Première publication.</p> : <Changes list={d.changes} empty="Identique à la version publiée." />}
              </section>
            ))}
            {check.docs.some((d) => d.domain === 'workflow' && !d.new) && <Notice>Les tickets en cours gardent la version du workflow avec laquelle ils ont été créés. Seuls les nouveaux tickets suivront celle-ci.</Notice>}
          </>
        )}
        <Field label="Commentaire (facultatif)" hint="Visible dans l’historique">
          <Input value={comment} maxLength={500} onChange={(e) => setComment(e.target.value)} placeholder="Pourquoi ce changement ?" />
        </Field>
      </div>
    </Modal>
  )
}

/** Versions publiées d'un document, différences et retour arrière. */
export function HistoryDialog({ domain, docKey, immediate, canEdit, onClose }: { domain: string; docKey: string; immediate: boolean; canEdit: boolean; onClose: () => void }) {
  const { canPublish } = useConfig()
  const base = `/api/ticket-config/docs/${domain}/${docKey || '_'}`
  const r = useApi<any[]>(`${base}/versions`)
  const [pick, setPick] = useState<number | null>(null)
  const [restore, setRestore] = useState<number | null>(null)
  const v = useApi<any>(pick === null ? null : `${base}/versions/${pick}`)
  const list = r.data ?? []
  const allowed = canEdit && (immediate || canPublish)
  return (
    <Modal title="Historique des versions" size="lg" onClose={onClose}>
      <ErrorBox error={r.error} onRetry={r.reload} />
      {!r.data && !r.error && <Loading />}
      <div className="versions">
        <ul className="list-plain">
          {list.map((x) => (
            <li key={x.version}>
              <button type="button" className={`version ${pick === x.version ? 'active' : ''}`} aria-pressed={pick === x.version} onClick={() => setPick(x.version)}>
                <span className="row">
                  <strong>Version {x.version}</strong>
                  {x.state === 'published' && <Badge tone="ok">en service</Badge>}
                  {domain === 'workflow' && x.tickets > 0 && (
                    <Badge tone="info">
                      {x.tickets} ticket{x.tickets > 1 ? 's' : ''} ouvert{x.tickets > 1 ? 's' : ''}
                    </Badge>
                  )}
                </span>
                <span className="muted small">
                  {dateTime(x.published_at)} · {x.published_by || 'Régie'}
                </span>
                {x.comment && <span className="small">{x.comment}</span>}
              </button>
            </li>
          ))}
        </ul>
        <div>
          {pick === null && <p className="muted">Choisissez une version pour voir ce qu’elle a changé.</p>}
          <ErrorBox error={v.error} />
          {pick !== null && v.data && (
            <div className="stack">
              <h3>Changements apportés par la version {pick}</h3>
              <Changes list={v.data.from_previous ?? []} empty="Première version, ou identique à la précédente." />
              {list[0]?.version !== pick && (
                <>
                  <h3>Écarts avec la version en service</h3>
                  <Changes list={v.data.to_current ?? []} />
                  {allowed && (
                    <div>
                      <Button icon="refresh" onClick={() => setRestore(pick)}>
                        Revenir à cette version
                      </Button>
                    </div>
                  )}
                </>
              )}
            </div>
          )}
        </div>
      </div>
      {restore !== null && (
        <Confirm title={`Revenir à la version ${restore}`} confirmLabel="Republier" onClose={() => setRestore(null)} onConfirm={() => api.post(`${base}/restore`, { version: restore, comment: `Retour à la version ${restore}` }).then(() => r.reload())}>
          Son contenu est republié comme une nouvelle version, tout de suite en service. Les versions suivantes restent dans l’historique, et les éléments portés par des tickets sont conservés, archivés.
        </Confirm>
      )}
    </Modal>
  )
}

export function DocBar({ d, title, hint, preset = true, onPick }: { d: DocState<any>; title: string; hint?: string; preset?: boolean; onPick?: (i: Issue) => void }) {
  const { canPublish } = useConfig()
  const [dialog, setDialog] = useState<'publish' | 'history' | 'discard' | 'reset' | 'changes' | null>(null)
  const { run, busy } = useAction()
  const s = d.server
  if (!s) return null
  const base = `/api/ticket-config/docs/${s.domain}/${s.key || '_'}`
  const direct = s.immediate && !s.draft
  const save = () => run(() => d.save().then(() => true), direct ? 'Enregistré' : 'Brouillon enregistré')
  return (
    <div className="stack docbar">
      <div className="docbar-head">
        <div>
          <h2>{title}</h2>
          <p className="muted small">
            {hint && <>{hint} </>}
            {s.version ? `Version ${s.version} en service.` : 'Jamais publié.'}
            {s.draft && ` Brouillon de ${s.draft.author || '—'}, ${ago(s.draft.updated_at)}.`}
          </p>
        </div>
        <div className="row">
          {d.dirty ? <Badge tone="warn">modifications non enregistrées</Badge> : s.draft && <Badge tone="info">brouillon</Badge>}
          {d.canEdit && d.dirty && (
            <>
              <Button variant="ghost" disabled={!d.canUndo} onClick={d.undo}>
                Annuler la dernière
              </Button>
              <Button variant="ghost" onClick={d.revert}>
                Tout abandonner
              </Button>
            </>
          )}
          {d.canEdit && (
            <Button variant={d.dirty ? 'primary' : 'default'} busy={busy} disabled={!d.dirty || d.stale} onClick={save}>
              {direct ? 'Enregistrer' : 'Enregistrer le brouillon'}
            </Button>
          )}
          {s.draft && canPublish && (
            <Button variant={d.dirty ? 'default' : 'primary'} disabled={d.dirty} title={d.dirty ? 'Enregistrez d’abord le brouillon' : undefined} onClick={() => setDialog('publish')}>
              Publier…
            </Button>
          )}
          <details className="menu">
            <summary className="btn" aria-label="Autres actions">
              ⋯
            </summary>
            <div className="menu-pop" onClick={(e) => ((e.currentTarget.parentElement as HTMLDetailsElement).open = false)}>
              {s.draft && s.version > 0 && <button type="button" onClick={() => setDialog('changes')}>Différences avec la version en service</button>}
              {s.version > 0 && <button type="button" onClick={() => setDialog('history')}>Historique et retour arrière</button>}
              {s.draft && d.canEdit && <button type="button" onClick={() => setDialog('discard')}>Supprimer le brouillon</button>}
              {preset && d.canEdit && <button type="button" onClick={() => setDialog('reset')}>Revenir au préréglage…</button>}
            </div>
          </details>
        </div>
      </div>
      {d.stale && (
        <Notice tone="warn">
          Ce document vient d’être modifié ailleurs. Pour ne rien écraser, abandonnez vos modifications puis refaites-les sur la nouvelle version.{' '}
          <button type="button" className="link-btn" onClick={d.revert}>
            Abandonner et recharger
          </button>
        </Notice>
      )}
      {!d.canEdit && <Notice>Lecture seule : il vous manque le droit de modifier cette partie.</Notice>}
      {s.draft && !canPublish && <Notice>Votre brouillon est prêt ? Une personne ayant le droit « Publier la configuration » doit le mettre en service.</Notice>}
      <Issues list={d.issues} onPick={onPick} doc={d.doc} />
      {dialog === 'publish' && <PublishDialog first={s} onClose={() => setDialog(null)} />}
      {dialog === 'history' && <HistoryDialog domain={s.domain} docKey={s.key} immediate={s.immediate} canEdit={d.canEdit} onClose={() => setDialog(null)} />}
      {dialog === 'changes' && (
        <Modal title="Brouillon et version en service" size="lg" onClose={() => setDialog(null)}>
          <Changes list={s.changes} empty="Le brouillon est identique à la version en service." />
        </Modal>
      )}
      {dialog === 'discard' && (
        <Confirm title="Supprimer le brouillon" danger confirmLabel="Supprimer" onClose={() => setDialog(null)} onConfirm={() => api.del(`${base}/draft`).then(d.revert)}>
          {s.version ? 'La version en service reste inchangée.' : 'Ce document n’a jamais été publié : il disparaîtra.'}
        </Confirm>
      )}
      {dialog === 'reset' && (
        <Confirm title="Revenir au préréglage" confirmLabel="Préparer le brouillon" onClose={() => setDialog(null)} onConfirm={() => api.post(`${base}/reset`).then(d.revert)}>
          Le préréglage « ITIL Régie » remplace {s.draft ? 'votre brouillon' : 'ce document dans un brouillon'}. Rien ne change pour les tickets tant qu’il n’est pas publié ; les éléments déjà utilisés sont conservés, archivés.
        </Confirm>
      )}
    </div>
  )
}

export type { DocInfo }
