import test from 'node:test'
import assert from 'node:assert/strict'
import { formError, formPayload, layoutFields, visibleForm, type FormField } from './forms.ts'

const form: FormField[] = [
  { key: 'kind', label: 'Type', type: 'select', options: ['Portable', 'Autre'], required: true },
  { key: 'why', label: 'Précisez', type: 'text', required: true, show_if: { field: 'kind', op: 'eq', value: 'Autre' } },
  { key: 'deep', label: 'Détail', type: 'text', show_if: { field: 'why', op: 'set' } },
  { key: 'qty', label: 'Quantité', type: 'number', default: 1, min: 1, max: 5 },
  { key: 'code', label: 'Code', type: 'text', pattern: '[A-Z]{3}', pattern_help: 'trois majuscules' },
  { key: 'ok', label: 'J’accepte', type: 'bool', required: true },
]

test('un champ masqué ne bloque pas et n’est pas envoyé', () => {
  const data = { kind: 'Portable', why: 'vieux texte', deep: 'reste' }
  assert.deepEqual(visibleForm(form, data).map((f) => f.key), ['kind', 'qty', 'code', 'ok'], 'un champ dépendant d’un champ masqué est masqué')
  assert.equal(formError(form, data), '')
  assert.deepEqual(formPayload(form, data), { kind: 'Portable', qty: 1, ok: false })
})

test('contrôles', () => {
  assert.match(formError(form, {}), /Type.*obligatoire/)
  assert.match(formError(form, { kind: 'Autre' }), /Précisez/)
  assert.match(formError(form, { kind: 'Portable', qty: 9 }), /entre 1 et 5/)
  assert.match(formError(form, { kind: 'Portable', code: 'ABCD' }), /trois majuscules/)
})

test('champs personnalisés : type, catégorie, sections', () => {
  const cfg = {
    categories: [{ key: 'reseau' }, { key: 'vpn', parent: 'reseau' }],
    fields: [
      { key: 'a', label: 'A', type: 'text' },
      { key: 'b', label: 'B', type: 'text', types: ['request'] },
      { key: 'c', label: 'C', type: 'text', categories: ['reseau'] },
      { key: 'd', label: 'D', type: 'text' },
      { key: 'z', label: 'Z', type: 'text', archived: true },
    ],
    sections: [{ key: 's', label: 'Réseau', fields: ['c', 'a'], columns: 1 }, { key: 'h', label: 'Masquée', fields: ['d'], show_if: { field: 'impact', op: 'eq', value: '1' } }],
  }
  const keys = (type: string, path: string[], facts = {}) => layoutFields(cfg, type, path, facts).map((g) => `${g.key}:${g.fields.map((f) => f.key)}`)
  assert.deepEqual(keys('incident', ['vpn', 'reseau']), ['s:c,a'], 'un champ de section masquée ne réapparaît pas ailleurs')
  assert.deepEqual(keys('request', [], { impact: 1 }), ['s:a', 'h:d', '_:b'])
})
