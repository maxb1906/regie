import { test } from 'node:test'
import assert from 'node:assert/strict'
import { demoScene } from '../demo.ts'
import type { Op } from './history.ts'
import { applyOp, overlay, pendingId, stillPending } from './optimistic.ts'
import type { Pending } from './optimistic.ts'

const move: Op = { type: 'place', ci: 'ap', label: 'AP', from: null, to: { zone: 'bench', x: 1200 } }
const link: Op = { type: 'connect', layer: 'network', id: '', a: { ci: 'switch', port: 'gi6' }, b: { ci: 'box', port: 'wan' }, note: 'n', label: 'x' }

test('applyOp : placement, câble créé, supprimé, masqué', () => {
  const placed = applyOp(demoScene, move, 1)
  assert.deepEqual(placed.devices.find((d) => d.id === 'ap')?.placement, { zone: 'bench', x: 1200 })
  assert.equal(placed.cables, demoScene.cables)

  const linked = applyOp(demoScene, link, 7)
  const c = linked.cables[linked.cables.length - 1]
  assert.equal(c.id, pendingId(7))
  assert.equal(c.media, 'copper') // un seul bout en SFP
  assert.equal(c.note, 'n')
  assert.equal(applyOp(demoScene, { ...link, id: 'real' }, 7).cables.at(-1)?.id, 'real')

  const fiber = applyOp(demoScene, { ...link, a: { ci: 'switch', port: 'sfp1' }, b: { ci: 'server', port: 'sfp1' } }, 1)
  assert.equal(fiber.cables.at(-1)?.media, 'fiber')

  const power = applyOp(demoScene, { ...link, layer: 'power', a: { ci: 'pdu', port: 'prise3' }, b: { ci: 'mini', port: 'alim1' } }, 2)
  assert.equal(power.cables.at(-1)?.media, 'power')
  assert.equal(power.cables.at(-1)?.layer, 'power')

  const gone = applyOp(demoScene, { ...link, type: 'disconnect', id: 'net1' }, 3)
  assert.ok(!gone.cables.some((x) => x.id === 'net1'))
  const hidden = applyOp(demoScene, { type: 'hide', id: 'net2', hidden: true, label: 'x' }, 4)
  assert.equal(hidden.cables.find((x) => x.id === 'net2')?.hidden, true)
  // La scène d'origine n'est jamais modifiée.
  assert.equal(demoScene.devices.find((d) => d.id === 'ap')?.placement, null)
})

test('un geste reste affiché jusqu’à une lecture commencée après sa fin', () => {
  const p: Pending[] = [{ n: 1, op: move, settled: null }, { n: 2, op: link, settled: 3 }]
  assert.equal(stillPending(p, 99).length, 1) // le geste en cours reste toujours
  assert.equal(stillPending(p, 3).length, 2) // lecture n° 3 : commencée avant la fin du geste 2
  assert.deepEqual(stillPending(p, 4).map((x) => x.n), [1])
})

test('overlay : sans geste, la même scène (même objet)', () => {
  assert.equal(overlay(demoScene, [], 0), demoScene)
  assert.equal(overlay(demoScene, [{ n: 1, op: move, settled: 0 }], 1), demoScene)
  const s = overlay(demoScene, [{ n: 1, op: move, settled: null }, { n: 2, op: link, settled: null }], 0)
  assert.ok(s.devices.find((d) => d.id === 'ap')?.placement)
  assert.equal(s.cables.length, demoScene.cables.length + 1)
})
