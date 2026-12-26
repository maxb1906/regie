/** Relation telle que la renvoie GET /api/cmdb/cis/{id}/relations. */
export interface Rel {
  type: string
  direction: 'out' | 'in' | string
  label: string
  other: { id: string; ref: string; name: string; class_label: string }
}

/**
 * Ordre de préférence pour remonter vers l'infrastructure qui porte un CI :
 * son hôte (VM → hyperviseur), ce sur quoi il est installé, l'équipement
 * auquel il est branché (→ switch), ce dont il dépend (→ onduleur), puis le
 * lieu où il se trouve.
 */
const upward: [string, string][] = [
  ['hosts', 'in'],
  ['installed_on', 'out'],
  ['connected_to', 'out'],
  ['depends_on', 'out'],
  ['provided_by', 'out'],
  ['located_in', 'out'],
]

/** Relation qui mène au « parent » d'un CI, ou null. Les CI déjà vus sont écartés (boucles). */
export function pickUpward(rels: Rel[], seen: Set<string>): Rel | null {
  for (const [type, dir] of upward) {
    const r = rels.find((x) => x.type === type && x.direction === dir && !seen.has(x.other.id))
    if (r) return r
  }
  return null
}

/** Libellé court du lien entre deux étapes du fil. */
export function stepLabel(r: Rel): string {
  switch (r.type) {
    case 'hosts':
      return 'hébergé par'
    case 'installed_on':
      return 'installé sur'
    case 'connected_to':
      return 'branché sur'
    case 'depends_on':
      return 'alimenté / dépend de'
    case 'provided_by':
      return 'fourni par'
    case 'located_in':
      return 'situé dans'
    default:
      return r.label
  }
}

export type Dir = 'out' | 'in'

/** Sens à proposer d'après l'API (a = CI affiché, b = l'autre), ou null si indécidable. */
export function suggestedDir(upstream?: string): Dir | null {
  return upstream === 'b' ? 'out' : upstream === 'a' ? 'in' : null
}

/** Source et cible à envoyer : les ports sont saisis par CI et suivent leur CI. */
export function relationEnds(ciId: string, otherId: string, dir: Dir, ports: { local: string; remote: string }) {
  return dir === 'out'
    ? { source_id: ciId, target_id: otherId, source_port: ports.local, target_port: ports.remote }
    : { source_id: otherId, target_id: ciId, source_port: ports.remote, target_port: ports.local }
}
