// Recette 1.6.3 : un seul libellé par CI (son type, sinon sa classe), le même
// partout, et un seul filtre.
// À lancer contre une instance de test (schéma isolé) :
//   REGIE_URL=http://localhost:8095 REGIE_ADMIN_PASSWORD=… REGIE_TEST_SCHEMA=… node tests/e2e/v163.mjs
import { execFileSync } from 'node:child_process'
import { kindLabel } from '../../web/src/features/cmdb/kind.ts'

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

const RUN = Date.now().toString(36)
const classes = (await admin('GET', '/api/cmdb/classes')).data
const mk = async (class_id, name, device_type, extra = {}) => {
  const x = await admin('POST', '/api/cmdb/cis', { class_id, name, attrs: device_type ? { device_type } : {}, ...extra })
  if (x.status !== 200) ok(false, `création ${name}`, x.data)
  return x.data.id
}
const get = async (id) => (await admin('GET', `/api/cmdb/cis/${id}`)).data.ci

// Chaque type : la base, l'API et la console donnent le même libellé.
const ids = {}
for (const c of classes) {
  const types = c.fields.find((f) => f.key === 'device_type')?.options
  if (!types) continue
  const bad = []
  for (const t of ['', ...types]) {
    const id = (ids[`${c.id}|${t}`] = await mk(c.id, `${c.id}-${t || 'vide'}-${RUN}`, t))
    const got = (await get(id)).class_label
    if (got !== kindLabel(c.label, t)) bad.push([t, got])
  }
  ok(bad.length === 0, `${c.label} : ${types.length + 1} libellés identiques`, bad)
}
const label = async (k) => (await get(ids[k])).class_label
ok((await label('peripheral|autre')) === 'Périphérique' && (await label('server|')) === 'Serveur', '« autre » ou rien : la classe seule')
ok((await label('server|NAS')) === 'NAS' && (await label('peripheral|écran')) === 'Écran', 'type précis : le type seul')

// Filtre et tri.
const list = async (qs) => (await admin('GET', '/api/cmdb/cis?per_page=200&q=' + RUN + qs)).data.items
let l = await list('&class=server&type=NAS')
ok(l.length === 1 && l[0].class_label === 'NAS', 'filtre sur un type', l)
l = await list('&class=server')
ok(l.length === 7 && l.some((c) => c.class_label === 'NAS') && l.some((c) => c.class_label === 'Serveur'), 'filtre sur une classe : tous ses types', l.map((c) => c.class_label))
l = (await list('&sort=class&dir=asc')).map((c) => c.class_label)
const pos = (x) => l.indexOf(x)
ok(pos('Imprimante') < pos('NAS') && pos('NAS') < pos('Routeur') && pos('Routeur') < pos('Serveur') && pos('Serveur') < pos('Tablette'), 'tri sur le libellé affiché', l)

// Même libellé dans les écrans voisins.
const NAS = ids['server|NAS'], SW = ids['network|switch']
await admin('POST', '/api/cmdb/relations', { type: 'connected_to', source_id: SW, target_id: NAS })
r = await admin('GET', `/api/cmdb/cis/${SW}/relations`)
ok(JSON.stringify(r.data).includes('"class_label":"NAS"'), 'relations', r.data)
r = await admin('GET', '/api/cmdb/cis/' + NAS + '/impact')
ok(r.status === 200, 'impact', r.data)
const G = await mk('server', `garantie-${RUN}`, 'hyperviseur')
await admin('PUT', '/api/cmdb/cis/' + G, { attrs: { warranty_end: new Date(Date.now() + 5 * 864e5).toISOString().slice(0, 10) } })
r = await admin('GET', '/api/cmdb/expiring')
ok(JSON.stringify(r.data).includes('"class_label":"Hyperviseur"'), 'échéances', r.data)
await admin('PUT', '/api/cmdb/cis/' + SW, { ip: '198.51.100.63' })
r = await admin('GET', '/api/topology/candidates')
ok(Array.isArray(r.data) && r.data.find((c) => c.id === SW)?.class_label === 'Switch', 'topologie : CI à interroger', r.data)
sql(`INSERT INTO discovered_devices (id, ip, mac, device_type) VALUES (gen_random_uuid(), '198.51.100.64', 'aa:16:30:00:00:01', 'printer')`)
r = await admin('GET', '/api/discovery/devices?class=peripheral&class_type=imprimante')
ok(r.data.length === 1 && r.data[0].class_label === 'Imprimante', 'découverte : libellé et filtre', r.data)

console.log(fails ? `\n${fails} échec(s)` : '\nTout est OK')
process.exit(fails ? 1 : 0)
