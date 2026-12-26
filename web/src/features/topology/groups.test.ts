import { test } from 'node:test'
import assert from 'node:assert/strict'
import { clearOf, descendants, fitSize, parentsFirst, pickContainer, resolveParents } from './groups.ts'

test('le choix de l’opérateur l’emporte sur le parent du serveur', () => {
  const present = new Set(['a', 'b', 'z', 'host'])
  const p = resolveParents({ a: 'host', b: 'host' }, { a: 'z', b: '' }, present)
  assert.equal(p.a, 'z')
  assert.equal(p.b, undefined)
  assert.equal(p.host, undefined)
})

test('un parent absent ou une boucle sont ignorés', () => {
  const present = new Set(['a', 'b'])
  const p = resolveParents({ a: 'gone' }, { a: 'b', b: 'a' }, present)
  assert.ok(p.a === undefined || p.b === undefined)
  const q = resolveParents({ a: 'gone' }, {}, present)
  assert.equal(q.a, undefined)
})

test('les parents précèdent leurs enfants', () => {
  const out = parentsFirst([
    { id: 'vm', parentId: 'host' },
    { id: 'host', parentId: 'zone' },
    { id: 'zone' },
  ])
  assert.deepEqual(
    out.map((n) => n.id),
    ['zone', 'host', 'vm'],
  )
})

test('descendants d’un groupe', () => {
  const d = descendants('zone', { host: 'zone', vm: 'host', other: undefined })
  assert.deepEqual([...d].sort(), ['host', 'vm'])
})

test('le groupe le plus intérieur est choisi', () => {
  const boxes = [
    { id: 'zone', x: 0, y: 0, w: 1000, h: 1000 },
    { id: 'host', x: 100, y: 100, w: 300, h: 200 },
  ]
  assert.equal(pickContainer({ x: 150, y: 150 }, boxes, new Set()), 'host')
  assert.equal(pickContainer({ x: 600, y: 600 }, boxes, new Set()), 'zone')
  assert.equal(pickContainer({ x: 150, y: 150 }, boxes, new Set(['host'])), 'zone')
  assert.equal(pickContainer({ x: 2000, y: 0 }, boxes, new Set()), undefined)
})

test('un groupe grandit pour contenir ses enfants, sans rétrécir', () => {
  assert.deepEqual(fitSize({ w: 100, h: 100 }, [{ x: 50, y: 40, w: 190, h: 64 }]), { w: 256, h: 120 })
  assert.deepEqual(fitSize({ w: 500, h: 400 }, [{ x: 0, y: 0, w: 10, h: 10 }]), { w: 500, h: 400 })
})

test('de nouveaux nœuds ne recouvrent pas ceux déjà placés', () => {
  const placed = [{ x: 100, y: 50, w: 190, h: 64 }, { x: 400, y: 200, w: 190, h: 64 }]
  assert.deepEqual(clearOf(placed, [{ x: 1000, y: 0, w: 190, h: 64 }]), { x: 0, y: 0 })
  const fresh = [{ x: 90, y: 40, w: 190, h: 64 }, { x: 500, y: 300, w: 190, h: 64 }]
  assert.deepEqual(clearOf(placed, fresh), { x: 10, y: 304 })
})

test('un hôte non encadré n’est le parent de personne', () => {
  const present = new Set(['host', 'vm', 'lxc', 'z'])
  const frames = new Set(['z'])
  const p = resolveParents({ vm: 'host', lxc: 'host' }, { lxc: 'z' }, present, frames)
  assert.equal(p.vm, undefined)
  assert.equal(p.lxc, 'z')
  // Encadré, il reprend ses invités.
  assert.equal(resolveParents({ vm: 'host' }, {}, present, new Set(['z', 'host'])).vm, 'host')
  // Un ancien choix vers un hôte non encadré ne le transforme pas en boîte.
  assert.equal(resolveParents({}, { vm: 'host' }, present, frames).vm, undefined)
})
