// Lancer : node --test web/src/app/modules.test.ts
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { matchNav } from './modules.ts'

const items = [{ path: '' }, { path: 'machines' }, { path: 'tickets' }, { path: 'tickets/catalog' }, { path: 'cmdb' }, { path: 'cmdb/contacts' }]
const m = (p: string) => matchNav(items, p)?.path

test('accueil', () => assert.equal(m('/'), ''))
test('page simple', () => assert.equal(m('/machines'), 'machines'))
test('fiche détaillée → page parente', () => assert.equal(m('/machines/abc'), 'machines'))
test('le plus long préfixe gagne', () => assert.equal(m('/tickets/catalog'), 'tickets/catalog'))
test('fiche ticket → Tickets', () => assert.equal(m('/tickets/42'), 'tickets'))
test('fiche contact → Contacts', () => assert.equal(m('/cmdb/contacts/7'), 'cmdb/contacts'))
test('fiche CI → CMDB', () => assert.equal(m('/cmdb/ci/7'), 'cmdb'))
test('préfixe par segment entier seulement', () => assert.equal(m('/machinesX'), undefined))
test('barre finale tolérée', () => assert.equal(m('/machines/'), 'machines'))
test('page hors menu', () => assert.equal(m('/account'), undefined))
