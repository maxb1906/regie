// Recette 1.7 : sens des connexions et lisibilité de la topologie (migration 3810).
// À lancer contre une instance de TEST (schéma isolé) :
//   REGIE_URL=… REGIE_ADMIN_PASSWORD=… REGIE_TEST_SCHEMA=… [PGPASSWORD=…] node tests/e2e/v171.mjs
// La migration est rejouée sur des données semées dans un schéma temporaire
// (<schéma>_mig), supprimé à la fin.
import { execFileSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { readFileSync } from 'node:fs'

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
const RUN = Date.now().toString(36).slice(-5)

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
  return c
}

function sql(script) {
  return execFileSync(process.env.REGIE_PSQL ?? 'psql', ['-X', '-q', '-t', '-A', '-v', 'ON_ERROR_STOP=1', '-h', process.env.PGHOST ?? 'localhost', '-U', process.env.PGUSER ?? 'regie', '-d', process.env.PGDATABASE ?? 'regie'], {
    input: `SET search_path=${SCHEMA};\n${script}`,
    encoding: 'utf8',
  }).trim()
}

const same = (got, want, msg) => ok(JSON.stringify(got) === JSON.stringify(want), msg, got)

// ------------------------------------------------------------------ Migration
const MIG = `${SCHEMA}_mig`
const migSQL = readFileSync(new URL('../../server/migrations/3810_relation_direction.sql', import.meta.url), 'utf8')
sql(`DROP SCHEMA IF EXISTS ${MIG} CASCADE; CREATE SCHEMA ${MIG};
CREATE TABLE ${MIG}.cis (LIKE ${SCHEMA}.cis INCLUDING DEFAULTS);
CREATE TABLE ${MIG}.ci_history (LIKE ${SCHEMA}.ci_history INCLUDING DEFAULTS);
CREATE TABLE ${MIG}.ci_relations (LIKE ${SCHEMA}.ci_relations INCLUDING ALL);
CREATE TABLE ${MIG}.topo_links (LIKE ${SCHEMA}.topo_links INCLUDING DEFAULTS);
CREATE TABLE ${MIG}.topo_containers (LIKE ${SCHEMA}.topo_containers INCLUDING DEFAULTS);
SET search_path=${MIG};
ALTER TABLE ci_relations DROP COLUMN verify_dir; ALTER TABLE topo_links DROP COLUMN up_side; ALTER TABLE topo_containers DROP COLUMN enabled;
INSERT INTO cis(name, class_id, attrs, number) SELECT n, c, jsonb_build_object('device_type', t), row_number() OVER () FROM (VALUES
  ('box','network','box opérateur'),('sw1','network','switch'),('sw2','network','switch'),('pc','workstation','fixe'),
  ('pc2','workstation','fixe'),('inconnu','network',''),('srv','server','hyperviseur'),('nas','server','NAS')) v(n, c, t);
INSERT INTO ci_relations(type, source_id, target_id, source_port, target_port, note, created_at)
  SELECT 'connected_to', a.id, b.id, sp, tp, note, now() + ord * interval '1s' FROM (VALUES
    (1,'sw1','pc','Gi1','eth0',''),(2,'sw1','sw2','1','2',''),
    (3,'pc2','sw1','','','note gardée'),(4,'sw1','pc2','Gi2','e0',''),
    (5,'srv','sw1','e1','Gi5',''),(6,'sw1','srv','Gi6','e2',''),
    (7,'nas','sw1','a','b',''),(8,'sw1','nas','b','a',''),
    (9,'inconnu','box','','',''),(10,'inconnu','pc','','','')) v(ord, a, b, sp, tp, note)
  JOIN cis a ON a.name = v.a JOIN cis b ON b.name = v.b;
${migSQL}`)
const after = sql(`SET search_path=${MIG}; SELECT x FROM (SELECT a.name||'>'||b.name||' '||source_port||'/'||target_port||CASE WHEN verify_dir THEN ' ?' ELSE '' END AS x FROM ci_relations r
  JOIN cis a ON a.id=source_id JOIN cis b ON b.id=target_id ) t ORDER BY x COLLATE "C"`).split(/\r?\n/)
same(after, ['inconnu>box / ?', 'nas>sw1 a/b', 'pc2>sw1 e0/Gi2', 'pc>inconnu /', 'pc>sw1 eth0/Gi1', 'srv>sw1 e1/Gi5', 'srv>sw1 e2/Gi6', 'sw1>sw2 1/2 ?'], 'migration : sens, doublons et câbles multiples')
ok(sql(`SELECT count(*) FROM ${MIG}.ci_relations WHERE note='note gardée' AND source_port='e0'`) === '1', 'migration : la note du doublon est reprise')
ok(Number(sql(`SELECT count(*) FROM ${MIG}.ci_history WHERE source='migration 1.7'`)) === 12, 'migration : historique des fiches', sql(`SELECT count(*) FROM ${MIG}.ci_history`))
sql(`DROP SCHEMA ${MIG} CASCADE`)

// ------------------------------------------------------------------ Relations
const admin = client()
let r = await admin('POST', '/api/auth/login', { username: 'admin', password: PW })
ok(r.status === 200, 'connexion admin', r.data)
const ci = async (name, class_id, device_type, extra = {}) => {
  const x = await admin('POST', '/api/cmdb/cis', { class_id, name: `${name}-${RUN}`, attrs: device_type ? { device_type } : {}, ...extra })
  if (x.status !== 200) ok(false, `création ${name}`, x.data)
  return x.data.id
}
const post = (type, source_id, target_id, extra = {}) => admin('POST', '/api/cmdb/relations', { type, source_id, target_id, ...extra })
const relOf = async (id, rid) => (await admin('GET', `/api/cmdb/cis/${id}/relations`)).data.find((x) => x.id === rid)
const view = async (kind) => (await admin('GET', `/api/topology/views/${kind}`)).data
const node = (v, id) => v.nodes.find((n) => n.id === id)
const up = (e) => e && e[e.upstream]

const box = await ci('box', 'network', 'box opérateur')
const sw1 = await ci('sw1', 'network', 'switch')
const sw2 = await ci('sw2', 'network', 'switch')
const pc = await ci('pc', 'workstation', 'fixe')
const pve = await ci('pve', 'server', 'hyperviseur')
const vm = await ci('vm', 'server', 'machine virtuelle')
const app = await ci('app', 'application')
const rack = await ci('Baie A', 'rack')

const dir = async (a, b) => (await admin('GET', `/api/cmdb/relations/direction?a=${a}&b=${b}`)).data.upstream
same([await dir(pc, sw1), await dir(sw1, pc), await dir(sw1, sw2), await dir(pc, app)], ['b', 'a', '', ''], 'sens proposé selon les types')

const R1 = (await post('connected_to', pc, sw1, { source_port: 'eth0', target_port: 'Gi1' })).data.id
let x = await relOf(pc, R1)
ok(x?.label === 'branché sur' && x.verify === false, 'libellé « branché sur »', x)
x = await relOf(sw1, R1)
ok(x?.label === 'alimente en réseau' && x.local_port === 'Gi1', 'libellé vu de l’amont', x)
ok((await post('connected_to', sw1, pc)).status === 409, 'doublon inversé sans port refusé')
ok((await post('connected_to', sw1, pc, { source_port: 'Gi1', target_port: 'eth0' })).status === 409, 'doublon inversé aux mêmes ports refusé')
r = await post('connected_to', sw1, pc, { source_port: 'Gi9', target_port: 'eth9' })
ok(r.status === 200, 'second câble aux ports différents accepté', r.data)
await admin('DELETE', `/api/cmdb/relations/${r.data.id}`)

ok((await admin('PUT', `/api/cmdb/relations/${R1}`, { invert: true })).status === 200, 'inversion')
x = await relOf(pc, R1)
ok(x?.direction === 'in' && x.local_port === 'eth0' && x.remote_port === 'Gi1', 'inversion : chaque port reste sur son CI', x)
await admin('PUT', `/api/cmdb/relations/${R1}`, { invert: true })
sql(`UPDATE ci_relations SET verify_dir=true WHERE id='${R1}'`)
ok((await relOf(pc, R1)).verify === true, 'relation à vérifier signalée')
ok((await admin('PUT', `/api/cmdb/relations/${R1}`, { invert: false })).status === 200 && (await relOf(pc, R1)).verify === false, 'sens confirmé')
const H = (await post('hosts', pve, vm)).data.id
ok((await admin('PUT', `/api/cmdb/relations/${H}`, { invert: true })).status === 400, '« héberge » ne s’inverse pas')

// ------------------------------------------------------------------ Schémas
await post('located_in', pve, rack)
sql(`UPDATE cis SET rack_u=12, rack_height=1 WHERE id='${pve}'`)
const D = (await post('depends_on', pc, vm)).data.id
await post('installed_on', app, vm)
let v = await view('physical')
ok(node(v, vm)?.parent === pve && node(v, pve)?.auto_container && !node(v, pve)?.container, 'physique : cadre automatique', node(v, pve))
ok(node(v, pve)?.location === `Baie A-${RUN} · U12` && !node(v, rack), 'physique : emplacement en texte', node(v, pve))
ok(v.edges.some((e) => e.id === D) && !node(v, app), 'physique : dépendance tracée, sans amener de CI')
ok(up(v.edges.find((e) => e.id === R1)) === sw1, 'physique : le switch est l’amont du PC')
await admin('PUT', `/api/topology/containers/${pve}`, { enabled: false })
v = await view('physical')
ok(!node(v, pve)?.auto_container && node(v, vm)?.parent !== pve && v.edges.some((e) => e.id === H), 'cadre refusé : le trait « héberge » revient')
await admin('PUT', `/api/topology/containers/${pve}`, { enabled: true })
ok(node(await view('physical'), pve)?.container === true, 'cadre choisi à la main')

const L1 = (await admin('POST', '/api/topology/links', { a_ci: box, b_ci: sw1, a_port: 'LAN1', b_port: 'Gi24', note: '' })).data.id
const L2 = (await admin('POST', '/api/topology/links', { a_ci: sw1, b_ci: sw2, a_port: '1', b_port: '1', note: '' })).data.id
const link = async (id) => (await view('physical')).edges.find((e) => e.link_id === id)
let e = await link(L1)
ok(up(e) === box && !e.verify, 'lien réseau : amont d’après le type', e)
ok((await link(L2)).verify === true, 'lien switch-switch : à vérifier')
const R2 = (await post('connected_to', sw2, sw1)).data.id
e = await link(L2)
ok(up(e) === sw1 && !e.verify, 'lien réseau : la relation CMDB tranche', e)
const other = e.upstream === 'source' ? 'target' : 'source'
ok((await admin('PUT', `/api/topology/links/${L2}`, { up_side: other })).status === 200 && up(await link(L2)) === sw2, 'lien réseau : le choix à la main l’emporte')
await admin('POST', '/api/topology/links', { a_ci: box, b_ci: pc, a_port: 'x', b_port: 'x', note: '' }) // relance le calcul des liens
await new Promise((res) => setTimeout(res, 1500))
ok(up(await link(L2)) === sw2, 'lien réseau : choix gardé après recalcul')
ok((await admin('PUT', `/api/topology/links/${L2}`, { up_side: 'haut' })).status === 400, 'amont invalide refusé')
r = await admin('POST', '/api/topology/links', { a_ci: sw2, b_ci: pve, a_port: '7', b_port: '7', note: '', upstream_ci: pve })
ok(up(await link(r.data.id)) === pve, 'lien réseau : amont choisi à la création')

// Lecture seule.
const pw = randomBytes(18).toString('base64url') + 'aA1!'
r = await admin('POST', '/api/users', { username: `lecteur171-${RUN}`, display_name: 'Lecteur', email: '', password: pw, role: 'readonly', all_groups: true, group_ids: [] })
const ro = client()
const l = await ro('POST', '/api/auth/login', { username: `lecteur171-${RUN}`, password: pw })
ok(l.status === 200, 'connexion lecture seule', [r.data, l.data])
ok((await ro('PUT', `/api/cmdb/relations/${R2}`, { invert: true })).status === 403, 'lecture seule : pas d’inversion')
ok((await ro('GET', `/api/cmdb/relations/direction?a=${pc}&b=${sw1}`)).status === 200, 'lecture seule : sens lisible')

console.log(fails ? `\n${fails} échec(s)` : '\nTout est OK')
process.exit(fails ? 1 : 0)
