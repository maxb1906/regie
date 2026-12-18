// Recette 1.5.1 : CMDB limitée au parc et aux ajouts manuels, ajout depuis la
// découverte, CI-groupes de la topologie, mise en forme (parents, ajouts) et
// flux d'événements en direct.
// À lancer contre une instance de test VIDE (schéma isolé) :
//   REGIE_URL=http://localhost:8095 REGIE_ADMIN_PASSWORD=… REGIE_TEST_SCHEMA=… node tests/e2e/v151.mjs
// psql doit être dans le PATH (ou REGIE_PSQL) : les équipements découverts sont injectés en SQL.
import { execFileSync } from 'node:child_process'

const BASE = process.env.REGIE_URL ?? 'http://localhost:8080'
const PW = process.env.REGIE_ADMIN_PASSWORD ?? ''
const SCHEMA = process.env.REGIE_TEST_SCHEMA ?? ''
if (!PW || !SCHEMA) {
  console.error('Définir REGIE_ADMIN_PASSWORD et REGIE_TEST_SCHEMA (instance de test)')
  process.exit(2)
}
let fails = 0
const ok = (cond, msg, extra) => {
  console.log(`${cond ? 'OK  ' : 'FAIL'} ${msg}${!cond && extra !== undefined ? ' → ' + JSON.stringify(extra).slice(0, 400) : ''}`)
  if (!cond) fails++
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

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
r = await admin('POST', '/api/users', { username: 'lecteur151', display_name: 'Lecteur', email: '', role: 'readonly', all_groups: true, password: 'Lecteur-Test-2026!' })
const reader = client()
r = await reader('POST', '/api/auth/login', { username: 'lecteur151', password: 'Lecteur-Test-2026!' })
ok(r.status === 200, 'connexion lecteur', r.data)

// ---------------------------------------------------------------- CMDB = parc + ajouts manuels
const PRN = 'a1510000-0000-0000-0000-000000000001'
const SW = 'a1510000-0000-0000-0000-000000000002'
sql(`INSERT INTO discovered_devices (id, ip, mac, hostname, device_type) VALUES
  ('${PRN}', '198.51.100.21', 'aa:15:10:00:00:01', 'imprimante-151', 'printer'),
  ('${SW}', '198.51.100.22', 'aa:15:10:00:00:02', 'switch-151', 'network')`)
r = await admin('POST', '/api/cmdb/sync')
ok(r.status === 200, 'synchronisation CMDB lancée', r.data)
await sleep(1500)
r = await admin('GET', '/api/cmdb/cis?q=151')
ok(r.status === 200 && (r.data.items ?? []).length === 0, 'la synchronisation ne crée aucun CI pour les équipements découverts', r.data.items)

r = await admin('GET', '/api/cmdb/device-cis')
ok(r.status === 200 && Array.isArray(r.data) && r.data.length === 0, 'aucun équipement dans la CMDB au départ', r.data)
r = await reader('POST', '/api/cmdb/device-cis', { device_id: PRN })
ok(r.status === 403, 'lecture seule : ajout à la CMDB refusé', r.status)
r = await admin('POST', '/api/cmdb/device-cis', { device_id: '00000000-0000-0000-0000-00000000dead' })
ok(r.status === 404, 'équipement inconnu : 404', r.status)
r = await admin('POST', '/api/cmdb/device-cis', { device_id: PRN })
ok(r.status === 200 && r.data.id, 'imprimante ajoutée à la CMDB', r.data)
const prnCI = r.data.id
r = await admin('POST', '/api/cmdb/device-cis', { device_id: PRN })
ok(r.status === 409, 'second ajout refusé (déjà dans la CMDB)', r.status)
r = await admin('GET', `/api/cmdb/cis/${prnCI}`)
ok(r.data?.ci?.class_id === 'peripheral' && r.data.ci.ip === '198.51.100.21' && r.data.ci.name === 'imprimante-151', 'classe, nom et IP repris de la découverte', r.data?.ci)
r = await admin('POST', '/api/cmdb/device-cis', { device_id: SW, class_id: 'network' })
ok(r.status === 200, 'switch ajouté avec une classe choisie', r.data)
r = await reader('GET', '/api/cmdb/device-cis')
ok(r.status === 200 && r.data.length === 2 && r.data.every((x) => x.ref && x.ci_id), 'lecture seule : correspondances équipement → CI visibles', r.data)
r = await admin('POST', '/api/cmdb/device-cis', { device_id: PRN, extra: 1 })
ok(r.status === 400, 'champ inconnu refusé', r.status)

// ---------------------------------------------------------------- CI-groupes de la topologie
const mk = async (name, ip) => {
  const x = await admin('POST', '/api/cmdb/cis', { class_id: 'server', name, status: 'in_service', criticality: 'high', site_id: '', owner_contact_id: '', manufacturer: '', model: '', serial: '', asset_tag: '', ip, description: '', attrs: {} })
  return x.data.id
}
const pve = await mk('pve-151', '198.51.100.10')
const vm1 = await mk('vm-151-a', '198.51.100.11')
const vm2 = await mk('vm-151-b', '198.51.100.12')
for (const g of [vm1, vm2]) {
  r = await admin('POST', '/api/cmdb/relations', { type: 'hosts', source_id: pve, target_id: g })
  ok(r.status === 200, 'relation « héberge »', r.data)
}
r = await admin('PUT', '/api/topology/views/services', { positions: {}, groups: [], annotations: [], hidden: [], parents: {}, added: [pve] })
ok(r.status === 200, 'hôte ajouté à la vue des services', r.data)
r = await admin('GET', '/api/topology/views/services')
ok(r.data.nodes.some((n) => n.id === pve && n.added) && !r.data.nodes.some((n) => n.id === vm1), 'CI ajouté présent, invités absents tant qu’il n’est pas un groupe', r.data.nodes)

r = await reader('PUT', `/api/topology/containers/${pve}`, { enabled: true })
ok(r.status === 403, 'lecture seule : CI-groupe refusé', r.status)
r = await admin('PUT', `/api/topology/containers/${pve}`, { enabled: true })
ok(r.status === 200, 'hôte affiché comme groupe', r.data)
r = await admin('GET', '/api/topology/containers')
ok(r.data.some((c) => c.ci_id === pve && c.hosted === 2), 'liste des CI-groupes (2 hébergés)', r.data)
r = await admin('GET', '/api/topology/views/services')
const byId = new Map(r.data.nodes.map((n) => [n.id, n]))
ok(byId.get(pve)?.container && byId.get(vm1)?.parent === pve && byId.get(vm2)?.parent === pve, 'les VM sont dans leur hôte', r.data.nodes)
ok(r.data.edges.filter((e) => e.kind === 'hosts' && e.source === pve).length === 2, 'relations « héberge » présentes entre les CI affichés', r.data.edges)

r = await admin('PUT', '/api/topology/views/services', { positions: {}, groups: [], annotations: [], hidden: [], parents: { [vm2]: '' }, added: [pve] })
ok(r.status === 200, 'VM sortie du groupe (mise en forme)', r.data)
r = await admin('GET', '/api/topology/views/services')
ok(r.data.layout.parents?.[vm2] === '' && Array.isArray(r.data.layout.added), 'choix de l’opérateur conservé (parents, ajouts)', r.data.layout)
r = await admin('PUT', '/api/topology/views/services', { positions: {}, groups: [], annotations: [], hidden: [], parents: {}, added: [], bogus: 1 })
ok(r.status === 400, 'mise en forme : champ inconnu refusé', r.status)

r = await admin('PUT', `/api/topology/containers/${pve}`, { enabled: false })
r = await admin('GET', '/api/topology/views/services')
ok(!r.data.nodes.some((n) => n.parent === pve), 'groupe retiré : plus de contenu', r.data.nodes)
r = await admin('GET', '/api/audit?q=topology.container')
ok(r.status === 200 && JSON.stringify(r.data).includes('topology.container'), 'CI-groupe journalisé dans l’audit', r.status)

// ---------------------------------------------------------------- Flux en direct
r = await fetch(BASE + '/api/live')
ok(r.status === 401, 'flux en direct : session obligatoire', r.status)

async function listen(c, ms) {
  const ac = new AbortController()
  const got = []
  const res = await fetch(BASE + '/api/live', { headers: { Cookie: c.cookie() }, signal: ac.signal })
  const done = (async () => {
    const dec = new TextDecoder()
    try {
      for await (const chunk of res.body) {
        for (const m of dec.decode(chunk).matchAll(/data: (\w+)/g)) got.push(m[1])
      }
    } catch {}
  })()
  return { status: res.status, type: res.headers.get('content-type'), got, stop: async () => { await sleep(ms); ac.abort(); await done } }
}
const la = await listen(admin, 1200)
const lr = await listen(reader, 1200)
ok(la.status === 200 && (la.type ?? '').startsWith('text/event-stream'), 'flux ouvert (text/event-stream)', la)
await sleep(200)
r = await admin('POST', '/api/tickets', { type: 'incident', title: 'Test du flux 1.5.1', description: '', impact: 3, urgency: 3, category: '', requester_contact_id: null, queue_id: null, assignee_id: null, ci_ids: [], machine_ids: [] })
ok(r.status === 200, 'ticket créé', r.data)
await la.stop()
await lr.stop()
ok(la.got.includes('tickets'), 'administrateur prévenu : « tickets »', la.got)
ok(lr.got.includes('tickets'), 'lecture seule (tickets.read) prévenue aussi', lr.got)
ok(!la.got.some((x) => x.length > 20), 'seul le domaine est envoyé, aucun contenu', la.got)

console.log(fails ? `\n${fails} échec(s)` : '\nTout est vert')
process.exit(fails ? 1 : 0)
