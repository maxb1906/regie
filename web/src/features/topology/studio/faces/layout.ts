// Mise en page des façades du studio (1.7) : logique pure, sans React, testée avec
// node --test (layout.test.ts). Toutes les cotes sont en millimètres, dans le
// repère de la scène. La position des ports vient de geometry.ts, jamais d'ici.
import { RACK_W, portRects, portZone, type Rect } from '../geometry.ts'
import type { FaceForm, Layer, PortMedia, Side, StudioDevice, StudioPort } from '../types.ts'

/** Largeur d'une oreille de rack. S'arrête avant la zone des ports (96 % de la largeur). */
export const EAR_W = 16

const clamp = (v: number, min: number, max: number) => Math.min(max, Math.max(min, v))

// ---------- Textes ----------

const NARROW = /[iljtfrI.,:;'|!()[\] ]/
const WIDE = /[mwMW@%&]/

/** Largeur approchée d'un texte en Inter semi-gras : assez juste pour tronquer sans mesurer. */
export function textWidth(text: string, size: number): number {
  let em = 0
  for (const c of text) {
    if (NARROW.test(c)) em += 0.34
    else if (WIDE.test(c)) em += 0.9
    else em += c !== c.toLowerCase() ? 0.7 : 0.6
  }
  return em * size
}

/** Texte tronqué avec « … » pour tenir dans la largeur ; vide si rien de lisible ne tient. */
export function fitText(text: string, width: number, size: number): string {
  const clean = text.trim()
  if (textWidth(clean, size) <= width) return clean
  const chars = [...clean]
  while (chars.length > 0 && textWidth(chars.join('').trimEnd() + '…', size) > width) chars.pop()
  return chars.length >= 2 ? chars.join('').trimEnd() + '…' : ''
}

/** Réduit d'abord la taille (jusqu'à min), puis tronque. */
export function fitName(text: string, width: number, max: number, min: number): { text: string; size: number } {
  const size = clamp((max * width) / Math.max(1, textWidth(text.trim(), max)), min, max)
  return { text: fitText(text, width + 0.01, size), size }
}

// ---------- Ports ----------

export type PortState = 'up' | 'down' | 'unknown'
export const portState = (p: StudioPort): PortState => (p.up === null ? 'unknown' : p.up ? 'up' : 'down')

export const isPower = (m: PortMedia) => m === 'power_in' || m === 'power_out'

/** Vrai si le calque affiché estompe ce port. */
export const isDimmed = (m: PortMedia, layer: Layer) => layer !== 'both' && isPower(m) !== (layer === 'power')

/** Repère court écrit dans le port : « Gi1/0/24 » → 24, « SFP 1 » → 1, « wan » → wan, sinon rien. */
export function portNumber(p: StudioPort): string {
  const label = p.label.trim() || p.key
  const last = label.match(/(\d+)\s*$/)
  if (last) return last[1].length <= 3 ? last[1] : ''
  return label.length <= 3 ? label : ''
}

export function speedLabel(mbps: number): string {
  if (mbps <= 0) return ''
  return mbps >= 1000 ? `${(mbps / 1000).toLocaleString('fr-FR')} Gbit/s` : `${mbps} Mbit/s`
}

/** Infobulle et nom accessible d'un port : nom, état, débit, VLAN. */
export function portTitle(p: StudioPort): string {
  const label = p.label.trim() || p.key
  const parts = [/^\d/.test(label) ? `Port ${label}` : label]
  const state = portState(p)
  if (isPower(p.media)) {
    parts.push(p.media === 'power_in' ? 'entrée d’alimentation' : 'sortie d’alimentation')
    if (state !== 'unknown') parts.push(state === 'up' ? 'sous tension' : 'hors tension')
    return parts.join(' · ')
  }
  parts.push(state === 'up' ? 'actif' : state === 'down' ? 'inactif' : 'état inconnu')
  const speed = speedLabel(p.speed_mbps)
  parts.push(speed || 'débit inconnu')
  parts.push(p.vlan === null ? 'VLAN inconnu' : `VLAN ${p.vlan}`)
  if (p.uplink) parts.push('liaison montante')
  return parts.join(' · ')
}

// ---------- Appareil ----------

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n > 1 ? many : one}`

export const FORM_LABEL: Readonly<Record<FaceForm, string>> = {
  switch: 'Commutateur', router: 'Routeur', firewall: 'Pare-feu', ap: 'Borne Wi-Fi', server: 'Serveur',
  tower: 'Tour', mini: 'Mini PC', nas: 'NAS', ups: 'Onduleur', pdu: 'Multiprise', patch: 'Panneau de brassage',
  printer: 'Imprimante', generic: 'Appareil',
}

/** Infobulle et nom accessible d'un appareil. */
export function deviceTitle(d: StudioDevice, lost: boolean): string {
  const parts = [d.label, FORM_LABEL[d.face.form] ?? d.class_label]
  if (d.ip) parts.push(d.ip)
  if (lost) parts.push('perdu dans la simulation')
  if (d.online !== null) parts.push(d.online ? 'en ligne' : 'hors ligne')
  if (d.alerts > 0) parts.push(plural(d.alerts, 'alerte'))
  if (d.incidents > 0) parts.push(plural(d.incidents, 'incident'))
  return parts.join(' · ')
}

/** Nombre d'une pastille, plafonné : « 99+ », ou « 9+ » faute de place. */
export const countLabel = (n: number, max = 99) => (n > max ? `${max}+` : String(n))

export interface StatusRow {
  /** Marque « Perdu » ou « Hors ligne » : largeur nulle si elle n'a pas la place. */
  mark: { text: string; w: number }
  /** glyph : faux quand la place manque pour le symbole. */
  badges: { kind: 'alert' | 'incident'; text: string; x: number; w: number; glyph: boolean }[]
  ip: { text: string; x: number }
}

/**
 * Seconde ligne du nom, dans une largeur donnée (x à partir de 0). Les pastilles
 * passent avant tout ; puis la marque, qui perd son texte avant de disparaître (le
 * voyant éteint et le contour la disent aussi) ; l'adresse IP, entière ou absente, prend ce qui reste.
 */
export function statusRow(d: Pick<StudioDevice, 'alerts' | 'incidents' | 'ip'>, mark: string, width: number, size: number): StatusRow {
  const gap = 3
  const badges = (max: number, glyph: boolean) => {
    let x = 0
    const list: StatusRow['badges'] = []
    for (const [kind, n] of [['alert', d.alerts], ['incident', d.incidents]] as const) {
      if (n <= 0) continue
      const text = countLabel(n, max)
      const w = textWidth(text, size) + (glyph ? size + 8 : 5)
      list.push({ kind, text, x, w, glyph })
      x += w + gap
    }
    return { list, end: x }
  }
  let b = badges(99, true)
  if (b.end - gap > width) b = badges(9, true)
  if (b.end - gap > width) b = badges(9, false)
  const icon = size + 6
  const full = icon + textWidth(mark, size) + 4
  const room = width - (b.end > 0 ? b.end : 0)
  const w = !mark ? 0 : full <= room ? full : icon <= room ? icon : 0
  const shift = w > 0 ? w + gap : 0
  for (const item of b.list) item.x += shift
  const x = shift + b.end > 0 ? shift + b.end + 1 : 0
  return { mark: { text: w === full ? mark : '', w }, badges: b.list, ip: { text: textWidth(d.ip, size) <= width - x ? d.ip : '', x } }
}

// ---------- Découpage de la façade ----------

export interface FaceLayout {
  box: Rect
  /** En baie : deux oreilles, le châssis est entre elles. */
  rack: boolean
  /** Boîte plate (nom à gauche, ports à droite) ou haute (nom en haut, ports en bas). */
  flat: boolean
  body: Rect
  label: Rect
  /** Place laissée au décor (disques, grilles, écran) ; null si elle est trop petite. */
  decor: Rect | null
  /** Cadre de l'ensemble des ports de cette face ; null s'il n'y en a pas. */
  ports: Rect | null
}

export function boundsOf(rects: Iterable<Rect>): Rect | null {
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity
  for (const r of rects) {
    x0 = Math.min(x0, r.x)
    y0 = Math.min(y0, r.y)
    x1 = Math.max(x1, r.x + r.w)
    y1 = Math.max(y1, r.y + r.h)
  }
  return x1 < x0 ? null : { x: x0, y: y0, w: x1 - x0, h: y1 - y0 }
}

const solid = (r: Rect): Rect | null => (r.w >= 10 && r.h >= 8 ? r : null)

/** Découpe la boîte en nom, décor et ports, sans qu'aucun ne chevauche l'autre. */
export function faceLayout(d: StudioDevice, box: Rect, side: Side, rects = portRects(d, box, side)): FaceLayout {
  const rack = d.placement?.zone === 'rack' && box.w >= RACK_W - 1
  const ear = rack ? EAR_W : 0
  const body = { x: box.x + ear, y: box.y, w: box.w - 2 * ear, h: box.h }
  const ports = boundsOf(rects.values())
  // portZone est collée à gauche de la boîte quand les ports occupent toute la largeur.
  const zone = portZone(box)
  const flat = zone.x - box.x > 0.2 * box.w
  const pad = clamp(Math.min(box.w, box.h) * 0.12, 4, 10)
  const form = d.face.form
  if (flat) {
    // La borne posée sur le plan a des bouts ronds : le nom s'en écarte.
    const x = body.x + pad + (form === 'ap' && !rack ? 7 : 0)
    const right = ports ? ports.x - 6 : body.x + body.w - pad
    // Petits appareils : le nom prend plus de place, quitte à réduire le décor.
    const share = box.w <= 300 ? 0.64 : 0.42
    let labelRight = ports || box.w <= 300 ? Math.min(right, Math.max(zone.x - 4, box.x + share * box.w)) : zone.x - 4
    // Le mur de briques distingue le pare-feu du commutateur : il garde toujours sa place.
    if (form === 'firewall') labelRight = Math.max(x + 60, Math.min(labelRight, right - 40))
    const label = { x, y: box.y + 3, w: labelRight - x, h: box.h - 6 }
    const decor = solid({ x: labelRight + 4, y: box.y + pad, w: right - labelRight - 4, h: box.h - 2 * pad })
    return { box, rack, flat, body, label, decor, ports }
  }
  const x = body.x + pad
  const w = body.w - 2 * pad
  const label = { x, y: box.y + pad * 0.8, w, h: clamp(box.h * 0.15, 30, 44) }
  const top = label.y + label.h + 5
  const bottom = ports ? ports.y - 6 : box.y + box.h - pad
  return { box, rack, flat, body, label, decor: solid({ x, y: top, w, h: bottom - top }), ports }
}

/**
 * n cases égales dans une zone, au plus près du rapport largeur / hauteur voulu :
 * baies de disques. Ordre de lecture, gap mm entre deux cases.
 */
export function cells(area: Rect, n: number, ratio: number, gap = 2): Rect[] {
  if (n <= 0) return []
  let best = { cols: 1, rows: n, score: -1 }
  for (let cols = 1; cols <= n; cols++) {
    const rows = Math.ceil(n / cols)
    const w = (area.w - (cols - 1) * gap) / cols
    const h = (area.h - (rows - 1) * gap) / rows
    if (w <= 0 || h <= 0) continue
    // Aire de la plus grande case au bon rapport qui tient, réduite par les cases vides.
    const score = (Math.min(w, h * ratio) ** 2 / ratio) * (n / (cols * rows))
    if (score > best.score + 1e-9) best = { cols, rows, score }
  }
  const w = Math.max(0.5, (area.w - (best.cols - 1) * gap) / best.cols)
  const h = Math.max(0.5, (area.h - (best.rows - 1) * gap) / best.rows)
  return Array.from({ length: n }, (_, i) => ({
    x: area.x + (i % best.cols) * (w + gap),
    y: area.y + Math.floor(i / best.cols) * (h + gap),
    w, h,
  }))
}

/** Hachures à 45° (tracé SVG) coupées aux bords du rectangle, sans clipPath. */
export function hatch(r: Rect, step: number): string {
  let d = ''
  for (let c = step; c < r.w + r.h; c += step) {
    // Droite x + y = c, dans le repère du rectangle.
    const x0 = Math.max(0, c - r.h), x1 = Math.min(r.w, c)
    d += `M${n2(r.x + x0)} ${n2(r.y + c - x0)}L${n2(r.x + x1)} ${n2(r.y + c - x1)}`
  }
  return d
}

/** Deux décimales : tracés plus courts. */
export const n2 = (v: number) => Math.round(v * 100) / 100
