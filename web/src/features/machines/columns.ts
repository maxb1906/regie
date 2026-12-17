// Colonnes de la liste des machines (1.4.1) : lesquelles existent, lesquelles
// sont affichées par défaut, et lecture tolérante du choix enregistré.

export const PREF_KEY = 'machines.columns'

/** Colonnes dans l'ordre d'affichage. `fixed` : toujours affichée. */
export const machineColumnDefs: { id: string; label: string; default?: boolean; fixed?: boolean }[] = [
  { id: 'hostname', label: 'Machine', fixed: true },
  { id: 'online', label: 'État', default: true },
  { id: 'group', label: 'Groupe', default: true },
  { id: 'site', label: 'Site' },
  { id: 'os', label: 'Système', default: true },
  { id: 'arch', label: 'Architecture' },
  { id: 'ip', label: 'Adresse IP', default: true },
  { id: 'domain', label: 'Domaine' },
  { id: 'user', label: 'Utilisateur', default: true },
  { id: 'manufacturer', label: 'Fabricant' },
  { id: 'model', label: 'Modèle' },
  { id: 'serial', label: 'Numéro de série' },
  { id: 'virtual', label: 'Type (physique ou virtuelle)' },
  { id: 'cpu_model', label: 'Processeur' },
  { id: 'memory', label: 'Mémoire installée' },
  { id: 'cpu', label: 'CPU', default: true },
  { id: 'mem', label: 'Mémoire utilisée', default: true },
  { id: 'disk', label: 'Disque le plus plein' },
  { id: 'boot_time', label: 'Démarrée le' },
  { id: 'agent_version', label: 'Version de l’agent' },
  { id: 'enrolled_at', label: 'Enrôlée le' },
  { id: 'last_seen', label: 'Dernier contact', default: true },
]

export const defaultColumns = machineColumnDefs.filter((c) => c.fixed || c.default).map((c) => c.id)

/**
 * Colonnes à afficher d'après la préférence enregistrée : identifiants inconnus
 * ignorés, colonnes fixes toujours présentes, ordre de machineColumnDefs.
 * Préférence absente ou illisible : colonnes par défaut.
 */
export function visibleColumns(saved: unknown): string[] {
  if (!Array.isArray(saved)) return defaultColumns
  const want = new Set(saved.filter((x): x is string => typeof x === 'string'))
  return machineColumnDefs.filter((c) => c.fixed || want.has(c.id)).map((c) => c.id)
}

/** Ajoute ou retire une colonne (les colonnes fixes ne se retirent pas). */
export function toggleColumn(current: string[], id: string, on: boolean): string[] {
  const def = machineColumnDefs.find((c) => c.id === id)
  if (!def || def.fixed) return visibleColumns(current)
  const s = new Set(current)
  if (on) s.add(id)
  else s.delete(id)
  return visibleColumns([...s])
}
