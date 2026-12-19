import test from 'node:test'
import assert from 'node:assert/strict'
import { describe, match } from './cond.ts'

const f = { type: 'incident', category: ['vpn', 'reseau'], title: 'VPN coupé ce matin', tags: ['vip'], 'cf.montant': 1200, open_tasks: 0, 'cf.accord': false }

test('comparaisons', () => {
  assert.ok(match(undefined, f))
  assert.ok(match({}, f))
  assert.ok(match({ field: 'category', op: 'eq', value: 'reseau' }, f), 'la catégorie parente compte')
  assert.ok(match({ field: 'type', op: 'in', value: ['request', 'INCIDENT'] }, f), 'sans casse')
  assert.ok(match({ field: 'title', op: 'contains', value: ['imprimante', 'vpn'] }, f))
  assert.ok(!match({ field: 'title', op: 'contains', value: '' }, f), 'un mot-clé vide ne trouve rien')
  assert.ok(match({ field: 'cf.montant', op: 'gte', value: '1200' }, f))
  assert.ok(!match({ field: 'cf.absent', op: 'lt', value: 5 }, f), 'une valeur absente ne satisfait aucune comparaison')
  assert.ok(match({ field: 'open_tasks', op: 'unset' }, f), 'zéro tâche = vide')
  assert.ok(match({ field: 'cf.absent', op: 'eq', value: 'false' }, f), 'une case jamais cochée vaut non')
  assert.ok(match({ field: 'cf.accord', op: 'eq', value: 'false' }, f))
})

test('groupes', () => {
  const vip = { field: 'tags', op: 'eq', value: 'vip' }
  const req = { field: 'type', op: 'eq', value: 'request' }
  assert.ok(match({ any: [vip, req] }, f))
  assert.ok(!match({ all: [vip, req] }, f))
  assert.ok(match({ all: [vip], not: req }, f))
  assert.ok(match({ all: [vip], not: {} }, f), 'une négation vide ne bloque rien')
})

test('description', () => {
  const label = (k: string) => ({ type: 'Type', tags: 'Étiquettes' })[k] ?? k
  assert.equal(describe(undefined, label), 'toujours')
  assert.equal(
    describe({ all: [{ field: 'type', op: 'eq', value: 'incident' }, { any: [{ field: 'tags', op: 'eq', value: 'vip' }, { field: 'tags', op: 'unset' }] }] }, label),
    '(Type est « incident » et (Étiquettes est « vip » ou Étiquettes est vide))',
  )
})
