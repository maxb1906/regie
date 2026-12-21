// Glisser un appareil (1.7) : place visée, validité et message pendant le geste.
// Logique pure, sans React, testée avec node --test (drop.test.ts).
import { BENCH_SIZE, BENCH_STEP, RACK_FRAME, dropTarget, fits, placementRect } from '../geometry.ts'
import type { Rect, SceneGeometry } from '../geometry.ts'
import type { Placement, StudioDevice, StudioScene } from '../types.ts'

/** Déplacement (px) à partir duquel un appui devient un glisser : le même que le catalogue. */
export const DRAG_THRESHOLD = 5

export interface DropState {
  /** Place visée, même refusée ; null hors de toute zone. */
  place: Placement | null
  /** Boîte à dessiner : à la place visée, sinon sous le pointeur. */
  rect: Rect
  ok: boolean
  /** Vrai si la place visée est celle de l'appareil : rien à enregistrer. */
  same: boolean
  /** Ce que la place donne, ou pourquoi elle est refusée. */
  text: string
}

export function samePlace(a: Placement | null, b: Placement | null): boolean {
  if (!a || !b) return a === b
  if (a.zone === 'bench' || b.zone === 'bench') return a.zone === 'bench' && b.zone === 'bench' && a.x === b.x
  return a.rack_id === b.rack_id && a.u === b.u && a.height === b.height
}

export function placeText(s: StudioScene, p: Placement): string {
  if (p.zone === 'bench') return 'Plan de travail'
  const rack = s.racks.find((r) => r.id === p.rack_id)?.label ?? 'Baie'
  return p.height > 1 ? `${rack}, U ${p.u} à ${p.u + p.height - 1}` : `${rack}, U ${p.u}`
}

/** Nom de l'appareil qui occupe déjà une partie de la place, s'il y en a un. */
function occupant(s: StudioScene, d: StudioDevice, p: Placement): string | null {
  for (const o of s.devices) {
    if (o.id === d.id || !o.placement || o.placement.zone !== p.zone) continue
    if (p.zone === 'rack' && o.placement.zone === 'rack') {
      if (o.placement.rack_id === p.rack_id && p.u + p.height > o.placement.u && o.placement.u + o.placement.height > p.u) return o.label
    } else if (p.zone === 'bench' && o.placement.zone === 'bench') {
      const w = (x: StudioDevice) => (BENCH_SIZE[x.face.form] ?? BENCH_SIZE.generic).w
      if (p.x + w(d) > o.placement.x && o.placement.x + w(o) > p.x) return o.label
    }
  }
  return null
}

/**
 * État d'un glisser dont le CENTRE de l'appareil est en `center` (mm). La place
 * est aimantée par dropTarget, puis vérifiée par fits : une place occupée est
 * montrée refusée, avec le nom de l'occupant.
 */
export function dropState(center: { x: number; y: number }, d: StudioDevice, g: SceneGeometry, s: StudioScene): DropState {
  const place = dropTarget(center, d, g, s)
  if (place) {
    const rect = placementRect(d, place, g)!
    const ok = fits(s, d.id, place)
    const same = samePlace(place, d.placement)
    const who = ok ? null : occupant(s, d, place)
    const text = ok ? placeText(s, place) : who ? `Occupé par ${who}` : 'Place refusée'
    return { place, rect, ok, same, text }
  }
  const size = sizeOf(d, g)
  const rect = { x: center.x - size.w / 2, y: center.y - size.h / 2, ...size }
  return { place: null, rect, ok: false, same: false, text: inRack(center, g) ? 'Dépasse de la baie' : 'Hors d’une baie et du plan de travail' }
}

function inRack(p: { x: number; y: number }, g: SceneGeometry): boolean {
  return Object.values(g.racks).some((r) =>
    p.x >= r.x - RACK_FRAME && p.x <= r.x + r.w + RACK_FRAME && p.y >= r.y - RACK_FRAME && p.y <= r.y + r.h + RACK_FRAME)
}

/** Taille de l'appareil sous le pointeur : sa taille actuelle, sinon celle du plan de travail. */
function sizeOf(d: StudioDevice, g: SceneGeometry): { w: number; h: number } {
  const box = g.devices[d.id]
  if (box) return { w: box.w, h: box.h }
  return BENCH_SIZE[d.face.form] ?? BENCH_SIZE.generic
}

/** Première place libre sur le plan de travail, de gauche à droite (pose au clavier). */
export function firstFreeBench(s: StudioScene, d: StudioDevice): Placement {
  const w = (x: StudioDevice) => (BENCH_SIZE[x.face.form] ?? BENCH_SIZE.generic).w
  const taken = s.devices
    .filter((o) => o.id !== d.id && o.placement?.zone === 'bench')
    .map((o) => ({ lo: (o.placement as { x: number }).x, hi: (o.placement as { x: number }).x + w(o) }))
    .sort((a, b) => a.lo - b.lo)
  let x = 0
  for (const t of taken) {
    if (x + w(d) <= t.lo) break
    x = Math.max(x, Math.ceil(t.hi / BENCH_STEP) * BENCH_STEP)
  }
  return { zone: 'bench', x }
}

/**
 * Place voisine pour un déplacement au clavier : un U plus haut ou plus bas en
 * baie, un pas de 50 mm sur le plan de travail. null si l'appareil n'est pas
 * placé ou si la place sort de la zone. La validité se vérifie ensuite par fits.
 */
export function nudge(s: StudioScene, d: StudioDevice, dir: 'up' | 'down' | 'left' | 'right'): Placement | null {
  const p = d.placement
  if (!p) return null
  if (p.zone === 'rack') {
    if (dir !== 'up' && dir !== 'down') return null
    const rack = s.racks.find((r) => r.id === p.rack_id)
    const u = p.u + (dir === 'up' ? 1 : -1)
    if (!rack || u < 1 || u + p.height - 1 > Math.max(1, rack.units)) return null
    return { ...p, u }
  }
  if (dir !== 'left' && dir !== 'right') return null
  const x = p.x + (dir === 'right' ? 5 : -5) * BENCH_STEP
  return x < 0 ? null : { zone: 'bench', x }
}
