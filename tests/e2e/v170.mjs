// Recette 1.7 : studio de topologie. Chaque route du §4.2 du cadrage : scène,
// placement (double droit), façade et valeurs, câbles d'alimentation, simulation
// « Et si ça tombe ? » (qui ne doit rien écrire), plus les liens réseau existants
// tels que le studio les montre.
// À lancer contre une instance de TEST (schéma isolé), vide ou déjà passée par
// v150 / v151 : la recette range ses données dans un site qui lui est propre.
//   REGIE_URL=http://localhost:8107 REGIE_ADMIN_PASSWORD=… REGIE_TEST_SCHEMA=… [PGPASSWORD=…] node tests/e2e/v170.mjs
// psql doit être dans le PATH (ou REGIE_PSQL) : rôles de test, machine d'un autre
// groupe et contrôles « rien n'est écrit » passent par SQL.
// Comptes créés une fois, mot de passe tiré au hasard à chaque passage :
// lecteur170 (lecture seule), cableur170 (topology.edit sans cmdb.write),
// fiche170 (cmdb.write sans topology.edit), aveugle170 (sans cmdb.read),
// perimetre170 (technicien limité à un groupe).
import { execFileSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'

const BASE = process.env.REGIE_URL ?? 'http://localhost:8080'
const PW = process.env.REGIE_ADMIN_PASSWORD ?? ''
const SCHEMA = process.env.REGIE_TEST_SCHEMA ?? ''
if (!PW || !SCHEMA) {
  console.error('Définir REGIE_ADMIN_PASSWORD et REGIE_TEST_SCHEMA (instance de test)')
  process.exit(2)
}
if (!/^[a-z_][a-z0-9_]*$/i.test(SCHEMA) || SCHEMA === 'public') {
  console.error('REGIE_TEST_SCHEMA doit nommer un schéma de test, jamais « public »')
  process.exit(2)
}
let fails = 0
const ok = (cond, msg, extra) => {
  console.log(`${cond ? 'OK  ' : 'FAIL'} ${msg}${!cond && extra !== undefined ? ' → ' + JSON.stringify(extra).slice(0, 400) : ''}`)
  if (!cond) fails++
}
const note = (msg) => console.log(`--   ${msg}`)
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const RUN = Date.now().toString(36).slice(-5)
const NOPE = '00000000-0000-0000-0000-00000000dead'

function client() {
  const jar = new Map()
  let csrf = ''
  const c = async (method, path, body) => {
    const h = { Cookie: [...jar].map(([k, v]) => `${k}=${v}`).join('; ') }
    if (method !== 'GET') h['X-CSRF-Token'] = csrf
    if (body !== undefined) h['Content-Type'] = 'application/json'
    const r = await fetch(BASE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) })
    for (const sc of r.headers.getSetCookie?.() ?? []) {
      const [kv] = sc.split(';')
      const i = kv.indexOf('=')
      jar.set(kv.slice(0, i), kv.slice(i + 1))
    }
    const ct = r.headers.get('content-type') || ''
    const data = ct.includes('json') ? await r.json() : await r.text()
    if (data && typeof data === 'object' && data.csrf_token) csrf = data.csrf_token
    return { status: r.status, data }
  }
  c.cookie = () => [...jar].map(([k, v]) => `${k}=${v}`).join('; ')
  return c
}

function sql(script) {
  return execFileSync(process.env.REGIE_PSQL ?? 'psql', ['-X', '-q', '-t', '-A', '-v', 'ON_ERROR_STOP=1', '-h', process.env.PGHOST ?? 'localhost', '-U', process.env.PGUSER ?? 'regie', '-d', process.env.PGDATABASE ?? 'regie'], {
    input: `SET search_path=${SCHEMA};\n${script}`,
    encoding: 'utf8',
  }).trim()
}

const admin = client()
let r = await admin('POST', '/api/auth/login', { username: 'admin', password: PW })
ok(r.status === 200, 'connexion admin', r.data)

// ---------------------------------------------------------------- Comptes de test
sql(`INSERT INTO roles(name, label, permissions) VALUES
  ('cableur170', 'Câbleur (recette 1.7)', ARRAY['cmdb.read','topology.edit']),
  ('fiche170', 'Fiches CMDB (recette 1.7)', ARRAY['cmdb.read','cmdb.write']),
  ('aveugle170', 'Sans CMDB (recette 1.7)', ARRAY['machines.read'])
  ON CONFLICT (name) DO NOTHING`)

async function group(name) {
  const list = (await admin('GET', '/api/groups')).data
  const found = (list?.items ?? list ?? []).find?.((g) => g.name === name)
  if (found) return found.id
  return (await admin('POST', '/api/groups', { site_id: null, name, description: 'Recette 1.7', require_remote_consent: false })).data.id
}
const groupA = await group('Recette 170 A')
const groupB = await group('Recette 170 B')

async function account(username, role, extra = {}) {
  const password = 'Recette-' + randomBytes(12).toString('base64url') + '7!'
  const body = { username, display_name: username, email: '', role, all_groups: true, group_ids: [], password, ...extra }
  let rr = await admin('POST', '/api/users', body)
  if (rr.status !== 200) {
    const users = (await admin('GET', '/api/users')).data
    const u = (users.items ?? users).find((x) => x.username === username)
    await admin('PUT', `/api/users/${u.id}`, { ...body, password: undefined, disabled: false })
    await admin('POST', `/api/users/${u.id}/password`, { password })
  }
  const c = client()
  rr = await c('POST', '/api/auth/login', { username, password })
  ok(rr.status === 200, `compte ${username} (${role})`, rr.data)
  return c
}
const reader = await account('lecteur170', 'readonly')
const cabler = await account('cableur170', 'cableur170')
const filer = await account('fiche170', 'fiche170')
const blind = await account('aveugle170', 'aveugle170')
const scoped = await account('perimetre170', 'technician', { all_groups: false, group_ids: [groupA] })
const anon = client()

// ---------------------------------------------------------------- Instance vide
const isArr = (s) => Array.isArray(s?.racks) && Array.isArray(s?.devices) && Array.isArray(s?.cables)
r = await admin('GET', '/api/topology/studio')
ok(r.status === 200 && isArr(r.data), 'scène : listes jamais null', r.data)
if (r.data.racks?.length === 0 && r.data.devices?.length === 0) {
  ok(r.data.cables.length === 0, 'instance vide : scène vide, sans erreur', r.data)
  r = await admin('POST', '/api/topology/studio/simulate', { devices: [], cables: [], mains: true })
  ok(r.status === 200 && r.data.lost.length === 0 && r.data.ups.length === 0 && Array.isArray(r.data.warnings) && Array.isArray(r.data.services), 'instance vide : secteur coupé, rien de perdu', r.data)
} else note(`instance déjà peuplée (${r.data.devices.length} appareils) : contrôle de la scène vide sur un site vierge`)

const site = (await admin('POST', '/api/sites', { name: `Site 170 ${RUN}`, description: 'Recette 1.7' })).data.id
ok(!!site, 'site de la recette créé', site)
r = await admin('GET', `/api/topology/studio?site=${site}`)
ok(r.status === 200 && isArr(r.data) && r.data.racks.length + r.data.devices.length + r.data.cables.length === 0, 'site sans matériel : scène vide, listes vides', r.data)
r = await admin('GET', `/api/topology/studio?site=${NOPE}`)
ok(r.status === 200 && isArr(r.data) && r.data.devices.length === 0, 'site inconnu : scène vide, sans erreur', r.data)
r = await admin('POST', '/api/topology/studio/simulate', { devices: [], cables: [], mains: false })
ok(r.status === 200 && ['lost', 'services', 'ups', 'warnings'].every((k) => Array.isArray(r.data[k]) && r.data[k].length === 0), 'simulation sans rien couper : résultat vide', r.data)
r = await admin('POST', '/api/topology/studio/simulate', { devices: null, cables: null, mains: false })
ok(r.status === 200 && r.data.lost.length === 0, 'simulation : listes à null acceptées', r.data)

// ---------------------------------------------------------------- Parc de la recette
const mk = async (class_id, name, attrs = {}, extra = {}) => {
  const x = await admin('POST', '/api/cmdb/cis', { class_id, name, status: 'in_service', criticality: 'medium', site_id: site, owner_contact_id: '', manufacturer: '', model: '', serial: '', asset_tag: '', ip: '', description: '', attrs, ...extra })
  if (!x.data?.id) ok(false, `CI ${name} créé`, x.data)
  return x.data.id
}
const rel = async (type, source_id, target_id) => {
  const x = await admin('POST', '/api/cmdb/relations', { type, source_id, target_id })
  if (x.status !== 200) ok(false, `relation ${type}`, x.data)
}
const N = (s) => `${s}-170-${RUN}`
const RACK = await mk('rack', N('BAIE'), { units: 12 })
const RACK2 = await mk('rack', N('BAIE2'), { units: 6 })
const LOC = await mk('location', N('LOCAL'))
const SW = await mk('network', N('SW'), { device_type: 'switch', ports: 8 })
const BOX = await mk('network', N('BOX'), { device_type: 'box opérateur' }, { criticality: 'critical' })
const SRV = await mk('server', N('SRV'), {}, { criticality: 'high' })
const NAS = await mk('peripheral', N('NAS'), { device_type: 'NAS' })
const UPS = await mk('peripheral', N('UPS'), { device_type: 'onduleur' })
const PC = await mk('workstation', N('PC'))
const VM = await mk('server', N('VM'), { virtual: true })
const SVC = await mk('service', N('SVC'), {}, { criticality: 'critical' })
const RET = await mk('server', N('RET'), {}, { status: 'retired' })
await rel('hosts', SRV, VM)
await rel('depends_on', SVC, VM)
await rel('located_in', SRV, LOC)

r = await admin('GET', `/api/topology/studio?site=${site}`)
let scene = r.data
let dev = (id) => scene.devices.find((d) => d.id === id)
ok(r.status === 200 && scene.racks.length === 2 && scene.racks.find((k) => k.id === RACK)?.units === 12, 'scène : les deux baies du site, hauteur lue dans la CMDB', scene.racks)
ok([SW, BOX, SRV, NAS, UPS, PC].every((id) => dev(id)?.placement === null), 'matériel du site présent, à placer', scene.devices.map((d) => [d.label, d.placement]))
ok(!dev(VM) && !dev(RET) && !dev(SVC) && !dev(LOC), 'VM hébergée, CI retiré, service et local absents de la scène', scene.devices.map((d) => d.label))
ok(!scene.devices.some((d) => /-151$/.test(d.label)), 'filtre par site : rien d’un autre site', scene.devices.map((d) => d.label))
const keys = (id, media) => dev(id)?.face.ports.filter((p) => !media || p.media === media).map((p) => p.key)
ok(dev(SW)?.face.form === 'switch' && keys(SW, 'rj45').join() === '1,2,3,4,5,6,7,8' && dev(SW).face.source === 'deduced', 'façade déduite du commutateur : 8 ports saisis', dev(SW)?.face)
ok(dev(UPS)?.face.form === 'ups' && keys(UPS, 'power_out').length === 6 && keys(UPS, 'power_in').join() === 'alim1', 'façade déduite de l’onduleur : 1 entrée, 6 prises', dev(UPS)?.face)
ok(dev(SRV)?.face.form === 'server' && keys(SRV, 'power_in').join() === 'alim1,alim2', 'serveur : deux alimentations', dev(SRV)?.face)
ok(dev(NAS)?.face.form === 'nas' && dev(BOX)?.face.form === 'router' && dev(PC)?.face.form === 'tower', 'formes déduites : NAS, box, poste', scene.devices.map((d) => d.face.form))
ok(scene.devices.every((d) => Array.isArray(d.face.ports)), 'ports : jamais null', scene.devices)
r = await reader('GET', `/api/topology/studio?site=${site}`)
ok(r.status === 200 && r.data.devices.length === scene.devices.length, 'lecture seule : scène lisible', r.status)
r = await blind('GET', '/api/topology/studio')
ok(r.status === 403, 'sans cmdb.read : scène refusée (403)', r.status)
r = await anon('GET', '/api/topology/studio')
ok(r.status === 401, 'sans session : scène refusée (401)', r.status)

// ---------------------------------------------------------------- Placement
const place = (c, id, placement) => c('PUT', `/api/topology/studio/placement/${id}`, { placement })
const inRack = (rack_id, u, height = 1) => ({ zone: 'rack', rack_id, u, height })
const rackRels = (id) => sql(`SELECT count(*) FROM ci_relations r JOIN cis k ON k.id=r.target_id WHERE r.type='located_in' AND r.source_id='${id}' AND k.class_id='rack'`)
const rackOf = (id) => sql(`SELECT coalesce(string_agg(r.target_id::text, ','), '') FROM ci_relations r JOIN cis k ON k.id=r.target_id WHERE r.type='located_in' AND r.source_id='${id}' AND k.class_id='rack'`)
const uOf = (id) => sql(`SELECT coalesce(rack_u::text,'-')||'/'||coalesce(rack_height::text,'-') FROM cis WHERE id='${id}'`)

// Refus d'abord : rien ne doit être écrit.
r = await reader('PUT', `/api/topology/studio/placement/${SW}`, { placement: inRack(RACK, 1) })
ok(r.status === 403, 'lecture seule : placement refusé (403)', r.status)
r = await cabler('PUT', `/api/topology/studio/placement/${SW}`, { placement: inRack(RACK, 1) })
ok(r.status === 403, 'topology.edit sans cmdb.write : placement refusé (403)', r.status)
r = await filer('PUT', `/api/topology/studio/placement/${SW}`, { placement: inRack(RACK, 1) })
ok(r.status === 403, 'cmdb.write sans topology.edit : placement refusé (403)', r.status)
r = await anon('PUT', `/api/topology/studio/placement/${SW}`, { placement: inRack(RACK, 1) })
ok(r.status === 401, 'sans session : placement refusé (401)', r.status)
ok(uOf(SW) === '-/-' && rackRels(SW) === '0', 'placements refusés : fiche CI inchangée', uOf(SW))

r = await place(admin, SW, inRack(RACK, 1))
ok(r.status === 200 && r.data.ok === true, 'commutateur posé au U 1', r.data)
ok(uOf(SW) === '1/1' && rackOf(SW) === RACK, 'fiche CI : rack_u, rack_height et « situé dans » la baie', [uOf(SW), rackOf(SW)])

// Événement en direct : un placement prévient les autres consoles (cmdb).
async function listen(c, ms) {
  const ac = new AbortController()
  const got = []
  const res = await fetch(BASE + '/api/live', { headers: { Cookie: c.cookie() }, signal: ac.signal })
  const done = (async () => {
    const dec = new TextDecoder()
    try {
      for await (const chunk of res.body) for (const m of dec.decode(chunk).matchAll(/data: (\w+)/g)) got.push(m[1])
    } catch {}
  })()
  return { got, stop: async () => { await sleep(ms); ac.abort(); await done } }
}
const live = await listen(reader, 1200)
await sleep(200)
r = await place(admin, SRV, inRack(RACK, 2, 2))
ok(r.status === 200, 'serveur posé aux U 2 et 3', r.data)
await live.stop()
ok(live.got.includes('cmdb'), 'flux en direct : « cmdb » reçu après un placement', live.got)
ok(sql(`SELECT count(*) FROM ci_history WHERE ci_id='${SRV}' AND field='rack_u' AND new_value='2'`) === '1', 'historique de la fiche : rack_u écrit', sql(`SELECT field, new_value FROM ci_history WHERE ci_id='${SRV}'`))

r = await place(admin, NAS, inRack(RACK, 3))
ok(r.status === 409 && /occup/i.test(r.data?.error?.message ?? '') && r.data.error.message.includes(N('SRV')), 'U déjà occupés : 409, occupant nommé', r.data)
r = await place(admin, NAS, inRack(RACK, 12, 2))
ok(r.status === 400, 'dépasse de la baie : 400', r.data)
r = await place(admin, NAS, inRack(RACK, 0))
ok(r.status === 400, 'U 0 : 400', r.status)
r = await place(admin, NAS, { zone: 'mur', x: 1 })
ok(r.status === 400, 'zone inconnue : 400', r.status)
r = await place(admin, NAS, { zone: 'bench', x: -5 })
ok(r.status === 400, 'position négative sur le plan de travail : 400', r.status)
r = await admin('PUT', `/api/topology/studio/placement/${NAS}`, {})
ok(r.status === 400, 'corps sans placement : 400 (ne retire rien)', r.status)
r = await admin('PUT', `/api/topology/studio/placement/${NAS}`, { placement: inRack(RACK, 4), extra: 1 })
ok(r.status === 400, 'champ inconnu : 400', r.status)
r = await place(admin, NAS, inRack(SRV, 1))
ok(r.status === 400, 'baie qui n’en est pas une : 400', r.status)
r = await place(admin, VM, inRack(RACK, 8))
ok(r.status === 400, 'VM hébergée : 400 (pas de boîtier)', r.status)
r = await place(admin, RET, inRack(RACK, 8))
ok(r.status === 400, 'CI retiré : 400', r.status)
r = await place(admin, RACK2, inRack(RACK, 8))
ok(r.status === 400, 'classe non dessinée (baie) : 400', r.status)
r = await place(admin, NOPE, inRack(RACK, 8))
ok(r.status === 404, 'CI inconnu : 404', r.status)
r = await place(admin, NAS, inRack(NOPE, 8))
ok(r.status === 404, 'baie inconnue : 404', r.status)
r = await place(admin, NAS, inRack(RACK, 4))
ok(r.status === 200, 'NAS posé au U 4', r.data)

// Changer de baie : une seule relation vers une baie, celle vers le local est gardée.
r = await place(admin, SRV, inRack(RACK2, 1, 2))
ok(r.status === 200 && rackOf(SRV) === RACK2 && rackRels(SRV) === '1', 'serveur déplacé dans l’autre baie : une seule relation « situé dans » une baie', rackOf(SRV))
ok(sql(`SELECT count(*) FROM ci_relations WHERE type='located_in' AND source_id='${SRV}' AND target_id='${LOC}'`) === '1', 'relation vers le local gardée', rackOf(SRV))
r = await place(admin, SRV, inRack(RACK, 2, 2))
ok(r.status === 200 && rackOf(SRV) === RACK, 'serveur remis dans la première baie', rackOf(SRV))

// Plan de travail, retrait.
for (const [id, x] of [[BOX, 0], [UPS, 400], [PC, 900]]) {
  r = await place(admin, id, { zone: 'bench', x })
  ok(r.status === 200, `posé sur le plan de travail (x = ${x})`, r.data)
}
r = await place(admin, NAS, { zone: 'bench', x: 1500 })
ok(r.status === 200 && uOf(NAS) === '-/-' && rackRels(NAS) === '0', 'NAS passé de la baie au plan de travail : position en baie effacée', [uOf(NAS), rackRels(NAS)])
r = await place(admin, NAS, null)
ok(r.status === 200 && sql(`SELECT coalesce(bench_x::text,'-') FROM studio_items WHERE ci_id='${NAS}'`) === '-', 'NAS retiré du studio : plus de position', r.data)
r = await place(admin, NAS, inRack(RACK, 4))
ok(r.status === 200, 'NAS reposé au U 4', r.data)

// Périmètre de groupe : un CI rattaché à une machine d'un autre groupe est introuvable.
const MID = 'a1700000-0000-0000-0000-000000000001'
sql(`INSERT INTO machines(id, hostname, os, os_name, os_version, arch, agent_version, ip, online) VALUES
  ('${MID}', 'srv-perimetre-170', 'linux', 'Debian GNU/Linux 13', '13', 'amd64', '1.7.0', '198.51.100.170', true) ON CONFLICT (id) DO NOTHING;
  UPDATE machines SET group_id='${groupB}' WHERE id='${MID}'`)
await admin('POST', '/api/cmdb/sync')
const OUT = sql(`SELECT coalesce(id::text,'') FROM cis WHERE machine_id='${MID}'`)
ok(!!OUT, 'CI de la machine d’un autre groupe synchronisé', OUT)
r = await place(scoped, OUT, { zone: 'bench', x: 2500 })
ok(r.status === 404, 'hors du groupe du compte : placement 404', r.status)
r = await scoped('PUT', `/api/topology/studio/items/${OUT}`, { face: null, power_w: 10, capacity_w: null, battery_wh: null })
ok(r.status === 404, 'hors du groupe du compte : façade 404', r.status)
r = await scoped('POST', '/api/topology/studio/power', { source_ci: UPS, source_port: 'prise5', target_ci: OUT, target_port: 'alim1' })
ok(r.status === 404, 'hors du groupe du compte : câble d’alimentation 404', r.status)
r = await place(scoped, PC, { zone: 'bench', x: 950 })
ok(r.status === 200, 'dans le périmètre (CI sans machine) : placement accepté', r.data)
r = await place(admin, OUT, { zone: 'bench', x: 2500 })
ok(r.status === 200, 'administrateur : CI de l’autre groupe placé', r.data)

r = await admin('GET', `/api/topology/studio?site=${site}`)
scene = r.data
ok(JSON.stringify(dev(SW)?.placement) === JSON.stringify(inRack(RACK, 1)) && JSON.stringify(dev(SRV)?.placement) === JSON.stringify(inRack(RACK, 2, 2)), 'scène : placements en baie relus', [dev(SW)?.placement, dev(SRV)?.placement])
ok(dev(PC)?.placement?.zone === 'bench' && dev(PC).placement.x === 950 && dev(BOX)?.placement?.x === 0, 'scène : plan de travail relu', [dev(PC)?.placement, dev(BOX)?.placement])

// ---------------------------------------------------------------- Façade et valeurs
const item = (c, id, body) => c('PUT', `/api/topology/studio/items/${id}`, body)
r = await item(reader, UPS, { face: null, power_w: null, capacity_w: 1000, battery_wh: 600 })
ok(r.status === 403, 'lecture seule : façade et valeurs refusées (403)', r.status)
r = await item(filer, UPS, { face: null, power_w: null, capacity_w: 1000, battery_wh: 600 })
ok(r.status === 403, 'cmdb.write sans topology.edit : façade refusée (403)', r.status)
r = await item(admin, UPS, { face: null, power_w: null, capacity_w: 1000, battery_wh: 600 })
ok(r.status === 200 && r.data.ok === true, 'onduleur : 1000 W, 600 Wh', r.data)
for (const [id, w] of [[SRV, 200], [SW, 20], [NAS, 40]]) {
  r = await item(cabler, id, { face: null, power_w: w, capacity_w: null, battery_wh: null })
  ok(r.status === 200, `câbleur (topology.edit) : consommation ${w} W enregistrée`, r.data)
}
r = await item(admin, SRV, { face: null, power_w: -1, capacity_w: null, battery_wh: null })
ok(r.status === 400, 'consommation négative : 400', r.status)
r = await item(admin, UPS, { face: null, power_w: null, capacity_w: null, battery_wh: 2000000 })
ok(r.status === 400, 'batterie hors bornes : 400', r.status)
r = await item(admin, SRV, { face: null, power_w: 1, capacity_w: null, battery_wh: null, couleur: 'rouge' })
ok(r.status === 400, 'champ inconnu : 400', r.status)
const port = (key, side, media) => ({ key, label: key, side, media, up: null, speed_mbps: 0, vlan: null, uplink: false })
const manual = { form: 'switch', ports: [...['1', '2', '3', '4', '5', '6', '7', '8', '9', '10'].map((k) => port(k, 'front', 'rj45')), port('sfp1', 'front', 'sfp'), port('alim1', 'rear', 'power_in')], bays: 0, source: 'manual' }
r = await item(admin, SW, { face: { ...manual, form: 'grille-pain' }, power_w: 20, capacity_w: null, battery_wh: null })
ok(r.status === 400, 'forme de façade inconnue : 400', r.status)
r = await item(admin, SW, { face: { ...manual, ports: [port('1', 'front', 'rj45'), port('1', 'front', 'rj45')] }, power_w: 20, capacity_w: null, battery_wh: null })
ok(r.status === 400, 'port en double : 400', r.status)
r = await item(admin, VM, { face: null, power_w: 5, capacity_w: null, battery_wh: null })
ok(r.status === 400, 'VM hébergée : 400', r.status)
r = await item(admin, NOPE, { face: null, power_w: 5, capacity_w: null, battery_wh: null })
ok(r.status === 404, 'CI inconnu : 404', r.status)
r = await item(admin, SW, { face: manual, power_w: 20, capacity_w: null, battery_wh: null })
ok(r.status === 200, 'façade manuelle du commutateur (10 RJ45 + 1 SFP)', r.data)
r = await admin('GET', `/api/topology/studio?site=${site}`)
scene = r.data
ok(dev(SW)?.face.source === 'manual' && keys(SW, 'rj45').length === 10 && keys(SW, 'sfp').join() === 'sfp1' && dev(SW).power_w === 20, 'scène : façade manuelle et consommation relues', dev(SW))
ok(dev(UPS)?.capacity_w === 1000 && dev(UPS).battery_wh === 600 && dev(UPS).power_w === null, 'scène : capacité et batterie de l’onduleur relues', dev(UPS))
r = await item(admin, SW, { face: null, power_w: 20, capacity_w: null, battery_wh: null })
r = await admin('GET', `/api/topology/studio?site=${site}`)
scene = r.data
ok(r.status === 200 && dev(SW)?.face.source === 'deduced' && keys(SW, 'rj45').length === 8, 'retour à la façade déduite', dev(SW)?.face)

// ---------------------------------------------------------------- Câbles d'alimentation
const power = (c, source_ci, source_port, target_ci, target_port) => c('POST', '/api/topology/studio/power', { source_ci, source_port, target_ci, target_port })
r = await power(reader, UPS, 'prise1', SRV, 'alim1')
ok(r.status === 403, 'lecture seule : câble d’alimentation refusé (403)', r.status)
r = await power(filer, UPS, 'prise1', SRV, 'alim1')
ok(r.status === 403, 'cmdb.write sans topology.edit : câble refusé (403)', r.status)
r = await power(admin, UPS, 'prise1', SRV, 'alim1')
ok(r.status === 200 && r.data.id, 'onduleur · prise 1 → serveur · alim 1', r.data)
const P1 = r.data.id
r = await power(admin, UPS, 'prise2', SW, '')
ok(r.status === 200 && r.data.id, 'onduleur · prise 2 → commutateur (entrée par défaut)', r.data)
const P2 = r.data.id
r = await power(cabler, UPS, 'prise3', NAS, 'alim1')
ok(r.status === 200 && r.data.id, 'câbleur : onduleur · prise 3 → NAS', r.data)
const P3 = r.data.id
r = await power(admin, UPS, 'prise1', NAS, 'alim2')
ok(r.status === 409, 'prise déjà utilisée : 409', r.data)
r = await power(admin, UPS, 'prise4', SRV, 'alim1')
ok(r.status === 409, 'entrée déjà alimentée : 409', r.data)
r = await power(admin, SRV, 'prise9', UPS, 'alim1')
ok(r.status === 409 && /boucle/i.test(r.data?.error?.message ?? ''), 'boucle d’alimentation : 409', r.data)
r = await power(admin, UPS, 'alim1', PC, 'alim1')
ok(r.status === 400, 'source branchée sur une entrée : 400', r.status)
r = await power(admin, UPS, 'prise4', NAS, 'lan1')
ok(r.status === 400, 'cible branchée sur un port réseau : 400', r.status)
r = await power(admin, UPS, 'prise4', UPS, 'alim1')
ok(r.status === 400, 'même appareil des deux côtés : 400', r.status)
r = await power(admin, UPS, '', PC, 'alim1')
ok(r.status === 400, 'prise de la source manquante : 400', r.status)
r = await admin('POST', '/api/topology/studio/power', { source_ci: UPS, source_port: 'prise4', target_ci: PC, target_port: 'alim1', couleur: 'noir' })
ok(r.status === 400, 'champ inconnu : 400', r.status)
r = await power(admin, UPS, 'prise4', RET, 'alim1')
ok(r.status === 400, 'CI retiré : 400', r.status)
r = await power(admin, UPS, 'prise4', NOPE, 'alim1')
ok(r.status === 404, 'CI inconnu : 404', r.status)
r = await power(cabler, UPS, 'prise4', PC, 'alim1')
ok(r.status === 200 && r.data.id, 'câbleur : onduleur · prise 4 → poste', r.data)
const P4 = r.data.id
ok(sql(`SELECT count(*) FROM studio_power_links WHERE source_ci='${UPS}'`) === '4', 'quatre câbles d’alimentation en base', sql(`SELECT source_port, target_port FROM studio_power_links WHERE source_ci='${UPS}'`))

r = await reader('DELETE', `/api/topology/studio/power/${P4}`)
ok(r.status === 403, 'lecture seule : suppression refusée (403)', r.status)
r = await filer('DELETE', `/api/topology/studio/power/${P4}`)
ok(r.status === 403, 'cmdb.write sans topology.edit : suppression refusée (403)', r.status)
r = await cabler('DELETE', `/api/topology/studio/power/${P4}`)
ok(r.status === 200 && r.data.ok === true, 'câbleur : câble du poste supprimé', r.data)
r = await cabler('DELETE', `/api/topology/studio/power/${P4}`)
ok(r.status === 404, 'câble déjà supprimé : 404', r.status)
r = await admin('DELETE', `/api/topology/studio/power/${NOPE}`)
ok(r.status === 404, 'câble inconnu : 404', r.status)

// ---------------------------------------------------------------- Liens réseau (route existante) vus par le studio
const link = async (a_ci, a_port, b_ci, b_port) => {
  const x = await admin('POST', '/api/topology/links', { a_ci, a_port, b_ci, b_port, note: 'recette 1.7' })
  ok(x.status === 200 && x.data.id, `lien réseau ${a_port} ↔ ${b_port}`, x.data)
  return x.data.id
}
const L_BOX = await link(SW, '1', BOX, 'lan1')
const L_SRV = await link(SW, '2', SRV, 'eth1')
const L_NAS = await link(SW, '3', NAS, 'lan1')
const L_PC = await link(SW, '4', PC, 'eth1')
r = await cabler('PUT', `/api/topology/links/${L_PC}`, { hidden: true })
ok(r.status === 200, 'câbleur : lien du poste masqué', r.data)
r = await admin('GET', `/api/topology/studio?site=${site}`)
scene = r.data
const cab = (id) => scene.cables.find((c) => c.id === id)
ok([L_BOX, L_SRV, L_NAS].every((id) => cab(id)?.layer === 'network' && cab(id).media === 'copper' && cab(id).manual), 'scène : câbles réseau manuels, en cuivre', scene.cables)
ok(cab(L_PC)?.hidden === true, 'scène : lien masqué rendu avec hidden', cab(L_PC))
ok([P1, P2, P3].every((id) => cab(id)?.layer === 'power' && cab(id).media === 'power' && cab(id).a.ci === UPS) && !cab(P4), 'scène : câbles d’alimentation, source en a', scene.cables.filter((c) => c.layer === 'power'))
ok(cab(L_SRV) && [cab(L_SRV).a, cab(L_SRV).b].some((e) => e.ci === SRV && e.port === 'eth1'), 'clés de port égales à celles des liens', cab(L_SRV))
const used = scene.cables.flatMap((c) => [c.a, c.b])
ok(used.every((e) => dev(e.ci)?.face.ports.some((p) => p.key === e.port)), 'aucun câble sans port sur la façade', used)
r = await admin('PUT', `/api/topology/links/${L_PC}`, { hidden: false })
ok(r.status === 200, 'lien du poste réaffiché', r.data)

// ---------------------------------------------------------------- « Et si ça tombe ? »
const sim = (c, body) => c('POST', '/api/topology/studio/simulate', body)
// Instantané des tables que le studio ou la CMDB pourraient écrire.
const snapshot = () =>
  sql(`SELECT concat_ws(' | ',
    (SELECT count(*)||':'||coalesce(md5(string_agg(t::text, ',' ORDER BY t.ci_id)),'') FROM studio_items t),
    (SELECT count(*)||':'||coalesce(md5(string_agg(t::text, ',' ORDER BY t.id)),'') FROM studio_power_links t),
    (SELECT count(*)||':'||coalesce(md5(string_agg(concat_ws('/', t.id, t.rack_u, t.rack_height, t.status, t.updated_at), ',' ORDER BY t.id)),'') FROM cis t),
    (SELECT count(*)||':'||coalesce(md5(string_agg(t.id::text, ',' ORDER BY t.id)),'') FROM ci_relations t),
    (SELECT count(*) FROM ci_history),
    (SELECT count(*)||':'||coalesce(md5(string_agg(concat_ws('/', t.id, t.hidden, t.manual, t.conflict), ',' ORDER BY t.id)),'') FROM topo_links t),
    (SELECT coalesce(max(id),0) FROM audit_log))`)
// Les liens réseau relancent une reconstruction en tâche de fond : attendre qu'elle soit finie.
async function settle() {
  let last = snapshot()
  for (let i = 0; i < 20; i++) {
    await sleep(1000)
    const again = snapshot()
    if (again === last) break
    last = again
  }
  return last
}
let before = await settle()
const L = (res, id) => res.lost.find((x) => x.id === id)
const noWrite = (what) => {
  const now = snapshot()
  ok(now === before, `simulation : rien n’est écrit en base (${what})`, { before, now })
}

r = await sim(blind, { devices: [UPS], cables: [], mains: false })
ok(r.status === 403, 'sans cmdb.read : simulation refusée (403)', r.status)
r = await sim(anon, { devices: [UPS], cables: [], mains: false })
ok(r.status === 401, 'sans session : simulation refusée (401)', r.status)
r = await sim(admin, { devices: [NOPE], cables: [], mains: false })
ok(r.status === 404, 'appareil inconnu : 404', r.status)
r = await sim(admin, { devices: [VM], cables: [], mains: false })
ok(r.status === 404, 'VM (hors de la scène) : 404', r.status)
r = await sim(admin, { devices: [RET], cables: [], mains: false })
ok(r.status === 404, 'CI retiré : 404', r.status)
r = await sim(admin, { devices: [], cables: [NOPE], mains: false })
ok(r.status === 404, 'câble inconnu : 404', r.status)
r = await sim(admin, { devices: [], cables: [], mains: false, couper: true })
ok(r.status === 400, 'champ inconnu : 400', r.status)
r = await sim(admin, { devices: Array.from({ length: 501 }, () => UPS), cables: [], mains: false })
ok(r.status === 400, 'plus de 500 appareils : 400', r.status)

// Secteur coupé : tout ce qui est derrière l'onduleur tient, autonomie estimée.
r = await sim(reader, { devices: [], cables: [], mains: true })
ok(r.status === 200, 'lecture seule : simulation permise (cmdb.read)', r.data)
let res = r.data
const ups = res.ups?.find((u) => u.id === UPS)
ok(![SW, SRV, NAS, UPS].some((id) => L(res, id)), 'secteur coupé : rien ne tombe derrière l’onduleur', res.lost)
ok(ups?.load_w === 260 && ups.capacity_w === 1000 && ups.runtime_min === 138 && ups.overload === false, 'onduleur : 260 W, autonomie 600 Wh / 260 W × 60 = 138 min', ups)
ok(res.warnings.some((w) => /aucune alimentation déclarée/.test(w) && w.includes(N('BOX'))), 'avertissement : la box n’a pas de source déclarée', res.warnings)
noWrite('refus, erreurs et secteur coupé')

// Surcharge et donnée manquante.
await item(admin, UPS, { face: null, power_w: null, capacity_w: 200, battery_wh: 600 })
r = await sim(admin, { devices: [], cables: [], mains: true })
ok(r.data.ups?.find((u) => u.id === UPS)?.overload === true, 'charge au-delà de la capacité : surcharge signalée', r.data.ups)
await item(admin, UPS, { face: null, power_w: null, capacity_w: 1000, battery_wh: null })
r = await sim(admin, { devices: [], cables: [], mains: true })
ok(r.data.ups?.find((u) => u.id === UPS)?.runtime_min === null, 'batterie non renseignée : autonomie inconnue (null)', r.data.ups)
await item(admin, UPS, { face: null, power_w: null, capacity_w: 1000, battery_wh: 600 })
before = await settle()

// Onduleur coupé : alimentation, dépendances, services, isolement.
r = await sim(admin, { devices: [UPS], cables: [], mains: false })
res = r.data
ok(r.status === 200 && L(res, UPS)?.reason === 'cut', 'onduleur coupé : marqué « coupé »', res.lost)
ok([SRV, SW, NAS].every((id) => L(res, id)?.reason === 'power' && L(res, id).via === N('UPS')), 'serveur, commutateur et NAS perdus par l’alimentation, via l’onduleur', res.lost)
ok(L(res, VM)?.reason === 'dependency' && L(res, VM).via === N('SRV'), 'VM perdue par dépendance (hébergée par le serveur)', L(res, VM))
ok(res.services.some((s) => s.id === SVC && s.reason === 'dependency') && !L(res, SVC), 'service touché, listé dans « services » seulement', res.services)
ok(L(res, PC)?.reason === 'network', 'poste isolé : son commutateur est éteint', L(res, PC))
ok(!L(res, BOX), 'la box (sortie) reste en marche', res.lost)
ok(res.ups.length === 0 || !res.ups.some((u) => u.id === UPS), 'onduleur coupé : aucune autonomie annoncée', res.ups)
ok(res.lost.findIndex((x) => x.id === SRV) < res.lost.findIndex((x) => x.id === NAS), 'ordre : criticité haute d’abord', res.lost.map((x) => x.label))

// Commutateur coupé : isolements seulement, sans propagation.
r = await sim(admin, { devices: [SW], cables: [], mains: false })
res = r.data
ok([SRV, NAS, PC].every((id) => L(res, id)?.reason === 'network') && !L(res, VM) && res.services.length === 0, 'commutateur coupé : isolement réseau, sans propagation aux VM', res)

// Câbles coupés.
r = await sim(admin, { devices: [], cables: [L_PC], mains: false })
ok(r.status === 200 && L(r.data, PC)?.reason === 'network' && r.data.lost.length === 1, 'câble du poste coupé : poste isolé, rien d’autre', r.data.lost)
r = await sim(admin, { devices: [], cables: [P1], mains: false })
ok(L(r.data, SRV)?.reason === 'power' && L(r.data, VM)?.reason === 'dependency', 'câble d’alimentation du serveur coupé : serveur et VM perdus', r.data.lost)
noWrite('appareils et câbles coupés')
r = await power(admin, UPS, 'prise5', SRV, 'alim2')
const P5 = r.data.id
before = await settle()
r = await sim(admin, { devices: [], cables: [P1], mains: false })
ok(r.status === 200 && !L(r.data, SRV), 'deux alimentations : une seule suffit', r.data.lost)
r = await sim(admin, { devices: [], cables: [P1, P5], mains: false })
ok(L(r.data, SRV)?.reason === 'power', 'deux alimentations coupées : serveur perdu', r.data.lost)
r = await sim(admin, { devices: [SW, SW], cables: [L_BOX, L_BOX], mains: true })
ok(r.status === 200, 'doublons et secteur ensemble : accepté', r.status)
noWrite('double alimentation, doublons')

// Lien masqué : ignoré par la simulation.
r = await admin('PUT', `/api/topology/links/${L_NAS}`, { hidden: true })
before = await settle()
r = await sim(admin, { devices: [], cables: [L_NAS], mains: false })
ok(r.status === 200 && !L(r.data, NAS), 'lien masqué coupé : sans effet (il était déjà ignoré)', r.data.lost)
noWrite('lien masqué')
await admin('PUT', `/api/topology/links/${L_NAS}`, { hidden: false })

// Aucune simulation dans le journal d'audit.
r = await admin('GET', '/api/audit?q=simulat&per_page=50')
ok(r.status === 200 && !(r.data.items ?? []).some((e) => e.action.startsWith('studio.')), 'simulation : aucune entrée d’audit', r.data.items?.map((e) => e.action))

// ---------------------------------------------------------------- Journal d'audit
const audit = async (action) => (await admin('GET', `/api/audit?action=${action}&per_page=200`)).data.items ?? []
let a = await audit('studio.placement')
ok(a.some((e) => e.target.includes(N('SRV')) && e.username === 'admin' && e.detail?.rack === N('BAIE')), 'audit : studio.placement (CI, compte, baie)', a.slice(0, 2))
ok(a.some((e) => e.target.includes(N('PC')) && e.username === 'perimetre170'), 'audit : placement fait par un technicien limité', a.map((e) => e.username))
ok(!a.some((e) => ['cableur170', 'lecteur170', 'fiche170'].includes(e.username)), 'audit : aucun placement refusé journalisé', a.map((e) => e.username))
a = await audit('studio.item')
ok(a.some((e) => e.target.includes(N('UPS')) && e.detail?.battery_wh === 600) && a.some((e) => e.username === 'cableur170'), 'audit : studio.item (valeurs, compte)', a.slice(0, 2))
ok(a.some((e) => e.target.includes(N('SW')) && e.detail?.face?.form === 'switch'), 'audit : façade manuelle résumée (forme, ports)', a.filter((e) => e.detail?.face))
a = await audit('studio.power_create')
ok(a.some((e) => e.detail?.id === P1 && e.target.includes(N('UPS')) && e.target.includes(N('SRV'))), 'audit : studio.power_create (source → cible)', a.slice(0, 2))
a = await audit('studio.power_delete')
ok(a.some((e) => e.detail?.id === P4 && e.username === 'cableur170'), 'audit : studio.power_delete', a.slice(0, 2))
r = await reader('GET', '/api/audit?action=studio.placement')
ok(r.status === 403, 'lecture seule : journal d’audit non lisible', r.status)

// ---------------------------------------------------------------- Rangement de fin
// Retrait du studio, puis contrôle d'une scène relue sans erreur.
r = await admin('DELETE', `/api/topology/studio/power/${P5}`)
ok(r.status === 200, 'câble de la seconde alimentation supprimé', r.data)
r = await place(admin, OUT, null)
ok(r.status === 200, 'CI de l’autre groupe retiré du studio', r.data)
r = await admin('GET', '/api/topology/studio')
ok(r.status === 200 && isArr(r.data), 'scène du parc entier relue', r.status)

console.log(fails ? `\n${fails} échec(s)` : '\nTout est vert')
process.exit(fails ? 1 : 0)
