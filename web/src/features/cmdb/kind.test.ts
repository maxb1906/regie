import assert from 'node:assert/strict'
import test from 'node:test'
import { kindGroups, kindLabel, kindValue, parseKind } from './kind.ts'

const server = { id: 'server', label: 'Serveur', family: 'materiel', fields: [{ key: 'device_type', options: ['NAS', 'hyperviseur', 'autre'] }] }
const software = { id: 'software', label: 'Logiciel', family: 'logiciel', fields: [] }

test('un seul libellé : le type précis, sinon la classe', () => {
  assert.equal(kindLabel('Serveur', 'NAS'), 'NAS')
  assert.equal(kindLabel('Périphérique', 'écran'), 'Écran')
  assert.equal(kindLabel('Poste de travail', 'portable'), 'PC portable')
  assert.equal(kindLabel('Périphérique', 'autre'), 'Périphérique')
  assert.equal(kindLabel('Serveur'), 'Serveur')
})

test('« autre » et vide sont le même choix ; aller-retour des valeurs', () => {
  assert.equal(kindValue('server', 'autre'), kindValue('server'))
  assert.deepEqual(parseKind(kindValue('network', 'modem/ONT')), { classId: 'network', type: 'modem/ONT' })
  assert.deepEqual(parseKind(kindValue('server')), { classId: 'server', type: '' })
})

test('rubriques : une par classe à types, sans « autre »', () => {
  const g = kindGroups([server, software], (c) => `${c.label} (sans précision)`)
  assert.deepEqual(g.map((x) => x.label), ['Serveur', 'Autres éléments'])
  assert.deepEqual(g[0].options.map((o) => o.label), ['Serveur (sans précision)', 'NAS', 'Hyperviseur'])
  assert.deepEqual(g[1].options, [{ value: 'software|', label: 'Logiciel' }])
})
