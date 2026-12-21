// Géométrie stable d'une lecture à l'autre (1.7) : une boîte dont les valeurs ne
// changent pas garde le même objet, pour que les façades mémorisées ne soient pas
// redessinées. Logique pure, testée avec node --test (stable.test.ts).
import type { Rect, SceneGeometry } from '../geometry.ts'

const same = (a: Rect, b: Rect) => a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h

function keep(prev: Record<string, Rect>, next: Record<string, Rect>): Record<string, Rect> {
  const out: Record<string, Rect> = {}
  for (const [id, r] of Object.entries(next)) {
    const p = prev[id]
    out[id] = p && same(p, r) ? p : r
  }
  return out
}

export function stableGeometry(prev: SceneGeometry | null, next: SceneGeometry): SceneGeometry {
  if (!prev) return next
  return {
    ...next,
    racks: keep(prev.racks, next.racks),
    devices: keep(prev.devices, next.devices),
    bench: same(prev.bench, next.bench) ? prev.bench : next.bench,
  }
}
