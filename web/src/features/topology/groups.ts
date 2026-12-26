// Logique pure des groupes de la topologie (1.5.1), sans dépendance React :
// testée avec node --test (groups.test.ts).

export interface Box {
  id: string
  x: number
  y: number
  w: number
  h: number
}

/**
 * Parent effectif de chaque nœud : le choix de l'opérateur (overrides, "" = hors
 * groupe) l'emporte sur le parent calculé par le serveur (sous-réseau, CI-groupe).
 * Un parent absent de la vue, ou qui créerait une boucle, est ignoré. `frames`
 * (1.7) : seuls nœuds affichés comme une boîte ; un hôte non encadré n'est le
 * parent de personne.
 */
export function resolveParents(base: Record<string, string | undefined>, overrides: Record<string, string>, present: Set<string>, frames?: Set<string>): Record<string, string | undefined> {
  const out: Record<string, string | undefined> = {}
  for (const id of present) {
    const wanted = id in overrides ? overrides[id] || undefined : base[id]
    out[id] = wanted && wanted !== id && present.has(wanted) && (!frames || frames.has(wanted)) ? wanted : undefined
  }
  // Boucles : on remonte ; si l'on revient sur soi, le lien est coupé.
  for (const id of present) {
    const seen = new Set<string>([id])
    let cur = out[id]
    while (cur) {
      if (seen.has(cur)) {
        out[id] = undefined
        break
      }
      seen.add(cur)
      cur = out[cur]
    }
  }
  return out
}

/** Profondeur d'imbrication de chaque nœud (0 = racine). */
export function depths(parents: Record<string, string | undefined>): Record<string, number> {
  const d: Record<string, number> = {}
  const get = (id: string, guard = 0): number => {
    if (d[id] !== undefined) return d[id]
    const p = parents[id]
    d[id] = p && guard < 50 ? get(p, guard + 1) + 1 : 0
    return d[id]
  }
  for (const id of Object.keys(parents)) get(id)
  return d
}

/** Trie pour que chaque parent précède ses enfants (exigence de React Flow). */
export function parentsFirst<T extends { id: string; parentId?: string }>(nodes: T[]): T[] {
  const parents: Record<string, string | undefined> = {}
  for (const n of nodes) parents[n.id] = n.parentId
  const d = depths(parents)
  return nodes
    .map((n, i) => ({ n, i }))
    .sort((a, b) => (d[a.n.id] ?? 0) - (d[b.n.id] ?? 0) || a.i - b.i)
    .map((x) => x.n)
}

/** Descendants d'un nœud (pour ne pas déposer un groupe dans lui-même). */
export function descendants(id: string, parents: Record<string, string | undefined>): Set<string> {
  const out = new Set<string>()
  let grew = true
  while (grew) {
    grew = false
    for (const [k, p] of Object.entries(parents)) {
      if (p && (p === id || out.has(p)) && !out.has(k)) {
        out.add(k)
        grew = true
      }
    }
  }
  return out
}

/** Groupe le plus intérieur contenant le point (coordonnées absolues), hors exclusions. */
export function pickContainer(point: { x: number; y: number }, boxes: Box[], exclude: Set<string>): string | undefined {
  let best: Box | undefined
  for (const b of boxes) {
    if (exclude.has(b.id)) continue
    if (point.x < b.x || point.y < b.y || point.x > b.x + b.w || point.y > b.y + b.h) continue
    if (!best || b.w * b.h < best.w * best.h) best = b
  }
  return best?.id
}

/**
 * Décalage à appliquer aux nœuds nouvellement disposés pour qu'aucun ne recouvre
 * ceux que l'opérateur a déjà placés : tout le bloc passe dessous si besoin.
 */
export function clearOf(placed: Omit<Box, 'id'>[], fresh: Omit<Box, 'id'>[], gap = 40): { x: number; y: number } {
  const hit = fresh.some((a) => placed.some((b) => a.x < b.x + b.w + gap && b.x < a.x + a.w + gap && a.y < b.y + b.h + gap && b.y < a.y + a.h + gap))
  if (!hit) return { x: 0, y: 0 }
  return {
    x: Math.min(...placed.map((b) => b.x)) - Math.min(...fresh.map((b) => b.x)),
    y: Math.max(...placed.map((b) => b.y + b.h)) + gap * 2 - Math.min(...fresh.map((b) => b.y)),
  }
}

/**
 * Taille minimale d'un groupe pour contenir ses enfants (positions relatives),
 * avec une marge ; la taille actuelle n'est jamais réduite.
 */
export function fitSize(current: { w: number; h: number }, children: { x: number; y: number; w: number; h: number }[], pad = 16): { w: number; h: number } {
  let w = current.w
  let h = current.h
  for (const c of children) {
    w = Math.max(w, c.x + c.w + pad)
    h = Math.max(h, c.y + c.h + pad)
  }
  return { w, h }
}
