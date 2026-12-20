import { test } from 'node:test'
import assert from 'node:assert/strict'
import { demoScene } from '../demo.ts'
import type { SimulationLoss, SimulationResult, StudioScene } from '../types.ts'
import { collateral, emptyInput, groupLosses, isEmpty, prune, runtimeText, searchTargets, sortLosses, targetOf, toggle } from './group.ts'

const loss = (id: string, reason: SimulationLoss['reason'], criticality = 'medium'): SimulationLoss =>
  ({ id, label: id, class_label: '', criticality, reason, via: '' })
const result = (lost: SimulationLoss[], services: SimulationLoss[] = []): SimulationResult => ({ lost, services, ups: [], warnings: [] })

test('la cible choisie est un appareil ou un câble visible', () => {
  assert.equal(targetOf(demoScene, 'switch')?.kind, 'device')
  assert.equal(targetOf(demoScene, 'pow1')?.detail, 'Câble d’alimentation')
  assert.equal(targetOf(demoScene, null), null)
  const hidden: StudioScene = { ...demoScene, cables: demoScene.cables.map((c) => ({ ...c, hidden: true })) }
  assert.equal(targetOf(hidden, 'net2'), null)
})

test('ajouter puis retirer une cible rend l’entrée vide', () => {
  const t = targetOf(demoScene, 'net1')!
  const one = toggle(emptyInput, t)
  assert.deepEqual(one, { devices: [], cables: ['net1'], mains: false })
  assert.ok(!isEmpty(one))
  assert.ok(isEmpty(toggle(one, t)))
  assert.ok(isEmpty(emptyInput))
  assert.ok(!isEmpty({ ...emptyInput, mains: true }))
})

test('la recherche propose appareils puis câbles, sans ceux déjà choisis', () => {
  assert.deepEqual(searchTargets(demoScene, emptyInput, 'nas').map((t) => t.id), ['nas', 'net2', 'pow2'])
  assert.deepEqual(searchTargets(demoScene, { devices: ['nas'], cables: ['net2'], mains: false }, 'nas').map((t) => t.id), ['pow2'])
  assert.deepEqual(searchTargets(demoScene, emptyInput, ' '), [])
  assert.equal(searchTargets(demoScene, emptyInput, 'cable', 3).length, 3)
})

test('ce qui a quitté la scène sort de la simulation', () => {
  assert.deepEqual(prune(demoScene, { devices: ['nas', 'parti'], cables: ['net1', 'parti'], mains: true }), { devices: ['nas'], cables: ['net1'], mains: true })
})

test('les pertes sont groupées par cause, les plus critiques d’abord', () => {
  const r = result(
    [loss('b', 'power'), loss('z', 'power', 'critical'), loss('a', 'power'), loss('c', 'cut'), loss('n', 'network'), loss('s', 'dependency')],
    [loss('s', 'dependency')],
  )
  const groups = groupLosses(r)
  assert.deepEqual(groups.map((g) => [g.id, g.items.map((x) => x.id)]), [['cut', ['c']], ['power', ['z', 'a', 'b']], ['network', ['n']]])
  assert.equal(collateral(groups), 4)
  assert.deepEqual(groupLosses(result([])), [])
})

test('le tri ne modifie pas la liste reçue', () => {
  const list = [loss('b', 'cut', 'low'), loss('a', 'cut', 'high')]
  assert.deepEqual(sortLosses(list).map((x) => x.id), ['a', 'b'])
  assert.equal(list[0].id, 'b')
})

test('l’autonomie se lit en heures et minutes', () => {
  assert.deepEqual([0, 45, 59.8, 60, 125, 140].map(runtimeText), ['moins d’une minute', 'environ 45 min', 'environ 1 h', 'environ 1 h', 'environ 2 h 05', 'environ 2 h 20'])
})
