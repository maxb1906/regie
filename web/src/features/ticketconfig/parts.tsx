// Briques des éditeurs : choix multiples, couleurs, listes ordonnables.
import { useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { Icon } from '@/components/Icon'
import { Button, Field, Input, Select, Textarea } from '@/components/ui'
import { cssColor } from '@/components/itsm'
import { useConfig } from './state'
import { move, slug, type Count, type Item, type Model } from './model'

export interface Opt { value: string; label: string }
export const none = (label = '—'): Opt => ({ value: '', label })
export const names = (l: string[]): Opt[] => l.map((x) => ({ value: x, label: x }))

/** Éléments en service d'une liste, plus ceux déjà choisis même archivés. */
export const opts = (l: Item[] | undefined, keep: string | string[] = []): Opt[] =>
  (l ?? []).filter((x) => !x.archived || x.key === keep || (Array.isArray(keep) && keep.includes(x.key))).map((x) => ({ value: x.key, label: x.archived ? `${x.label} (archivé)` : x.label }))

/** Statuts de tous les workflows, par clé : un même libellé n'est cité qu'une fois. */
export function allStatuses(m: Model): Opt[] {
  const out = new Map<string, Set<string>>()
  for (const w of Object.values(m.workflow)) for (const s of w.statuses) out.set(s.key, (out.get(s.key) ?? new Set()).add(s.label))
  return [...out].map(([value, l]) => ({ value, label: [...l].join(' / ') })).sort((a, b) => a.label.localeCompare(b.label, 'fr'))
}

export function categoryOpts(m: Model, keep: string | string[] = []): Opt[] {
  const all = m.categories.categories
  const path = (k: string, n = 0): string => {
    const c = all.find((x) => x.key === k)
    if (!c) return k
    return c.parent && n < 10 ? `${path(c.parent, n + 1)} › ${c.label}` : c.label
  }
  return opts(all, keep).map((o) => ({ ...o, label: path(o.value) }))
}

// ---------- Saisies ----------

export function Multi({ value, options, onChange, placeholder = 'Ajouter…', empty, free }: {
  value: string[] | undefined
  options: Opt[]
  onChange: (v: string[] | undefined) => void
  placeholder?: string
  /** Texte affiché quand rien n'est choisi (« tous les types »). */
  empty?: string
  /** Saisie libre en plus des choix (adresse, valeur). */
  free?: string
}) {
  const cur = value ?? []
  const [text, setText] = useState('')
  const left = options.filter((o) => !cur.includes(o.value))
  const put = (l: string[]) => onChange(l.length ? l : undefined)
  const add = () => {
    const t = text.trim()
    if (t && !cur.includes(t)) put([...cur, t])
    setText('')
  }
  return (
    <div className="multi">
      {cur.map((v) => {
        const label = options.find((o) => o.value === v)?.label ?? v
        return (
          <span key={v} className="chip">
            {label}
            <button type="button" className="chip-x" aria-label={`Retirer ${label}`} onClick={() => put(cur.filter((x) => x !== v))}>
              <Icon name="close" size={12} />
            </button>
          </span>
        )
      })}
      {!cur.length && empty && <span className="muted small">{empty}</span>}
      {left.length > 0 && <select className="input select multi-add" aria-label={placeholder} value="" onChange={(e) => e.target.value && put([...cur, e.target.value])}>
        <option value="">{placeholder}</option>
        {left.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>}
      {free && (
        <input
          className="input multi-add"
          aria-label={free}
          placeholder={free}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onBlur={add}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              add()
            }
          }}
        />
      )}
    </div>
  )
}

/** Champ sans <label> englobant : pour les groupes de boutons, pastilles et listes. */
export function Group({ label, hint, wide, children }: { label: ReactNode; hint?: ReactNode; wide?: boolean; children: ReactNode }) {
  return (
    <div className={`field ${wide ? 'field-wide' : ''}`} role="group" aria-label={typeof label === 'string' ? label : undefined}>
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </div>
  )
}

const toneNames: [string, string][] = [['', 'Aucune'], ['ok', 'Vert'], ['info', 'Bleu'], ['warn', 'Orange'], ['bad', 'Rouge'], ['muted', 'Gris']]

export function ColorPick({ value, onChange }: { value?: string; onChange: (v: string | undefined) => void }) {
  const custom = !!value && value.startsWith('#')
  return (
    <div className="swatches" role="radiogroup" aria-label="Couleur">
      {toneNames.map(([k, label]) => (
        <button key={k} type="button" role="radio" aria-checked={(value ?? '') === k} title={label} aria-label={label} className={`swatch ${(value ?? '') === k ? 'on' : ''} ${k ? '' : 'swatch-none'}`} style={{ background: k ? cssColor(k) : undefined }} onClick={() => onChange(k || undefined)} />
      ))}
      <label className={`swatch ${custom ? 'on' : ''}`} title="Autre couleur" style={{ background: custom ? value : undefined }}>
        {!custom && <Icon name="plus" size={12} />}
        <input type="color" aria-label="Autre couleur" value={custom ? value : '#7c3aed'} onChange={(e) => onChange(e.target.value)} />
      </label>
    </div>
  )
}

/** Nombre entier ; le serveur contrôle les bornes. */
export function Num({ value, onChange, min = 0, max = 99999, ...rest }: { value: number | undefined; onChange: (v: number) => void; min?: number; max?: number; style?: CSSProperties; 'aria-label'?: string }) {
  return <Input type="number" min={min} max={max} value={value ?? ''} onChange={(e) => onChange(e.target.value === '' ? 0 : Math.round(Number(e.target.value)))} {...rest} />
}

/** Texte avec insertion de variables {{…}} à l'endroit du curseur. */
export function TemplateText({ value, onChange, rows = 5, label }: { value: string; onChange: (v: string) => void; rows?: number; label: string }) {
  const { refs, model } = useConfig()
  const ref = useRef<HTMLDivElement>(null)
  const insert = (k: string) => {
    const el = ref.current?.querySelector('textarea')
    const at = el?.selectionStart ?? value.length
    const end = el?.selectionEnd ?? at
    onChange(`${value.slice(0, at)}{{${k}}}${value.slice(end)}`)
    window.setTimeout(() => {
      el?.focus()
      el?.setSelectionRange(at + k.length + 4, at + k.length + 4)
    }, 0)
  }
  return (
    <div className="template" ref={ref}>
      <Textarea aria-label={label} rows={rows} value={value} onChange={(e) => onChange(e.target.value)} />
      <Select
        aria-label="Insérer une variable"
        value=""
        onChange={(e) => e.target.value && insert(e.target.value)}
        options={[none('Insérer une variable…'), ...refs.template_vars.map((v) => ({ value: v.key, label: v.label })), ...model.fields.fields.filter((f) => !f.archived).map((f) => ({ value: `cf.${f.key}`, label: f.label }))]}
      />
    </div>
  )
}

// ---------- Listes ordonnables ----------

/** Réordonne par glisser-déposer (poignée) ou avec les flèches du clavier. */
export function Sortable<T>({ items, onChange, rowKey, render, disabled, className = '' }: {
  items: T[]
  onChange: (l: T[]) => void
  rowKey: (t: T, i: number) => string
  render: (t: T, i: number) => ReactNode
  disabled?: boolean
  className?: string
}) {
  const [drag, setDrag] = useState<number | null>(null)
  const [over, setOver] = useState<number | null>(null)
  const end = () => {
    setDrag(null)
    setOver(null)
  }
  return (
    <ul className={`sortable ${className}`}>
      {items.map((t, i) => (
        <li
          key={rowKey(t, i)}
          className={`sort-row ${drag === i ? 'dragging' : ''} ${over === i && drag !== null && drag !== i ? (i > drag ? 'drop-after' : 'drop-before') : ''}`}
          onDragOver={(e) => {
            if (drag === null) return
            e.preventDefault()
            e.stopPropagation()
            setOver(i)
          }}
          onDrop={(e) => {
            if (drag === null) return
            e.preventDefault()
            e.stopPropagation()
            onChange(move(items, drag, i))
            end()
          }}
        >
          {!disabled && items.length > 1 && (
            <button
              type="button"
              className="grip"
              draggable
              aria-label={`Déplacer la ligne ${i + 1} (flèches haut et bas)`}
              title="Glisser pour déplacer, ou flèches haut et bas"
              onDragStart={(e) => {
                e.stopPropagation()
                e.dataTransfer.effectAllowed = 'move'
                e.dataTransfer.setData('text/plain', String(i))
                const row = e.currentTarget.closest('li')
                if (row) e.dataTransfer.setDragImage(row, 10, 10)
                setDrag(i)
              }}
              onDragEnd={end}
              onKeyDown={(e) => {
                const d = e.key === 'ArrowUp' ? -1 : e.key === 'ArrowDown' ? 1 : 0
                if (!d) return
                e.preventDefault()
                onChange(move(items, i, i + d))
              }}
            >
              ⠿
            </button>
          )}
          <div className="sort-body">{render(t, i)}</div>
        </li>
      ))}
    </ul>
  )
}

interface Base { key: string; label: string; archived?: boolean; replaced_by?: string }

export interface ListProps<T> {
  items: T[]
  onChange: (l: T[]) => void
  /** Nom d'un élément, avec article : « une file ». */
  what: string
  /** Libellé donné d'office à un nouvel élément. */
  newLabel: string
  create: (label: string, key: string) => T
  editor?: (t: T, set: (patch: Partial<T>) => void, isNew: boolean) => ReactNode
  badge?: (t: T) => ReactNode
  usage?: Record<string, Count>
  /** Clés déjà publiées : elles ne changent plus. */
  saved?: Set<string>
  /** Éléments sans archivage (règles, sections) : la suppression est immédiate. */
  plain?: boolean
  /** Raison pour laquelle l'élément ne peut pas être supprimé. */
  locked?: (t: T) => string
  selected?: string
  onSelect?: (key: string) => void
  /** Met à jour les renvois quand une clé neuve suit son libellé. */
  renamed?: (list: T[], from: string, to: string) => T[]
  disabled?: boolean
}

/** Liste à gauche, réglages de l'élément choisi à droite : même geste dans tous les écrans. */
export function ItemList<T extends Base>(p: ListProps<T>) {
  const [own, setOwn] = useState('')
  const [old, setOld] = useState(false)
  const name = useRef<HTMLInputElement>(null)
  const picked = p.selected ?? own
  const live = p.items.filter((x) => !x.archived)
  const archived = p.items.filter((x) => x.archived)
  const cur = p.items.find((x) => x.key === picked) ?? live[0] ?? archived[0]
  const pick = (k: string) => {
    setOwn(k)
    p.onSelect?.(k)
  }
  const isNew = !!cur && !p.saved?.has(cur.key)
  const set = (patch: Partial<T>) => p.onChange(p.items.map((x) => (x.key === cur.key ? { ...x, ...patch } : x)))
  const rename = (label: string) => {
    // Tant que l'élément n'est pas publié, sa clé suit son libellé.
    if (!isNew) return set({ label } as Partial<T>)
    const key = slug(label, p.items.filter((x) => x.key !== cur.key).map((x) => x.key))
    const next = p.items.map((x) => (x.key === cur.key ? { ...x, label, key } : x))
    p.onChange(key !== cur.key && p.renamed ? p.renamed(next, cur.key, key) : next)
    pick(key)
  }
  const add = () => {
    const key = slug(p.newLabel, p.items.map((x) => x.key))
    p.onChange([...p.items, p.create(p.newLabel, key)])
    pick(key)
    window.setTimeout(() => {
      name.current?.focus()
      name.current?.select()
    }, 30)
  }
  const n = cur ? p.usage?.[cur.key] : undefined
  const why = cur ? (p.locked?.(cur) ?? '') : ''
  const row = (t: T) => (
    <button type="button" className={`item-row ${cur?.key === t.key ? 'active' : ''}`} aria-current={cur?.key === t.key} onClick={() => pick(t.key)}>
      <span className="item-label">{t.label || '(sans nom)'}</span>
      {p.badge?.(t)}
    </button>
  )
  return (
    <div className="items">
      <div className="items-side">
        <Sortable items={live} disabled={p.disabled} rowKey={(t) => t.key} onChange={(l) => p.onChange([...l, ...archived])} render={row} />
        {!live.length && <p className="muted small items-empty">Rien pour l’instant.</p>}
        {!p.disabled && (
          <Button icon="plus" onClick={add}>
            Ajouter {p.what}
          </Button>
        )}
        {archived.length > 0 && (
          <div>
            <button type="button" className="link-btn small" aria-expanded={old} onClick={() => setOld(!old)}>
              {old ? 'Masquer' : 'Voir'} les éléments archivés ({archived.length})
            </button>
            {old && (
              <ul className="sortable">
                {archived.map((t) => (
                  <li key={t.key} className="sort-row">
                    <div className="sort-body">{row(t)}</div>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>
      <fieldset className="items-main" disabled={p.disabled} key={cur ? p.items.indexOf(cur) : -1}>
        {!cur && <p className="muted">Ajoutez {p.what} pour commencer.</p>}
        {cur && (
          <div className="stack">
            <div className="form-grid">
              <Field label="Libellé">
                <input ref={name} className="input" value={cur.label} maxLength={120} onChange={(e) => rename(e.target.value)} />
              </Field>
              <Group label="Clé technique" hint={isNew ? 'Suit le libellé, puis ne change plus une fois publiée' : 'Utilisée par l’API, les règles et les exports'}>
                <code className="key-code">{cur.key}</code>
              </Group>
            </div>
            {cur.archived && (
              <Field label="Remplacé par" hint="Proposé à la place sur les tickets ouverts">
                <Select value={cur.replaced_by ?? ''} onChange={(e) => set({ replaced_by: e.target.value || undefined } as Partial<T>)} options={[none('Personne : la valeur reste en place'), ...live.map((x) => ({ value: x.key, label: x.label }))]} />
              </Field>
            )}
            {p.editor?.(cur, set, isNew)}
            {!p.disabled && (
              <div className="row items-foot">
                {cur.archived ? (
                  <Button onClick={() => set({ archived: undefined, replaced_by: undefined } as Partial<T>)}>Remettre en service</Button>
                ) : why ? (
                  <span className="muted small">{why}</span>
                ) : n?.total ? (
                  <>
                    <Button onClick={() => set({ archived: true } as Partial<T>)}>Archiver</Button>
                    <span className="muted small">
                      Porté par {n.total} ticket{n.total > 1 ? 's' : ''}, dont {n.open} ouvert{n.open > 1 ? 's' : ''} : il ne peut qu’être archivé.
                    </span>
                  </>
                ) : (
                  <>
                    <Button
                      variant="ghost"
                      icon="trash"
                      onClick={() => {
                        p.onChange(p.items.filter((x) => x.key !== cur.key))
                        pick('')
                      }}
                    >
                      Supprimer
                    </Button>
                    {!p.plain && (
                      <Button variant="ghost" onClick={() => set({ archived: true } as Partial<T>)}>
                        Archiver
                      </Button>
                    )}
                  </>
                )}
              </div>
            )}
          </div>
        )}
      </fieldset>
    </div>
  )
}
