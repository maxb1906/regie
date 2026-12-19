import test from 'node:test'
import assert from 'node:assert/strict'
import { addStatus, addTransition, between, edges, entries, removeStatus, renameStatus, setStatus, toggleCell } from './graph.ts'
import { icsDates, minutesLabel, move, parseMinutes, slug, type Workflow } from './model.ts'

const wf = (): Workflow => ({
  label: 'Test',
  statuses: [
    { key: 'neuf', label: 'Neuf', category: 'new', initial: true },
    { key: 'cours', label: 'En cours', category: 'open' },
    { key: 'accord', label: 'En approbation', category: 'waiting', purpose: 'approval', approval: { steps: [], approved_to: 'cours', rejected_to: 'fin' } },
    { key: 'fin', label: 'Fini', category: 'closed', final: true },
  ],
  transitions: [
    { key: 'prendre', label: 'Prendre', from: ['neuf'], to: 'cours' },
    { key: 'clore', label: 'Clore', from: ['*'], to: 'fin' },
    { key: 'menu', label: 'En cours', from: ['fin'], to: 'cours', menu: true },
  ],
  layout: { neuf: { x: 0, y: 0 } },
})

test('ajouter un statut : clé tirée du libellé, unique', () => {
  const a = addStatus(wf(), 'En cours', 'open', { x: 5, y: 6 })
  assert.equal(a.key, 'en_cours')
  assert.equal(addStatus(a.w, 'En cours', 'open').key, 'en_cours_2')
  assert.deepEqual(a.w.layout!.en_cours, { x: 5, y: 6 })
  assert.equal(addStatus({ label: '', statuses: [], transitions: [] }, 'Début', 'new').w.statuses[0].initial, true)
})

test('un seul statut initial', () => {
  const w = setStatus(wf(), 'cours', { initial: true })
  assert.deepEqual(w.statuses.filter((s) => s.initial).map((s) => s.key), ['cours'])
})

test('retirer un statut retire ce qui y mène et ses positions', () => {
  const w = removeStatus(wf(), 'cours')
  assert.deepEqual(w.transitions.map((t) => t.key), ['clore'])
  assert.equal(w.statuses.find((s) => s.key === 'accord')!.approval!.approved_to, undefined)
  assert.deepEqual(removeStatus(wf(), 'neuf').layout, {})
  assert.deepEqual(removeStatus(wf(), 'neuf').transitions.map((t) => t.key), ['clore', 'menu'], 'une transition sans départ disparaît')
})

test('renommer la clé d’un statut neuf suit tous les renvois', () => {
  const w = renameStatus(wf(), 'cours', 'atelier')
  assert.deepEqual(w.transitions.map((t) => [t.from, t.to]), [[['neuf'], 'atelier'], [['*'], 'fin'], [['fin'], 'atelier']])
  assert.equal(w.statuses[2].approval!.approved_to, 'atelier')
  assert.deepEqual(renameStatus(wf(), 'neuf', 'debut').layout, { debut: { x: 0, y: 0 } })
})

test('matrice : cocher, prolonger, décocher', () => {
  const w = wf()
  assert.equal(toggleCell(w, 'neuf', 'fin').blocked, true, '« depuis tout statut » ne se décoche pas case par case')
  const on = toggleCell(w, 'neuf', 'accord')
  assert.equal(between(on.w, 'neuf', 'accord').length, 1)
  const two = toggleCell(on.w, 'cours', 'accord')
  assert.equal(two.key, on.key, 'la transition existante est prolongée')
  assert.deepEqual(between(two.w, 'cours', 'accord')[0].from, ['neuf', 'cours'])
  const off = toggleCell(toggleCell(two.w, 'neuf', 'accord').w, 'cours', 'accord')
  assert.deepEqual(off.w.transitions, w.transitions)
})

test('une transition « depuis tout statut » n’interrompt pas une approbation', () => {
  assert.equal(between(wf(), 'accord', 'fin').length, 0)
  assert.equal(between(wf(), 'cours', 'fin').length, 1)
  assert.equal(between(wf(), 'fin', 'fin').length, 0)
})

test('flèches : couples regroupés, menu sur demande, issues d’approbation', () => {
  const e = edges(addTransition(wf(), 'neuf', 'cours').w)
  assert.deepEqual(e.map((x) => [x.id, x.label, x.kind]), [
    ['neuf>cours', 'Prendre / En cours', 'button'],
    ['accord>cours!', 'Approuvé', 'outcome'],
    ['accord>fin!', 'Refusé', 'outcome'],
  ])
  assert.ok(edges(wf(), true).some((x) => x.id === 'fin>cours' && x.kind === 'menu'))
  assert.deepEqual(Object.keys(entries(wf())), ['fin'])
})

test('clés, ordre et durées', () => {
  assert.equal(slug('  Élément à vérifier ! '), 'element_a_verifier')
  assert.equal(slug('Cœur'), 'coeur')
  assert.equal(slug('2e niveau'), 'c_2e_niveau')
  assert.equal(slug('', ['c']), 'c_2')
  assert.deepEqual(move(['a', 'b', 'c'], 0, 2), ['b', 'c', 'a'])
  assert.deepEqual(move(['a', 'b'], 0, 5), ['a', 'b'])
  assert.deepEqual([minutesLabel(90), minutesLabel(45), minutesLabel(1440), minutesLabel(0)], ['1 h 30', '45 min', '24 h', '—'])
  assert.deepEqual(['4h', '1h30', '90', '45 min', '1,5 h', '', 'abc'].map(parseMinutes), [240, 90, 90, 45, 90, 0, null])
})

test('iCal : journées entières, plages et lignes repliées', () => {
  const ics = ['BEGIN:VEVENT', 'DTSTART;VALUE=DATE:20261224', 'DTEND;VALUE=DATE:20261227', 'END:VEVENT', 'BEGIN:VEVENT', 'DTSTART;VALUE=DA', ' TE:20270515', 'END:VEVENT', 'BEGIN:VEVENT', 'DTSTART:20261201T090000Z', 'END:VEVENT'].join('\r\n')
  assert.deepEqual(icsDates(ics), ['2026-12-24', '2026-12-25', '2026-12-26', '2027-05-15'])
  assert.deepEqual(icsDates('bonjour'), [])
})
