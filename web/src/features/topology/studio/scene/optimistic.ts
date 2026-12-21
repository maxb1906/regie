// Affichage immédiat des gestes (1.7) : un geste en cours d'enregistrement est
// appliqué à la scène affichée, jusqu'à ce qu'une scène relue APRÈS sa fin le
// contienne. Une erreur le retire : la scène revient d'elle-même à l'état
// précédent. Logique pure, sans React, testée avec node --test (optimistic.test.ts).
import type { StudioCable, StudioPort, StudioScene } from '../types.ts'
import type { Op } from './history.ts'

export interface Pending {
  /** Numéro d'ordre du geste. */
  n: number
  op: Op
  /**
   * null : en cours. Sinon, nombre de lectures de la scène commencées quand le
   * geste a réussi : seule une lecture commencée après le contient sûrement.
   */
  settled: number | null
}

/** Identifiant provisoire d'un câble en cours de création. */
export const pendingId = (n: number) => `pending-${n}`

const portOf = (s: StudioScene, ci: string, key: string): StudioPort | undefined =>
  s.devices.find((d) => d.id === ci)?.face.ports.find((p) => p.key === key)

function newCable(s: StudioScene, op: Extract<Op, { type: 'connect' }>, id: string): StudioCable {
  const fiber = op.layer === 'network' && portOf(s, op.a.ci, op.a.port)?.media === 'sfp' && portOf(s, op.b.ci, op.b.port)?.media === 'sfp'
  return {
    id, layer: op.layer, a: op.a, b: op.b,
    media: op.layer === 'power' ? 'power' : fiber ? 'fiber' : 'copper',
    kind: op.layer === 'power' ? 'power' : 'manual',
    manual: true, hidden: false, conflict: '', note: op.note,
  }
}

/** La scène telle qu'elle sera une fois le geste enregistré. */
export function applyOp(s: StudioScene, op: Op, n: number): StudioScene {
  switch (op.type) {
    case 'place':
      return { ...s, devices: s.devices.map((d) => (d.id === op.ci ? { ...d, placement: op.to } : d)) }
    case 'connect':
      return { ...s, cables: [...s.cables, newCable(s, op, op.id || pendingId(n))] }
    case 'disconnect':
      return { ...s, cables: s.cables.filter((c) => c.id !== op.id) }
    case 'hide':
      return { ...s, cables: s.cables.map((c) => (c.id === op.id ? { ...c, hidden: op.hidden } : c)) }
  }
}

/** Gestes encore à montrer, quand la scène affichée vient de la lecture n° `loaded` (comptée à son début). */
export function stillPending(pending: readonly Pending[], loaded: number): Pending[] {
  return pending.filter((p) => p.settled === null || loaded <= p.settled)
}

/** Scène affichée : la scène lue, plus les gestes pas encore relus. Sans geste, la même scène (même objet). */
export function overlay(s: StudioScene, pending: readonly Pending[], loaded: number): StudioScene {
  return stillPending(pending, loaded).reduce((acc, p) => applyOp(acc, p.op, p.n), s)
}
