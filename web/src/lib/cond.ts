// Conditions de la configuration du ticketing (1.6) : même sens que
// server/internal/features/ticketconfig/cond.go. Sert à masquer un champ de
// formulaire sans aller-retour ; le serveur reste seul juge à l'enregistrement.

export interface Cond {
  all?: Cond[]
  any?: Cond[]
  not?: Cond
  field?: string
  op?: string
  value?: any
}

export type Facts = Record<string, any>

export const emptyCond = (c?: Cond | null): boolean => !c || (!c.all?.length && !c.any?.length && !c.not && !c.field)

const str = (v: any): string => (v === null || v === undefined ? '' : String(v))
const list = (v: any): string[] => (Array.isArray(v) ? v.map(str) : str(v) === '' ? [] : [str(v)])

export function isSet(v: any): boolean {
  if (v === null || v === undefined) return false
  if (typeof v === 'string') return v.trim() !== ''
  if (Array.isArray(v)) return v.length > 0
  if (typeof v === 'number') return v !== 0
  return !!v
}

const num = (v: any): number | null => {
  const s = str(v).trim()
  return s !== '' && Number.isFinite(Number(s)) ? Number(s) : null
}

function compare(have: any, want: any, op: string): boolean {
  const a = num(have)
  const b = num(want)
  let cmp: number
  if (a !== null && b !== null) cmp = Math.sign(a - b)
  else {
    const x = str(have)
    const y = str(want)
    if (!x || !y) return false
    cmp = x < y ? -1 : x > y ? 1 : 0
  }
  return op === 'gt' ? cmp > 0 : op === 'gte' ? cmp >= 0 : op === 'lt' ? cmp < 0 : cmp <= 0
}

function overlap(have: any, want: any): boolean {
  const h = list(have)
  // Une valeur vide reste une valeur : « est égal à rien ».
  const w = Array.isArray(want) ? want.map(str) : str(want) === '' ? [] : [str(want)]
  if (!h.length) return !w.length || w.includes('false') || w.includes('')
  const fold = (x: string) => x.trim().toLowerCase()
  return h.some((a) => w.some((b) => fold(a) === fold(b)))
}

const contains = (have: any, want: any): boolean =>
  list(have).some((a) => list(want).some((b) => b.trim() !== '' && a.toLowerCase().includes(b.trim().toLowerCase())))

/** Évalue une condition ; vide = toujours vraie. */
export function match(c: Cond | null | undefined, f: Facts): boolean {
  if (!c || emptyCond(c)) return true
  if (c.all?.some((x) => !match(x, f))) return false
  if (c.any?.length && !c.any.some((x) => match(x, f))) return false
  if (c.not && !emptyCond(c.not) && match(c.not, f)) return false
  if (!c.field) return true
  const have = f[c.field]
  switch (c.op) {
    case 'set':
      return isSet(have)
    case 'unset':
      return !isSet(have)
    case 'eq':
    case 'in':
      return overlap(have, c.value)
    case 'ne':
    case 'nin':
      return !overlap(have, c.value)
    case 'contains':
      return contains(have, c.value)
    case 'not_contains':
      return !contains(have, c.value)
    case 'gt':
    case 'gte':
    case 'lt':
    case 'lte':
      return compare(have, c.value, c.op)
  }
  return false
}

export const opLabels: Record<string, string> = {
  eq: 'est',
  ne: 'n’est pas',
  in: 'est parmi',
  nin: 'n’est pas parmi',
  contains: 'contient',
  not_contains: 'ne contient pas',
  set: 'est renseigné',
  unset: 'est vide',
  gt: 'est supérieur à',
  gte: 'est au moins',
  lt: 'est inférieur à',
  lte: 'est au plus',
}

export const noValue = (op?: string) => op === 'set' || op === 'unset'

/** Condition en toutes lettres. label traduit un champ, value une valeur de ce champ. */
export function describe(c: Cond | null | undefined, label: (field: string) => string, value: (field: string, v: string) => string = (_f, v) => v): string {
  if (!c || emptyCond(c)) return 'toujours'
  const parts: string[] = []
  const group = (l: Cond[], sep: string) => {
    const s = l.map((x) => describe(x, label, value))
    return l.length > 1 ? `(${s.join(sep)})` : s[0]
  }
  if (c.field) {
    const vals = list(c.value).map((v) => `« ${value(c.field!, v)} »`).join(' ou ')
    parts.push(`${label(c.field)} ${opLabels[c.op ?? ''] ?? c.op}${noValue(c.op) ? '' : ` ${vals || '(vide)'}`}`)
  }
  if (c.all?.length) parts.push(group(c.all, ' et '))
  if (c.any?.length) parts.push(group(c.any, ' ou '))
  if (c.not && !emptyCond(c.not)) parts.push(`sauf si ${describe(c.not, label, value)}`)
  return parts.join(' et ')
}
