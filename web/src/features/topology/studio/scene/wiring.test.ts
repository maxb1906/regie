import { test } from 'node:test'
import assert from 'node:assert/strict'
import { demoScene } from '../demo.ts'
import type { StudioScene } from '../types.ts'
import { candidates, canStart, cableAt, checkPair, isWirable, wiringIndex } from './wiring.ts'

const ix = wiringIndex(demoScene)
const e = (ci: string, port: string) => ({ ci, port })
const reason = (r: ReturnType<typeof checkPair>) => (r.ok ? '' : r.reason)

test('réseau avec réseau, sur deux ports libres', () => {
  const r = checkPair(ix, e('switch', 'gi6'), e('nas', 'lan2'))
  assert.deepEqual(r, { ok: true, layer: 'network', a: e('switch', 'gi6'), b: e('nas', 'lan2'), reshow: null })
  // RJ45 et SFP se relient (module, convertisseur).
  assert.equal(checkPair(ix, e('server', 'eth2'), e('box', 'wan')).ok, true)
})

test('alimentation : la source passe en a, quel que soit le premier clic', () => {
  const one = checkPair(ix, e('pdu', 'prise3'), e('mini', 'alim1'))
  const two = checkPair(ix, e('mini', 'alim1'), e('pdu', 'prise3'))
  for (const r of [one, two]) assert.deepEqual(r, { ok: true, layer: 'power', a: e('pdu', 'prise3'), b: e('mini', 'alim1'), reshow: null })
})

test('types incompatibles refusés', () => {
  assert.match(reason(checkPair(ix, e('switch', 'gi6'), e('mini', 'alim1'))), /réseau/)
  assert.match(reason(checkPair(ix, e('pdu', 'prise3'), e('ups', 'prise4'))), /entrée d’un appareil/)
  const twoInputs = checkPair(ix, e('mini', 'alim1'), e('printer', 'alim1'))
  assert.equal(twoInputs.ok, false)
})

test('même appareil, port pris ou appareil à placer : refusés', () => {
  assert.match(reason(checkPair(ix, e('switch', 'gi6'), e('switch', 'gi7'))), /autre appareil/)
  assert.match(reason(checkPair(ix, e('switch', 'gi6'), e('nas', 'lan1'))), /déjà câblé/)
  assert.match(reason(checkPair(ix, e('ups', 'prise1'), e('mini', 'alim1'))), /déjà câblé/)
  assert.match(reason(checkPair(ix, e('pdu', 'prise3'), e('switch', 'alim1'))), /déjà câblé/)
  assert.match(reason(checkPair(ix, e('switch', 'gi6'), e('ap', 'eth1'))), /Placez d’abord/)
  assert.match(reason(checkPair(ix, e('switch', 'nope'), e('nas', 'lan2'))), /introuvable/)
})

test('port d’un lien sans port connu : jamais proposé', () => {
  const s: StudioScene = {
    ...demoScene,
    devices: demoScene.devices.map((d) => (d.id === 'switch'
      ? { ...d, face: { ...d.face, ports: [...d.face.ports, { key: 'auto1', label: '?', side: 'front', media: 'rj45', up: null, speed_mbps: 0, vlan: null, uplink: false }] } }
      : d)),
  }
  const port = s.devices.find((d) => d.id === 'switch')!.face.ports.find((p) => p.key === 'auto1')!
  assert.equal(isWirable(port), false)
  assert.equal(isWirable({ ...port, key: 'gi1', label: '?' }), false)
  assert.equal(isWirable({ ...port, key: 'auto2', label: '2' }), false)
  assert.equal(isWirable({ ...port, key: 'gi1', label: '1' }), true)
  const sx = wiringIndex(s)
  assert.equal(canStart(sx, e('switch', 'auto1')).ok, false)
  assert.equal(checkPair(sx, e('nas', 'lan2'), e('switch', 'auto1')).ok, false)
  assert.ok(!candidates(sx, e('nas', 'lan2'), s.devices.find((d) => d.id === 'switch')!).includes('auto1'))
})

test('un câble masqué ne prend pas le port ; le même couple se réaffiche au lieu d’être recréé', () => {
  const s: StudioScene = { ...demoScene, cables: demoScene.cables.map((c) => (c.id === 'net2' ? { ...c, hidden: true } : c)) }
  const sx = wiringIndex(s)
  assert.equal(cableAt(sx, e('nas', 'lan1')), null)
  const same = checkPair(sx, e('nas', 'lan1'), e('switch', 'gi2'))
  assert.ok(same.ok && same.reshow?.id === 'net2')
  const other = checkPair(sx, e('nas', 'lan1'), e('switch', 'gi6'))
  assert.ok(other.ok && other.reshow === null)
})

test('candidates : seuls les ports qui termineraient le câble', () => {
  const ups = demoScene.devices.find((d) => d.id === 'ups')!
  assert.deepEqual(candidates(ix, e('mini', 'alim1'), ups), ['prise4', 'prise5', 'prise6'])
  const sw = demoScene.devices.find((d) => d.id === 'switch')!
  assert.deepEqual(candidates(ix, e('nas', 'lan2'), sw), ['gi6', 'gi7', 'gi8'])
  assert.deepEqual(candidates(ix, e('switch', 'gi6'), sw), [])
})
