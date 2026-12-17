// Markdown réduit (1.5) pour la base de connaissances : titres, paragraphes,
// listes, citations, blocs de code, gras, italique, code, liens. Analyse pure
// (sans DOM ni React) : le rendu se fait dans components/Markdown.tsx, qui ne
// produit que des éléments React. Aucun HTML brut n'est interprété et seuls
// les liens http(s), mailto et relatifs à la console sont gardés.

export type Inline =
  | { t: 'text'; v: string }
  | { t: 'b' | 'i'; c: Inline[] }
  | { t: 'code'; v: string }
  | { t: 'a'; href: string; c: Inline[] }

export type Block =
  | { t: 'h'; level: number; c: Inline[] }
  | { t: 'p'; c: Inline[] }
  | { t: 'ul' | 'ol'; items: Inline[][] }
  | { t: 'quote'; c: Inline[] }
  | { t: 'code'; v: string }
  | { t: 'hr' }

/** Lien accepté : http(s), mailto, ou chemin de la console (/…). */
export function safeHref(href: string): string | null {
  const h = href.trim()
  if (/^https?:\/\//i.test(h) || /^mailto:/i.test(h)) return h
  if (h.startsWith('/') && !h.startsWith('//')) return h
  return null
}

export function parseInline(s: string): Inline[] {
  const out: Inline[] = []
  let buf = ''
  const flush = () => {
    if (buf) out.push({ t: 'text', v: buf })
    buf = ''
  }
  let i = 0
  while (i < s.length) {
    const ch = s[i]
    if (ch === '\\' && i + 1 < s.length) {
      buf += s[i + 1]
      i += 2
      continue
    }
    if (ch === '`') {
      const end = s.indexOf('`', i + 1)
      if (end > i) {
        flush()
        out.push({ t: 'code', v: s.slice(i + 1, end) })
        i = end + 1
        continue
      }
    }
    if (ch === '*' && s[i + 1] === '*') {
      const end = s.indexOf('**', i + 2)
      if (end > i + 2) {
        flush()
        out.push({ t: 'b', c: parseInline(s.slice(i + 2, end)) })
        i = end + 2
        continue
      }
    }
    if (ch === '*' || ch === '_') {
      const end = s.indexOf(ch, i + 1)
      // « _ » au milieu d'un mot (nom_de_fichier) n'est pas de l'italique.
      const wordBefore = ch === '_' && i > 0 && /\w/.test(s[i - 1])
      if (end > i + 1 && !wordBefore && s[i + 1] !== ' ') {
        flush()
        out.push({ t: 'i', c: parseInline(s.slice(i + 1, end)) })
        i = end + 1
        continue
      }
    }
    if (ch === '[') {
      const close = s.indexOf('](', i)
      const end = close > 0 ? s.indexOf(')', close + 2) : -1
      if (close > i && end > close) {
        const href = safeHref(s.slice(close + 2, end))
        const label = parseInline(s.slice(i + 1, close))
        flush()
        out.push(href ? { t: 'a', href, c: label } : { t: 'text', v: s.slice(i + 1, close) })
        i = end + 1
        continue
      }
    }
    if ((s.startsWith('http://', i) || s.startsWith('https://', i)) && (i === 0 || /\s/.test(s[i - 1]))) {
      const m = /^https?:\/\/[^\s<>()]+[^\s<>().,;:!?]/.exec(s.slice(i))
      if (m) {
        flush()
        out.push({ t: 'a', href: m[0], c: [{ t: 'text', v: m[0] }] })
        i += m[0].length
        continue
      }
    }
    buf += ch
    i++
  }
  flush()
  return out
}

export function parseMarkdown(src: string): Block[] {
  const lines = src.replace(/\r\n?/g, '\n').split('\n')
  const out: Block[] = []
  let para: string[] = []
  const endPara = () => {
    if (para.length) out.push({ t: 'p', c: parseInline(para.join(' ')) })
    para = []
  }
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    const trimmed = line.trim()
    if (trimmed.startsWith('```')) {
      endPara()
      const code: string[] = []
      i++
      while (i < lines.length && !lines[i].trim().startsWith('```')) code.push(lines[i++])
      out.push({ t: 'code', v: code.join('\n') })
      continue
    }
    if (!trimmed) {
      endPara()
      continue
    }
    const h = /^(#{1,4})\s+(.*)$/.exec(trimmed)
    if (h) {
      endPara()
      out.push({ t: 'h', level: h[1].length, c: parseInline(h[2]) })
      continue
    }
    if (/^(-{3,}|\*{3,})$/.test(trimmed)) {
      endPara()
      out.push({ t: 'hr' })
      continue
    }
    const ul = /^[-*+]\s+(.*)$/.exec(trimmed)
    const ol = /^\d+[.)]\s+(.*)$/.exec(trimmed)
    if (ul || ol) {
      endPara()
      const kind = ul ? 'ul' : 'ol'
      const re = ul ? /^[-*+]\s+(.*)$/ : /^\d+[.)]\s+(.*)$/
      const items: Inline[][] = []
      while (i < lines.length) {
        const m = re.exec(lines[i].trim())
        if (!m) break
        items.push(parseInline(m[1]))
        i++
      }
      i--
      out.push({ t: kind, items })
      continue
    }
    if (trimmed.startsWith('>')) {
      endPara()
      const q: string[] = []
      while (i < lines.length && lines[i].trim().startsWith('>')) q.push(lines[i++].trim().replace(/^>\s?/, ''))
      i--
      out.push({ t: 'quote', c: parseInline(q.join(' ')) })
      continue
    }
    para.push(trimmed)
  }
  endPara()
  return out
}
