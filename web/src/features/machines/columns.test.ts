// Lancer : node --test web/src/features/machines/columns.test.ts
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { defaultColumns, toggleColumn, visibleColumns } from './columns.ts'

test('sans préférence : colonnes par défaut', () => {
  assert.deepEqual(visibleColumns(null), defaultColumns)
  assert.deepEqual(visibleColumns({ x: 1 }), defaultColumns)
})
test('les colonnes par défaut sont celles de la 1.4.0', () =>
  assert.deepEqual(defaultColumns, ['hostname', 'online', 'group', 'os', 'ip', 'user', 'cpu', 'mem', 'last_seen']))
test('la colonne Machine est toujours affichée', () => assert.deepEqual(visibleColumns(['ip']), ['hostname', 'ip']))
test('identifiants inconnus ignorés, ordre canonique', () =>
  assert.deepEqual(visibleColumns(['last_seen', 'zzz', 'serial', 4]), ['hostname', 'serial', 'last_seen']))
test('liste vide : seulement Machine', () => assert.deepEqual(visibleColumns([]), ['hostname']))
test('ajouter une colonne', () => assert.deepEqual(toggleColumn(['hostname', 'ip'], 'site', true), ['hostname', 'site', 'ip']))
test('retirer une colonne', () => assert.deepEqual(toggleColumn(['hostname', 'site', 'ip'], 'site', false), ['hostname', 'ip']))
test('on ne retire pas Machine', () => assert.deepEqual(toggleColumn(['hostname', 'ip'], 'hostname', false), ['hostname', 'ip']))
