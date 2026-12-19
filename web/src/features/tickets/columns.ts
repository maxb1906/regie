// Colonnes du tableau (1.6) : par catégorie d'état, ou par statut d'un workflow choisi.
export interface Column {
  id: string
  label: string
  /** Le ticket est-il dans cette colonne ? */
  has: (t: CardLike) => boolean
  /** Le statut d'arrivée d'une transition mène-t-il à cette colonne ? */
  takes: (c: ChoiceLike) => boolean
  /** Colonne d'attente d'une décision : on n'y dépose rien, on n'en retire rien. */
  locked?: boolean
}
interface CardLike { status: string; status_category: string; status_purpose?: string; workflow_key?: string }
interface ChoiceLike { key: string; to: string; category: string; menu: boolean; allowed: boolean; reason?: string; approval?: boolean }
interface StatusLike { key: string; label: string; category: string; purpose?: string; kanban?: string }

const approval = (t: { status_purpose?: string }) => t.status_purpose === 'approval'

export function columnsFor(conf: { mode: string; workflow?: string } | undefined, workflows: Record<string, { statuses: StatusLike[] }>): Column[] {
  const wf = conf?.mode === 'workflow' ? workflows[conf.workflow ?? ''] : undefined
  if (!wf) {
    const byCat = (id: string, label: string): Column => ({ id, label, has: (t) => t.status_category === id && !approval(t), takes: (c) => c.category === id })
    return [
      byCat('new', 'Nouveaux'),
      { id: 'approval', label: 'En approbation', has: approval, takes: () => false, locked: true },
      byCat('open', 'En cours'),
      byCat('waiting', 'En attente'),
      byCat('resolved', 'Résolus'),
    ]
  }
  const out: (Column & { keys: string[] })[] = []
  for (const s of wf.statuses) {
    if (s.category === 'closed') continue
    const label = s.kanban || s.label
    const col = out.find((c) => c.label === label)
    if (col) {
      col.keys.push(s.key)
      continue
    }
    const keys = [s.key]
    out.push({ id: s.key, label, keys, has: (t) => t.workflow_key === conf!.workflow && keys.includes(t.status), takes: (c) => keys.includes(c.to), locked: s.purpose === 'approval' })
  }
  return out
}

/** Transition à emprunter pour déposer une carte dans une colonne : un bouton d'abord, sinon le menu des statuts. */
export function moveTo(choices: ChoiceLike[], col: Column): ChoiceLike | undefined {
  const fit = choices.filter((c) => col.takes(c))
  return fit.find((c) => c.allowed && !c.menu) ?? fit.find((c) => c.allowed) ?? fit[0]
}
