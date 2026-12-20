// Tests de la mise en page des façades (1.7). Lancer avec node --test.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { demoScene } from '../demo.ts'
import { BENCH_SIZE, RACK_UNITS, RACK_W, U_MM, portRects, sceneGeometry, type Rect } from '../geometry.ts'
import type { FaceForm, PortMedia, Side, StudioDevice, StudioPort } from '../types.ts'
import { cells, countLabel, deviceTitle, faceLayout, fitName, fitText, hatch, isDimmed, portNumber, portTitle, statusRow, textWidth } from './layout.ts'

const port = (p: Partial<StudioPort>): StudioPort => ({
  key: 'p1', label: '', side: 'front', media: 'rj45', up: null, speed_mbps: 0, vlan: null, uplink: false, ...p,
})
const inside = (a: Rect, b: Rect) =>
  a.x >= b.x - 1e-6 && a.y >= b.y - 1e-6 && a.x + a.w <= b.x + b.w + 1e-6 && a.y + a.h <= b.y + b.h + 1e-6
const overlap = (a: Rect, b: Rect) =>
  a.x < b.x + b.w - 1e-6 && b.x < a.x + a.w - 1e-6 && a.y < b.y + b.h - 1e-6 && b.y < a.y + a.h - 1e-6

test('un nom court reste entier, un nom long finit par une ellipse et tient', () => {
  assert.equal(fitText('SW-01', 100, 12), 'SW-01')
  const cut = fitText('SRV-PRODUCTION-PARIS-01', 80, 12)
  assert.match(cut, /^SRV-.*…$/)
  assert.ok(textWidth(cut, 12) <= 80)
  assert.equal(fitText('SRV-01', 3, 12), '')
})

test('le nom est réduit avant d’être tronqué', () => {
  assert.equal(fitName('NAS', 200, 13, 8).size, 13)
  const reduced = fitName('Panneau de brassage', 110, 13, 8)
  assert.equal(reduced.text, 'Panneau de brassage')
  assert.ok(reduced.size < 13)
  const cut = fitName('Commutateur du deuxième étage, aile nord', 110, 13, 8)
  assert.equal(cut.size, 8)
  assert.ok(cut.text.endsWith('…'))
})

test('repère court des ports', () => {
  assert.equal(portNumber(port({ label: 'Gi1/0/24' })), '24')
  assert.equal(portNumber(port({ label: 'SFP 1' })), '1')
  assert.equal(portNumber(port({ label: 'wan' })), 'wan')
  assert.equal(portNumber(port({ label: 'management' })), '')
  assert.equal(portNumber(port({ key: 'eth2', label: '' })), '2')
  assert.equal(portNumber(port({ label: 'if10101' })), '')
})

test('infobulle d’un port : nom, état, débit, VLAN', () => {
  assert.equal(portTitle(port({ label: '5', up: true, speed_mbps: 1000, vlan: 20, uplink: true })),
    'Port 5 · actif · 1 Gbit/s · VLAN 20 · liaison montante')
  assert.equal(portTitle(port({ label: 'eth1', up: false, speed_mbps: 100 })), 'eth1 · inactif · 100 Mbit/s · VLAN inconnu')
  assert.equal(portTitle(port({ label: 'eth1' })), 'eth1 · état inconnu · débit inconnu · VLAN inconnu')
  assert.equal(portTitle(port({ label: 'alim1', media: 'power_in' })), 'alim1 · entrée d’alimentation')
})

test('calques : chacun estompe les ports de l’autre', () => {
  assert.ok(isDimmed('power_in', 'network') && isDimmed('power_out', 'network'))
  assert.ok(isDimmed('rj45', 'power') && isDimmed('sfp', 'power'))
  assert.ok(!isDimmed('rj45', 'network') && !isDimmed('power_in', 'power'))
  assert.ok(!isDimmed('rj45', 'both') && !isDimmed('power_out', 'both'))
})

test('infobulle d’un appareil et compteur', () => {
  const nas = demoScene.devices.find((d) => d.id === 'nas')!
  assert.equal(deviceTitle(nas, false), 'NAS-01 · NAS · 192.0.2.10 · 1 alerte')
  const server = demoScene.devices.find((d) => d.id === 'server')!
  assert.equal(deviceTitle(server, true), 'SRV-01 · Serveur · 192.0.2.20 · perdu dans la simulation · en ligne · 1 incident')
  assert.equal(countLabel(7), '7')
  assert.equal(countLabel(140), '99+')
})

test('seconde ligne : rien ne dépasse ni ne se chevauche, les pastilles restent', () => {
  for (const width of [32, 48, 52, 70, 110, 180]) for (const mark of ['', 'Perdu', 'Hors ligne']) {
    for (const alerts of [0, 2, 240]) for (const incidents of [0, 12, 120]) {
      const row = statusRow({ alerts, incidents, ip: '192.168.100.200' }, mark, width, 7.5)
      assert.equal(row.badges.length, Number(alerts > 0) + Number(incidents > 0))
      let x = row.mark.w
      for (const b of row.badges) {
        assert.ok(b.x >= x, `${width} ${mark} ${alerts} ${incidents}`)
        x = b.x + b.w
      }
      if (row.ip.text) assert.ok(row.ip.x >= x && row.ip.x + textWidth(row.ip.text, 7.5) <= width + 1e-6)
      assert.ok(x <= width, `${width} ${mark} ${alerts} ${incidents} : ${x}`)
    }
  }
  assert.equal(statusRow({ alerts: 0, incidents: 0, ip: '' }, 'Hors ligne', 110, 8).mark.text, 'Hors ligne')
  assert.equal(statusRow({ alerts: 0, incidents: 0, ip: '' }, 'Hors ligne', 40, 8).mark.text, '')
})

const forms = Object.keys(BENCH_SIZE) as FaceForm[]
const media: PortMedia[] = ['rj45', 'sfp', 'power_in', 'power_out']
const base = demoScene.devices[0]

test('nom, décor et ports ne se chevauchent jamais et restent dans la boîte', () => {
  for (const form of forms) for (const n of [0, 1, 6, 24, 52]) for (const side of ['front', 'rear'] as Side[]) {
    const ports = Array.from({ length: n }, (_, i) => port({ key: `p${i}`, side, media: media[Math.floor((i * 4) / n)] }))
    const bench: Rect = { x: 900, y: 300, ...BENCH_SIZE[form] }
    const cases: [StudioDevice, Rect][] = [[{ ...base, face: { form, ports, bays: 4, source: 'manual' }, placement: { zone: 'bench', x: 0 } }, bench]]
    for (const height of new Set([1, RACK_UNITS[form]])) {
      cases.push([{ ...cases[0][0], placement: { zone: 'rack', rack_id: 'r', u: 1, height } }, { x: 260, y: 40, w: RACK_W, h: height * U_MM }])
    }
    for (const [d, box] of cases) {
      const l = faceLayout(d, box, side)
      const name = `${form} ${n} ${side} ${d.placement!.zone} ${box.h}`
      assert.ok(l.label.w > 20 && inside(l.label, box), `nom : ${name}`)
      if (l.decor) assert.ok(inside(l.decor, l.body) && !overlap(l.decor, l.label), `décor : ${name}`)
      for (const r of portRects(d, box, side).values()) {
        assert.ok(!overlap(r, l.label), `nom sur un port : ${name}`)
        assert.ok(inside(r, l.body), `port sur une oreille : ${name}`)
        if (l.decor) assert.ok(!overlap(r, l.decor), `décor sur un port : ${name}`)
      }
    }
  }
})

test('les appareils de la scène de démonstration ont tous un nom lisible', () => {
  const g = sceneGeometry(demoScene)
  for (const d of demoScene.devices) {
    const box = g.devices[d.id]
    if (!box) continue
    for (const side of ['front', 'rear'] as Side[]) {
      const l = faceLayout(d, box, side)
      assert.ok(fitName(d.label, l.label.w - 8, 13, 8).text.length >= 5, `${d.id} ${side}`)
    }
  }
})

test('baies de disques : le compte y est, sans débordement ni chevauchement', () => {
  const area = { x: 10, y: 20, w: 300, h: 70 }
  for (const n of [0, 1, 2, 5, 8, 24, 60]) {
    const list = cells(area, n, 4)
    assert.equal(list.length, n)
    list.forEach((a, i) => {
      assert.ok(inside(a, area))
      for (const b of list.slice(i + 1)) assert.ok(!overlap(a, b))
    })
  }
})

test('hachures : segments à 45° dans le rectangle', () => {
  const r = { x: 5, y: 7, w: 100, h: 40 }
  const segs = hatch(r, 12).split('M').slice(1).map((s) => s.split(/[L ]/).map(Number))
  assert.ok(segs.length > 5)
  for (const [x0, y0, x1, y1] of segs) {
    assert.ok(Math.abs(x1 - x0 + (y1 - y0)) < 0.05)
    for (const [x, y] of [[x0, y0], [x1, y1]]) assert.ok(x >= 5 && x <= 105 && y >= 7 && y <= 47)
  }
})
