// node --test web/src/features/dashboard/layout.test.ts
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { layout } from './layout.ts'

const available = [
  { id: 'plot', size: 4 as const, byDefault: true },
  { id: 'disks', size: 1 as const, byDefault: true },
  { id: 'tickets.mine', size: 2 as const },
]

test('sans préférence : les widgets par défaut', () => {
  assert.deepEqual(layout(null, available), [
    { id: 'plot', size: 4 },
    { id: 'disks', size: 1 },
  ])
})

test('ordre choisi gardé ; inconnus, doublons et tailles invalides écartés', () => {
  const pref = [
    { id: 'tickets.mine', size: 4 },
    { id: 'cmdb.gone', size: 1 },
    { id: 'tickets.mine', size: 1 },
    { id: 'disks', size: 3 },
  ] as any
  assert.deepEqual(layout(pref, available), [
    { id: 'tickets.mine', size: 4 },
    { id: 'disks', size: 1 },
  ])
})

test('une disposition vide reste vide', () => {
  assert.deepEqual(layout([], available), [])
})
