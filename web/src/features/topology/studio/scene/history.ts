// Gestes du studio (1.7) et pile Annuler / Rétablir : logique pure, sans React,
// testée avec node --test (history.test.ts).
//
// Un geste décrit ce qui a été écrit sur le serveur ; son inverse le défait.
// Recréer un câble lui donne un NOUVEL identifiant : remap() le reporte dans les
// deux piles, pour qu'un geste plus ancien qui le cite vise toujours le bon câble.
import type { CableEnd, Placement } from '../types.ts'

export type Op =
  /** Placer, déplacer ou retirer (to = null) un appareil. */
  | { type: 'place'; ci: string; label: string; from: Placement | null; to: Placement | null }
  /** Créer un câble. id : celui rendu par le serveur. Alimentation : a = source, b = appareil. */
  | { type: 'connect'; layer: 'network' | 'power'; id: string; a: CableEnd; b: CableEnd; note: string; label: string }
  /** Supprimer un câble manuel ou d'alimentation. */
  | { type: 'disconnect'; layer: 'network' | 'power'; id: string; a: CableEnd; b: CableEnd; note: string; label: string }
  /** Masquer (hidden = true) ou réafficher un câble déduit de la collecte. */
  | { type: 'hide'; id: string; hidden: boolean; label: string }

export interface History { undo: Op[]; redo: Op[] }

export const emptyHistory: History = { undo: [], redo: [] }
/** Au-delà, les gestes les plus anciens sont oubliés. */
export const HISTORY_MAX = 100

/** Le geste qui défait op. */
export function inverse(op: Op): Op {
  switch (op.type) {
    case 'place':
      return { ...op, from: op.to, to: op.from }
    case 'connect':
      return { ...op, type: 'disconnect' }
    case 'disconnect':
      return { ...op, type: 'connect' }
    case 'hide':
      return { ...op, hidden: !op.hidden }
  }
}

/** Nouveau geste réussi : il rejoint la pile Annuler et vide la pile Rétablir. */
export function record(h: History, op: Op): History {
  const undo = [...h.undo, op]
  return { undo: undo.length > HISTORY_MAX ? undo.slice(undo.length - HISTORY_MAX) : undo, redo: [] }
}

/** Remplace un identifiant de câble par un autre, dans les deux piles. */
export function remap(h: History, from: string, to: string): History {
  if (from === to) return h
  const fix = (op: Op): Op => ('id' in op && op.id === from ? { ...op, id: to } : op)
  return { undo: h.undo.map(fix), redo: h.redo.map(fix) }
}

/** Geste à exécuter pour annuler, ou null si la pile est vide. */
export function nextUndo(h: History): Op | null {
  const top = h.undo[h.undo.length - 1]
  return top ? inverse(top) : null
}

/** Geste à exécuter pour rétablir, ou null si la pile est vide. */
export function nextRedo(h: History): Op | null {
  return h.redo[h.redo.length - 1] ?? null
}

/**
 * Annulation réussie : le geste passe dans la pile Rétablir. created : identifiant
 * du câble recréé par l'annulation, s'il y en a un.
 */
export function undone(h: History, created?: string): History {
  const top = h.undo[h.undo.length - 1]
  if (!top) return h
  const next = { undo: h.undo.slice(0, -1), redo: [...h.redo, top] }
  return created && 'id' in top ? remap(next, top.id, created) : next
}

/** Rétablissement réussi : le geste revient dans la pile Annuler. */
export function redone(h: History, created?: string): History {
  const top = h.redo[h.redo.length - 1]
  if (!top) return h
  const next = { undo: [...h.undo, top], redo: h.redo.slice(0, -1) }
  return created && 'id' in top ? remap(next, top.id, created) : next
}

/** Phrase courte qui nomme le geste, pour les messages et les infobulles. */
export function describe(op: Op): string {
  switch (op.type) {
    case 'place':
      if (!op.to) return `retrait de ${op.label}`
      if (!op.from) return `placement de ${op.label}`
      return `déplacement de ${op.label}`
    case 'connect':
      return `${op.layer === 'power' ? 'câble d’alimentation' : 'câble'} ${op.label}`
    case 'disconnect':
      return `suppression du câble ${op.label}`
    case 'hide':
      return `${op.hidden ? 'masquage' : 'réaffichage'} du câble ${op.label}`
  }
}
