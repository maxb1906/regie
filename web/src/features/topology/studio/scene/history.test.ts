import { test } from 'node:test'
import assert from 'node:assert/strict'
import { HISTORY_MAX, describe, emptyHistory, inverse, nextRedo, nextUndo, record, redone, remap, undone } from './history.ts'
import type { History, Op } from './history.ts'

const place = (from: number | null, to: number | null): Op => ({
  type: 'place', ci: 'sw', label: 'SW-01',
  from: from === null ? null : { zone: 'bench', x: from },
  to: to === null ? null : { zone: 'bench', x: to },
})
const connect = (id: string): Op => ({
  type: 'connect', layer: 'network', id, a: { ci: 'sw', port: '1' }, b: { ci: 'nas', port: 'lan1' }, note: '', label: 'SW-01 · 1 → NAS · lan1',
})

test('inverse : chaque geste est défait par son inverse, et l’inverse de l’inverse est le geste', () => {
  const ops: Op[] = [place(null, 10), place(10, null), place(10, 20), connect('c1'), inverse(connect('c1')), { type: 'hide', id: 'c2', hidden: true, label: 'x' }]
  for (const op of ops) assert.deepEqual(inverse(inverse(op)), op)
  assert.deepEqual(inverse(place(10, 20)), place(20, 10))
  assert.equal(inverse(connect('c1')).type, 'disconnect')
  assert.deepEqual(inverse({ type: 'hide', id: 'c2', hidden: true, label: 'x' }), { type: 'hide', id: 'c2', hidden: false, label: 'x' })
})

test('record : un nouveau geste vide la pile Rétablir', () => {
  let h = record(emptyHistory, place(null, 10))
  h = record(h, place(10, 20))
  h = undone(h)
  assert.equal(h.redo.length, 1)
  h = record(h, place(10, 30))
  assert.deepEqual(h.redo, [])
  assert.equal(h.undo.length, 2)
})

test('record : la pile Annuler est bornée, les plus anciens gestes partent', () => {
  let h: History = emptyHistory
  for (let i = 0; i < HISTORY_MAX + 5; i++) h = record(h, place(i, i + 1))
  assert.equal(h.undo.length, HISTORY_MAX)
  assert.deepEqual(h.undo[0], place(5, 6))
})

test('annuler puis rétablir un placement', () => {
  let h = record(emptyHistory, place(null, 10))
  assert.deepEqual(nextUndo(h), place(10, null))
  h = undone(h)
  assert.deepEqual(h.undo, [])
  assert.deepEqual(nextRedo(h), place(null, 10))
  h = redone(h)
  assert.deepEqual(h, { undo: [place(null, 10)], redo: [] })
  assert.equal(nextUndo(emptyHistory), null)
  assert.equal(nextRedo(emptyHistory), null)
  assert.deepEqual(undone(emptyHistory), emptyHistory)
})

test('un câble recréé change d’identifiant : les deux piles suivent', () => {
  // Créer c1, le masquer… puis annuler deux fois et rétablir deux fois.
  let h = record(emptyHistory, connect('c1'))
  h = record(h, { type: 'hide', id: 'c1', hidden: true, label: 'x' })
  h = undone(h) // réaffiche c1
  h = undone(h) // supprime c1 : aucun nouvel identifiant
  assert.equal(nextRedo(h)?.type, 'connect')
  h = redone(h, 'c9') // recrée le câble, le serveur rend c9
  assert.deepEqual(h.undo, [connect('c9')])
  assert.deepEqual(h.redo, [{ type: 'hide', id: 'c9', hidden: true, label: 'x' }])
})

test('annuler une suppression recrée le câble et reporte son nouvel identifiant', () => {
  let h = record(emptyHistory, inverse(connect('c1'))) // suppression de c1
  h = record(h, place(0, 10))
  h = undone(h)
  const op = nextUndo(h)
  assert.equal(op?.type, 'connect')
  h = undone(h, 'c2')
  assert.deepEqual(h.redo, [place(0, 10), inverse(connect('c2'))])
  assert.equal(nextRedo(h)?.type, 'disconnect')
  assert.equal((nextRedo(h) as { id: string }).id, 'c2')
})

test('remap ne touche que l’identifiant visé', () => {
  const h: History = { undo: [connect('a'), place(1, 2)], redo: [connect('b')] }
  assert.deepEqual(remap(h, 'a', 'z'), { undo: [connect('z'), place(1, 2)], redo: [connect('b')] })
  assert.equal(remap(h, 'a', 'a'), h)
})

test('describe nomme chaque geste', () => {
  assert.equal(describe(place(null, 1)), 'placement de SW-01')
  assert.equal(describe(place(1, 2)), 'déplacement de SW-01')
  assert.equal(describe(place(1, null)), 'retrait de SW-01')
  assert.match(describe(connect('c')), /^câble SW-01/)
  assert.match(describe(inverse(connect('c'))), /^suppression du câble/)
  assert.match(describe({ type: 'hide', id: 'c', hidden: false, label: 'x' }), /^réaffichage/)
})
