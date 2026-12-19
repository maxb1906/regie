// SLA : politiques (objectifs par priorité), compteurs, calendriers ouvrés.
import { useState } from 'react'
import { Badge, Check, Field, IconButton, Input, Panel, Select, Tabs, useToast } from '@/components/ui'
import { ColorBadge } from '@/components/itsm'
import { useConfig } from './state'
import { categoryLabel, icsDates, minutesLabel, parseMinutes, reopenLabel, tokenLabel, type CalendarDef, type Counter, type Policy, type SLADoc } from './model'
import { allStatuses, Group, ItemList, Multi, none, Num, opts, type Opt } from './parts'
import { ActionsEditor } from './logic'
import { DocPage } from './Domains'

const keys = (l?: { key: string }[]) => new Set((l ?? []).map((x) => x.key))
const builtin: Record<string, string> = { respond: 'prise en charge', resolve: 'résolution' }

export function SlaEditor() {
  const [tab, setTab] = useState<'policies' | 'counters' | 'calendars'>('policies')
  const { model } = useConfig()
  return (
    <DocPage<SLADoc> domain="sla" title="SLA" hint="Délais promis, comptés en heures ouvrées. Les tickets planifiés n’en ont pas.">
      {(doc, set, { d, sel, select, ro }) => {
        const pub = d.server!.published as SLADoc | null
        const tokens: Opt[] = [
          ...Object.entries(tokenLabel).map(([value, label]) => ({ value, label })),
          ...Object.entries(categoryLabel).map(([k, l]) => ({ value: `category:${k}`, label: `Passage en catégorie « ${l} »` })),
          ...Object.entries(categoryLabel).map(([k, l]) => ({ value: `agent_category:${k}`, label: `Passage en catégorie « ${l} » par un technicien` })),
          ...allStatuses(model).map((s) => ({ value: `status:${s.value}`, label: `Passage au statut « ${s.label} »` })),
        ]
        return (
          <>
            <Panel>
              <Tabs
                tabs={[{ id: 'policies', label: 'Politiques' }, { id: 'counters', label: 'Compteurs' }, { id: 'calendars', label: 'Calendriers' }]}
                value={tab}
                onChange={(x) => {
                  setTab(x)
                  select('')
                }}
              />
              {tab === 'policies' && (
                <ItemList<Policy>
                  items={doc.policies}
                  onChange={(policies) => set({ ...doc, policies }, { merge: 'policies' })}
                  what="une politique"
                  newLabel="Nouvelle politique"
                  disabled={ro}
                  saved={keys(pub?.policies)}
                  selected={sel}
                  onSelect={select}
                  create={(label, key) => ({ key, label, targets: [] })}
                  badge={(p) => p.default && <Badge tone="info">par défaut</Badge>}
                  editor={(p, patch) => <PolicyForm p={p} patch={patch} doc={doc} />}
                />
              )}
              {tab === 'counters' && (
                <ItemList<Counter>
                  items={doc.counters}
                  onChange={(counters) => set({ ...doc, counters }, { merge: 'counters' })}
                  what="un compteur"
                  newLabel="Nouveau compteur"
                  disabled={ro}
                  saved={keys(pub?.counters)}
                  selected={sel}
                  onSelect={select}
                  create={(label, key) => ({ key, label, start: ['created'], stop: ['category:resolved', 'category:closed'], reopen: 'resume' })}
                  locked={(c) => (c.builtin ? `Alimente les échéances de ${builtin[c.builtin]} des listes et des rapports : il reste en place.` : '')}
                  editor={(c, patch) => (
                    <>
                      <Group label="Démarre">
                        <Multi value={c.start} options={tokens} onChange={(start) => patch({ start: start ?? [] })} />
                      </Group>
                      <Group label="S’arrête au premier de ces événements">
                        <Multi value={c.stop} options={tokens} onChange={(stop) => patch({ stop: stop ?? [] })} />
                      </Group>
                      <Field label="À la réouverture du ticket, il">
                        <Select value={c.reopen} onChange={(e) => patch({ reopen: e.target.value })} options={Object.entries(reopenLabel).map(([value, label]) => ({ value, label }))} />
                      </Field>
                      <p className="muted small">Les statuts qui le mettent en pause se cochent dans chaque workflow.</p>
                    </>
                  )}
                />
              )}
              {tab === 'calendars' && (
                <ItemList<CalendarDef>
                  items={doc.calendars}
                  onChange={(calendars) => set({ ...doc, calendars }, { merge: 'calendars' })}
                  what="un calendrier"
                  newLabel="Nouveau calendrier"
                  disabled={ro}
                  saved={keys(pub?.calendars)}
                  selected={sel}
                  onSelect={select}
                  create={(label, key) => ({ key, label, timezone: 'Europe/Brussels', belgian_holidays: true, hours: Object.fromEntries(['1', '2', '3', '4', '5'].map((x) => [x, [['09:00', '17:00']]])) as CalendarDef['hours'] })}
                  badge={(c) => doc.default_calendar === c.key && <Badge tone="info">par défaut</Badge>}
                  locked={(c) => (doc.default_calendar === c.key ? 'Calendrier par défaut : choisissez-en d’abord un autre.' : '')}
                  editor={(c, patch) => <CalendarForm c={c} patch={patch} />}
                />
              )}
            </Panel>
            <Panel title="Réglages communs">
              <fieldset className="plain-set form-grid" disabled={ro}>
                <Field label="Calendrier par défaut" hint="Quand ni l’objectif, ni la politique, ni la file, ni le type n’en fixent un">
                  <Select value={doc.default_calendar} onChange={(e) => set({ ...doc, default_calendar: e.target.value })} options={opts(doc.calendars, doc.default_calendar)} />
                </Field>
                <Field label="« SLA proche » à partir de (%)" hint="Couleur du voyant ; les actions se règlent par politique">
                  <Num min={1} max={99} value={doc.warn_pct} onChange={(warn_pct) => set({ ...doc, warn_pct }, { merge: 'warn' })} />
                </Field>
              </fieldset>
            </Panel>
          </>
        )
      }}
    </DocPage>
  )
}

function PolicyForm({ p, patch, doc }: { p: Policy; patch: (p: Partial<Policy>) => void; doc: SLADoc }) {
  const { model } = useConfig()
  const levels = model.priorities.levels.filter((l) => !l.archived)
  const counters = doc.counters.filter((c) => !c.archived)
  const target = (c: string, l: string) => p.targets.find((t) => t.counter === c && t.priority === l)
  const put = (counter: string, priority: string, x: { minutes?: number; calendar?: string }) => {
    const cur = target(counter, priority) ?? { counter, priority, minutes: 0 }
    const next = { ...cur, ...x }
    const rest = p.targets.filter((t) => t !== target(counter, priority))
    patch({ targets: next.minutes || next.calendar ? [...rest, next] : rest })
  }
  const thresholds = p.thresholds ?? []
  const queueOnly = model.queues.queues.filter((q) => q.policy === p.key).map((q) => q.label)
  return (
    <>
      <div className="form-grid">
        <Group label="Pour les types" hint="Type et file : la politique la plus précise l’emporte">
          <Multi value={p.types} options={opts(model.types.types)} empty="Tous" onChange={(types) => patch({ types })} />
        </Group>
        <Group label="Pour les files">
          <Multi value={p.queues} options={opts(model.queues.queues)} empty="Toutes" onChange={(queues) => patch({ queues })} />
        </Group>
        <Field label="Calendrier ouvré">
          <Select value={p.calendar ?? ''} onChange={(e) => patch({ calendar: e.target.value || undefined })} options={[none('Celui de la file, du type, ou par défaut'), ...opts(doc.calendars, p.calendar)]} />
        </Field>
        <Group label="À défaut d’une autre">
          <Check label="Politique par défaut" checked={!!p.default} onChange={(x) => patch({ default: x || undefined })} />
        </Group>
      </div>
      {queueOnly.length > 0 && <p className="muted small">Imposée par les réglages de : {queueOnly.join(', ')}.</p>}
      <Group label="Objectifs" hint="Écrivez 30 min, 4h ou 1h30. Vide : le délai est mesuré, sans objectif">
        <div className="table-wrap">
          <table className="table targets">
            <thead>
              <tr>
                <th scope="col">Priorité</th>
                {counters.map((c) => (
                  <th key={c.key} scope="col">
                    {c.label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {levels.map((l) => (
                <tr key={l.key}>
                  <th scope="row">
                    <ColorBadge color={l.color}>{l.short}</ColorBadge>
                  </th>
                  {counters.map((c) => {
                    const t = target(c.key, l.key)
                    return (
                      <td key={c.key}>
                        <Minutes label={`${c.label}, ${l.label}`} value={t?.minutes ?? 0} onChange={(minutes) => put(c.key, l.key, { minutes })} />
                        {!!t?.minutes && (
                          <Select aria-label={`Calendrier : ${c.label}, ${l.label}`} value={t.calendar ?? ''} onChange={(e) => put(c.key, l.key, { calendar: e.target.value || undefined })} options={[none('calendrier habituel'), ...opts(doc.calendars, t.calendar)]} />
                        )}
                      </td>
                    )
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Group>
      <Group label="À l’approche et au dépassement">
        {thresholds.map((t, i) => {
          const setT = (x: Partial<typeof t>) => patch({ thresholds: thresholds.map((y, j) => (j === i ? { ...y, ...x } : y)) })
          return (
            <div key={i} className="stack step">
              <div className="row nowrap">
                <span>À</span>
                <Num aria-label="Seuil en pour cent" min={1} max={500} style={{ width: 80 }} value={t.pct} onChange={(pct) => setT({ pct })} />
                <span>% du délai{t.pct === 100 ? ' (dépassement)' : t.pct > 100 ? ' (après dépassement)' : ''}</span>
                <IconButton
                  icon="trash"
                  label="Retirer le seuil"
                  onClick={() => {
                    const l = thresholds.filter((_, j) => j !== i)
                    patch({ thresholds: l.length ? l : undefined })
                  }}
                />
              </div>
              <Multi value={t.counters} options={opts(doc.counters)} empty="Tous les compteurs" onChange={(l) => setT({ counters: l })} />
              <ActionsEditor value={t.actions} onChange={(actions) => setT({ actions: actions ?? [] })} empty="Aucune action : le seuil ne sert qu’aux règles qui le surveillent." />
            </div>
          )
        })}
        <button type="button" className="link-btn small" onClick={() => patch({ thresholds: [...thresholds, { pct: thresholds.some((t) => t.pct === 100) ? 80 : 100, actions: [{ kind: 'notify', template: 'sla', to: ['assignee_or_queue'] }] }] })}>
          + Seuil
        </button>
      </Group>
    </>
  )
}

/** Durée saisie librement ; la valeur n'est prise qu'une fois lisible. */
function Minutes({ value, onChange, label }: { value: number; onChange: (v: number) => void; label: string }) {
  const [text, setText] = useState<string | null>(null)
  const bad = text !== null && parseMinutes(text) === null
  const commit = () => {
    const v = text === null ? null : parseMinutes(text)
    if (v !== null && v !== value) onChange(v)
    if (v !== null) setText(null)
  }
  return (
    <Input
      aria-label={label}
      aria-invalid={bad}
      title={bad ? 'Durée illisible : écrivez 30 min, 4h ou 1h30' : undefined}
      value={text ?? (value ? minutesLabel(value) : '')}
      placeholder="sans objectif"
      onChange={(e) => setText(e.target.value)}
      onBlur={commit}
      onKeyDown={(e) => e.key === 'Enter' && commit()}
    />
  )
}

const days: [string, string][] = [['1', 'Lundi'], ['2', 'Mardi'], ['3', 'Mercredi'], ['4', 'Jeudi'], ['5', 'Vendredi'], ['6', 'Samedi'], ['0', 'Dimanche']]

function CalendarForm({ c, patch }: { c: CalendarDef; patch: (p: Partial<CalendarDef>) => void }) {
  const toast = useToast()
  const [day, setDay] = useState('')
  const setDayHours = (k: string, l: [string, string][]) => {
    const hours = { ...c.hours, [k]: l }
    if (!l.length) delete hours[k]
    patch({ hours })
  }
  const dates = (k: 'extra_holidays' | 'worked_holidays', l: string[]) => patch({ [k]: l.length ? [...new Set(l)].sort() : undefined })
  const fr = (s: string) => new Date(`${s}T00:00:00`).toLocaleDateString('fr-FR', { weekday: 'short', day: 'numeric', month: 'long', year: 'numeric' })
  const DateList = ({ k, add }: { k: 'extra_holidays' | 'worked_holidays'; add: string }) => (
    <div className="multi">
      {(c[k] ?? []).map((x) => (
        <span key={x} className="chip">
          {fr(x)}
          <button type="button" className="chip-x" aria-label={`Retirer ${fr(x)}`} onClick={() => dates(k, c[k]!.filter((y) => y !== x))}>
            ×
          </button>
        </span>
      ))}
      <button type="button" className="link-btn small" disabled={!day} onClick={() => dates(k, [...(c[k] ?? []), day])}>
        {add}
      </button>
    </div>
  )
  return (
    <>
      <Field label="Fuseau horaire">
        <Input value={c.timezone} onChange={(e) => patch({ timezone: e.target.value })} placeholder="Europe/Brussels" />
      </Field>
      <Group label="Plages ouvrées">
        <div className="hours">
          {days.map(([k, label]) => {
            const l = c.hours[k] ?? []
            return (
              <div key={k} className="hours-day">
                <span>{label}</span>
                <div className="row">
                  {l.map((h, i) => (
                    <span key={i} className="row nowrap">
                      <Input aria-label={`${label}, début`} value={h[0]} placeholder="08:30" style={{ width: 76 }} onChange={(e) => setDayHours(k, l.map((x, j) => (j === i ? [e.target.value, x[1]] : x)))} />
                      –
                      <Input aria-label={`${label}, fin`} value={h[1]} placeholder="17:00" style={{ width: 76 }} onChange={(e) => setDayHours(k, l.map((x, j) => (j === i ? [x[0], e.target.value] : x)))} />
                      <IconButton icon="close" label="Retirer la plage" onClick={() => setDayHours(k, l.filter((_, j) => j !== i))} />
                    </span>
                  ))}
                  {!l.length && <span className="muted small">fermé</span>}
                  <button type="button" className="link-btn small" onClick={() => setDayHours(k, [...l, l.length ? ['13:30', '17:00'] : ['08:30', '17:00']])}>
                    + plage
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      </Group>
      <Check label="Jours fériés belges fermés" hint="Les dix jours légaux, Pâques comprise, calculés chaque année" checked={c.belgian_holidays} onChange={(belgian_holidays) => patch({ belgian_holidays })} />
      <Group label="Jours particuliers">
        <Input type="date" aria-label="Jour à ajouter" value={day} style={{ width: 'auto' }} onChange={(e) => setDay(e.target.value)} />
        <span className="field-label">Fermetures supplémentaires (ponts, congés)</span>
        <DateList k="extra_holidays" add="+ Fermer ce jour" />
        {c.belgian_holidays && (
          <>
            <span className="field-label">Jours fériés travaillés</span>
            <DateList k="worked_holidays" add="+ Travailler ce jour" />
          </>
        )}
        <label className="link-btn small file-link">
          Importer des fermetures d’un fichier iCal…
          <input
            type="file"
            accept=".ics,text/calendar"
            onChange={async (e) => {
              const f = e.target.files?.[0]
              e.target.value = ''
              if (!f) return
              const l = icsDates(await f.text())
              if (!l.length) return toast('Aucune journée entière dans ce fichier', 'bad')
              dates('extra_holidays', [...(c.extra_holidays ?? []), ...l])
              toast(`${l.length} jour(s) ajouté(s)`)
            }}
          />
        </label>
      </Group>
    </>
  )
}
