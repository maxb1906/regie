// Scénario bout en bout v1.1 (CMDB, incidents, SLA, changements et CAB, catalogue, portail, droits).
// À lancer contre une instance de test VIDE (il crée des données) :
//   REGIE_URL=http://localhost:8081 REGIE_ADMIN_PASSWORD=… node tests/e2e/v11.mjs
// Il crée aussi un compte « lecteur » (lecture seule) et un contact « alice@example.test ».
const BASE = process.env.REGIE_URL ?? 'http://localhost:8080'
const PW = process.env.REGIE_ADMIN_PASSWORD ?? ''
if (!PW) {
  console.error('Définir REGIE_ADMIN_PASSWORD (compte admin de l’instance de test)')
  process.exit(2)
}
let fails = 0
const ok = (cond, msg, extra) => {
  console.log(`${cond ? 'OK  ' : 'FAIL'} ${msg}${!cond && extra !== undefined ? ' → ' + JSON.stringify(extra).slice(0, 300) : ''}`)
  if (!cond) fails++
}

function client() {
  const jar = new Map()
  let csrf = ''
  const c = async (method, path, body, raw) => {
    const h = { Cookie: [...jar].map(([k, v]) => `${k}=${v}`).join('; ') }
    if (method !== 'GET') h['X-CSRF-Token'] = csrf
    let b
    if (body !== undefined) {
      if (raw) b = body
      else {
        h['Content-Type'] = 'application/json'
        b = JSON.stringify(body)
      }
    }
    const r = await fetch(BASE + path, { method, headers: h, body: b, redirect: 'manual' })
    for (const sc of r.headers.getSetCookie?.() ?? []) {
      const [kv] = sc.split(';')
      const i = kv.indexOf('=')
      jar.set(kv.slice(0, i), kv.slice(i + 1))
    }
    const ct = r.headers.get('content-type') || ''
    const data = ct.includes('json') ? await r.json() : await r.text()
    if (data && typeof data === 'object') {
      if (data.csrf_token) csrf = data.csrf_token
      if (data.csrf) csrf = data.csrf
    }
    return { status: r.status, data, ct }
  }
  return c
}

const admin = client()
let r = await admin('POST', '/api/auth/login', { username: 'admin', password: PW })
ok(r.status === 200, 'connexion admin console', r.data)

// --- Pages web
for (const p of ['/', '/cmdb', '/portal/', '/portal/tickets']) {
  r = await admin('GET', p)
  const want = p.startsWith('/portal') ? 'src="/assets/portal-' : 'src="/assets/main-'
  ok(r.status === 200 && String(r.data).includes(want), `page ${p} servie (${p.startsWith('/portal') ? 'portail' : 'console'})`, String(r.data).slice(0, 200))
}

// --- CMDB
r = await admin('GET', '/api/cmdb/classes')
const classes = r.data
ok(Array.isArray(classes) && classes.length >= 10, `classes CMDB (${classes?.length})`, r.data)
const cls = (id) => classes.find((c) => c.id === id)?.id
ok(!!cls('server') && !!cls('application'), 'classes server et application présentes', classes?.map((c) => c.id))

r = await admin('POST', '/api/cmdb/contacts', { name: 'Alice Test', email: 'alice@example.test', department: 'Compta', phone: '', job_title: '', username: 'alice', notes: '' })
ok(r.status === 200 || r.status === 201, 'création contact', r.data)
const alice = r.data
r = await admin('POST', '/api/cmdb/cis', { class_id: 'server', name: 'SRV-ERP', criticality: 'critical', ip: '192.0.2.10', status: 'in_service' })
ok(r.status < 300, 'création CI serveur', r.data)
const srv = r.data
r = await admin('POST', '/api/cmdb/cis', { class_id: 'application', name: 'ERP', criticality: 'high', owner_contact_id: alice.id })
ok(r.status < 300, 'création CI application', r.data)
const app = r.data
r = await admin('POST', '/api/cmdb/cis', { class_id: 'workstation', name: 'PC-ALICE', owner_contact_id: alice.id })
ok(r.status < 300, 'création CI poste', r.data)
const pc = r.data
r = await admin('POST', '/api/cmdb/relations', { source_id: app.id, target_id: srv.id, type: 'depends_on' })
ok(r.status < 300, 'relation application → serveur', r.data)
r = await admin('GET', `/api/cmdb/cis/${srv.id}/impact`)
ok(r.status === 200 && JSON.stringify(r.data).includes(app.id), 'analyse d’impact du serveur inclut ERP', r.data)
r = await admin('GET', '/api/cmdb/cis?q=SRV')
ok(r.data?.total >= 1, 'recherche CMDB', r.data)
r = await admin('GET', `/api/cmdb/cis/${srv.id}/qr.png`)
ok(r.status === 200 && r.ct.includes('image/png'), 'étiquette QR', r.ct)
r = await admin('GET', '/api/cmdb/cis/export.csv')
ok(r.status === 200 && String(r.data).includes('SRV-ERP'), 'export CSV CMDB')
r = await admin('POST', '/api/cmdb/cis/import', 'classe,nom,statut,criticite\nserver,SRV-IMPORT,in_use,medium\n', true)
ok(r.status === 200, 'import CSV CMDB', r.data)
r = await admin('GET', '/api/cmdb/summary')
ok(r.status === 200, 'résumé CMDB', r.data)

// --- Incident + SLA
r = await admin('GET', '/api/ticket-users')
const me = r.data.find((u) => u.username === 'admin')
ok(!!me, 'utilisateurs du support', r.data)
r = await admin('POST', '/api/tickets', { type: 'incident', title: 'ERP inaccessible', description: 'Erreur 500', impact: 1, urgency: 1, ci_ids: [srv.id], requester_contact_id: alice.id })
ok(r.status < 300 && r.data.priority === 1, `incident créé (P${r.data?.priority})`, r.data)
const inc = r.data
ok(!!inc.resolve_due && !!inc.respond_due, 'échéances SLA calculées', inc)
r = await admin('PUT', `/api/tickets/${inc.id}`, { assignee_id: me.id, status: 'in_progress' })
ok(r.status === 200 && r.data.status === 'in_progress', 'prise en charge', r.data)
r = await admin('POST', `/api/tickets/${inc.id}/comments`, { body: 'Note interne', internal: true })
ok(r.status < 300, 'note interne', r.data)
r = await admin('POST', `/api/tickets/${inc.id}/comments`, { body: 'Pouvez-vous réessayer ?', internal: false, status: 'waiting_requester' })
ok(r.status < 300, 'réponse publique + attente demandeur', r.data)
const fd = new FormData()
fd.append('file', new Blob(['journal de test'], { type: 'text/plain' }), 'journal.txt')
r = await admin('POST', `/api/tickets/${inc.id}/attachments`, fd, true)
ok(r.status < 300, 'pièce jointe', r.data)
r = await admin('GET', `/api/tickets/${inc.id}`)
ok(r.status === 200 && r.data.ticket?.paused_at, 'SLA en pause pendant l’attente du demandeur', r.data.ticket ?? r.data)

// --- Changement depuis l'incident, CAB
r = await admin('POST', `/api/tickets/${inc.id}/change`, {})
ok(r.status < 300 && r.data.type === 'change', 'changement créé depuis l’incident', r.data)
const chg = r.data
const start = new Date(Date.now() + 2 * 86400e3)
start.setUTCHours(18, 0, 0, 0)
const end = new Date(start.getTime() + 2 * 3600e3)
r = await admin('PUT', `/api/tickets/${chg.id}`, { justification: 'Correctif', impl_plan: 'Redémarrer', backout_plan: 'Restaurer', test_plan: 'Ouvrir ERP', risk: 'medium', planned_start: start.toISOString(), planned_end: end.toISOString() })
ok(r.status === 200, 'plan du changement', r.data)
r = await admin('GET', '/api/changes/settings')
const cab = r.data
r = await admin('PUT', '/api/changes/settings', { ...cab, approver_ids: [me.id] })
ok(r.status === 200, 'membres du CAB', r.data)
r = await admin('POST', `/api/changes/${chg.id}/submit`, {})
ok(r.status < 300, 'soumission au CAB', r.data)
r = await admin('GET', '/api/approvals/mine')
ok(r.status === 200 && JSON.stringify(r.data).includes(chg.id), 'approbation en attente', r.data)
r = await admin('POST', `/api/changes/${chg.id}/decision`, { decision: 'approved', comment: 'OK' })
ok(r.status < 300, 'décision du CAB', r.data)
r = await admin('GET', `/api/tickets/${chg.id}`)
ok(r.data.ticket?.status === 'approved', `changement approuvé (${r.data.ticket?.status})`, r.data.ticket)
r = await admin('GET', `/api/changes/calendar?from=${new Date().toISOString()}&to=${new Date(Date.now() + 30 * 86400e3).toISOString()}`)
ok(r.status === 200 && JSON.stringify(r.data).includes(chg.id), 'calendrier des changements', r.data)

// --- Catalogue + portail
r = await admin('POST', '/api/tickets/catalog', {
  name: 'Nouveau logiciel', description: 'Installer un logiciel', category: 'Logiciels', enabled: true, portal_visible: true,
  requires_approval: true, approver_ids: [me.id], priority: 3, position: 0, tasks: [{ title: 'Installer' }],
  form: [{ key: 'logiciel', label: 'Logiciel', type: 'text', required: true }, { key: 'poste', label: 'Poste', type: 'my_machine' }],
  action: { kind: '' },
})
ok(r.status < 300, 'article du catalogue', r.data)
const item = r.data
r = await admin('GET', '/api/portal-admin/settings')
r = await admin('PUT', '/api/portal-admin/settings', { ...r.data, enabled: true, require_mfa: false })
ok(r.status === 200, 'portail activé', r.data)
r = await admin('POST', `/api/contacts/${alice.id}/portal/invite`, {})
ok(r.status === 200 && r.data.link?.includes('/portal/reset?token='), 'invitation portail', r.data?.link ? 'lien' : r.data)
const token = new URL(r.data.link).searchParams.get('token')
const portal = client()
const ppw = 'Portail-' + Math.random().toString(36).slice(2) + 'X7'
r = await portal('POST', '/api/portal/reset', { token, password: 'court' })
ok(r.status === 400, 'mot de passe trop court refusé (400)', r)
r = await portal('POST', '/api/portal/reset', { token, password: ppw })
ok(r.status === 200, 'choix du mot de passe portail', r.data)
r = await portal('POST', '/api/portal/login', { email: 'alice@example.test', password: 'mauvais' })
ok(r.status === 401 || r.status === 400, 'mauvais mot de passe refusé', r.status)
r = await portal('POST', '/api/portal/login', { email: 'alice@example.test', password: ppw })
ok(r.status === 200 && r.data.mfa_required === false, 'connexion portail', r.data)
r = await portal('GET', '/api/portal/me')
ok(r.data?.contact?.name === 'Alice Test', 'profil portail', r.data)
r = await portal('GET', '/api/portal/tickets')
ok(Array.isArray(r.data) && r.data.some((t) => t.id === inc.id), 'Alice voit son incident', r.data)
r = await portal('GET', `/api/portal/tickets/${inc.id}`)
ok(r.status === 200 && !JSON.stringify(r.data).includes('Note interne'), 'note interne invisible côté portail', r.data)
r = await portal('POST', `/api/portal/tickets/${inc.id}/comments`, { body: 'Toujours en panne' })
ok(r.status === 200, 'réponse du demandeur', r.data)
r = await admin('GET', `/api/tickets/${inc.id}`)
ok(r.data.ticket?.status === 'in_progress', `retour en cours après réponse (${r.data.ticket?.status})`, r.data.ticket)
r = await portal('GET', '/api/portal/cis')
ok(Array.isArray(r.data) && r.data.some((c) => c.name === 'PC-ALICE'), 'mon matériel', r.data)
r = await portal('GET', '/api/portal/catalog')
ok(Array.isArray(r.data) && r.data.some((c) => c.id === item.id), 'catalogue portail', r.data)
r = await portal('POST', `/api/portal/catalog/${item.id}/order`, { form_data: {} })
ok(r.status === 400 || r.status === 422, 'champ obligatoire vérifié', r.data)
r = await portal('POST', `/api/portal/catalog/${item.id}/order`, { form_data: { logiciel: 'GIMP' } })
ok(r.status === 200 && r.data.status === 'pending_approval', `demande catalogue (${r.data?.status})`, r.data)
const req = r.data
r = await admin('POST', `/api/tickets/${req.id}/approvals/decision`, { decision: 'approved', comment: '' })
ok(r.status < 300, 'approbation de la demande', r.data)
r = await admin('GET', `/api/tickets/${req.id}`)
ok(r.data.ticket?.status !== 'pending_approval' && (r.data.tasks?.length ?? 0) >= 1, `demande approuvée (${r.data.ticket?.status}), tâches créées`, r.data)
r = await portal('POST', '/api/portal/tickets', { title: 'Écran noir', description: '', ci_id: pc.id, impact: 3, urgency: 2 })
ok(r.status === 200 && r.data.ref, 'incident déclaré depuis le portail', r.data)
r = await portal('GET', '/api/tickets')
ok(r.status === 401, 'session portail sans accès à la console', r.status)
const noCsrf = client()
r = await noCsrf('POST', '/api/portal/login', { email: 'alice@example.test', password: ppw })
r = await fetch(BASE + '/api/portal/tickets', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' })
ok(r.status === 401, 'portail sans session refusé', r.status)

// --- Topologie, politique de mise à jour
for (const p of ['/api/topology/views/physical', '/api/topology/views/logical', '/api/topology/views/services', '/api/topology/devices', '/api/topology/links', '/api/topology/settings', '/api/updatepolicy/rings', '/api/updatepolicy/waves', '/api/updatepolicy/settings', '/api/updatepolicy/firmware', '/api/updatepolicy/apps', '/api/tickets/stats', '/api/tickets/sla', '/api/cmdb/licenses', '/api/cmdb/expiring', '/api/cmdb/duplicates']) {
  r = await admin('GET', p)
  ok(r.status === 200, `GET ${p}`, r.data)
}
r = await admin('GET', '/api/topology/views/services')
ok(JSON.stringify(r.data).includes('ERP'), 'vue services contient ERP', r.data)

// --- RBAC : utilisateur en lecture seule
r = await admin('GET', '/api/users')
r = await admin('POST', '/api/users', { username: 'lecteur', display_name: 'Lecteur', email: '', role: 'readonly', all_groups: true, password: 'Lecteur-Test-2026!' })
ok(r.status < 300, 'utilisateur lecteur', r.data)
const viewer = client()
r = await viewer('POST', '/api/auth/login', { username: 'lecteur', password: 'Lecteur-Test-2026!' })
ok(r.status === 200, 'connexion lecteur', r.data)
const denied = [
  ['POST', '/api/cmdb/cis', { class_id: 'server', name: 'X' }],
  ['POST', '/api/tickets', { type: 'incident', title: 'x' }],
  ['POST', '/api/ticket-config/publish', {}],
  ['POST', `/api/changes/${chg.id}/decision`, { decision: 'approved' }],
  ['PUT', '/api/topology/views/physical', { positions: {} }],
  ['POST', '/api/updatepolicy/rings', { name: 'x' }],
  ['PUT', '/api/portal-admin/settings', {}],
  ['POST', `/api/contacts/${alice.id}/portal/invite`, {}],
  ['DELETE', `/api/cmdb/cis/${srv.id}`],
]
for (const [m, p, b] of denied) {
  r = await viewer(m, p, b)
  ok(r.status === 403, `lecteur refusé : ${m} ${p} (${r.status})`, r.data)
}

// --- Audit
r = await admin('GET', '/api/audit?q=portal')
ok(r.status === 200, 'journal d’audit consultable', r.data)

console.log(fails ? `\n${fails} échec(s)` : '\nTout est vert')
process.exit(fails ? 1 : 0)
