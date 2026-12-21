import { test } from 'node:test'
import assert from 'node:assert/strict'
import { demoScene } from '../demo.ts'
import { sceneGeometry } from '../geometry.ts'
import { stableGeometry } from './stable.ts'

test('une boîte inchangée garde le même objet, une boîte déplacée change', () => {
  const before = sceneGeometry(demoScene)
  const moved = { ...demoScene, devices: demoScene.devices.map((d) => (d.id === 'mini' ? { ...d, placement: { zone: 'bench' as const, x: 1200 } } : d)) }
  const after = stableGeometry(before, sceneGeometry(moved))
  assert.equal(after.devices.switch, before.devices.switch)
  assert.equal(after.racks.rack, before.racks.rack)
  assert.notEqual(after.devices.mini, before.devices.mini)
  assert.equal(after.devices.mini.x, sceneGeometry(moved).devices.mini.x)
  assert.equal(stableGeometry(null, before), before)
})
