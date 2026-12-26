// Recette 1.6.1 : un équipement découvert, ajouté à la CMDB, peut être renommé
// et garde son nom après synchronisation. Le nom d'une machine reste celui de l'agent.
// À lancer contre une instance de test VIDE (schéma isolé) :
//   REGIE_URL=http://localhost:8095 REGIE_ADMIN_PASSWORD=… REGIE_TEST_SCHEMA=… node tests/e2e/v161.mjs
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

const RTR = 'a1610000-0000-0000-0000-000000000001'
const SW = 'a1610000-0000-0000-0000-000000000002'
sql(`INSERT INTO discovered_devices (id, ip, mac, device_type) VALUES ('${RTR}', '198.51.100.31', 'aa:16:10:00:00:01', 'network');
  INSERT INTO discovered_devices (id, ip, mac, device_type, snmp) VALUES ('${SW}', '198.51.100.32', 'aa:16:10:00:00:02', 'network', '{"sys_name":"sw-usine"}')`)

const sync = async () => {
  const s = await admin('POST', '/api/cmdb/sync')
  ok(s.status === 200, 'synchronisation CMDB lancée', s.data)
  await sleep(1500)
}

for (const [device, from, source, to] of [
  [RTR, '198.51.100.31', 'auto:decouverte', 'Routeur du bureau'],
  [SW, 'sw-usine', 'auto:snmp', 'Switch du local technique'],
]) {
  r = await admin('POST', '/api/cmdb/device-cis', { device_id: device, class_id: 'network' })
  ok(r.status === 200, `${from} : ajouté à la CMDB`, r.data)
  const url = `/api/cmdb/cis/${r.data.id}`
  let ci = (await admin('GET', url)).data.ci
  ok(ci.name === from && ci.sources?.name === source, `${from} : nom proposé par ${source}`, [ci.name, ci.sources])
  r = await admin('PUT', url, { name: '  ' })
  ok(r.status === 400, `${from} : nom vide refusé`, r.data)
  r = await admin('PUT', url, { name: to })
  ok(r.status === 200, `${from} : renommage accepté`, r.data)
  await sync()
  ci = (await admin('GET', url)).data.ci
  ok(ci.name === to && ci.sources?.name === 'manuel', `${from} : le nom choisi survit à la synchronisation`, [ci.name, ci.sources])
  ok(ci.sources?.ip === source, `${from} : l'IP reste suivie automatiquement`, ci.sources)
  r = await admin('PUT', url, { ip: '198.51.100.99' })
  ok(r.status === 400, `${from} : l'IP automatique reste verrouillée`, r.data)
}

// Machine avec agent : le nom suit l'ordinateur.
const M = sql(`INSERT INTO machines (hostname, os) VALUES ('PC-161', 'windows') RETURNING id`)
await sync()
const id = sql(`SELECT id FROM cis WHERE machine_id='${M}'`)
r = await admin('PUT', `/api/cmdb/cis/${id}`, { name: 'Autre nom' })
ok(r.status === 400 && /agent/.test(JSON.stringify(r.data)), 'machine avec agent : nom verrouillé, message clair', r.data)

console.log(fails ? `\n${fails} échec(s)` : '\nTout est OK')
process.exit(fails ? 1 : 0)
