// Formulaires dynamiques du ticketing (1.6) : champs visibles, contrôles, valeurs.
import { match, type Cond, type Facts } from './cond.ts'

export interface CustomField {
  key: string
  label: string
  type: string
  help?: string
  options?: string[]
  required?: boolean
  default?: any
  types?: string[]
  categories?: string[]
  portal?: string
  ci_class?: string
  show_if?: Cond
  archived?: boolean
}

export interface FieldSection {
  key: string
  label: string
  types?: string[]
  columns?: number
  fields: string[]
  show_if?: Cond
}

export interface FormField {
  key: string
  label: string
  type: string
  required?: boolean
  options?: string[]
  help?: string
  placeholder?: string
  default?: any
  show_if?: Cond
  min?: number
  max?: number
  max_length?: number
  pattern?: string
  pattern_help?: string
}

export const blank = (v: any) => v === undefined || v === null || v === '' || (Array.isArray(v) && !v.length)

/** Champs applicables à un ticket, groupés par section ; les champs hors section viennent à la fin. */
export function layoutFields(cfg: { fields: CustomField[]; sections: FieldSection[]; categories: { key: string; parent?: string }[] }, type: string, path: string[], facts: Facts) {
  const ok = (f: CustomField) =>
    !f.archived && (!f.types?.length || f.types.includes(type)) && (!f.categories?.length || f.categories.some((c) => path.includes(c))) && match(f.show_if, facts)
  const placed = new Set<string>()
  const out: { key: string; label: string; columns: number; fields: CustomField[] }[] = []
  for (const s of cfg.sections) {
    if (s.types?.length && !s.types.includes(type)) continue
    // Un champ de section masquée est masqué aussi, sans retomber dans le groupe général.
    const list = s.fields.filter((k) => !placed.has(k)).map((k) => cfg.fields.find((f) => f.key === k)).filter((f): f is CustomField => !!f)
    list.forEach((f) => placed.add(f.key))
    if (!match(s.show_if, facts)) continue
    const shown = list.filter(ok)
    if (shown.length) out.push({ key: s.key, label: s.label, columns: s.columns || 2, fields: shown })
  }
  const rest = cfg.fields.filter((f) => !placed.has(f.key) && ok(f))
  if (rest.length) out.push({ key: '_', label: '', columns: 2, fields: rest })
  return out
}

/** Affichage d'une valeur enregistrée. */
export function showValue(v: any): string {
  if (blank(v)) return '—'
  if (typeof v === 'boolean') return v ? 'Oui' : 'Non'
  if (Array.isArray(v)) return v.map(String).join(', ')
  if (/^\d{4}-\d{2}-\d{2}$/.test(String(v))) return new Date(`${v}T00:00:00`).toLocaleDateString('fr-FR')
  return String(v)
}

/** Champs visibles d'un formulaire : une condition porte sur les champs qui précèdent, eux-mêmes visibles. */
export function visibleForm(form: FormField[], data: Record<string, any>): FormField[] {
  const facts: Facts = {}
  return form.filter((f) => {
    if (!match(f.show_if, facts)) return false
    facts[f.key] = data[f.key] !== undefined ? data[f.key] : f.default
    return true
  })
}

/** Valeurs à envoyer : champs visibles seulement, valeurs par défaut comprises. */
export function formPayload(form: FormField[], data: Record<string, any>) {
  const out: Record<string, any> = {}
  for (const f of visibleForm(form, data)) {
    if (f.type === 'section') continue
    let v = data[f.key] !== undefined ? data[f.key] : f.default
    if (f.type === 'bool' && f.required) v = v === true // une case obligatoire non cochée répond « non »
    if (!blank(v)) out[f.key] = v
  }
  return out
}

/** Premier problème de saisie, ou '' si tout est bon. Le serveur refait ces contrôles. */
export function formError(form: FormField[], data: Record<string, any>): string {
  for (const f of visibleForm(form, data)) {
    if (f.type === 'section') continue
    const v = data[f.key] !== undefined ? data[f.key] : f.default
    if (blank(v)) {
      if (f.required && f.type !== 'bool') return `« ${f.label} » est obligatoire`
      continue
    }
    if (f.type === 'number' && ((f.min != null && v < f.min) || (f.max != null && v > f.max)))
      return `« ${f.label} » doit être compris entre ${f.min ?? '−∞'} et ${f.max ?? '+∞'}`
    if (f.pattern && typeof v === 'string') {
      try {
        if (!new RegExp(`^(?:${f.pattern})$`).test(v)) return `« ${f.label} » : ${f.pattern_help || 'format incorrect'}`
      } catch {
        // Motif propre au serveur (syntaxe Go) : c'est lui qui tranche.
      }
    }
  }
  return ''
}

