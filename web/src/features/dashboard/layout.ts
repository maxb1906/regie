/** Emplacement d'un widget dans la disposition enregistrée (préférence dashboard.widgets). */
export interface Slot {
  id: string
  size: 1 | 2 | 4
}

interface Known {
  id: string
  size: 1 | 2 | 4
  byDefault?: boolean
}

/**
 * Disposition effective : la préférence de l'utilisateur, sans les widgets
 * disparus ou hors de ses droits ; sinon les widgets proposés par défaut.
 */
export function layout(pref: Slot[] | null | undefined, available: Known[]): Slot[] {
  const known = new Map(available.map((w) => [w.id, w]))
  if (Array.isArray(pref)) {
    const seen = new Set<string>()
    return pref
      .filter((s) => s && known.has(s.id) && !seen.has(s.id) && seen.add(s.id))
      .map((s) => ({ id: s.id, size: [1, 2, 4].includes(s.size) ? s.size : known.get(s.id)!.size }))
  }
  return available.filter((w) => w.byDefault).map((w) => ({ id: w.id, size: w.size }))
}
