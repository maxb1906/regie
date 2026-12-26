import { test } from 'node:test'
import assert from 'node:assert/strict'
import { bendPath, defaultLayers, focusSet, HEADER, isFramed, storedHost, layerOf, midpoint, oriented, portsOf, routeEdges, shortPort, type GraphEdge, type Rect } from './graph.ts'

const edge = (kind: string, extra: Partial<GraphEdge> = {}): GraphEdge => ({ id: 'e', source: 's', target: 't', kind, ...extra })

test('l’amont est en haut, quel que soit le sens enregistré', () => {
  assert.deepEqual(oriented(edge('connected_to', { upstream: 'target' })), { top: 't', bottom: 's', flipped: true })
  assert.deepEqual(oriented(edge('connected_to', { upstream: 'source' })), { top: 's', bottom: 't', flipped: false })
  assert.deepEqual(oriented(edge('lldp', { link_id: 'e', upstream: 'source' })), { top: 's', bottom: 't', flipped: false })
})

test('sans sens connu, la cible est l’amont', () => {
  assert.equal(oriented(edge('connected_to')).top, 't')
  assert.equal(oriented(edge('manual', { link_id: 'e' })).top, 't')
  assert.equal(oriented(edge('gateway')).top, 't')
})

test('l’hôte et le CI dépendant sont en haut', () => {
  assert.deepEqual(oriented(edge('hosts')), { top: 's', bottom: 't', flipped: false })
  assert.deepEqual(oriented(edge('depends_on')), { top: 's', bottom: 't', flipped: false })
  assert.equal(oriented(edge('installed_on')).top, 's')
})

test('chaque port suit son CI quand le lien est retourné', () => {
  const p = { source_port: 'eth0', target_port: 'Gi1/0/3' }
  assert.deepEqual(portsOf({ ...edge('connected_to', { upstream: 'target' }), ...p }), { top: 'Gi1/0/3', bottom: 'eth0' })
  assert.deepEqual(portsOf({ ...edge('connected_to', { upstream: 'source' }), ...p }), { top: 'eth0', bottom: 'Gi1/0/3' })
  assert.deepEqual(portsOf(edge('lldp')), { top: '', bottom: '' })
})

test('couche de chaque type de lien', () => {
  for (const k of ['lldp', 'cdp', 'fdb', 'manual', 'gateway', 'connected_to']) assert.equal(layerOf(edge(k)), 'network', k)
  assert.equal(layerOf(edge('hosts')), 'hosting')
  assert.equal(layerOf(edge('installed_on')), 'dependency')
  assert.equal(layerOf(edge('depends_on')), 'dependency')
  assert.equal(layerOf(edge('inconnu', { link_id: 'x' })), 'network')
})

test('couches affichées par défaut', () => {
  assert.deepEqual(defaultLayers('physical'), { network: true, hosting: true, dependency: false })
  assert.equal(defaultLayers('services').dependency, true)
  assert.equal(defaultLayers('logical').network, true)
})

test('mise en évidence : le CI, ses voisins et leurs liens', () => {
  const es = [
    { id: '1', source: 'sw', target: 'rt', kind: 'lldp' },
    { id: '2', source: 'pc', target: 'sw', kind: 'connected_to' },
    { id: '3', source: 'nas', target: 'rt', kind: 'connected_to' },
  ]
  const f = focusSet('sw', es)
  assert.deepEqual([...f.nodes].sort(), ['pc', 'rt', 'sw'])
  assert.deepEqual([...f.edges].sort(), ['1', '2'])
  assert.deepEqual([...focusSet('seul', es).nodes], ['seul'])
})

test('un hôte est encadré sauf s’il était déjà rangé sans cadre', () => {
  const ctx = { relayout: false, framedNow: false }
  assert.equal(isFramed({ container: true }, { ...ctx, stored: {} }), true)
  assert.equal(isFramed({ auto_container: true }, ctx), true)
  assert.equal(isFramed({ auto_container: true }, { ...ctx, stored: {} }), false)
  assert.equal(isFramed({ auto_container: true }, { ...ctx, stored: { w: 400 } }), true)
  assert.equal(isFramed({ auto_container: true }, { ...ctx, stored: {}, relayout: true }), true)
  assert.equal(isFramed({ auto_container: true }, { ...ctx, stored: {}, framedNow: true }), true)
  assert.equal(isFramed({}, { relayout: true, framedNow: true, stored: { w: 400 } }), false)
})

const box = (x: number, y: number, w = 190, h = 64): Rect => ({ x, y, w, h })

test('tracé : du bas de l’amont au haut de l’aval, droit si possible', () => {
  const r = routeEdges([{ id: 'a', top: 'sw', bottom: 'pc' }], { sw: box(0, 0), pc: box(20, 200) }).get('a')!
  assert.equal(r.points[0].y, 64)
  assert.equal(r.points.at(-1)!.y, 200)
  assert.equal(r.points[0].x, r.points.at(-1)!.x)
  assert.equal(r.startSide, 'bottom')
  assert.equal(r.endSide, 'top')
})

test('tracé : aval placé au-dessus ou à côté par l’opérateur', () => {
  const up = routeEdges([{ id: 'a', top: 'sw', bottom: 'pc' }], { sw: box(0, 400), pc: box(0, 0) }).get('a')!
  assert.deepEqual([up.startSide, up.endSide], ['top', 'bottom'])
  const side = routeEdges([{ id: 'a', top: 'sw', bottom: 'pc' }], { sw: box(0, 0), pc: box(400, 10) }).get('a')!
  assert.deepEqual([side.startSide, side.endSide], ['right', 'left'])
})

test('tracé : un lien latéral contourne par le bas l’appareil qui le masquerait', () => {
  const boxes = { sw: box(0, 0), autre: box(300, 0), pve: box(600, 10) }
  const r = routeEdges([{ id: 'a', top: 'sw', bottom: 'pve' }], boxes).get('a')!
  assert.deepEqual([r.startSide, r.endSide], ['bottom', 'bottom'])
  assert.ok(r.points[1].y > 74)
  assert.equal(r.points[1].y, r.points[2].y)
  // Deux contournements de la même rangée ne se superposent pas.
  const two = routeEdges([{ id: 'a', top: 'sw', bottom: 'pve' }, { id: 'b', top: 'autre', bottom: 'loin' }], { ...boxes, loin: box(900, 0) })
  assert.notEqual(two.get('a')!.points[1].y, two.get('b')!.points[1].y)
  // Une zone qui contient les deux appareils n'est pas un obstacle.
  const z = routeEdges([{ id: 'a', top: 'sw', bottom: 'pve' }], { sw: box(0, 0), pve: box(600, 10), zone: box(-50, -50, 1000, 300) }).get('a')!
  assert.deepEqual([z.startSide, z.endSide], ['right', 'left'])
})

test('des câbles parallèles gardent des tracés distincts', () => {
  const m = routeEdges([{ id: 'a', top: 'sw', bottom: 'nas' }, { id: 'b', top: 'sw', bottom: 'nas' }], { sw: box(0, 0), nas: box(0, 200) })
  const [a, b] = [m.get('a')!, m.get('b')!]
  assert.ok(Math.abs(a.points[0].x - b.points[0].x) >= 20)
  assert.ok(Math.abs(a.points.at(-1)!.x - b.points.at(-1)!.x) >= 20)
  // Même ordre aux deux bouts : ils ne se croisent pas.
  assert.equal(Math.sign(a.points[0].x - b.points[0].x), Math.sign(a.points.at(-1)!.x - b.points.at(-1)!.x))
})

test('les coudes d’un même appareil ne se superposent pas', () => {
  const boxes = { sw: box(400, 0), a: box(0, 220), b: box(200, 220), c: box(700, 220), d: box(900, 220) }
  const m = routeEdges(['a', 'b', 'c', 'd'].map((id) => ({ id, top: 'sw', bottom: id })), boxes)
  const y = (id: string) => m.get(id)!.points[1].y
  // Vers la gauche, le plus à gauche tourne en premier ; vers la droite, le plus à droite.
  assert.ok(y('a') < y('b'))
  assert.ok(y('d') < y('c'))
})

test('tracé d’un hôte branché sur l’un de ses invités', () => {
  const r = routeEdges([{ id: 'a', top: 'vm', bottom: 'pve' }], { pve: box(0, 0, 400, 300), vm: box(20, 100) }).get('a')!
  assert.equal(r.points[0].y, 100)
  assert.equal(r.points.at(-1)!.y, HEADER)
})

test('un lien dont une extrémité manque n’est pas tracé', () => {
  assert.equal(routeEdges([{ id: 'a', top: 'sw', bottom: 'x' }], { sw: box(0, 0) }).size, 0)
})

test('chemin coudé et milieu', () => {
  const pts = [{ x: 0, y: 0 }, { x: 0, y: 50 }, { x: 100, y: 50 }, { x: 100, y: 100 }]
  assert.match(bendPath(pts), /^M 0 0 L 0 42 Q 0 50 8 50 L 92 50 Q 100 50 100 58 L 100 100$/)
  assert.deepEqual(midpoint(pts), { x: 50, y: 50 })
})

test('un nom de port long garde sa fin, qui le distingue', () => {
  assert.equal(shortPort('Gi1/0/24'), 'Gi1/0/24')
  assert.equal(shortPort('GigabitEthernet1/0/24'), '…rnet1/0/24')
})

test('un hôte ajouté après le rangement de ses invités ne les déplace pas', () => {
  const nodes = [{ id: 'pve' }, { id: 'vm', parent: 'pve' }]
  const host = { auto_container: true }
  const ctx = { relayout: false, framedNow: false }
  assert.equal(isFramed(host, { ...ctx, stored: storedHost('pve', nodes, { vm: {} }) }), false)
  assert.equal(isFramed(host, { ...ctx, stored: storedHost('pve', nodes, {}) }), true)
  assert.equal(isFramed(host, { ...ctx, stored: storedHost('pve', nodes, { pve: { w: 400 }, vm: {} }) }), true)
})
