import { test } from 'node:test'
import assert from 'node:assert/strict'
import { ZOOM_MAX, ZOOM_MIN, fit, keepVisible, toScene, wheelFactor, wheelZooms, zoomLimits, zoomPercent, zoomTo } from './viewport.ts'

const near = (a: number, b: number) => assert.ok(Math.abs(a - b) < 1e-6, `${a} ≠ ${b}`)
const scene = { w: 4000, h: 2000 }
const view = { w: 1000, h: 600 }

test('fit : toute la scène tient, centrée, avec la marge', () => {
  const v = fit(scene, view, 20)
  near(v.k, Math.min(960 / 4000, 560 / 2000))
  near(v.x, (1000 - 4000 * v.k) / 2)
  near(v.y, (600 - 2000 * v.k) / 2)
  // Les quatre coins de la scène sont dans la zone.
  for (const [x, y] of [[0, 0], [4000, 2000]]) {
    const px = x * v.k + v.x, py = y * v.k + v.y
    assert.ok(px >= 0 && px <= view.w && py >= 0 && py <= view.h)
  }
})

test('fit reste dans les bornes absolues, même pour une zone vide', () => {
  assert.equal(fit({ w: 1, h: 1 }, { w: 5000, h: 5000 }).k, ZOOM_MAX)
  assert.equal(fit({ w: 1e9, h: 1e9 }, { w: 10, h: 10 }).k, ZOOM_MIN)
  assert.ok(Number.isFinite(fit({ w: 0, h: 0 }, { w: 0, h: 0 }).k))
})

test('zoomTo garde immobile le point sous le pointeur', () => {
  const lim = { min: 0.01, max: 4 }
  const v = { x: 30, y: -40, k: 0.25 }
  const before = toScene(v, 400, 300)
  const z = zoomTo(v, 0.5, 400, 300, lim)
  near(z.k, 0.5)
  const after = toScene(z, 400, 300)
  near(after.x, before.x)
  near(after.y, before.y)
})

test('zoomTo s’arrête aux bornes et rend la même vue en butée', () => {
  const lim = { min: 0.1, max: 2 }
  const v = { x: 0, y: 0, k: 2 }
  assert.equal(zoomTo(v, 3, 10, 10, lim), v)
  assert.equal(zoomTo({ x: 0, y: 0, k: 1 }, 0.01, 0, 0, lim).k, 0.1)
})

test('molette : en butée, elle laisse défiler la page', () => {
  const lim = { min: 0.1, max: 2 }
  assert.equal(wheelZooms({ x: 0, y: 0, k: 2 }, -100, lim), false)
  assert.equal(wheelZooms({ x: 0, y: 0, k: 2 }, 100, lim), true)
  assert.equal(wheelZooms({ x: 0, y: 0, k: 0.1 }, 100, lim), false)
  assert.equal(wheelZooms({ x: 0, y: 0, k: 1 }, 0, lim), false)
  assert.ok(wheelFactor(-100, 0) > 1)
  assert.ok(wheelFactor(100, 0) < 1)
  near(wheelFactor(3, 1), wheelFactor(48, 0))
  // Un grand cran est borné : pas de saut énorme.
  near(wheelFactor(5000, 0), wheelFactor(120, 0))
})

test('zoomLimits : on peut dézoomer jusqu’à la moitié de « Ajuster »', () => {
  const lim = zoomLimits(scene, view)
  const k = fit(scene, view).k
  near(lim.min, Math.max(ZOOM_MIN, Math.min(k / 2, 0.2)))
  assert.equal(lim.max, ZOOM_MAX)
  assert.equal(zoomPercent(fit(scene, view), scene, view), 100)
})

test('keepVisible : la scène ne sort jamais entièrement de la zone', () => {
  const v = keepVisible({ x: -1e6, y: 1e6, k: 0.5 }, scene, view, 80)
  const right = v.x + scene.w * v.k
  near(right, 80)
  near(v.y, view.h - 80)
  const ok = { x: 10, y: 10, k: 0.5 }
  assert.deepEqual(keepVisible(ok, scene, view), ok)
})
