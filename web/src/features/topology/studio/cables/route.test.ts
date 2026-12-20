// Tests du tracé des câbles (1.7) : node --test.
import test from 'node:test'
import assert from 'node:assert/strict'
import { demoScene } from '../demo.ts'
import { portPoint, sceneGeometry } from '../geometry.ts'
import type { FaceForm, Placement, StudioCable, StudioDevice, StudioScene } from '../types.ts'
import { allocateLanes, inLayer, isLost, portHoles, routeCables, splitBySide } from './route.ts'
import type { CableRoute, Point } from './route.ts'

const geometry = sceneGeometry(demoScene)
const routes = routeCables(demoScene, geometry)
const byId = (id: string, list = routes) => list.find((r) => r.cable.id === id)!

/** Appareil à `count` ports RJ45 « p1 », « p2 »… en façade. */
const device = (id: string, form: FaceForm, placement: Placement | null, count: number): StudioDevice => ({
  ...demoScene.devices[0], id, label: id, placement,
  face: {
    form, bays: 0, source: 'manual',
    ports: Array.from({ length: count }, (_, i) => ({
      key: `p${i + 1}`, label: `p${i + 1}`, side: 'front' as const, media: 'rj45' as const,
      up: null, speed_mbps: 0, vlan: null, uplink: false,
    })),
  },
})
const cable = (id: string, a: [string, string], b: [string, string], more: Partial<StudioCable> = {}): StudioCable => ({
  ...demoScene.cables[0], id, a: { ci: a[0], port: a[1] }, b: { ci: b[0], port: b[1] }, ...more,
})

/** 4 baies, un commutateur 48 ports et 10 serveurs chacune, 8 mini PC, 200 câbles. */
function bigScene(): StudioScene {
  const ids = [0, 1, 2, 3]
  const devices: StudioDevice[] = []
  const cables: StudioCable[] = []
  const add = (a: [string, string], b: [string, string]) => cables.push(cable(`c${cables.length}`, a, b))
  for (const r of ids) {
    devices.push(device(`sw${r}`, 'switch', { zone: 'rack', rack_id: `r${r}`, u: 40, height: 1 }, 48))
    for (let k = 0; k < 10; k++) {
      devices.push(device(`s${r}-${k}`, 'server', { zone: 'rack', rack_id: `r${r}`, u: 1 + k * 3, height: 2 }, 6))
    }
    for (let k = 0; k < 40; k++) add([`sw${r}`, `p${k + 1}`], [`s${r}-${k % 10}`, `p${Math.floor(k / 10) + 1}`])
  }
  for (let k = 0; k < 8; k++) devices.push(device(`b${k}`, 'mini', { zone: 'bench', x: 200 * k }, 4))
  for (let k = 0; k < 32; k++) add([`sw${k % 4}`, `p${41 + Math.floor(k / 4)}`], [`b${k % 8}`, `p${Math.floor(k / 8) + 1}`])
  for (let k = 0; k < 8; k++) add([`s0-${k}`, 'p5'], [`s${1 + (k % 3)}-${k}`, 'p6'])
  return { racks: ids.map((i) => ({ id: `r${i}`, label: `Baie ${i}`, units: 42, site_id: null })), devices, cables }
}
const big = bigScene()
const bigGeometry = sceneGeometry(big)
const bigRoutes = routeCables(big, bigGeometry)

/** Longueur commune à deux câbles : segments parallèles au même endroit. */
function overlap(a: CableRoute, b: CableRoute): number {
  const segments = (r: CableRoute) => r.points.slice(1).map((q, i): [Point, Point] => [r.points[i], q])
  let total = 0
  for (const [p, q] of segments(a)) {
    for (const [r, s] of segments(b)) {
      for (const [u, v] of [['x', 'y'], ['y', 'x']] as const) {
        if (p[u] !== q[u] || r[u] !== s[u] || Math.abs(p[u] - r[u]) > 0.05) continue
        const lo = Math.max(Math.min(p[v], q[v]), Math.min(r[v], s[v]))
        const hi = Math.min(Math.max(p[v], q[v]), Math.max(r[v], s[v]))
        total += Math.max(0, hi - lo)
      }
    }
  }
  return total
}
function assertOrthogonal(list: CableRoute[]) {
  for (const { cable: c, points } of list) {
    assert.ok(points.length >= 2, c.id)
    points.slice(1).forEach((q, i) => {
      const p = points[i]
      assert.ok(Number.isFinite(q.x) && Number.isFinite(q.y), c.id)
      assert.ok(Math.abs(p.x - q.x) < 1e-6 || Math.abs(p.y - q.y) < 1e-6, `${c.id} : segment ${i} en diagonale`)
    })
  }
}
function assertExactEnds(scene: StudioScene, list: CableRoute[]) {
  const g = sceneGeometry(scene)
  for (const { cable: c, points } of list) {
    for (const [end, p] of [[c.a, points[0]], [c.b, points[points.length - 1]]] as const) {
      const at = portPoint(scene.devices.find((d) => d.id === end.ci)!, g.devices[end.ci], end.port)!
      assert.deepEqual({ x: p.x, y: p.y }, { x: at.x, y: at.y }, c.id)
    }
  }
}

test('démonstration : tous les câbles, extrémités exactes, aucun segment diagonal', () => {
  assert.equal(routes.length, demoScene.cables.length)
  assertExactEnds(demoScene, routes)
  assertOrthogonal(routes)
})

test('200 câbles : extrémités exactes, aucun segment diagonal, rien hors de la scène', () => {
  assert.equal(bigRoutes.length, 200)
  assertExactEnds(big, bigRoutes)
  assertOrthogonal(bigRoutes)
  for (const r of bigRoutes) {
    for (const p of r.points) {
      assert.ok(p.x > 0 && p.x < bigGeometry.width && p.y > 0 && p.y < bigGeometry.height, `${r.cable.id} sort de la scène`)
    }
  }
})

test('deux câbles ne se superposent jamais, même nombreux', () => {
  for (const list of [routes, bigRoutes]) {
    list.forEach((a, i) => {
      for (const b of list.slice(i + 1)) {
        const shared = overlap(a, b)
        assert.ok(shared < 1, `${a.cable.id} et ${b.cable.id} se superposent sur ${shared} mm`)
      }
    })
  }
})

test('en baie, un câble longe le montant sans passer sur un autre appareil', () => {
  const rack = geometry.racks.rack
  for (const id of ['net2', 'net3', 'net4', 'net6']) {
    const { points, cable: c } = byId(id)
    const outside = points.filter((p) => p.x > rack.x + rack.w)
    assert.ok(outside.length >= 2 && outside.every((p) => p.x < rack.x + rack.w + 130), id)
    for (const [ci, box] of Object.entries(geometry.devices)) {
      if (ci === c.a.ci || ci === c.b.ci) continue
      for (const p of points) {
        assert.ok(p.x <= box.x || p.x >= box.x + box.w || p.y <= box.y || p.y >= box.y + box.h, `${id} passe sur ${ci}`)
      }
    }
  }
})

test('un câble du plan de travail passe sous la surface', () => {
  const { bench } = geometry
  for (const id of ['net1', 'net5', 'pow1', 'pow5']) {
    assert.ok(byId(id).points.some((p) => p.x >= bench.x && p.y > bench.y && p.y < bench.y + bench.h), id)
  }
})

test('deux baies éloignées sont reliées par le sol, deux baies voisines par leur intervalle', () => {
  const names = ['a', 'b', 'c']
  const scene: StudioScene = {
    racks: names.map((id) => ({ id, label: id, units: 42, site_id: null })),
    devices: names.map((id) => device(id, 'switch', { zone: 'rack', rack_id: id, u: 40, height: 1 }, 2)),
    cables: [cable('loin', ['a', 'p1'], ['c', 'p1']), cable('voisin', ['a', 'p2'], ['b', 'p2'])],
  }
  const g = sceneGeometry(scene)
  const list = routeCables(scene, g)
  const floor = g.bench.y + g.bench.h
  assert.ok(byId('loin', list).points.some((p) => p.y > floor))
  assert.ok(byId('voisin', list).points.every((p) => p.y < floor))
})

test('les parallèles sont décalés, et resserrés quand la place manque', () => {
  const items = Array.from({ length: 5 }, (_, i) => ({ id: `${i}`, lo: 0, hi: 100 + i }))
  assert.deepEqual([...allocateLanes(items, 100, 9).values()], [0, 9, 18, 27, 36])
  assert.deepEqual([...allocateLanes(items, 20, 9).values()], [0, 5, 10, 15, 20])
  // Bout à bout, deux câbles partagent la même voie.
  assert.deepEqual([...allocateLanes([{ id: 'a', lo: 0, hi: 50 }, { id: 'b', lo: 80, hi: 200 }], 100, 9).values()], [0, 0])
})

test('deux câbles sur le même port ont deux tracés', () => {
  const cables = [cable('x', ['switch', 'gi2'], ['nas', 'lan1']), cable('y', ['switch', 'gi2'], ['server', 'eth1'])]
  const [x, y] = routeCables({ ...demoScene, cables }, geometry)
  assert.deepEqual(x.points[0], y.points[0])
  assert.ok(overlap(x, y) < 1)
})

test('port introuvable, appareil absent ou à placer, câble masqué : ignorés sans erreur', () => {
  const cables = [
    cable('port', ['switch', 'absent'], ['nas', 'lan1']),
    cable('ci', ['switch', 'gi2'], ['absent', 'lan1']),
    cable('a-placer', ['switch', 'gi2'], ['ap', 'eth1']),
    cable('masque', ['switch', 'gi2'], ['nas', 'lan1'], { hidden: true }),
    cable('bon', ['switch', 'gi2'], ['nas', 'lan1']),
  ]
  assert.deepEqual(routeCables({ ...demoScene, cables }, geometry).map((r) => r.cable.id), ['bon'])
  const empty: StudioScene = { racks: [], devices: [], cables }
  assert.deepEqual(routeCables(empty, sceneGeometry(empty)), [])
})

test('cas limites : appareil relié à lui-même, même port aux deux bouts', () => {
  const cables = [
    cable('boucle', ['switch', 'gi2'], ['switch', 'gi3']),
    cable('meme', ['switch', 'gi4'], ['switch', 'gi4']),
    cable('plan', ['pdu', 'prise3'], ['pdu', 'prise4']),
  ]
  const list = routeCables({ ...demoScene, cables }, geometry)
  assert.equal(list.length, 3)
  assertOrthogonal(list)
  for (const r of list) assert.doesNotMatch(Object.values(r.d).join(''), /NaN|Infinity/)
})

test('les trois morceaux du tracé se raccordent et vont de port à port', () => {
  const start = (d: string) => d.slice(1).split(/[LQ ]/).slice(0, 2).map(Number)
  const end = (d: string) => d.split(/[MLQ ]/).slice(-2).map(Number)
  const near = (p: number[], q: number[]) =>
    assert.ok(Math.abs(p[0] - q[0]) < 0.02 && Math.abs(p[1] - q[1]) < 0.02, `${p} / ${q}`)
  for (const r of [...routes, ...bigRoutes]) {
    const last = r.points[r.points.length - 1]
    near(start(r.d.a), [r.points[0].x, r.points[0].y])
    near(end(r.d.a), start(r.d.body))
    near(end(r.d.body), start(r.d.b))
    near(end(r.d.b), [last.x, last.y])
  }
})

test('face affichée : ce qui est branché de l’autre côté passe derrière', () => {
  const front = byId('net4') // commutateur avant → panneau avant
  assert.equal(splitBySide(front, 'front').behind, '')
  assert.equal(splitBySide(front, 'rear').front, '')
  const mixed = byId('net2') // commutateur avant → NAS arrière
  assert.equal(splitBySide(mixed, 'front').behind, mixed.d.b)
  assert.equal(splitBySide(mixed, 'rear').behind, mixed.d.a)
})

test('libellé, calques et perte', () => {
  const { cable: c, label } = byId('net2')
  assert.equal(label, 'SW-BAIE-01 · 2 → NAS-01 · lan1')
  assert.deepEqual([inLayer(c, 'both'), inLayer(c, 'network'), inLayer(c, 'power')], [true, true, false])
  for (const id of ['net2', 'nas', 'switch']) assert.ok(isLost(c, new Set([id])), id)
  assert.ok(!isLost(c, new Set(['server', 'net3'])))
})

test('un trou par port visible dans la zone cliquable', () => {
  const ports = demoScene.devices.filter((d) => d.placement).flatMap((d) => d.face.ports)
  for (const side of ['front', 'rear'] as const) {
    assert.equal(portHoles(demoScene, geometry, side).split('M').length - 2, ports.filter((p) => p.side === side).length)
  }
})
