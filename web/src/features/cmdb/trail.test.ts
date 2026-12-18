import { test } from 'node:test'
import assert from 'node:assert/strict'
import { pickUpward, stepLabel, type Rel } from './trail.ts'

const rel = (type: string, direction: string, id: string): Rel => ({ type, direction, label: type, other: { id, ref: id, name: id, class_label: '' } })

test("l'hôte passe avant le reste", () => {
  const r = pickUpward([rel('connected_to', 'out', 'sw'), rel('hosts', 'in', 'pve')], new Set())
  assert.equal(r?.other.id, 'pve')
})

test('un CI qui héberge (sens out) ne remonte pas vers son invité', () => {
  const r = pickUpward([rel('hosts', 'out', 'vm1'), rel('connected_to', 'out', 'sw')], new Set())
  assert.equal(r?.other.id, 'sw')
})

test('les CI déjà vus sont ignorés', () => {
  const r = pickUpward([rel('connected_to', 'in', 'vm'), rel('depends_on', 'out', 'ups')], new Set(['vm']))
  assert.equal(r?.other.id, 'ups')
})

test('sans relation montante : null', () => {
  assert.equal(pickUpward([rel('depends_on', 'in', 'app')], new Set()), null)
  assert.equal(stepLabel(rel('hosts', 'in', 'x')), 'hébergé par')
})
