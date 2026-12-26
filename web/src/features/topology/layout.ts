// Disposition automatique des vues de topologie avec ELK (algorithme « layered »).
// ELK (~1,4 Mo) n’est chargé qu’au premier calcul de disposition.
let elkP: Promise<any> | null = null
function getElk() {
  elkP ??= import('elkjs/lib/elk.bundled.js').then((m) => new m.default())
  return elkP
}

export const NODE_W = 190
export const NODE_H = 64

export interface LayoutInput {
  id: string
  parent?: string
  group?: boolean
}

export interface LayoutResult {
  [id: string]: { x: number; y: number; w?: number; h?: number }
}

const GAP = 16
/** Place de l'en-tête d'un groupe (CI-groupe : 46 px). */
const PAD_TOP = 58

/** Calcule positions (relatives au parent) et tailles des groupes. */
export async function autoLayout(nodes: LayoutInput[], edges: { source: string; target: string }[], direction: 'DOWN' | 'RIGHT' = 'DOWN', gap = { layers: 70, nodes: 40 }): Promise<LayoutResult> {
  const byParent = new Map<string, LayoutInput[]>()
  for (const n of nodes) {
    const p = n.parent ?? ''
    byParent.set(p, [...(byParent.get(p) ?? []), n])
  }
  // Groupe sans lien interne (ex. sous-réseau) : grille compacte calculée ici, le groupe
  // devient une simple boîte pour ELK. Sinon ELK dispose les enfants en couches.
  const touched = new Set(edges.flatMap((e) => [e.source, e.target]))
  const grids = new Map<string, LayoutResult>()
  const build = (n: LayoutInput): any => {
    const kids = byParent.get(n.id) ?? []
    if (kids.length && kids.every((k) => !k.group && !byParent.has(k.id) && !touched.has(k.id))) {
      const cols = Math.max(1, Math.min(kids.length, Math.ceil(Math.sqrt(kids.length * 1.2))))
      const rows = Math.ceil(kids.length / cols)
      const g: LayoutResult = {}
      kids.forEach((k, i) => {
        g[k.id] = { x: GAP + (i % cols) * (NODE_W + GAP), y: PAD_TOP + Math.floor(i / cols) * (NODE_H + GAP) }
      })
      grids.set(n.id, g)
      return { id: n.id, width: GAP * 2 + cols * NODE_W + (cols - 1) * GAP, height: PAD_TOP + GAP + rows * NODE_H + (rows - 1) * GAP }
    }
    if (n.group || kids.length) {
      return {
        id: n.id,
        layoutOptions: { 'elk.padding': `[top=${PAD_TOP},left=16,bottom=16,right=16]`, 'elk.algorithm': 'layered', 'elk.direction': 'RIGHT', 'elk.spacing.nodeNode': '24' },
        children: kids.map(build),
      }
    }
    return { id: n.id, width: NODE_W, height: NODE_H }
  }
  const ids = new Set(nodes.map((n) => n.id))
  const graph = {
    id: 'root',
    layoutOptions: {
      'elk.algorithm': 'layered',
      'elk.direction': direction,
      'elk.hierarchyHandling': 'INCLUDE_CHILDREN',
      'elk.layered.spacing.nodeNodeBetweenLayers': String(gap.layers),
      'elk.spacing.nodeNode': String(gap.nodes),
      'elk.spacing.componentComponent': '60',
      'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES',
    },
    children: (byParent.get('') ?? []).map(build),
    edges: edges.filter((e) => ids.has(e.source) && ids.has(e.target) && e.source !== e.target).map((e, i) => ({ id: `e${i}`, sources: [e.source], targets: [e.target] })),
  }
  const res = await (await getElk()).layout(graph as any)
  const out: LayoutResult = {}
  const walk = (n: any) => {
    for (const c of n.children ?? []) {
      const grid = grids.get(c.id)
      if (grid) {
        out[c.id] = { x: c.x ?? 0, y: c.y ?? 0, w: c.width, h: c.height }
        Object.assign(out, grid)
        continue
      }
      out[c.id] = { x: c.x ?? 0, y: c.y ?? 0, ...(c.children?.length || nodes.find((x) => x.id === c.id)?.group ? { w: c.width, h: c.height } : {}) }
      walk(c)
    }
  }
  walk(res)
  return out
}
