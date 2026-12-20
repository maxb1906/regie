import { test } from 'node:test'
import assert from 'node:assert/strict'
import { demoScene } from './demo.ts'
import {
  BENCH_H, BENCH_MIN_W, BENCH_SIZE, RACK_FRAME, RACK_GAP, RACK_W, U_MM,
  dropTarget, fits, placementRect, portPoint, portRects, rackUnits, sceneGeometry,
} from './geometry.ts'
import type { Rect } from './geometry.ts'
import type { FaceForm, Placement, PortMedia, Side, StudioDevice, StudioPort, StudioScene } from './types.ts'

const g = sceneGeometry(demoScene)
const dev = (id: string): StudioDevice => {
  const d = demoScene.devices.find((x) => x.id === id)
  assert.ok(d, id)
  return d
}
const moved = (id: string, placement: Placement | null, s: StudioScene = demoScene): StudioScene =>
  ({ ...s, devices: s.devices.map((d) => (d.id === id ? { ...d, placement } : d)) })
const rack = (u: number, height = 1, rack_id = 'rack'): Placement => ({ zone: 'rack', rack_id, u, height })
const near = (a: number, b: number) => assert.ok(Math.abs(a - b) < 1e-6, `${a} ≠ ${b}`)
const inside = (p: { x: number; y: number }, r: Rect) => p.x > r.x && p.x < r.x + r.w && p.y > r.y && p.y < r.y + r.h
const center = (r: Rect) => ({ x: r.x + r.w / 2, y: r.y + r.h / 2 })
const withPorts = (d: StudioDevice, n: number, side: Side = 'front', media: PortMedia = 'rj45'): StudioDevice => ({
  ...d,
  face: { ...d.face, ports: Array.from({ length: n }, (_, i): StudioPort => ({ key: `p${i + 1}`, label: '', side, media, up: null, speed_mbps: 0, vlan: null, uplink: false })) },
})

test('la scène de démonstration est complète et cohérente', () => {
  assert.equal(demoScene.racks[0].units, 12)
  assert.equal(demoScene.cables.filter((c) => c.layer === 'network').length, 6)
  assert.equal(demoScene.cables.filter((c) => c.layer === 'power').length, 5)
  assert.equal(demoScene.devices.filter((d) => !d.placement).length, 2)
  const used = new Set<string>()
  for (const c of demoScene.cables) {
    for (const [end, power] of [[c.a, 'power_out'], [c.b, 'power_in']] as const) {
      const p = dev(end.ci).face.ports.find((x) => x.key === end.port)
      assert.ok(p, `${c.id} : port ${end.ci}/${end.port}`)
      if (c.layer === 'power') assert.equal(p.media, power, c.id)
      else assert.ok(p.media === 'rj45' || p.media === 'sfp', c.id)
      const id = `${end.ci}/${end.port}`
      assert.ok(!used.has(id), `${id} porte deux câbles`)
      used.add(id)
    }
  }
  for (const d of demoScene.devices) {
    assert.equal(new Set(d.face.ports.map((p) => p.key)).size, d.face.ports.length, `${d.id} : clés uniques`)
    if (d.placement) assert.ok(fits(demoScene, d.id, d.placement), `${d.id} est bien placé`)
  }
})

test('le U 1 est en bas de la baie, le dernier en haut', () => {
  const r = g.racks.rack
  near(r.h, 12 * U_MM)
  near(r.w, RACK_W)
  const server = g.devices.server // U 1 et 2
  near(server.y + server.h, r.y + r.h)
  near(server.h, 2 * U_MM)
  near(g.devices.patch.y, r.y) // U 12
  assert.ok(server.y > g.devices.nas.y && g.devices.nas.y > g.devices.switch.y)
  for (const id of ['server', 'nas', 'switch', 'patch']) {
    near(g.devices[id].x, r.x)
    near(g.devices[id].w, RACK_W)
  }
})

test('les appareils du plan de travail posent sur sa surface', () => {
  near(g.bench.h, BENCH_H)
  near(g.bench.y + g.bench.h, g.racks.rack.y + g.racks.rack.h + RACK_FRAME) // même sol
  for (const id of ['box', 'mini', 'ups', 'pdu']) {
    const d = dev(id)
    const b = g.devices[id]
    near(b.y + b.h, g.bench.y)
    assert.ok(d.placement?.zone === 'bench')
    near(b.x - g.bench.x, d.placement.x)
    near(b.w, BENCH_SIZE[d.face.form].w)
    near(b.h, BENCH_SIZE[d.face.form].h)
  }
})

test('seuls les appareils placés ont une boîte, et tout tient dans la scène', () => {
  assert.deepEqual(Object.keys(g.devices).sort(), ['box', 'mini', 'nas', 'patch', 'pdu', 'server', 'switch', 'ups'])
  const tall = sceneGeometry({
    racks: [{ id: 'rack', label: '', units: 4, site_id: null }, { id: 'b', label: '', units: 47, site_id: null }],
    devices: demoScene.devices, // la baie raccourcie laisse dépasser des appareils
    cables: [],
  })
  for (const s of [g, tall]) {
    for (const r of [...Object.values(s.racks), s.bench, ...Object.values(s.devices)]) {
      assert.ok(r.x >= 0 && r.y >= 0 && r.x + r.w <= s.width && r.y + r.h <= s.height)
    }
  }
  near(tall.racks.b.x - tall.racks.rack.x, RACK_W + RACK_GAP)
  near(tall.racks.b.y + tall.racks.b.h, tall.racks.rack.y + tall.racks.rack.h)
  assert.ok(!('switch' in sceneGeometry(moved('switch', rack(1, 1, 'disparue'))).devices))
  const empty = sceneGeometry({ racks: [], devices: [], cables: [] })
  near(empty.bench.w, BENCH_MIN_W)
  near(empty.bench.x, RACK_GAP)
})

test('le plan de travail s’élargit quand un appareil va plus loin', () => {
  const wide = sceneGeometry(moved('pdu', { zone: 'bench', x: 3000 }))
  assert.ok(wide.bench.w > 3000 + BENCH_SIZE.pdu.w)
  near(wide.width, wide.bench.x + wide.bench.w + RACK_GAP)
})

test('fits refuse un chevauchement en baie et sur le plan de travail', () => {
  assert.ok(!fits(demoScene, 'switch', rack(1)))
  assert.ok(!fits(demoScene, 'switch', rack(2)), 'le serveur occupe deux U')
  assert.ok(fits(demoScene, 'switch', rack(3)), 'bord à bord entre serveur et NAS')
  assert.ok(!fits(demoScene, 'switch', rack(3, 2)), 'trop haut pour le trou')
  assert.ok(fits(demoScene, 'ap', rack(6)), 'un CI à placer')

  assert.ok(!fits(demoScene, 'mini', { zone: 'bench', x: 40 }))
  assert.ok(!fits(demoScene, 'mini', { zone: 'bench', x: 279 }))
  assert.ok(fits(demoScene, 'mini', { zone: 'bench', x: 40 + BENCH_SIZE.router.w }), 'bord à bord')
  assert.ok(!fits(demoScene, 'mini', { zone: 'bench', x: 540 - BENCH_SIZE.mini.w + 1 }))
  assert.ok(fits(demoScene, 'mini', { zone: 'bench', x: 540 - BENCH_SIZE.mini.w }))
  assert.ok(fits(demoScene, 'mini', { zone: 'bench', x: 5000 }), 'le plan s’élargit')
})

test('fits accepte un appareil sur sa propre place', () => {
  assert.ok(fits(demoScene, 'server', rack(1, 2)))
  assert.ok(fits(demoScene, 'server', rack(2, 2)), 'décalé d’un U sur lui-même')
  assert.ok(fits(demoScene, 'ups', { zone: 'bench', x: 550 }))
})

test('fits refuse une place invalide', () => {
  for (const p of [rack(0), rack(13), rack(12, 2), rack(6, 0), rack(6.5), rack(6, 1, 'inconnue')]) {
    assert.ok(!fits(demoScene, 'ap', p), JSON.stringify(p))
  }
  for (const x of [-1, 0.5, NaN]) assert.ok(!fits(demoScene, 'ap', { zone: 'bench', x }), String(x))
  assert.ok(!fits(demoScene, 'inconnu', rack(6)))
})

test('dropTarget aimante au U', () => {
  for (const [id, b] of Object.entries(g.devices)) {
    assert.deepEqual(dropTarget(center(b), dev(id), g, demoScene), dev(id).placement, `${id} lâché sur place n'a pas bougé`)
  }
  const r = g.racks.rack
  const bottom = r.y + r.h
  for (const dy of [0.05, 0.5, 0.95]) {
    assert.deepEqual(dropTarget({ x: r.x + 10, y: bottom - (5 + dy) * U_MM }, dev('ap'), g, demoScene), rack(6))
  }
  // Deux U : le centre s'aimante à la limite entre deux U.
  assert.deepEqual(dropTarget({ x: r.x, y: bottom - 7.3 * U_MM }, dev('server'), g, demoScene), rack(7, 2))
  // Une place occupée est rendue, et refusée par fits.
  const taken = dropTarget(center(g.devices.server), dev('switch'), g, demoScene)
  assert.ok(taken && !fits(demoScene, 'switch', taken))
})

test('dropTarget refuse de dépasser la baie', () => {
  const r = g.racks.rack
  const x = r.x + r.w / 2
  assert.equal(dropTarget({ x, y: r.y + 0.2 * U_MM }, dev('server'), g, demoScene), null)
  assert.equal(dropTarget({ x, y: r.y + r.h - 0.2 * U_MM }, dev('server'), g, demoScene), null)
  assert.equal(dropTarget({ x, y: r.y - RACK_FRAME + 1 }, dev('ap'), g, demoScene), null)
  const small: StudioScene = { ...demoScene, racks: [{ ...demoScene.racks[0], units: 1 }], devices: [dev('server')] }
  const sg = sceneGeometry(small)
  assert.equal(dropTarget(center(sg.racks.rack), dev('server'), sg, small), null, 'plus haut que la baie')
})

test('dropTarget pose sur le plan de travail, à 10 mm près', () => {
  const at = (x: number, y = g.bench.y - 20) => dropTarget({ x: g.bench.x + x, y }, dev('mini'), g, demoScene)
  const half = BENCH_SIZE.mini.w / 2
  assert.deepEqual(at(half + 204), { zone: 'bench', x: 200 })
  assert.deepEqual(at(half + 206), { zone: 'bench', x: 210 })
  assert.deepEqual(at(5), { zone: 'bench', x: 0 }, 'calé sur le bord gauche')
  assert.equal(at(-1), null, 'entre la baie et le plan')
  assert.equal(at(half, -10), null, 'hors de la scène')
  assert.equal(dropTarget({ x: 5, y: 5 }, dev('mini'), g, demoScene), null)
})

test('la boîte du fantôme est celle de la scène une fois posé', () => {
  for (const p of [rack(6, 2), { zone: 'bench', x: 4000 } as Placement]) {
    const after = sceneGeometry(moved('server', p))
    assert.deepEqual(placementRect(dev('server'), p, after), after.devices.server)
  }
  assert.equal(placementRect(dev('server'), rack(1, 1, 'inconnue'), g), null)
  assert.equal(rackUnits(moved('switch', rack(5, 3)).devices[1]), 3)
})

test('portPoint tombe dans la boîte pour chaque port de la démonstration', () => {
  for (const d of demoScene.devices) {
    const box = g.devices[d.id] ?? { x: 50, y: 80, ...BENCH_SIZE[d.face.form] }
    for (const p of d.face.ports) {
      const at = portPoint(d, box, p.key)
      assert.ok(at, `${d.id}/${p.key}`)
      assert.equal(at.side, p.side)
      assert.ok(inside(at, box), `${d.id}/${p.key} hors de la boîte`)
    }
  }
  assert.equal(portPoint(dev('switch'), g.devices.switch, 'inconnu'), null)
})

test('les ports restent dans la boîte sans se toucher, quels que soient la forme et le nombre', () => {
  for (const form of Object.keys(BENCH_SIZE) as FaceForm[]) {
    for (const units of [0, 1, 2, 4, 10]) {
      const size = units === 0 ? BENCH_SIZE[form] : { w: RACK_W, h: units * U_MM }
      const box = { x: 1000, y: 500, ...size }
      for (const n of [1, 2, 5, 24, 52, 96]) {
        const rects = [...portRects(withPorts(dev('switch'), n), box, 'front').values()]
        assert.equal(rects.length, n)
        rects.forEach((a, i) => {
          assert.ok(a.w > 0 && a.x >= box.x && a.y >= box.y && a.x + a.w <= box.x + box.w && a.y + a.h <= box.y + box.h, `${form} ${units}U ${n} ports`)
          for (const b of rects.slice(i + 1)) {
            assert.ok(a.x + a.w <= b.x + 1e-9 || b.x + b.w <= a.x + 1e-9 || a.y + a.h <= b.y + 1e-9 || b.y + b.h <= a.y + 1e-9, `${form} ${units}U ${n} ports : chevauchement`)
          }
        })
      }
    }
  }
})

test('numérotation : une rangée pour 8 ports, deux rangées en quinconce pour 48', () => {
  const box = g.devices.switch
  const eight = portRects(withPorts(dev('switch'), 8), box, 'front')
  assert.equal(new Set([...eight.values()].map((r) => r.y)).size, 1)
  const many = portRects(withPorts(dev('switch'), 48), box, 'front')
  const [p1, p2, p3] = ['p1', 'p2', 'p3'].map((k) => many.get(k)!)
  near(p1.x, p2.x)
  assert.ok(p2.y > p1.y)
  near(p3.y, p1.y)
  assert.ok(p3.x > p1.x)
})

test('la vue arrière n’est pas en miroir', () => {
  for (const box of [g.devices.switch, g.devices.ups]) {
    const front = withPorts(dev('switch'), 6, 'front')
    const rear = withPorts(dev('switch'), 6, 'rear')
    assert.deepEqual(portRects(front, box, 'front'), portRects(rear, box, 'rear'))
    assert.equal(portRects(front, box, 'rear').size, 0)
  }
})

test('les groupes vont de gauche à droite : RJ45, SFP, alimentation', () => {
  const r = portRects(dev('server'), g.devices.server, 'rear')
  const xs = ['eth1', 'sfp1', 'alim1'].map((k) => r.get(k)!.x)
  assert.ok(xs[0] < xs[1] && xs[1] < xs[2])
})
