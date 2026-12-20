// Géométrie du studio de topologie (1.7) : logique pure, sans React, testée avec
// node --test (geometry.test.ts).
//
// Unité : le millimètre. Origine en haut à gauche de la scène, y vers le bas.
//
// Disposition : les baies de gauche à droite, dans l'ordre de la scène, puis le
// plan de travail. Baies et plan reposent sur le même sol. Les baies sont
// séparées par RACK_GAP, qui sert aussi de marge tout autour de la scène : c'est
// la place des montants, des titres et des câbles.
//
// Largeur d'un appareil (StudioDevice n'en a pas) :
// - en baie, RACK_W (19 pouces) pour tous, hauteur = nombre de U × U_MM ;
// - sur le plan de travail, la taille de BENCH_SIZE selon la forme de façade.
//
// Deux faces : la vue arrière n'est PAS mise en miroir. La boîte d'un appareil
// est la même à l'avant et à l'arrière, et les deux faces partagent la même zone
// de ports. Changer de face ne déplace donc ni les appareils ni les câbles.
import type { FaceForm, Placement, Side, StudioDevice, StudioPort, StudioRack, StudioScene } from './types.ts'

export const U_MM = 44.45, RACK_W = 482.6, RACK_GAP = 260, BENCH_H = 740

/** Épaisseur du cadre d'une baie, dessiné AUTOUR de son rectangle (montants, socle, toit). */
export const RACK_FRAME = 30
/** Largeur minimale du plan de travail. */
export const BENCH_MIN_W = 1600
/** Place libre gardée à droite du dernier appareil : le plan s'élargit au besoin. */
export const BENCH_PAD = 200
/** Pas d'aimantation sur le plan de travail. */
export const BENCH_STEP = 10

/** Taille d'un appareil posé sur le plan de travail, selon sa forme (mm). */
export const BENCH_SIZE: Readonly<Record<FaceForm, { w: number; h: number }>> = {
  switch: { w: 330, h: 44 },
  router: { w: 240, h: 60 },
  firewall: { w: 300, h: 44 },
  ap: { w: 200, h: 40 },
  server: { w: 440, h: 88 },
  tower: { w: 190, h: 420 },
  mini: { w: 130, h: 50 },
  nas: { w: 170, h: 220 },
  ups: { w: 160, h: 260 },
  pdu: { w: 420, h: 50 },
  patch: { w: RACK_W, h: 44 },
  printer: { w: 420, h: 320 },
  generic: { w: 260, h: 80 },
}

/** Hauteur proposée (en U) à un appareil qui n'est pas encore en baie. */
export const RACK_UNITS: Readonly<Record<FaceForm, number>> = {
  switch: 1, router: 1, firewall: 1, ap: 1, server: 2, tower: 4, mini: 1,
  nas: 2, ups: 2, pdu: 1, patch: 1, printer: 8, generic: 1,
}

export interface Rect { x: number; y: number; w: number; h: number }
export interface SceneGeometry {
  width: number; height: number
  /** Espace utile des U, sans le cadre : le U 1 touche le bas du rectangle. */
  racks: Record<string, Rect>
  /** Bord haut = surface où posent les appareils ; bord bas = sol. Les câbles passent dessous. */
  bench: Rect
  /** Appareils placés seulement. Même boîte à l'avant et à l'arrière. */
  devices: Record<string, Rect>
}

const unitsOf = (r: StudioRack) => Math.max(1, r.units)
const benchSize = (d: StudioDevice) => BENCH_SIZE[d.face.form] ?? BENCH_SIZE.generic

/** Hauteur en U : celle de la baie actuelle, sinon celle de la forme. */
export function rackUnits(d: StudioDevice): number {
  return d.placement?.zone === 'rack' ? d.placement.height : RACK_UNITS[d.face.form] ?? 1
}

/**
 * Boîte qu'aurait l'appareil à cette place ; null si la baie n'existe pas.
 * Ne vérifie pas que la place est libre (voir fits) : sert aussi au fantôme d'un
 * glisser.
 */
export function placementRect(d: StudioDevice, p: Placement, g: Pick<SceneGeometry, 'racks' | 'bench'>): Rect | null {
  if (p.zone === 'bench') {
    const { w, h } = benchSize(d)
    return { x: g.bench.x + p.x, y: g.bench.y - h, w, h }
  }
  const rack = g.racks[p.rack_id]
  if (!rack) return null
  return { x: rack.x, y: rack.y + rack.h - (p.u - 1 + p.height) * U_MM, w: RACK_W, h: p.height * U_MM }
}

export function sceneGeometry(s: StudioScene): SceneGeometry {
  // Hauteur au-dessus du sol du plus haut élément. Un appareil plus haut que sa
  // baie (baie raccourcie dans la CMDB) reste ainsi dans la scène.
  let top = BENCH_H
  let benchW = BENCH_MIN_W
  for (const r of s.racks) top = Math.max(top, unitsOf(r) * U_MM + 2 * RACK_FRAME)
  for (const d of s.devices) {
    const p = d.placement
    if (p?.zone === 'rack') top = Math.max(top, (p.u - 1 + p.height) * U_MM + 2 * RACK_FRAME)
    if (p?.zone === 'bench') {
      const { w, h } = benchSize(d)
      top = Math.max(top, BENCH_H + h)
      benchW = Math.max(benchW, p.x + w + BENCH_PAD)
    }
  }
  const floor = RACK_GAP + top

  const racks: Record<string, Rect> = {}
  let x = RACK_GAP
  for (const r of s.racks) {
    const h = unitsOf(r) * U_MM
    racks[r.id] = { x, y: floor - RACK_FRAME - h, w: RACK_W, h }
    x += RACK_W + RACK_GAP
  }
  const bench: Rect = { x, y: floor - BENCH_H, w: benchW, h: BENCH_H }

  const devices: Record<string, Rect> = {}
  for (const d of s.devices) {
    const box = d.placement && placementRect(d, d.placement, { racks, bench })
    if (box) devices[d.id] = box
  }
  return { width: bench.x + bench.w + RACK_GAP, height: floor + RACK_GAP, racks, bench, devices }
}

// ---------- Ports ----------

// Zone des ports dans la boîte, identique sur les deux faces :
// - boîte plate (au moins 2,5 fois plus large que haute : tout appareil de 4U ou
//   moins en baie) : de 32 % à 96 % de la largeur. La gauche reste libre pour
//   le nom et les voyants ;
// - boîte haute (tour, onduleur, NAS) : la bande du bas, 40 % de la hauteur. Le
//   haut reste libre pour le nom et les disques.
const FLAT_RATIO = 2.5
const MARGIN = 0.04

/** Zone réservée aux ports dans la boîte d'un appareil, la même sur les deux faces. */
export function portZone(box: Rect): Rect {
  const my = box.h * MARGIN
  const mx = box.w * MARGIN
  if (box.w >= FLAT_RATIO * box.h) {
    const left = box.w * 0.28 + mx
    return { x: box.x + left, y: box.y + my, w: box.w - left - mx, h: box.h - 2 * my }
  }
  const h = box.h * 0.4
  return { x: box.x + mx, y: box.y + box.h - my - h, w: box.w - 2 * mx, h }
}

/** Côté maximal de la case d'un port (mm). */
const CELL_MAX = 24
/** Part de la case que le port occupe : le reste sépare deux ports voisins. */
const PORT_FILL = 0.8
/** Une rangée de plus doit agrandir nettement les cases : 48 ports restent sur deux rangées en 1U. */
const FEWER_ROWS = 0.8

const groupOf = (p: StudioPort) => (p.media === 'rj45' ? 0 : p.media === 'sfp' ? 1 : 2)

/**
 * Cadre de chaque port d'une face, par clé.
 *
 * Les ports forment jusqu'à trois groupes, de gauche à droite : RJ45, SFP,
 * alimentation, séparés d'une demi-case. Dans un groupe, l'ordre est celui de
 * face.ports. Toutes les cases sont carrées et de même taille : on retient le
 * plus petit nombre de rangées dont les cases approchent la plus grande taille
 * possible (FEWER_ROWS).
 * Sur deux rangées, la numérotation descend puis avance, comme sur un
 * commutateur (1 en haut, 2 en bas, 3 en haut…) ; sinon elle suit la lecture.
 * Le bloc est centré en hauteur, aligné à droite sur une boîte plate, centré sur
 * une boîte haute.
 */
export function portRects(d: StudioDevice, box: Rect, side: Side): Map<string, Rect> {
  const groups: StudioPort[][] = [[], [], []]
  let count = 0
  for (const p of d.face.ports) {
    if (p.side !== side) continue
    groups[groupOf(p)].push(p)
    count++
  }
  const out = new Map<string, Rect>()
  if (count === 0) return out

  const used = groups.filter((g) => g.length > 0)
  const zone = portZone(box)
  const columns = (rows: number) => used.reduce((n, g) => n + Math.ceil(g.length / rows), (used.length - 1) / 2)
  const sizes = Array.from({ length: count }, (_, i) => Math.min(CELL_MAX, zone.w / columns(i + 1), zone.h / (i + 1)))
  const best = Math.max(...sizes)
  const rows = sizes.findIndex((size) => size >= FEWER_ROWS * best) + 1
  const cell = sizes[rows - 1]

  const free = zone.w - columns(rows) * cell
  let x = zone.x + (box.w >= FLAT_RATIO * box.h ? free : free / 2)
  const port = cell * PORT_FILL
  const inset = (cell - port) / 2
  for (const g of used) {
    const cols = Math.ceil(g.length / rows)
    const lines = Math.ceil(g.length / cols)
    const y = zone.y + (zone.h - lines * cell) / 2
    g.forEach((p, i) => {
      const col = rows === 2 ? Math.floor(i / 2) : i % cols
      const row = rows === 2 ? i % 2 : Math.floor(i / cols)
      if (!out.has(p.key)) out.set(p.key, { x: x + col * cell + inset, y: y + row * cell + inset, w: port, h: port })
    })
    x += (cols + 0.5) * cell
  }
  return out
}

/**
 * Centre d'un port dans la scène, et la face qui le porte ; null si le port
 * n'existe pas. SEULE source de la position d'un port : la façade dessine à cet
 * endroit, le câble en part. Comme la vue arrière n'est pas en miroir, le point
 * est valable quelle que soit la face affichée.
 */
export function portPoint(d: StudioDevice, box: Rect, portKey: string): { x: number; y: number; side: Side } | null {
  const port = d.face.ports.find((p) => p.key === portKey)
  const r = port && portRects(d, box, port.side).get(portKey)
  return r ? { x: r.x + r.w / 2, y: r.y + r.h / 2, side: port.side } : null
}

// ---------- Placement ----------

/**
 * Place visée quand le CENTRE de la boîte de l'appareil est en p.
 *
 * - Dans une baie (cadre compris) : aimantée au U le plus proche ; null si
 *   l'appareil dépasserait en haut ou en bas.
 * - Au-dessus ou à hauteur du plan de travail, jusqu'au bord droit de la scène :
 *   l'appareil se pose sur le plan, aimanté à BENCH_STEP et calé sur le bord
 *   gauche s'il le dépasse. Le plan s'élargit ensuite tout seul.
 * - Ailleurs : null.
 *
 * Une place déjà occupée est RENDUE, pour pouvoir la montrer refusée pendant le
 * geste : toujours valider avec fits(s, d.id, place) avant d'enregistrer.
 */
export function dropTarget(p: { x: number; y: number }, d: StudioDevice, g: SceneGeometry, s: StudioScene): Placement | null {
  for (const rack of s.racks) {
    const r = g.racks[rack.id]
    if (!r) continue
    if (p.x < r.x - RACK_FRAME || p.x > r.x + r.w + RACK_FRAME) continue
    if (p.y < r.y - RACK_FRAME || p.y > r.y + r.h + RACK_FRAME) continue
    const height = rackUnits(d)
    const u = Math.round((r.y + r.h - p.y) / U_MM - height / 2) + 1
    return u >= 1 && u + height - 1 <= unitsOf(rack) ? { zone: 'rack', rack_id: rack.id, u, height } : null
  }
  if (p.x < g.bench.x || p.x > g.width || p.y < 0 || p.y > g.height) return null
  const left = p.x - g.bench.x - benchSize(d).w / 2
  return { zone: 'bench', x: Math.max(0, Math.round(left / BENCH_STEP) * BENCH_STEP) }
}

/**
 * Vrai si le CI peut prendre cette place : il existe, la place est valide (baie
 * connue, sans dépassement ; x >= 0 sur le plan) et aucun AUTRE appareil ne
 * l'occupe. Deux appareils bord à bord ne se chevauchent pas. Le plan de travail
 * n'a pas de limite à droite.
 */
export function fits(s: StudioScene, ci: string, p: Placement): boolean {
  const self = s.devices.find((d) => d.id === ci)
  if (!self) return false
  const others = s.devices.filter((d) => d.id !== ci)
  if (p.zone === 'bench') {
    if (!Number.isInteger(p.x) || p.x < 0) return false
    const right = p.x + benchSize(self).w
    return others.every((d) =>
      d.placement?.zone !== 'bench' || right <= d.placement.x || d.placement.x + benchSize(d).w <= p.x)
  }
  const rack = s.racks.find((r) => r.id === p.rack_id)
  if (!rack || !Number.isInteger(p.u) || !Number.isInteger(p.height)) return false
  if (p.u < 1 || p.height < 1 || p.u + p.height - 1 > unitsOf(rack)) return false
  return others.every(({ placement: o }) =>
    o?.zone !== 'rack' || o.rack_id !== p.rack_id || p.u + p.height <= o.u || o.u + o.height <= p.u)
}
