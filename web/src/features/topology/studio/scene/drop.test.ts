import { test } from 'node:test'
import assert from 'node:assert/strict'
import { demoScene } from '../demo.ts'
import { BENCH_SIZE, U_MM, sceneGeometry } from '../geometry.ts'
import type { Placement, StudioDevice, StudioScene } from '../types.ts'
import { dropState, firstFreeBench, nudge, placeText, samePlace } from './drop.ts'

const g = sceneGeometry(demoScene)
const dev = (id: string, s: StudioScene = demoScene): StudioDevice => s.devices.find((d) => d.id === id)!
const rack = g.racks.rack
/** Centre d'un appareil de `height` U dont le U du bas est u. */
const rackCenter = (u: number, height: number) => ({ x: rack.x + rack.w / 2, y: rack.y + rack.h - (u - 1 + height / 2) * U_MM })

test('baie : place libre acceptée, aimantée au U, avec son texte', () => {
  const ap = dev('ap')
  const s = dropState({ x: rackCenter(7, 1).x + 3, y: rackCenter(7, 1).y + 10 }, ap, g, demoScene)
  assert.deepEqual(s.place, { zone: 'rack', rack_id: 'rack', u: 7, height: 1 })
  assert.equal(s.ok, true)
  assert.equal(s.same, false)
  assert.equal(s.text, 'Baie principale, U 7')
})

test('baie : U occupés refusés, en nommant l’occupant', () => {
  const s = dropState(rackCenter(11, 1), dev('ap'), g, demoScene)
  assert.equal(s.ok, false)
  assert.ok(s.place)
  assert.equal(s.text, 'Occupé par SW-BAIE-01')
  // Le serveur (2U) posé sur le NAS (U 4-5) : refusé.
  assert.equal(dropState(rackCenter(5, 2), dev('server'), g, demoScene).text, 'Occupé par NAS-01')
})

test('baie : dépasser en haut est refusé avec un message clair', () => {
  const s = dropState({ x: rack.x + rack.w / 2, y: rack.y + 5 }, dev('server'), g, demoScene)
  assert.equal(s.place, null)
  assert.equal(s.ok, false)
  assert.equal(s.text, 'Dépasse de la baie')
})

test('reposer un appareil à sa place : accepté mais rien à enregistrer', () => {
  const s = dropState(rackCenter(4, 2), dev('nas'), g, demoScene)
  assert.equal(s.ok, true)
  assert.equal(s.same, true)
})

test('plan de travail : place libre, occupée, et hors zone', () => {
  const free = dropState({ x: g.bench.x + 1300, y: g.bench.y - 20 }, dev('ap'), g, demoScene)
  assert.equal(free.ok, true)
  assert.equal(free.text, 'Plan de travail')
  const taken = dropState({ x: g.bench.x + 600, y: g.bench.y - 20 }, dev('ap'), g, demoScene)
  assert.equal(taken.ok, false)
  assert.equal(taken.text, 'Occupé par Onduleur')
  const out = dropState({ x: 5, y: 5 }, dev('ap'), g, demoScene)
  assert.equal(out.place, null)
  assert.equal(out.text, 'Hors d’une baie et du plan de travail')
  // Hors zone, la boîte reste sous le pointeur, à la taille du plan de travail.
  assert.equal(out.rect.w, BENCH_SIZE.ap.w)
  assert.equal(out.rect.x + out.rect.w / 2, 5)
})

test('samePlace et placeText', () => {
  const r = (u: number): Placement => ({ zone: 'rack', rack_id: 'rack', u, height: 1 })
  assert.equal(samePlace(r(1), r(1)), true)
  assert.equal(samePlace(r(1), r(2)), false)
  assert.equal(samePlace(null, null), true)
  assert.equal(samePlace(null, r(1)), false)
  assert.equal(samePlace({ zone: 'bench', x: 10 }, r(1)), false)
  assert.equal(samePlace({ zone: 'bench', x: 10 }, { zone: 'bench', x: 10 }), true)
  assert.equal(placeText(demoScene, { zone: 'rack', rack_id: 'rack', u: 4, height: 2 }), 'Baie principale, U 4 à 5')
})

test('firstFreeBench : première place libre, valide pour fits', async () => {
  const { fits } = await import('../geometry.ts')
  const p = firstFreeBench(demoScene, dev('ap'))
  assert.equal(p.zone, 'bench')
  assert.ok(fits(demoScene, 'ap', p))
  const empty: StudioScene = { ...demoScene, devices: demoScene.devices.map((d) => ({ ...d, placement: null })) }
  assert.deepEqual(firstFreeBench(empty, dev('ap', empty)), { zone: 'bench', x: 0 })
})

test('nudge : un U, un pas de plan de travail, jamais hors zone', () => {
  assert.deepEqual(nudge(demoScene, dev('nas'), 'up'), { zone: 'rack', rack_id: 'rack', u: 5, height: 2 })
  assert.deepEqual(nudge(demoScene, dev('server'), 'down'), null)
  assert.deepEqual(nudge(demoScene, dev('patch'), 'up'), null)
  assert.equal(nudge(demoScene, dev('nas'), 'left'), null)
  assert.deepEqual(nudge(demoScene, dev('mini'), 'right'), { zone: 'bench', x: 390 })
  assert.deepEqual(nudge(demoScene, dev('box'), 'left'), null)
  assert.equal(nudge(demoScene, dev('ap'), 'up'), null)
})
