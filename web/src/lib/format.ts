// Formats d'affichage (français).

const dtf = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'short', timeStyle: 'short' })
const df = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'medium' })
const rtf = new Intl.RelativeTimeFormat('fr', { numeric: 'auto' })

export function dateTime(v?: string | number | null) {
  if (!v) return '—'
  const d = typeof v === 'number' ? new Date(v * 1000) : new Date(v)
  return isNaN(d.getTime()) ? '—' : dtf.format(d)
}

export function date(v?: string | number | null) {
  if (!v) return '—'
  const d = typeof v === 'number' ? new Date(v * 1000) : new Date(v)
  return isNaN(d.getTime()) ? '—' : df.format(d)
}

export function ago(v?: string | null) {
  if (!v) return 'jamais'
  const s = (new Date(v).getTime() - Date.now()) / 1000
  const abs = Math.abs(s)
  if (abs < 60) return 'à l’instant'
  if (abs < 3600) return rtf.format(Math.round(s / 60), 'minute')
  if (abs < 86400) return rtf.format(Math.round(s / 3600), 'hour')
  return rtf.format(Math.round(s / 86400), 'day')
}

export function bytes(n?: number | null) {
  if (n == null) return '—'
  const u = ['o', 'Ko', 'Mo', 'Go', 'To']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toLocaleString('fr-FR', { maximumFractionDigits: v < 10 && i > 0 ? 1 : 0 })} ${u[i]}`
}

export function pct(n?: number | null) {
  if (n == null) return '—'
  return `${Math.round(n)} %`
}

export function duration(sec?: number | null) {
  if (!sec) return '—'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  if (d) return `${d} j ${h} h`
  if (h) return `${h} h ${m} min`
  return `${m} min`
}

export const osLabel: Record<string, string> = { windows: 'Windows', linux: 'Linux', darwin: 'macOS' }

export function plural(n: number, one: string, many: string) {
  return `${n.toLocaleString('fr-FR')} ${n > 1 ? many : one}`
}
