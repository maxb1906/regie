// Export et import de la configuration entre deux instances de Régie.
import { useState } from 'react'
import { api } from '@/lib/api'
import { dateTime } from '@/lib/format'
import { Badge, Button, Check, ErrorBox, Field, Notice, Panel, Select, useAction, useToast } from '@/components/ui'
import type { Change, Issue } from './model'
import { useConfig, type Refs } from './state'
import { names, none } from './parts'
import { Changes, Issues } from './DocBar'

interface Missing { kind: string; name: string; count: number }
interface Preview { docs: { domain: string; key: string; label: string; new: boolean; changes: Change[] }[]; missing: Missing[]; issues: Issue[]; ref_kinds: { key: string; label: string }[] }
interface Package { format: string; regie: string; exported_at: string; docs: { domain: string; key?: string }[] }

const domains: [string, string][] = [
  ['types', 'Types'],
  ['workflow', 'Workflows'],
  ['priorities', 'Priorités'],
  ['sla', 'SLA'],
  ['queues', 'Files'],
  ['routing', 'Routage'],
  ['categories', 'Catégories'],
  ['fields', 'Champs et formulaires'],
  ['lists', 'Listes et délais'],
  ['messages', 'Messages'],
  ['rules', 'Règles'],
]

export function Transport() {
  return (
    <div className="stack">
      <div className="docbar-head">
        <div>
          <h2>Importer, exporter</h2>
          <p className="muted small">Reprenez la configuration d’une autre instance de Régie, ou gardez une copie de celle-ci.</p>
        </div>
      </div>
      <ExportPanel />
      <ImportPanel />
    </div>
  )
}

function ExportPanel() {
  const [picked, setPicked] = useState(domains.map(([k]) => k))
  const { run, busy } = useAction()
  const save = () =>
    run(async () => {
      const p = await api.get(`/api/ticket-config/export${picked.length === domains.length ? '' : `?domains=${picked.join(',')}`}`)
      const a = document.createElement('a')
      a.href = URL.createObjectURL(new Blob([JSON.stringify(p, null, 2)], { type: 'application/json' }))
      a.download = `regie-ticketing-${new Date().toISOString().slice(0, 10)}.json`
      a.click()
      window.setTimeout(() => URL.revokeObjectURL(a.href), 1000)
      return true
    }, 'Fichier exporté')
  return (
    <Panel title="Exporter">
      <div className="stack">
        <p className="muted small">Le fichier contient la configuration en service, sans les brouillons, ni aucun secret ou ticket. Comptes, rôles et scripts y figurent par leur nom.</p>
        <div className="checks">
          {domains.map(([k, label]) => (
            <Check key={k} label={label} checked={picked.includes(k)} onChange={(x) => setPicked(x ? [...picked, k] : picked.filter((y) => y !== k))} />
          ))}
        </div>
        <div>
          <Button icon="download" busy={busy} disabled={!picked.length} onClick={save}>
            Exporter
          </Button>
        </div>
      </div>
    </Panel>
  )
}

function ImportPanel() {
  const { refs, canPublish } = useConfig()
  const toast = useToast()
  const [pkg, setPkg] = useState<Package | null>(null)
  const [only, setOnly] = useState<string[]>([])
  const [mapping, setMapping] = useState<Record<string, Record<string, string>>>({})
  const [view, setView] = useState<Preview | null>(null)
  // Documents du paquet : la liste reste complète quand on en décoche.
  const [all, setAll] = useState<Preview['docs']>([])
  const [first, setFirst] = useState<Missing[]>([])
  const [error, setError] = useState<Error | null>(null)
  const [done, setDone] = useState(0)
  const { run, busy } = useAction()
  const id = (d: { domain: string; key?: string }) => `${d.domain}/${d.key ?? ''}` // même forme que le serveur
  const preview = async (p: Package, o: string[], m: typeof mapping, fresh = false) => {
    setError(null)
    try {
      const r = await api.post<Preview>('/api/ticket-config/import/preview', { package: p, only: fresh ? [] : o, mapping: m })
      setView(r)
      if (fresh) {
        setAll(r.docs)
        setFirst(r.missing)
        // Seulement ce qui diffère : un brouillon identique ne servirait à rien.
        setOnly(r.docs.filter((d) => d.new || d.changes.length).map(id))
      }
    } catch (e) {
      setView(null)
      setError(e as Error)
    }
  }
  const open = async (f: File | undefined) => {
    if (!f) return
    setDone(0)
    setMapping({})
    setView(null)
    setAll([])
    try {
      const p = JSON.parse(await f.text())
      setPkg(p)
      await preview(p, [], {}, true)
    } catch {
      setPkg(null)
      setError(new Error('Ce fichier n’est pas un export de Régie'))
    }
  }
  const pick = (d: string, x: boolean) => {
    const next = x ? [...only, d] : only.filter((y) => y !== d)
    setOnly(next)
    if (next.length) preview(pkg!, next, mapping)
    else setView(null)
  }
  const map = (m: Missing, to: string) => {
    const next = { ...mapping, [m.kind]: { ...mapping[m.kind], [m.name]: to } }
    if (!to) delete next[m.kind][m.name]
    setMapping(next)
    preview(pkg!, only, next)
  }
  // Références manquantes d'origine encore utiles, qu'elles soient déjà associées ou non.
  const missing = first.filter((m) => mapping[m.kind]?.[m.name] || view?.missing.some((x) => x.kind === m.kind && x.name === m.name))
  const errors = (view?.issues ?? []).some((i) => i.level === 'error')
  const apply = () =>
    run(async () => {
      const r = await api.post<{ drafts: string[] }>('/api/ticket-config/import', { package: pkg, only, mapping })
      setDone(r.drafts.length)
      setPkg(null)
      setView(null)
      setAll([])
      toast('Brouillons créés')
    })
  return (
    <Panel title="Importer">
      <div className="stack">
        <p className="muted small">L’import prépare des brouillons : rien ne change tant qu’ils ne sont pas publiés.</p>
        <div>
          <label className="btn file-link">
            Choisir un fichier…
            <input type="file" accept=".json,application/json" onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; open(f) }} />
          </label>
        </div>
        <ErrorBox error={error} />
        {done > 0 && (
          <Notice tone="ok">
            {done > 1 ? `${done} brouillons prêts` : 'Un brouillon prêt'}, à vérifier puis à essayer dans le simulateur. {canPublish ? 'La publication se fait depuis la vue d’ensemble.' : 'Une personne ayant le droit de publier doit ensuite les mettre en service.'}
          </Notice>
        )}
        {pkg && all.length > 0 && all.every((d) => !d.new && !d.changes.length) && <Notice>Ce fichier est identique à la configuration en service.</Notice>}
        {pkg && all.length > 0 && (
          <>
            <p className="small">
              Export de Régie {pkg.regie || '?'} du {dateTime(pkg.exported_at)}.
            </p>
            {missing.length > 0 && (
              <section className="stack">
                <h3>À faire correspondre</h3>
                <p className="muted small">Ces éléments du fichier n’existent pas ici. Choisissez leur équivalent.</p>
                <div className="form-grid">
                  {missing.map((m) => (
                    <Field key={`${m.kind}/${m.name}`} label={`${view?.ref_kinds.find((k) => k.key === m.kind)?.label ?? m.kind} « ${m.name} »`} hint={`Cité ${m.count} fois`}>
                      <Select value={mapping[m.kind]?.[m.name] ?? ''} onChange={(e) => map(m, e.target.value)} options={[none('À choisir…'), ...names((refs[m.kind as keyof Refs] as string[]) ?? [])]} />
                    </Field>
                  ))}
                </div>
              </section>
            )}
            {view && <Issues list={view.issues} />}
            <section className="stack">
              <h3>Ce qui va changer</h3>
              {all.map((d) => {
                const now = view?.docs.find((x) => id(x) === id(d)) ?? d
                const on = only.includes(id(d))
                return (
                  <details key={id(d)} className="import-doc">
                    <summary>
                      <input type="checkbox" aria-label={`Importer ${d.label}`} checked={on} onClick={(e) => e.stopPropagation()} onChange={(e) => pick(id(d), e.target.checked)} />
                      <strong>{d.label}</strong>
                      {now.new ? <Badge tone="ok">nouveau</Badge> : now.changes.length ? <Badge tone="info">{now.changes.length} différence(s)</Badge> : <Badge>identique</Badge>}
                    </summary>
                    <Changes list={now.changes} empty={now.new ? 'N’existe pas encore ici.' : 'Identique à la configuration en service.'} />
                  </details>
                )
              })}
            </section>
            <div className="row">
              <Button variant="primary" busy={busy} disabled={!only.length || !view || errors || view.missing.length > 0} onClick={apply}>
                Préparer {only.length > 1 ? `${only.length} brouillons` : 'le brouillon'}
              </Button>
              <Button variant="ghost" onClick={() => { setPkg(null); setView(null); setAll([]) }}>
                Abandonner
              </Button>
              {!!view?.missing.length && <span className="muted small">Faites d’abord correspondre les éléments manquants.</span>}
            </div>
          </>
        )}
      </div>
    </Panel>
  )
}
