// Un CI n'a qu'un libellé et qu'un champ à l'écran : « NAS », « Routeur », ou sa
// classe quand rien n'est précisé. La base garde la classe et le type.

export interface KindClass {
  id: string
  label: string
  family: string
  fields: { key: string; options?: string[] }[]
}

/** Miroir de KindLabel (server/internal/features/cmdb/kind.go). */
export function kindLabel(classLabel: string, type?: string) {
  const t = (type ?? '').trim()
  if (!t || t === 'autre') return classLabel
  if (t === 'fixe' || t === 'portable') return `PC ${t}`
  return t[0].toUpperCase() + t.slice(1)
}

/** Valeur d'une option : classe et type. « autre » et vide sont le même choix. */
export const kindValue = (classId: string, type?: string) => `${classId}|${!type || type === 'autre' ? '' : type}`

export function parseKind(v: string) {
  const i = v.indexOf('|')
  return i < 0 ? { classId: v, type: '' } : { classId: v.slice(0, i), type: v.slice(i + 1) }
}

export const typeOptions = (c?: KindClass) => c?.fields.find((f) => f.key === 'device_type')?.options ?? []

/** Une rubrique par classe qui a des types ; les autres classes ensemble. « whole » : libellé de l'entrée qui couvre la classe. */
export function kindGroups(classes: KindClass[], whole: (c: KindClass) => string) {
  const groups: { label: string; options: { value: string; label: string }[] }[] = []
  const plain: { value: string; label: string }[] = []
  for (const c of classes) {
    const types = typeOptions(c).filter((t) => t !== 'autre')
    if (types.length === 0) plain.push({ value: kindValue(c.id), label: c.label })
    else groups.push({ label: c.label, options: [{ value: kindValue(c.id), label: whole(c) }, ...types.map((t) => ({ value: kindValue(c.id, t), label: kindLabel(c.label, t) }))] })
  }
  if (plain.length > 0) groups.push({ label: 'Autres éléments', options: plain })
  return groups
}
