// Recette 1.6.4 : la classe des fiches créées par la découverte avant la 1.5.1
// se modifie. Leur type portait encore la marque « automatique ».
// À lancer contre une instance de test (schéma isolé) :
//   REGIE_URL=http://localhost:8095 REGIE_ADMIN_PASSWORD=… REGIE_TEST_SCHEMA=… node tests/e2e/v164.mjs
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'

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
// Fiches telles que la 1.5.0 les écrivait.
const old = (name, cls, type) => sql(`INSERT INTO cis(class_id, name, attrs, sources) VALUES ('${cls}', '${name}-${RUN}', '{"device_type":"${type}"}',
  '{"name":"auto:decouverte","ip":"auto:decouverte","macs":"auto:decouverte","attrs.device_type":"auto:decouverte"}') RETURNING id`)
const A = old('vieux-autre', 'peripheral', 'autre')
const B = old('vieux-switch', 'network', 'switch')
const C = old('vieille-imprimante', 'peripheral', 'imprimante')
const M = sql(`INSERT INTO cis(class_id, name, attrs, sources) VALUES ('server', 'machine-${RUN}', '{"cpu":"Xeon"}', '{"attrs.cpu":"auto:inventaire"}') RETURNING id`)

if (process.env.REGIE_SANS_MIGRATION !== '1') sql(readFileSync(new URL('../../server/migrations/3760_cmdb_type_unlock.sql', import.meta.url), 'utf8'))

const url = (id) => '/api/cmdb/cis/' + id
const get = async (id) => (await admin('GET', url(id))).data.ci
r = await admin('PUT', url(A), { class_id: 'server', attrs: { device_type: 'NAS' } })
ok(r.status === 200 && (await get(A)).class_label === 'NAS', 'autre classe et type', r.data)
r = await admin('PUT', url(B), { attrs: { device_type: 'routeur' } })
ok(r.status === 200 && (await get(B)).class_label === 'Routeur', 'autre type, même classe', r.data)
r = await admin('PUT', url(C), { attrs: { device_type: '' } })
ok(r.status === 200 && (await get(C)).class_label === 'Périphérique', 'sans précision', r.data)
await admin('POST', '/api/cmdb/sync')
await sleep(1500)
ok((await get(A)).class_label === 'NAS' && (await get(B)).class_label === 'Routeur', 'le choix survit à la synchronisation')
const D = old('vieux-copie', 'network', 'pare-feu')
if (process.env.REGIE_SANS_MIGRATION !== '1') sql(readFileSync(new URL('../../server/migrations/3760_cmdb_type_unlock.sql', import.meta.url), 'utf8'))
r = await admin('POST', url(D) + '/duplicate')
ok(r.status === 200 && (await get(r.data.id)).class_label === 'Pare-feu', 'la copie d’une fiche garde son type', r.data)

// Ce qui est vraiment alimenté reste verrouillé.
r = await admin('PUT', url(M), { attrs: { cpu: 'Autre' } })
ok(r.status === 400, 'processeur lu par l’agent : toujours verrouillé', r.data)
ok((await get(A)).sources?.ip === 'auto:decouverte', 'l’IP reste suivie automatiquement')

console.log(fails ? `\n${fails} échec(s)` : '\nTout est OK')
process.exit(fails ? 1 : 0)
