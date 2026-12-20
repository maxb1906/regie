import { test } from 'node:test'
import assert from 'node:assert/strict'
import { demoScene } from '../demo.ts'
import type { StudioDevice, StudioScene } from '../types.ts'
import {
  cableAction, cableLabel, catalogue, connections, countsForForm, faceChanged, faceToSave, familyOf, liveTotals,
  manualFace, matches, networkPorts, orphanedCables, parseCount, portCounts, portNumber,
} from './model.ts'

const dev = (id: string) => demoScene.devices.find((d) => d.id === id)!
const cab = (id: string) => demoScene.cables.find((c) => c.id === id)!

test('la famille suit la forme, sinon la classe', () => {
  assert.deepEqual(['switch', 'nas', 'ups', 'printer', 'mini'].map((id) => familyOf(dev(id))), ['network', 'systems', 'power', 'other', 'systems'])
  const vague = (class_id: string): StudioDevice => ({ ...dev('printer'), class_id, face: { ...dev('printer').face, form: 'generic' } })
  assert.deepEqual(['network', 'server', 'peripheral'].map((c) => familyOf(vague(c))), ['network', 'systems', 'other'])
})

test('la recherche ignore accents et casse, et exige tous les mots', () => {
  assert.ok(matches('ETAGE borne', 'Borne Wi-Fi étage'))
  assert.ok(matches('  ', 'x'))
  assert.ok(!matches('borne cave', 'Borne Wi-Fi étage'))
})

test('le catalogue ne garde que les appareils à placer et compte par famille', () => {
  const all = catalogue(demoScene.devices, '', 'all')
  assert.deepEqual(all.items.map((d) => d.id), ['ap', 'printer'])
  assert.deepEqual(all.counts, { all: 2, network: 1, systems: 0, power: 0, other: 1 })
  const net = catalogue(demoScene.devices, '192.0.2', 'network')
  assert.deepEqual(net.items.map((d) => d.id), ['ap'])
  assert.equal(net.counts.all, 2)
  const none = catalogue(demoScene.devices, 'introuvable', 'all')
  assert.deepEqual([none.waiting, none.counts.all, none.items.length], [2, 0, 0])
})

test('le bandeau totalise les appareils placés', () => {
  const t = liveTotals(demoScene)
  assert.deepEqual([t.placed, t.waiting], [8, 2])
  assert.deepEqual([t.online, t.tracked, t.alerts, t.incidents], [1, 2, 1, 1])
  // 18 + 45 + 180 + 12 W ; seul le mini PC manque : panneau, onduleur et multiprise ne comptent pas.
  assert.deepEqual([t.watts, t.noWatts], [255, 1])
  // 12 + 9 + 2 + 3 + 5 + 1 ports réseau ; 6 câbles réseau, soit 12 ports occupés.
  assert.deepEqual(t.ports, { used: 12, total: 32 })
})

test('un câble masqué n’occupe pas son port, un lien actif oui', () => {
  const cables = demoScene.cables.map((c) => ({ ...c, hidden: true }))
  assert.equal(networkPorts([dev('patch')], demoScene.cables).used, 1)
  assert.equal(networkPorts([dev('patch')], cables).used, 0)
  assert.equal(networkPorts([dev('switch')], cables).used, 6)
})

test('une scène vide donne des totaux nuls', () => {
  assert.deepEqual(liveTotals({ racks: [], devices: [], cables: [] }), {
    placed: 0, waiting: 0, online: 0, tracked: 0, alerts: 0, incidents: 0, ports: { used: 0, total: 0 }, watts: 0, noWatts: 0,
  })
})

test('les branchements suivent l’ordre des ports, les masqués en dernier', () => {
  const scene: StudioScene = { ...demoScene, cables: demoScene.cables.map((c) => (c.id === 'net2' ? { ...c, hidden: true } : c)).reverse() }
  const list = connections(scene, dev('switch'))
  assert.deepEqual(list.map((c) => c.cable.id), ['net1', 'net3', 'net4', 'net5', 'net6', 'pow1', 'net2'])
  assert.equal(list[0].other.name, 'Box opérateur')
  assert.equal(list[5].other.portLabel, 'prise1')
})

test('un câble vers un appareil absent de la scène reste lisible', () => {
  const scene: StudioScene = { ...demoScene, devices: demoScene.devices.filter((d) => d.id !== 'nas') }
  assert.equal(cableLabel(scene, cab('net2')), 'SW-BAIE-01 · 2 → Appareil hors de la vue · lan1')
})

test('supprimer un câble saisi, masquer ou réafficher un câble relevé', () => {
  assert.equal(cableAction(cab('net1')), 'delete')
  assert.equal(cableAction(cab('pow1')), 'delete')
  assert.equal(cableAction(cab('net2')), 'hide')
  assert.equal(cableAction({ ...cab('net2'), hidden: true }), 'show')
})

test('le numéro d’un port vient du libellé, de la clé, puis du rang', () => {
  const p = dev('switch').face.ports[0]
  assert.equal(portNumber({ ...p, key: 'x', label: 'Gi1/0/24' }, 0), '24')
  assert.equal(portNumber({ ...p, key: 'wan', label: 'wan' }, 0), 'wan')
  assert.equal(portNumber({ ...p, key: 'eth4', label: 'Port du fond' }, 0), '4')
  assert.equal(portNumber({ ...p, key: 'uplink', label: 'Uplink' }, 2), '3')
})

test('ajouter des ports garde les clés et poursuit la numérotation', () => {
  const base = dev('switch').face
  const next = manualFace(base, 'switch', { ...portCounts(base), rj45: 10, sfp: 2 }, 0)
  const keys = next.ports.map((p) => p.key)
  assert.deepEqual(keys.slice(0, base.ports.length), base.ports.map((p) => p.key))
  assert.deepEqual(next.ports.slice(base.ports.length).map((p) => [p.key, p.label, p.side]), [['gi9', '9', 'front'], ['gi10', '10', 'front'], ['sfp2', 'SFP 2', 'front']])
  assert.equal(next.source, 'manual')
})

test('une clé déjà prise par un autre type de port n’est jamais réutilisée', () => {
  const base = { ...dev('ap').face, ports: [{ ...dev('ap').face.ports[0], key: 'alim1' }] }
  const next = manualFace(base, 'ap', { rj45: 1, sfp: 0, power_in: 1, power_out: 0 }, 0)
  assert.deepEqual(next.ports.map((p) => p.key), ['alim1', 'alim2'])
})

test('retirer des ports commence par la fin et signale les câbles perdus', () => {
  const base = dev('switch').face
  const next = manualFace(base, 'switch', { ...portCounts(base), rj45: 3 }, 0)
  assert.deepEqual(next.ports.map((p) => p.key), ['gi1', 'gi2', 'gi3', 'sfp1', 'alim1'])
  assert.deepEqual(orphanedCables(demoScene, dev('switch'), next).map((c) => c.cable.id), ['net4', 'net5'])
  assert.deepEqual(orphanedCables(demoScene, dev('switch'), null), [])
})

test('une façade saisie ne fige pas l’état relevé des ports', () => {
  const next = manualFace(dev('switch').face, 'firewall', portCounts(dev('switch').face), 0)
  assert.ok(next.ports.every((p) => p.up === null && p.speed_mbps === 0 && p.vlan === null))
  assert.equal(next.ports[0].uplink, true)
})

test('la façade automatique n’est envoyée que si l’opérateur la change', () => {
  const sw = dev('switch').face
  assert.equal(faceToSave(sw, {}), null)
  assert.equal(faceToSave(sw, { form: 'switch', counts: { rj45: 8 } }), null)
  assert.equal(faceToSave(sw, { form: 'router' })?.form, 'router')
  assert.equal(faceToSave(sw, { counts: { rj45: 16 } })?.ports.length, 18)
})

test('une façade manuelle est renvoyée telle quelle, sauf retour à l’automatique', () => {
  const ups = dev('ups').face
  const kept = faceToSave(ups, {})
  assert.deepEqual(kept, ups)
  assert.equal(faceChanged(ups, kept), false)
  assert.equal(faceToSave(ups, { auto: true }), null)
  assert.equal(faceChanged(ups, null), true)
  assert.equal(faceChanged(dev('switch').face, null), false)
  assert.equal(faceChanged(ups, faceToSave(ups, { counts: { power_out: 8 } })), true)
})

test('choisir une forme propose ses ports, sans toucher à ceux qui existent', () => {
  const ap = dev('ap').face
  assert.deepEqual(countsForForm(ap, 'pdu'), { rj45: 1, sfp: 0, power_in: 1, power_out: 6 })
  assert.deepEqual(countsForForm(ap, 'ap'), { rj45: 1, sfp: 0, power_in: 0, power_out: 0 })
  const pdu = faceToSave(ap, { form: 'pdu' })!
  assert.deepEqual(pdu.ports.map((p) => p.key), ['eth1', 'alim1', 'prise1', 'prise2', 'prise3', 'prise4', 'prise5', 'prise6'])
})

test('la saisie d’un nombre distingue vide, valide et invalide', () => {
  assert.equal(parseCount(' ', 100), null)
  assert.equal(parseCount('1 200', 5000), 1200)
  assert.equal(parseCount('0', 10), 0)
  for (const bad of ['-1', '1,5', '12 W', '101']) assert.equal(parseCount(bad, 100), undefined)
})
