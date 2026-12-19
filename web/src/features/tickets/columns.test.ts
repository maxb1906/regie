import test from 'node:test'
import assert from 'node:assert/strict'
import { columnsFor, moveTo } from './columns.ts'

const choice = (key: string, to: string, category: string, menu = false, allowed = true) => ({ key, to, category, menu, allowed })

test('colonnes par catégorie d’état', () => {
  const cols = columnsFor({ mode: 'category' }, {})
  const at = (t: any) => cols.filter((c) => c.has(t)).map((c) => c.id)
  assert.deepEqual(at({ status: 'waiting_third', status_category: 'waiting' }), ['waiting'])
  assert.deepEqual(at({ status: 'pending_approval', status_category: 'waiting', status_purpose: 'approval' }), ['approval'], 'une demande en approbation n’est que dans sa colonne')
  assert.deepEqual(at({ status: 'diagnostic', status_category: 'open' }), ['open'], 'un statut ajouté suit sa catégorie')
})

test('colonnes d’un workflow : statuts regroupés, clos exclus', () => {
  const w = { it: { statuses: [{ key: 'a', label: 'Reçu', category: 'new' }, { key: 'b', label: 'Diagnostic', category: 'open', kanban: 'Atelier' }, { key: 'c', label: 'Réparation', category: 'open', kanban: 'Atelier' }, { key: 'd', label: 'Clos', category: 'closed' }] } }
  const cols = columnsFor({ mode: 'workflow', workflow: 'it' }, w)
  assert.deepEqual(cols.map((c) => c.label), ['Reçu', 'Atelier'])
  assert.ok(cols[1].has({ status: 'c', status_category: 'open', workflow_key: 'it' }))
  assert.ok(!cols[1].has({ status: 'c', status_category: 'open', workflow_key: 'autre' }))
  assert.equal(columnsFor({ mode: 'workflow', workflow: 'disparu' }, w).length, 5, 'workflow retiré : retour aux catégories')
})

test('transition choisie au dépôt', () => {
  const [, , , waiting, resolved] = columnsFor(undefined, {})
  const l = [choice('to_w', 'waiting_third', 'waiting', true), choice('wait', 'waiting_requester', 'waiting'), choice('resolve', 'resolved', 'resolved', false, false)]
  assert.equal(moveTo(l, waiting)?.key, 'wait')
  assert.equal(moveTo(l, resolved)?.allowed, false, 'transition bloquée rendue avec sa raison')
  assert.equal(moveTo([], waiting), undefined)
})
