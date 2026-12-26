// Recette 1.6.5 : les relations saisies dans la CMDB apparaissent dans la topologie.
// À lancer contre une instance de test (schéma isolé) :
//   REGIE_URL=http://localhost:8095 REGIE_ADMIN_PASSWORD=… node tests/e2e/v165.mjs
const BASE = process.env.REGIE_URL ?? 'http://localhost:8080'
const PW = process.env.REGIE_ADMIN_PASSWORD ?? ''
if (!PW) {
  console.error('Définir REGIE_ADMIN_PASSWORD (instance de test)')
  process.exit(2)
}
let fails = 0
const ok = (cond, msg, extra) => {
  console.log(`${cond ? 'OK  ' : 'FAIL'} ${msg}${!cond && extra !== undefined ? ' → ' + JSON.stringify(extra).slice(0, 400) : ''}`)
  if (!cond) fails++
}
const jar = new Map()
let csrf = ''
async function admin(method, path, body) {
  const h = { Cookie: [...jar].map(([k, v]) => `${k}=${v}`).join('; ') }
  if (method !== 'GET') h['X-CSRF-Token'] = csrf
  if (body !== undefined) h['Content-Type'] = 'application/json'
  const r = await fetch(BASE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) })
  for (const sc of r.headers.getSetCookie?.() ?? []) {
    const [kv] = sc.split(';')
    const i = kv.indexOf('=')
    jar.set(kv.slice(0, i), kv.slice(i + 1))
  }
  const data = (r.headers.get('content-type') || '').includes('json') ? await r.json() : await r.text()
  if (data && typeof data === 'object' && data.csrf_token) csrf = data.csrf_token
  return { status: r.status, data }
}

let r = await admin('POST', '/api/auth/login', { username: 'admin', password: PW })
ok(r.status === 200, 'connexion admin', r.data)

const RUN = Date.now().toString(36)
const ci = async (name, class_id, extra = {}) => {
  const x = await admin('POST', '/api/cmdb/cis', { class_id, name: `${name}-${RUN}`, ...extra })
  if (x.status !== 200) ok(false, `création ${name}`, x.data)
  return x.data.id
}
const rel = async (type, source_id, target_id, extra = {}) => {
  const x = await admin('POST', '/api/cmdb/relations', { type, source_id, target_id, ...extra })
  if (x.status !== 200) ok(false, `relation ${type}`, x.data)
  return x.data.id
}
const view = async (kind) => (await admin('GET', `/api/topology/views/${kind}`)).data
const has = (v, id) => v.nodes.some((n) => n.id === id)
const edge = (v, id) => v.edges.find((e) => e.id === id)

// Sans aucun équipement SNMP ni service métier : seules les relations de la CMDB relient ces CI.
const box = await ci('box', 'network')
const sw = await ci('switch', 'network', { ip: '192.168.7.2' })
const pve = await ci('pve', 'server', { ip: '192.168.7.10' })
const vm = await ci('vm', 'server', { ip: '192.168.7.11' })
const rack = await ci('baie', 'rack')
const nas = await ci('nas', 'server')
const agent = await ci('sauvegarde', 'server')
const old = await ci('retire', 'server')
const contract = await ci('contrat', 'contract', { attrs: { contract_type: 'support', end_date: '2030-01-01' } })
const alone = await ci('isole', 'server')

const R = {
  connected: await rel('connected_to', sw, box, { source_port: 'Gi1', target_port: 'LAN1' }),
  connected2: await rel('connected_to', pve, sw),
  hosts: await rel('hosts', pve, vm),
  located: await rel('located_in', pve, rack),
  depends: await rel('depends_on', agent, nas),
  installed: await rel('installed_on', agent, vm),
  old: await rel('connected_to', old, sw),
  covered: await rel('covered_by', nas, contract),
}
await admin('PUT', `/api/cmdb/cis/${old}`, { status: 'retired' })

let v = await view('physical')
ok([box, sw, pve, vm].every((x) => has(v, x)), 'physique : les CI reliés sont là')
// Depuis la 1.7, l'emplacement est un texte sous le CI : ni trait, ni nœud pour la baie.
ok(!has(v, rack) && v.nodes.find((n) => n.id === pve)?.location === `baie-${RUN}`, 'physique : emplacement en texte', v.nodes.find((n) => n.id === pve))
ok(edge(v, R.connected)?.source_port === 'Gi1' && edge(v, R.connected)?.target_port === 'LAN1', 'physique : « branché sur » avec ses ports', edge(v, R.connected))
ok(edge(v, R.connected2)?.label === 'branché sur' && edge(v, R.hosts)?.label === 'héberge' && !edge(v, R.located), 'physique : branché sur, héberge')
ok(!has(v, old), 'physique : un CI retiré n’est pas ajouté')
ok(!has(v, alone) && !has(v, contract), 'physique : ni CI isolé, ni contrat')

const link = (await admin('POST', '/api/topology/links', { a_ci: sw, b_ci: pve, a_port: '', b_port: '', note: '' })).data
v = await view('physical')
const between = v.edges.filter((e) => [e.source, e.target].sort().join() === [sw, pve].sort().join())
ok(between.length === 1 && between[0].link_id, 'physique : un lien réseau et « branché sur » ne font qu’un trait', between)
await admin('DELETE', `/api/topology/links/${between[0]?.link_id ?? link?.id}`)

v = await view('services')
ok([agent, nas, vm].every((x) => has(v, x)), 'services : dépendances visibles sans service métier')
ok(edge(v, R.depends)?.label === 'dépend de' && edge(v, R.installed)?.label === 'installé sur', 'services : dépend de, installé sur')
ok(!has(v, contract) && !has(v, old), 'services : ni contrat, ni CI retiré')

v = await view('logical')
ok(edge(v, R.connected2) && edge(v, R.hosts), 'logique : branché sur et héberge entre les CI présents')

const shown = new Set([...(await view('physical')).edges, ...(await view('services')).edges].map((e) => e.id))
ok(['connected', 'connected2', 'hosts', 'depends', 'installed'].every((k) => shown.has(R[k])), 'chaque relation technique est visible dans une vue')

console.log(fails ? `\n${fails} échec(s)` : '\nTout est OK')
process.exit(fails ? 1 : 0)
