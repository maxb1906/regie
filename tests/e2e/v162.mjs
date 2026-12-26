// Recette 1.6.2 : mêmes classes et mêmes types dans la CMDB et la découverte,
// classe modifiable, choix de la classe et du type à l'ajout.
// À lancer contre une instance de test (schéma isolé) :
//   REGIE_URL=http://localhost:8095 REGIE_ADMIN_PASSWORD=… REGIE_TEST_SCHEMA=… node tests/e2e/v162.mjs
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

const ID = (n) => `a1620000-0000-0000-0000-00000000000${n}`
const [NAS, RTR, INC, WIN] = [1, 2, 3, 4].map(ID)
sql(`INSERT INTO discovered_devices (id, ip, mac, device_type, snmp) VALUES
  ('${NAS}', '198.51.100.41', 'aa:16:20:00:00:01', 'nas', NULL),
  ('${RTR}', '198.51.100.42', 'aa:16:20:00:00:02', 'network', '{"sys_descr":"RouterOS CCR"}'),
  ('${INC}', '198.51.100.43', 'aa:16:20:00:00:03', 'unknown', NULL),
  ('${WIN}', '198.51.100.44', 'aa:16:20:00:00:04', 'windows', NULL)`)

// Chaque classe de matériel a un champ « Type », et le NAS est un serveur.
const classes = (await admin('GET', '/api/cmdb/classes')).data
const types = (id) => classes.find((c) => c.id === id)?.fields.find((f) => f.key === 'device_type')?.options ?? []
for (const [id, t] of [['workstation', 'portable'], ['server', 'hyperviseur'], ['server', 'NAS'], ['network', 'contrôleur Wi-Fi'], ['network', "point d'accès 4G/5G"], ['peripheral', 'onduleur']])
  ok(types(id).includes(t), `${id} propose « ${t} »`, types(id))
ok(!types('peripheral').includes('NAS'), 'le NAS n’est plus un périphérique', types('peripheral'))

// La découverte parle comme la CMDB.
const devices = async (qs = '') => (await admin('GET', '/api/discovery/devices' + qs)).data
const dev = async (id) => (await devices()).find((d) => d.id === id)
for (const [id, cls, type] of [[NAS, 'server', 'NAS'], [RTR, 'network', 'routeur'], [INC, '', ''], [WIN, 'workstation', '']]) {
  const d = await dev(id)
  ok(d.class_id === cls && d.class_type === type && !d.in_cmdb, `découverte : ${d.ip} → ${cls || 'non identifié'} ${type}`, d)
}
ok((await dev(NAS)).class_label === classes.find((c) => c.id === 'server').label, 'découverte : libellé de la classe CMDB')
const none = await devices('?class=none')
ok(none.some((d) => d.id === INC) && none.every((d) => !d.class_id), 'filtre « non identifié »', none)
ok((await devices('?class=server')).every((d) => d.class_id === 'server'), 'filtre par classe')

// Ajout avec un choix explicite.
r = await admin('POST', '/api/cmdb/device-cis', { device_id: INC, class_id: 'network', device_type: 'imprimante' })
ok(r.status === 400, 'ajout : type d’une autre classe refusé', r.data)
r = await admin('POST', '/api/cmdb/device-cis', { device_id: INC, class_id: 'server', device_type: 'hyperviseur' })
ok(r.status === 200, 'ajout : classe et type choisis', r.data)
let d = await dev(INC)
ok(d.in_cmdb && d.class_id === 'server' && d.class_type === 'hyperviseur', 'la découverte reprend la classe du CI', d)
r = await admin('POST', '/api/cmdb/device-cis', { device_id: RTR })
let ci = (await admin('GET', `/api/cmdb/cis/${r.data.id}`)).data.ci
ok(ci.class_id === 'network' && ci.attrs.device_type === 'routeur', 'ajout sans choix : classe et type reconnus', ci)
r = await admin('POST', '/api/cmdb/device-cis', { device_id: NAS, class_id: 'network' })
ci = (await admin('GET', `/api/cmdb/cis/${r.data.id}`)).data.ci
ok(r.status === 200 && ci.class_id === 'network' && !ci.attrs.device_type, 'type reconnu écarté si la classe choisie ne le propose pas', ci)

// Changement de classe.
r = await admin('POST', '/api/cmdb/cis', { class_id: 'peripheral', name: 'BOITIER-162', attrs: { device_type: 'onduleur', firmware: '3.1', purchase_date: '2026-01-02' } })
const url = `/api/cmdb/cis/${r.data.id}`
r = await admin('PUT', url, { class_id: 'network' })
ok(r.status === 200, 'classe modifiée sans préciser le type', r.data)
ci = (await admin('GET', url)).data.ci
ok(ci.class_id === 'network' && !ci.attrs.device_type && ci.attrs.firmware === '3.1' && ci.attrs.purchase_date === '2026-01-02', 'champs communs gardés, type étranger effacé', ci.attrs)
const hist = JSON.stringify((await admin('GET', url + '/history')).data)
ok(hist.includes('attrs.device_type') && hist.includes('onduleur'), 'la valeur effacée est dans l’historique', hist)
r = await admin('PUT', url, { class_id: 'server', attrs: { device_type: 'serveur physique' } })
ci = (await admin('GET', url)).data.ci
ok(r.status === 200 && ci.class_id === 'server' && ci.attrs.device_type === 'serveur physique', 'classe et type modifiés ensemble', [r.data, ci.attrs])
r = await admin('PUT', url, { class_id: 'inconnue' })
ok(r.status === 400, 'classe inconnue refusée', r.data)

// Machine avec agent : la classe suit le système.
const M = sql(`INSERT INTO machines (hostname, os) VALUES ('PC-162', 'windows') RETURNING id`)
await admin('POST', '/api/cmdb/sync')
await sleep(1500)
const mid = sql(`SELECT id FROM cis WHERE machine_id='${M}'`)
r = await admin('PUT', `/api/cmdb/cis/${mid}`, { class_id: 'server' })
ok(r.status === 400 && /agent/.test(JSON.stringify(r.data)), 'machine avec agent : classe verrouillée', r.data)
r = await admin('PUT', `/api/cmdb/cis/${mid}`, { attrs: { device_type: 'portable' } })
ok(r.status === 200, 'machine avec agent : type modifiable', r.data)

console.log(fails ? `\n${fails} échec(s)` : '\nTout est OK')
process.exit(fails ? 1 : 0)
