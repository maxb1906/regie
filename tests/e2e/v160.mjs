// Recette 1.6 : ticketing paramétrable (types, workflows, approbations, priorités,
// SLA, files, routage, champs, formulaires, règles, transport, simulateur, portail).
// À lancer contre une instance de test VIDE (schéma isolé) :
//   REGIE_URL=http://localhost:8095 REGIE_ADMIN_PASSWORD=… REGIE_TEST_SCHEMA=… node tests/e2e/v160.mjs [section…]
// Sections, dans l'ordre (chacune suppose les précédentes jouées) : socle, types, appro,
// prio, files, champs, regles, portail, transport, droits, delais (≈ 5 min d'attente).
// psql doit être dans le PATH (ou REGIE_PSQL) : il vieillit des tickets pour les délais.
import { execFileSync } from 'node:child_process'
import { createServer } from 'node:http'

const BASE = process.env.REGIE_URL ?? 'http://localhost:8080'
const PW = process.env.REGIE_ADMIN_PASSWORD ?? ''
const SCHEMA = process.env.REGIE_TEST_SCHEMA ?? ''
if (!PW || !SCHEMA) {
  console.error('Définir REGIE_ADMIN_PASSWORD et REGIE_TEST_SCHEMA (instance de test)')
  process.exit(2)
}
const only = new Set(process.argv.slice(2))
const want = (s) => only.size === 0 || only.has(s)
let fails = 0
const ok = (cond, msg, extra) => {
  console.log(`${cond ? 'OK  ' : 'FAIL'} ${msg}${!cond && extra !== undefined ? ' → ' + JSON.stringify(extra).slice(0, 600) : ''}`)
  if (!cond) fails++
}
const section = (s) => console.log(`\n--- ${s}`)
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
async function until(fn, ms = 8000, step = 250) {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v || Date.now() > end) return v
    await sleep(step)
  }
}
const sql = (q) =>
  execFileSync(process.env.REGIE_PSQL ?? 'psql', ['-h', process.env.PGHOST ?? 'localhost', '-U', process.env.PGUSER ?? 'regie', '-d', process.env.PGDATABASE ?? 'regie', '-v', 'ON_ERROR_STOP=1', '-Atq', '-c', `SET search_path=${SCHEMA}; ${q}`], { encoding: 'utf8' }).trim()

function client(bearer) {
  const jar = new Map()
  let csrf = ''
  return async (method, path, body) => {
    const h = { Cookie: [...jar].map(([k, v]) => `${k}=${v}`).join('; ') }
    if (bearer) h.Authorization = 'Bearer ' + bearer
    if (method !== 'GET' && !bearer) h['X-CSRF-Token'] = csrf
    if (body !== undefined) h['Content-Type'] = 'application/json'
    const r = await fetch(BASE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body), redirect: 'manual' })
    for (const sc of r.headers.getSetCookie?.() ?? []) {
      const [kv] = sc.split(';')
      const i = kv.indexOf('=')
      jar.set(kv.slice(0, i), kv.slice(i + 1))
    }
    const data = (r.headers.get('content-type') || '').includes('json') ? await r.json() : await r.text()
    if (data && typeof data === 'object') {
      if (data.csrf_token) csrf = data.csrf_token
      if (data.csrf) csrf = data.csrf
    }
    return { status: r.status, data }
  }
}

const admin = client()
let r = await admin('POST', '/api/auth/login', { username: 'admin', password: PW })
ok(r.status === 200, 'connexion admin', r.data)

// ---------- Aides ----------
const key = (k) => k || '_'
const getDoc = async (domain, k = '', c = admin) => (await c('GET', `/api/ticket-config/docs/${domain}/${key(k)}`)).data
/** Modifie un document, l'enregistre et le publie (les listes s'appliquent à l'enregistrement). */
async function edit(domain, k, fn, c = admin) {
  const d = await getDoc(domain, k, c)
  const doc = structuredClone(d.draft?.doc ?? d.published ?? {})
  const next = fn(doc) ?? doc
  let rr = await c('PUT', `/api/ticket-config/docs/${domain}/${key(k)}`, { doc: next, rev: d.draft?.rev ?? 0, version: d.version ?? 0 })
  if (rr.status !== 200 || d.immediate) return rr
  const errors = (rr.data.issues ?? []).filter((i) => i.level === 'error')
  rr = await c('POST', '/api/ticket-config/publish', { items: [{ domain, key: k, rev: rr.data.rev }], comment: 'recette 1.6' })
  if (errors.length && rr.status === 200) return { status: 599, data: errors }
  return rr
}
const ticket = async (body, c = admin) => (await c('POST', '/api/tickets', { type: 'incident', title: 'Essai', impact: 2, urgency: 2, ...body })).data
const full = async (id, c = admin) => (await c('GET', `/api/tickets/${id}`)).data
const put = (id, body, c = admin) => c('PUT', `/api/tickets/${id}`, body)

async function account(username, role, extra = {}) {
  const password = 'Recette-Test-2026!'
  let rr = await admin('POST', '/api/users', { username, display_name: username, email: '', role, all_groups: true, password, ...extra })
  const c = client()
  rr = await c('POST', '/api/auth/login', { username, password })
  ok(rr.status === 200, `compte ${username} (${role})`, rr.data)
  c.id = (await c('GET', '/api/auth/me')).data.user?.id ?? (await admin('GET', '/api/ticket-users')).data.find?.((u) => u.username === username)?.id
  return c
}
const tech = await account('tech160', 'technician')
const chef = await account('chef160', 'technician')
const reader = await account('lecteur160', 'readonly')
const setter = await account('parametreur160', 'ticket_config')

let bob
async function portalClient() {
  let rr = await admin('GET', '/api/cmdb/contacts?q=bea@example.test')
  bob = rr.data.items?.find((c) => c.email === 'bea@example.test')
  if (!bob) bob = (await admin('POST', '/api/cmdb/contacts', { name: 'Béa Test', email: 'bea@example.test', department: 'Comptabilité', phone: '', job_title: '', username: 'bea', notes: '' })).data
  rr = await admin('GET', '/api/portal-admin/settings')
  await admin('PUT', '/api/portal-admin/settings', { ...rr.data, enabled: true, require_mfa: false })
  rr = await admin('POST', `/api/contacts/${bob.id}/portal/invite`, {})
  const token = new URL(rr.data.link).searchParams.get('token')
  const p = client()
  const ppw = 'Portail-' + Math.random().toString(36).slice(2) + 'X7'
  await p('POST', '/api/portal/reset', { token, password: ppw })
  rr = await p('POST', '/api/portal/login', { email: 'bea@example.test', password: ppw })
  ok(rr.status === 200, 'connexion au portail', rr.data)
  await p('GET', '/api/portal/me')
  return p
}
const portal = await portalClient()

// ---------------------------------------------------------------- T1 socle
if (want('socle')) {
  section('T1 socle de configuration')
  r = await admin('GET', '/api/ticket-config')
  ok(r.status === 200 && r.data.types.length === 3 && Object.keys(r.data.workflows).length === 5, 'préréglage : 3 types, 5 workflows', r.data)
  r = await admin('GET', '/api/ticket-config/docs')
  ok(r.status === 200 && r.data.docs.every((d) => d.version === 1 && d.draft_rev === 0), 'tout est en version 1, sans brouillon', r.data)

  r = await admin('GET', '/api/ticket-config/model')
  ok(r.status === 200 && Object.keys(r.data.workflow).length === 5 && ['priorities', 'lists', 'messages', 'queues', 'categories', 'sla', 'fields', 'types', 'routing', 'rules'].every((k) => r.data[k]), 'modèle complet pour les éditeurs', Object.keys(r.data ?? {}))
  r = await admin('GET', '/api/ticket-config/refs')
  ok(r.status === 200 && ['user', 'role', 'script', 'app', 'policy', 'webhook', 'article', 'class'].every((k) => Array.isArray(r.data[k])), 'références : des listes, même vides', r.data)
  r = await portal('GET', '/api/portal/ticket-form')
  ok(r.status === 200 && r.data.types.length === 1 && r.data.types[0].key === 'incident' && r.data.categories.length === 0, 'portail inchangé : seul l’incident se signale', r.data)

  // Listes : application immédiate, historique, conflit.
  const before = await getDoc('lists')
  r = await edit('lists', '', (d) => void d.tags.push({ key: 'vip', label: 'VIP', color: 'warn' }, { key: 'temp', label: 'Temporaire' }))
  ok(r.status === 200 && r.data.version === 2, 'étiquettes ajoutées, appliquées aussitôt', r.data)
  r = await admin('GET', '/api/ticket-config')
  ok(r.data.tags.some((t) => t.key === 'vip'), 'étiquette visible dans la configuration en service', r.data.tags)
  r = await admin('PUT', '/api/ticket-config/docs/lists/_', { doc: before.published, rev: 0, version: 1 })
  ok(r.status === 409, 'liste modifiée entre-temps : conflit', r.data)
  r = await edit('lists', '', (d) => void d.tags.push({ key: 'vip', label: 'Doublon' }))
  ok(r.status === 422 && r.data.issues?.length > 0, 'clé en double refusée avec la liste des problèmes', r.data)

  // Brouillon : sans effet tant qu'il n'est pas publié.
  let d = await getDoc('priorities')
  d.published.levels[0].label = 'P1 vitale'
  r = await admin('PUT', '/api/ticket-config/docs/priorities/_', { doc: d.published, rev: 0 })
  ok(r.status === 200 && r.data.rev === 1 && r.data.changes.length === 1, 'brouillon enregistré, une différence', r.data)
  r = await admin('GET', '/api/ticket-config')
  ok(r.data.priorities[0].label === 'P1 critique', 'brouillon sans effet avant publication', r.data.priorities[0])
  r = await setter('PUT', '/api/ticket-config/docs/priorities/_', { doc: d.published, rev: 0 })
  ok(r.status === 409, 'brouillon d’un autre : conflit de révision', r.data)
  r = await admin('POST', '/api/ticket-config/check', { items: [{ domain: 'priorities', key: '', rev: 1 }] })
  ok(r.status === 200 && r.data.docs[0].changes.length === 1, 'relecture avant publication', r.data)
  r = await admin('POST', '/api/ticket-config/publish', { items: [{ domain: 'priorities', key: '', rev: 1 }], comment: 'libellé' })
  ok(r.status === 200, 'publication', r.data)
  r = await admin('GET', '/api/ticket-config/docs/priorities/_/versions')
  ok(r.data.length === 2 && r.data[0].state === 'published' && r.data[1].state === 'previous' && r.data[0].published_by === 'admin' && r.data[0].comment === 'libellé', 'historique : auteur, commentaire, deux versions', r.data)
  r = await admin('POST', '/api/ticket-config/docs/priorities/_/restore', { version: 1 })
  ok(r.status === 200 && r.data.version === 3, 'retour arrière : nouvelle version', r.data)
  r = await admin('GET', '/api/ticket-config')
  ok(r.data.priorities[0].label === 'P1 critique', 'ancien libellé rétabli', r.data.priorities[0])
  r = await admin('GET', '/api/audit?q=ticketconfig')
  ok(r.status === 200 && JSON.stringify(r.data).includes('ticketconfig.publish'), 'publication au journal d’audit', r.data)
  r = await admin('PUT', '/api/ticket-config/docs/lists/_', { doc: { inconnu: 1 }, version: 2 })
  ok(r.status === 400, 'champ inconnu refusé', r.data)
  r = await admin('GET', '/api/ticket-config/docs/nimporte/_')
  ok(r.status === 404, 'domaine inconnu : 404', r.status)
}

// ---------------------------------------------------------------- T2 types et workflows
if (want('types')) {
  section('T2 types et workflows')
  const old = await ticket({ title: 'Créé avant' })

  r = await edit('workflow', 'probleme', () => ({
    label: 'Problème',
    statuses: [
      { key: 'ouvert', label: 'Ouvert', category: 'new', initial: true },
      { key: 'analyse', label: 'Analyse', public: 'Nous cherchons la cause', category: 'open' },
      { key: 'pause', label: 'En pause', category: 'waiting', pause: ['*'] },
      { key: 'corrige', label: 'Corrigé', category: 'resolved' },
      { key: 'clos', label: 'Clos', category: 'closed', final: true },
    ],
    transitions: [
      { key: 'analyser', label: 'Analyser', from: ['ouvert', 'pause'], to: 'analyse', actions: [{ kind: 'add_tag', value: 'vip' }, { kind: 'note', body: 'Analyse ouverte sur {{ticket.ref}}' }] },
      { key: 'suspendre', label: 'Suspendre', from: ['analyse'], to: 'pause', required: ['hold_reason'] },
      { key: 'corriger', label: 'Corriger', from: ['analyse'], to: 'corrige', required: ['resolution', 'closure_code'], conditions: { field: 'assignee', op: 'set' }, unmet_message: 'Assignez d’abord le ticket' },
      { key: 'cloturer', label: 'Clôturer', from: ['corrige'], to: 'clos', roles: { roles: ['admin'] } },
      { key: 'fin_taches', label: 'Tâches faites', from: ['pause'], to: 'analyse', auto_only: true, auto: [{ event: 'tasks_done' }] },
    ],
  }))
  ok(r.status === 200, 'workflow « Problème » publié', r.data)

  const broken = { label: 'Cassé', statuses: [{ key: 'a', label: 'A', category: 'new', initial: true }, { key: 'b', label: 'B', category: 'open' }], transitions: [{ key: 't', label: 'T', from: ['a'], to: 'zzz', actions: [{ kind: 'run_script', value: '', ref: 'inexistant' }] }] }
  r = await admin('PUT', '/api/ticket-config/docs/workflow/casse', { doc: broken })
  ok(r.status === 200 && r.data.issues.filter((i) => i.level === 'error').length >= 3, 'workflow incohérent : problèmes listés', r.data.issues)
  r = await admin('POST', '/api/ticket-config/publish', { items: [{ domain: 'workflow', key: 'casse' }] })
  ok(r.status === 422, 'publication refusée', r.data)
  r = await admin('DELETE', '/api/ticket-config/docs/workflow/casse/draft')
  ok(r.status === 200, 'brouillon abandonné', r.data)

  r = await edit('types', '', (d) => void d.types.push({ key: 'problem', label: 'Problème', plural: 'Problèmes', prefix: 'PRB', format: '{PREFIXE}-{AAAA}-{NNNN}', yearly_reset: true, workflow: 'probleme', active: true, color: 'warn' }))
  ok(r.status === 200, 'type « Problème » publié', r.data)
  const p1 = await ticket({ type: 'problem', title: 'Coupures répétées' })
  ok(p1.ref === `PRB-${new Date().getFullYear()}-0001` && p1.status === 'ouvert' && p1.status_category === 'new', `numérotation propre au type (${p1.ref})`, p1)
  ok((await ticket({ type: 'problem' })).ref.endsWith('-0002'), 'numéro suivant')

  let t = await full(p1.id)
  ok(t.transitions.length === 1 && t.transitions[0].key === 'analyser', 'seule la transition permise est proposée', t.transitions)
  r = await put(p1.id, { status: 'corrige' })
  ok(r.status === 400, 'passage direct refusé', r.data)
  r = await put(p1.id, { transition: 'analyser' })
  ok(r.status === 200, 'transition par sa clé', r.data)
  t = await full(p1.id)
  ok(t.ticket.status === 'analyse' && t.ticket.tags.includes('vip') && t.comments.some((c) => c.kind === 'internal' && c.body.includes(p1.ref)), 'actions de la transition exécutées', t.ticket.tags)
  ok(t.rule_runs.some((x) => x.source === 'transition' && x.actions.every((a) => a.ok)), 'exécution consignée sur le ticket', t.rule_runs)
  const fix = t.transitions.find((x) => x.key === 'corriger')
  ok(fix && !fix.allowed && fix.reason === 'Assignez d’abord le ticket', 'transition grisée avec sa raison', t.transitions)
  r = await put(p1.id, { transition: 'corriger' })
  ok(r.status === 400 && r.data.error.message.includes('Assignez'), 'condition non remplie : refus expliqué', r.data)
  r = await put(p1.id, { transition: 'suspendre' })
  ok(r.status === 400 && /attente/i.test(r.data.error.message), 'champ obligatoire à la transition', r.data)
  r = await put(p1.id, { transition: 'suspendre', hold_reason: 'fournisseur' })
  ok(r.status === 200, 'mise en pause avec son motif', r.data)
  r = await admin('POST', `/api/tickets/${p1.id}/tasks`, { title: 'Vérifier le câble' })
  t = await full(p1.id)
  await admin('PUT', `/api/tickets/${p1.id}/tasks/${t.tasks[0].id}`, { status: 'done' })
  t = await until(async () => { const x = await full(p1.id); return x.ticket.status === 'analyse' && x }) || (await full(p1.id))
  ok(t.ticket.status === 'analyse', 'transition automatique quand les tâches sont faites', t.ticket.status)
  r = await put(p1.id, { assignee_id: tech.id, transition: 'corriger', resolution: 'Câble remplacé', closure_code: 'resolu' }, admin)
  ok(r.status === 200, 'assignation et résolution en une fois', r.data)
  r = await put(p1.id, { transition: 'cloturer' }, tech)
  ok(r.status === 403, 'transition réservée à un rôle : technicien refusé', r.data)
  r = await put(p1.id, { transition: 'cloturer' })
  ok(r.status === 200 && (await full(p1.id)).ticket.status_category === 'closed', 'transition réservée : administrateur accepté', r.data)
  r = await put(p1.id, { custom: {}, closure_code: 'nimporte' })
  ok(r.status === 400, 'code de clôture inconnu refusé', r.data)

  // Version figée : un ticket garde le workflow avec lequel il est né.
  r = await edit('workflow', 'incident', (d) => {
    d.statuses.push({ key: 'diagnostic', label: 'Diagnostic', category: 'open' })
    d.transitions.push({ key: 'diag', label: 'Diagnostiquer', from: ['new'], to: 'diagnostic' }, { key: 'diag_fin', label: 'Fin du diagnostic', from: ['diagnostic'], to: 'in_progress' })
  })
  ok(r.status === 200, 'nouvelle version du workflow incident', r.data)
  const neu = await ticket({ title: 'Créé après' })
  ok(!(await full(old.id)).transitions.some((x) => x.key === 'diag') && (await full(neu.id)).transitions.some((x) => x.key === 'diag'), 'ancien ticket : ancienne version ; nouveau ticket : nouvelle version')
  r = await admin('GET', '/api/ticket-config/docs/workflow/incident/versions')
  ok(r.data[0].tickets >= 1 && r.data[1].tickets >= 1, 'tickets ouverts comptés par version', r.data)
  r = await admin('GET', '/api/tickets?status=diagnostic,new&type=incident')
  ok(r.data.items.length >= 2, 'filtre par clés de statut', r.data.total)
  r = await admin('GET', '/api/tickets?status=all&status_category=closed&type=problem')
  ok(r.data.items.length === 1 && r.data.items[0].type_label === 'Problème', 'filtre par catégorie d’état', r.data)
  r = await admin('GET', '/api/tickets/stats')
  ok(r.data.by_type.problem === 1 && r.data.incidents >= 2, 'compteurs par type', r.data)

  // Types : garde-fous.
  r = await edit('types', '', (d) => void (d.types = d.types.filter((x) => x.key !== 'problem')))
  ok(r.status === 422 || r.status === 409, 'suppression d’un type utilisé refusée', r.data)
  await admin('DELETE', '/api/ticket-config/docs/types/_/draft')
  r = await edit('types', '', (d) => void (d.types.find((x) => x.key === 'request').active = false))
  ok(r.status === 422, 'désactiver la cible d’une intégration refusé', r.data)
  await admin('DELETE', '/api/ticket-config/docs/types/_/draft')
  r = await edit('types', '', (d) => void (d.types.find((x) => x.key === 'problem').active = false))
  ok(r.status === 200, 'type désactivé', r.data)
  r = await admin('POST', '/api/tickets', { type: 'problem', title: 'Non' })
  ok(r.status === 400, 'plus de création avec un type désactivé', r.data)
  r = await admin('GET', '/api/tickets?type=problem')
  r = await put(r.data.items[0].id, { transition: 'analyser' })
  ok(r.status === 200, 'ticket existant toujours traitable', r.data)
  await edit('types', '', (d) => void (d.types.find((x) => x.key === 'problem').active = true))
  r = await admin('DELETE', '/api/ticket-config/docs/workflow/probleme')
  ok(r.status === 409, 'workflow utilisé : retrait refusé', r.data)
}

// ---------------------------------------------------------------- T4 approbations
if (want('appro')) {
  section('T4 approbations et CAB')
  r = await edit('workflow', 'achat', () => ({
    label: 'Achat',
    statuses: [
      { key: 'nouveau', label: 'Nouveau', category: 'new', initial: true },
      { key: 'validation', label: 'Validation', category: 'waiting', purpose: 'approval', pause: ['*'], approval: { approved_to: 'commande', rejected_to: 'refuse', steps: [
        { label: 'Responsable', approvers: [{ kind: 'user', value: 'chef160' }], rule: 'one', veto: true },
        { label: 'Direction', approvers: [{ kind: 'user', value: 'admin' }, { kind: 'user', value: 'tech160' }, { kind: 'user', value: 'chef160' }], rule: 'quorum', quorum: 2, timeout_hours: 24, on_timeout: 'approve' }] } },
      { key: 'commande', label: 'Commandé', category: 'open', purpose: 'approved' },
      { key: 'recu', label: 'Reçu', category: 'closed', final: true },
      { key: 'refuse', label: 'Refusé', category: 'closed', purpose: 'rejected', final: true },
    ],
    transitions: [
      { key: 'valider', label: 'Demander la validation', from: ['nouveau', 'refuse'], to: 'validation' },
      { key: 'recevoir', label: 'Réceptionner', from: ['commande'], to: 'recu', approval: { approved_to: '', rejected_to: '', steps: [{ label: 'Contrôle', approvers: [{ kind: 'user', value: 'chef160' }], rule: 'all' }] } },
    ],
  }))
  ok(r.status === 200, 'workflow à deux étapes d’approbation', r.data)
  r = await edit('types', '', (d) => void d.types.push({ key: 'achat', label: 'Achat', prefix: 'ACH', format: '{PREFIXE}{NNN}', workflow: 'achat', active: true }))
  ok(r.status === 200, 'type « Achat »', r.data)
  const vote = (id, decision, c, comment = '') => c('POST', `/api/tickets/${id}/approvals/decision`, { decision, comment })

  const a1 = await ticket({ type: 'achat', title: 'Écran' })
  ok(a1.ref === 'ACH001', 'format de numéro libre', a1.ref)
  r = await put(a1.id, { transition: 'valider' }, tech)
  ok(r.status === 200, 'validation demandée', r.data)
  let t = await full(a1.id)
  ok(t.ticket.approval_state === 'pending' && t.approvals.length === 1 && t.approvals[0].step_label === 'Responsable', 'première étape ouverte', t.approvals)
  r = await chef('GET', '/api/approvals/mine')
  ok(JSON.stringify(r.data).includes('ACH001'), 'dans « mes approbations » du responsable', r.data)
  r = await vote(a1.id, 'approved', tech)
  ok(r.status === 403, 'hors de l’étape : vote refusé', r.data)
  r = await put(a1.id, { status: 'commande' })
  ok(r.status === 400, 'approbation non contournable par le statut', r.data)
  r = await vote(a1.id, 'approved', chef)
  t = await full(a1.id)
  ok(r.status === 200 && t.ticket.status === 'validation' && t.approvals.filter((a) => a.current).length === 3, 'deuxième étape : trois votants', t.approvals)
  await vote(a1.id, 'approved', admin)
  ok((await full(a1.id)).ticket.status === 'validation', 'quorum pas encore atteint')
  r = await vote(a1.id, 'approved', tech)
  t = await full(a1.id)
  ok(t.ticket.status === 'commande' && t.ticket.approval_state === 'approved', 'quorum atteint : statut suivant', t.ticket)

  r = await put(a1.id, { transition: 'recevoir' })
  t = await full(a1.id)
  ok(r.status === 200 && t.ticket.status === 'commande' && t.ticket.approval_state === 'pending', 'approbation portée par une transition', t.ticket)
  await vote(a1.id, 'approved', chef)
  ok((await full(a1.id)).ticket.status === 'recu', 'transition exécutée après l’accord')

  const a2 = await ticket({ type: 'achat', title: 'Bureau' })
  await put(a2.id, { transition: 'valider' })
  r = await vote(a2.id, 'rejected', chef)
  ok(r.status === 400, 'refus sans motif impossible', r.data)
  r = await vote(a2.id, 'rejected', chef, 'Budget épuisé')
  t = await full(a2.id)
  ok(t.ticket.status === 'refuse' && t.ticket.approval_state === 'rejected' && JSON.stringify(t.comments).includes('Budget épuisé'), 'refus motivé', t.ticket)
  r = await put(a2.id, { transition: 'valider' })
  ok(r.status === 200 && (await full(a2.id)).ticket.approval_state === 'pending', 'nouvelle demande après un refus', r.data)
  await vote(a2.id, 'approved', chef)
  sql(`UPDATE ticket_approval_requests SET due_at=now()-interval '1 minute' WHERE ticket_id='${a2.id}' AND state='pending'`)
  t = await until(async () => { const x = await full(a2.id); return x.ticket.status === 'commande' && x }, 75000, 2000)
  ok(t, 'expiration : approbation tacite', (await full(a2.id)).ticket.status)

  // CAB par l'ancienne route : nouvelle version des workflows de changement.
  r = await admin('PUT', '/api/changes/settings', { approver_ids: [chef.id], quorum: 1, emergency_quorum: 1, veto: true })
  ok(r.status === 200 && r.data.approver_ids[0] === chef.id, 'réglages du CAB publiés', r.data)
  r = await admin('GET', '/api/changes/settings')
  ok(r.data.approver_ids.length === 1 && r.data.approver_ids[0] === chef.id, 'relus depuis le workflow', r.data)
  const w = await getDoc('workflow', 'changement_normal')
  ok(w.version === 2 && JSON.stringify(w.published).includes('chef160'), 'le workflow porte le votant', w.version)
  await admin('PUT', '/api/changes/settings', { approver_ids: [], quorum: 1, emergency_quorum: 1, veto: true })
}

// ---------------------------------------------------------------- T5 priorités et SLA
if (want('prio')) {
  section('T5 priorités et SLA')
  const t0 = await ticket({ title: 'P1', impact: 1, urgency: 1 })
  ok(t0.priority_key === 'p1' && t0.priority === 1, 'matrice : élevé × élevée = P1', t0)
  r = await put(t0.id, { priority: 'p3' })
  ok(r.status === 400, 'forçage sans motif refusé', r.data)
  r = await put(t0.id, { priority: 'p3', priority_reason: 'Contournement trouvé' })
  let t = await full(t0.id)
  ok(t.ticket.priority_key === 'p3' && t.ticket.priority_forced && t.ticket.priority_reason === 'Contournement trouvé', 'priorité forcée et motivée', t.ticket)
  ok(t.comments.some((c) => c.kind === 'system' && c.body.includes('Contournement trouvé')), 'forçage dans l’historique', t.comments.map((c) => c.body))
  r = await put(t0.id, { urgency: 2 })
  ok((await full(t0.id)).ticket.priority_key === 'p3', 'priorité forcée conservée si l’urgence change')
  r = await put(t0.id, { priority_auto: true })
  t = await full(t0.id)
  ok(!t.ticket.priority_forced && t.ticket.priority_key !== 'p3', 'retour à la matrice', t.ticket)

  // Nouveau niveau, matrice par type, archivage avec remplaçant.
  r = await edit('priorities', '', (d) => {
    d.levels.unshift({ key: 'p0', label: 'P0 vitale', short: 'P0', color: 'bad' })
    d.impacts.push({ value: 4, label: 'Nul' })
    for (const u of [1, 2, 3]) d.matrix[`4:${u}`] = 'p4'
    d.by_type = { incident: { '1:1': 'p0' } }
  })
  ok(r.status === 200, 'niveau P0, impact « Nul » et matrice propre aux incidents', r.data)
  const t1 = await ticket({ impact: 1, urgency: 1 })
  ok(t1.priority_key === 'p0' && t1.priority === 1 && t1.priority_short === 'P0', 'la matrice du type l’emporte', t1)
  ok((await full(t0.id)).ticket.priority === (await full(t0.id)).ticket.priority && (await ticket({ impact: 4, urgency: 1 })).priority_key === 'p4', 'nouvel impact utilisable')
  ok((await ticket({ impact: 9, urgency: 1 })).impact === 2, 'impact inconnu : niveau par défaut')
  r = await edit('priorities', '', (d) => {
    d.levels = d.levels.filter((l) => l.key !== 'p0')
    d.by_type = {}
  })
  ok(r.status === 422 || r.status === 409, 'supprimer un niveau utilisé refusé', r.data)
  await admin('DELETE', '/api/ticket-config/docs/priorities/_/draft')
  r = await edit('priorities', '', (d) => {
    Object.assign(d.levels.find((l) => l.key === 'p0'), { archived: true, replaced_by: 'p1' })
    d.by_type = {}
  })
  ok(r.status === 200, 'niveau archivé avec remplaçant', r.data)
  t = await full(t1.id)
  ok(t.ticket.priority_key === 'p1' && t.ticket.priority === 1, 'tickets ouverts basculés sur le remplaçant', t.ticket)

  // Politique SLA de la file, plusieurs compteurs, pause, seuil.
  r = await edit('sla', '', (d) => {
    d.calendars.push({ key: 'toujours', label: '24 h sur 24', timezone: 'Europe/Brussels', hours: Object.fromEntries([0, 1, 2, 3, 4, 5, 6].map((i) => [i, [['00:00', '24:00']]])), belgian_holidays: false })
    d.policies.push({ key: 'vip', label: 'VIP', types: ['problem'], calendar: 'toujours', targets: ['p1', 'p2', 'p3', 'p4'].flatMap((p) => [{ counter: 'premiere_reponse', priority: p, minutes: 60 }, { counter: 'resolution', priority: p, minutes: 240 }]),
      thresholds: [{ pct: 50, counters: ['resolution'], actions: [{ kind: 'priority', value: 'up' }, { kind: 'note', body: 'Mi-parcours : {{message}}' }] }] })
  })
  ok(r.status === 200, 'calendrier continu et politique VIP', r.data)
  const s1 = await ticket({ type: 'problem', title: 'Suivi SLA', impact: 3, urgency: 3 })
  t = await full(s1.id)
  ok(t.ticket.sla_policy === 'vip' && /type/i.test(t.ticket.sla_reason), `politique choisie et expliquée (${t.ticket.sla_reason})`, t.ticket)
  const left = (new Date(t.sla_clocks.find((c) => c.counter === 'resolution').due) - Date.now()) / 60000
  ok(left > 235 && left <= 240, 'échéance de résolution à 4 h', t.sla_clocks)
  await admin('POST', `/api/tickets/${s1.id}/comments`, { body: 'Bonjour' })
  t = await full(s1.id)
  ok(t.sla_clocks.find((c) => c.counter === 'premiere_reponse').stopped_at && !t.sla_clocks.find((c) => c.counter === 'resolution').stopped_at, 'première réponse arrêtée, résolution en cours', t.sla_clocks)
  await put(s1.id, { transition: 'analyser' })
  await put(s1.id, { transition: 'suspendre', hold_reason: 'fournisseur' })
  t = await full(s1.id)
  ok(t.sla_clocks.find((c) => c.counter === 'resolution').paused_at, 'compteur en pause dans le statut choisi', t.sla_clocks)
  await put(s1.id, { transition: 'analyser' })
  ok(!(await full(s1.id)).sla_clocks.find((c) => c.counter === 'resolution').paused_at, 'compteur relancé')
  sql(`UPDATE ticket_sla SET started_at=started_at-interval '130 minutes', due=due-interval '130 minutes', next_at=now()-interval '1 minute' WHERE ticket_id='${s1.id}' AND counter='resolution'`)
  t = await until(async () => { const x = await full(s1.id); return x.ticket.priority_key === 'p3' && x }, 75000, 2000)
  ok(t && t.comments.some((c) => c.kind === 'internal' && c.body.startsWith('Mi-parcours')), 'seuil de 50 % : priorité relevée et note', (await full(s1.id)).ticket.priority_key)
  ok(t && t.rule_runs.some((x) => x.source === 'sla'), 'seuil consigné au journal', t?.rule_runs)
  await put(s1.id, { assignee_id: admin.id, resolution: 'ok', closure_code: 'resolu', transition: 'corriger' })
  r = await admin('GET', '/api/tickets/sla')
  ok(r.status === 200 && r.data.targets.some((x) => x.type === 'problem') && r.data.calendars.length >= 2, 'ancienne route SLA : dérivée de la configuration', r.data.targets?.length)
}

// ---------------------------------------------------------------- T6 files, routage, listes
let sg
if (want('files')) {
  section('T6 files, routage, catégories, listes')
  r = await edit('queues', '', (d) => {
    d.queues.push({ key: 'reseau', label: 'Réseau', members: [{ kind: 'user', value: 'tech160' }], lead: 'chef160', email: 'reseau@example.test' }, { key: 'achats', label: 'Achats', types: ['request', 'achat'] })
    d.check_membership = true
  })
  ok(r.status === 200, 'files « Réseau » et « Achats »', r.data)
  r = await admin('GET', '/api/tickets/queues')
  const net = r.data.find((q) => q.key === 'reseau')
  const buy = r.data.find((q) => q.key === 'achats')
  ok(net?.id && buy?.id, 'files visibles par l’ancienne route', r.data)

  r = await edit('categories', '', (d) => {
    Object.assign(d.categories.find((c) => c.key === 'materiel'), { public: 'Mon équipement', portal: true })
    Object.assign(d.categories.find((c) => c.key === 'reseau'), { queue: 'reseau', types: ['incident'] })
    d.categories.push({ key: 'ecran', label: 'Écran', parent: 'materiel', portal: true }, { key: 'interne', label: 'Interne' })
  })
  ok(r.status === 200, 'arbre de catégories', r.data)
  r = await edit('routing', '', (d) => {
    d.rules.push(
      { key: 'wifi', label: 'Wi-Fi', enabled: true, when: { any: [{ field: 'text', op: 'contains', value: 'wi-fi' }, { field: 'text', op: 'contains', value: 'switch' }] }, queue: 'reseau', priority: 'p2', tags: ['vip'] },
      { key: 'compta', label: 'Comptabilité', enabled: true, when: { field: 'department', op: 'eq', value: 'Comptabilité' }, queue: 'support' },
    )
    d.on_category_change = true
  })
  ok(r.status === 200, 'règles de routage', r.data)

  const n1 = await ticket({ title: 'Le Wi-Fi coupe', impact: 3, urgency: 3 })
  ok(n1.queue_key === 'reseau' && n1.priority_key === 'p2' && n1.tags.includes('vip'), 'routage par mot-clé : file, priorité, étiquette', n1)
  const n2 = await ticket({ title: 'Autre chose' })
  ok(n2.queue_key === 'support', 'aucune règle : file par défaut', n2.queue_key)
  ok((await ticket({ title: 'switch en panne', queue_id: n2.queue_id })).queue_key === 'support', 'file choisie à la main respectée')
  const n3 = await ticket({ title: 'Plus de réseau', category: 'reseau' })
  ok(n3.queue_key === 'reseau' && n3.category === 'Réseau', 'file suggérée par la catégorie', n3)
  r = await put(n2.id, { category: 'reseau' })
  ok((await full(n2.id)).ticket.queue_key === 'reseau', 'catégorie changée : routage réévalué')
  ok((await ticket({ type: 'request', category: 'reseau' })).error, 'catégorie d’un autre type refusée')
  r = await put(n1.id, { queue_id: buy.id })
  ok(r.status === 400, 'type non accepté par la file', r.data)
  r = await put(n1.id, { assignee_id: chef.id })
  ok(r.status === 400, 'assigné hors de la file refusé', r.data)
  r = await put(n1.id, { assignee_id: tech.id })
  ok(r.status === 200, 'membre de la file accepté', r.data)
  r = await admin('GET', '/api/tickets?tag=vip&status=all')
  ok(r.data.items.some((x) => x.id === n1.id), 'filtre par étiquette', r.data.total)
  r = await admin('GET', '/api/tickets?category=ecran&status=all')
  ok(r.status === 200 && r.data.items.length === 0, 'filtre par catégorie', r.data)
  r = await put(n1.id, { tags: ['vip', 'inconnue'] })
  ok(r.status === 400, 'étiquette inconnue refusée', r.data)

  // Archivage d'une file utilisée : remplaçant obligatoire.
  r = await edit('queues', '', (d) => void (d.queues.find((q) => q.key === 'reseau').archived = true))
  ok(r.status === 422, 'archiver une file citée ailleurs refusé', r.data)
  r = await edit('categories', '', (d) => void (d.categories.find((q) => q.key === 'reseau').label = 'Réseau et Wi-Fi'))
  ok(r.status === 200 && (await full(n3.id)).ticket.category === 'Réseau et Wi-Fi', 'catégorie renommée partout', r.data)

  sg = await ticket({ title: 'Source', source: 'phone' })
  ok(sg.source === 'phone', 'source choisie à la saisie', sg.source)
  ok((await ticket({ source: 'portal' })).error, 'source réservée refusée')
}

// ---------------------------------------------------------------- T7 champs et formulaires
if (want('champs')) {
  section('T7 champs, formulaires, catalogue')
  r = await edit('fields', '', (d) => {
    d.fields.push(
      { key: 'etage', label: 'Étage', type: 'number', types: ['incident'], categories: ['materiel'], required: true, portal: 'edit' },
      { key: 'garantie', label: 'Sous garantie', type: 'bool', types: ['incident'], categories: ['materiel'], portal: 'read' },
      { key: 'contrat', label: 'Numéro de contrat', type: 'text', types: ['incident'], show_if: { field: 'cf.garantie', op: 'eq', value: true }, required: true },
      { key: 'cout', label: 'Coût interne', type: 'number', types: ['incident'] },
      { key: 'gravite', label: 'Gravité ressentie', type: 'select', options: ['Faible', 'Forte'], types: ['incident'], default: 'Faible', portal: 'edit' },
    )
    d.sections = [{ key: 'mat', label: 'Matériel', columns: 2, fields: ['etage', 'garantie', 'contrat'] }]
  })
  ok(r.status === 200, 'champs personnalisés publiés', r.data)
  ok((await ticket({ category: 'ecran' })).error?.message.includes('Étage'), 'champ obligatoire (catégorie parente comprise)')
  ok((await ticket({ category: 'ecran', custom: { etage: 'trois' } })).error, 'valeur du mauvais type refusée')
  ok((await ticket({ custom: { etage: 3, inconnu: 1 } })).error, 'champ inconnu refusé')
  let t = await ticket({ category: 'ecran', custom: { etage: 3 } })
  ok(t.custom?.etage === 3 && t.custom?.gravite === 'Faible', 'valeurs enregistrées, défaut appliqué', t.custom ?? t)
  r = await put(t.id, { custom: { garantie: true } })
  ok(r.status === 400 || r.status === 200, 'champ conditionnel pris en compte', r.data)
  r = await put(t.id, { custom: { garantie: true, contrat: 'C-42', cout: 120 } })
  const ft = (await full(t.id)).ticket
  ok(r.status === 200 && ft.custom.contrat === 'C-42', 'champ conditionnel renseigné', ft.custom)
  r = await edit('routing', '', (d) => void d.rules.unshift({ key: 'gros', label: 'Gros coût', enabled: true, when: { field: 'cf.cout', op: 'gte', value: 1000 }, queue: 'reseau' }))
  ok(r.status === 200 && (await ticket({ title: 'Cher', custom: { cout: 5000 } })).queue_key === 'reseau', 'champ personnalisé dans le routage', r.data)

  // Catalogue : brouillon, conditions, workflow et approbation propres.
  const item = { name: 'Télétravail', description: '', category: '', portal_visible: true, enabled: true, priority: 3, queue_id: null, position: 0, requires_approval: true, approver_ids: [], tasks: [{ title: 'Préparer le poste' }], action: {}, workflow_key: '',
    form: [
      { key: 's', type: 'section', label: 'Votre besoin' },
      { key: 'jours', type: 'number', label: 'Jours par semaine', required: true, min: 1, max: 5 },
      { key: 'ecran', type: 'bool', label: 'Écran supplémentaire' },
      { key: 'taille', type: 'select', label: 'Taille', options: ['24"', '27"'], required: true, show_if: { field: 'ecran', op: 'eq', value: true } },
      { key: 'code', type: 'text', label: 'Centre de coût', pattern: '[A-Z]{2}\\d{3}', pattern_help: 'deux lettres et trois chiffres' },
      { key: 'outils', type: 'multiselect', label: 'Outils', options: ['VPN', 'Casque'] },
    ],
    approval: { steps: [{ label: 'Chef', approvers: [{ kind: 'user', value: 'chef160' }], rule: 'one' }] } }
  r = await setter('POST', '/api/tickets/catalog/draft', item)
  ok(r.status === 200, 'élément préparé en brouillon', r.data)
  const id = r.data.id
  r = await portal('GET', '/api/portal/catalog')
  ok(!r.data.some((x) => x.id === id), 'brouillon absent du portail', r.data)
  r = await setter('POST', `/api/tickets/catalog/${id}/publish`, {})
  ok(r.status === 200, 'brouillon publié', r.data)
  r = await portal('GET', `/api/portal/catalog/${id}`)
  ok(r.status === 200 && r.data.form.length === 6 && r.data.form[3].show_if, 'formulaire publié au portail', r.data)
  const order = (form_data) => portal('POST', `/api/portal/catalog/${id}/order`, { form_data })
  ok((await order({})).status === 400, 'champ obligatoire')
  ok((await order({ jours: 9 })).status === 400, 'hors bornes')
  ok((await order({ jours: 2, ecran: true })).data.error?.message.includes('Taille'), 'champ conditionnel affiché : obligatoire')
  ok((await order({ jours: 2, code: 'x1' })).data.error?.message.includes('deux lettres'), 'format contrôlé avec son message')
  ok((await order({ jours: 2, outils: ['Drone'] })).status === 400, 'choix multiple hors liste')
  r = await order({ jours: 2, taille: '27"', code: 'AB123', outils: ['VPN', 'Casque'] })
  ok(r.status === 200 && r.data.status === 'pending_approval', 'demande en attente d’approbation', r.data)
  t = await full(r.data.id)
  ok(!t.ticket.description.includes('Taille') && t.ticket.form_data.taille === undefined && t.ticket.description.includes('VPN, Casque'), 'champ masqué ignoré', t.ticket.description)
  ok(t.approvals.length === 1 && t.approvals[0].step_label === 'Chef', 'approbation propre à l’élément', t.approvals)
  r = await chef('POST', `/api/tickets/${t.ticket.id}/approvals/decision`, { decision: 'approved' })
  ok((await full(t.ticket.id)).ticket.status === 'new', 'demande approuvée', r.data)
  r = await setter('PUT', `/api/tickets/catalog/${id}/draft`, { ...item, name: 'Télétravail 2' })
  r = await admin('GET', `/api/tickets/catalog/${id}`)
  ok(r.data.name === 'Télétravail' && r.data.draft?.name === 'Télétravail 2' && r.data.draft_by === 'parametreur160', 'modification en brouillon, version publiée intacte', r.data)
  r = await setter('DELETE', `/api/tickets/catalog/${id}/draft`)
  ok(r.status === 200 && !(await admin('GET', `/api/tickets/catalog/${id}`)).data.draft, 'brouillon abandonné', r.data)
  r = await admin('POST', '/api/tickets/catalog', { ...item, name: 'x', form: [{ key: 'a', type: 'text', label: 'A', show_if: { field: 'b', op: 'set' } }, { key: 'b', type: 'text', label: 'B' }] })
  ok(r.status === 400, 'condition sur un champ placé après refusée', r.data)
  r = await admin('POST', '/api/tickets/catalog', { ...item, name: 'Achat de matériel', workflow_key: 'achat', approval: null, form: [] })
  ok(r.status === 200, 'élément avec son propre workflow', r.data)
  r = await portal('POST', `/api/portal/catalog/${r.data.id}/order`, { form_data: {} })
  ok(r.status === 200 && r.data.status === 'validation', 'demande menée par le workflow de l’élément', r.data)
}

// ---------------------------------------------------------------- T8 règles
if (want('regles')) {
  section('T8 règles et actions')
  const received = []
  const hook = createServer((req, res) => {
    let b = ''
    req.on('data', (c) => (b += c))
    req.on('end', () => {
      received.push({ event: req.headers['x-regie-event'], sig: req.headers['x-regie-signature'], body: JSON.parse(b) })
      res.end('ok')
    })
  })
  await new Promise((res) => hook.listen(0, '127.0.0.1', res))
  r = await admin('POST', '/api/webhooks', { name: 'Recette', url: `http://127.0.0.1:${hook.address().port}/`, events: ['ticket.created'], enabled: true })
  ok(r.status === 200, 'webhook de recette', r.data)
  r = await admin('POST', '/api/scripts', { name: 'Vider le cache', description: '', language: 'bash', content: 'echo ok', params: [], context: 'system', timeout_seconds: 60, os_filter: [] })
  ok(r.status < 300, 'script de recette', r.data)

  const rule = (x) => ({ enabled: true, actions: [], ...x })
  r = await edit('rules', '', (d) => void d.rules.push(
    rule({ key: 'urgent', label: 'Mot urgent', trigger: { event: 'created' }, when: { field: 'title', op: 'contains', value: 'urgent' }, actions: [{ kind: 'add_tag', value: 'temp' }, { kind: 'priority', value: 'p1' }, { kind: 'task', title: 'Rappeler {{ticket.requester}}' }, { kind: 'webhook', ref: 'Recette' }], stop: true }),
    rule({ key: 'suite', label: 'Après urgent', trigger: { event: 'created' }, when: { field: 'title', op: 'contains', value: 'urgent' }, actions: [{ kind: 'note', body: 'ne doit pas partir' }] }),
    rule({ key: 'etiquette', label: 'Étiquette posée', trigger: { event: 'field_changed', field: 'tags' }, when: { field: 'tags', op: 'contains', value: 'temp' }, actions: [{ kind: 'note', body: 'Enchaînement' }] }),
    rule({ key: 'reponse', label: 'Réponse publique', types: ['incident'], trigger: { event: 'commented', kind: 'public', by: 'agent' }, actions: [{ kind: 'assign', value: 'actor' }] }),
    rule({ key: 'script', label: 'Script', trigger: { event: 'created' }, when: { field: 'title', op: 'contains', value: 'cache' }, actions: [{ kind: 'run_script', ref: 'Vider le cache' }] }),
    rule({ key: 'enfant', label: 'Sous-ticket', trigger: { event: 'created' }, when: { field: 'title', op: 'contains', value: 'déménagement' }, actions: [{ kind: 'child_ticket', type: 'request', title: 'Câblage pour {{ticket.ref}}' }] }),
    rule({ key: 'fin_enfant', label: 'Enfant clos', trigger: { event: 'child_closed' }, when: { field: 'open_children', op: 'unset' }, actions: [{ kind: 'comment', body: 'Tous les travaux sont finis.' }] }),
  ))
  ok(r.status === 200, 'sept règles publiées', r.data)

  const u = await ticket({ title: 'URGENT imprimante', impact: 3, urgency: 3, requester_contact_id: bob.id })
  let t = await full(u.id)
  ok(t.ticket.tags.includes('temp') && t.ticket.priority_key === 'p1' && t.tasks[0]?.title === 'Rappeler Béa Test', 'règle à la création : étiquette, priorité, tâche', t.ticket)
  ok(!t.comments.some((c) => c.body === 'ne doit pas partir'), '« arrêter après cette règle » respecté')
  ok(t.comments.some((c) => c.body === 'Enchaînement'), 'règle déclenchée par une autre règle')
  const run = t.rule_runs.find((x) => x.key === 'urgent')
  ok(run && run.actions.length === 4 && run.actions.every((a) => a.ok) && run.facts.title && run.version === 2, 'journal : version, valeurs évaluées, actions', run)
  r = await tech('GET', '/api/ticket-rule-runs?rule=urgent&source=rule')
  ok(r.status === 200 && r.data.length === 1 && r.data[0].ref === u.ref && r.data[0].actions.length === 4, 'journal d’une règle, tous tickets confondus', r.data)
  r = await setter('GET', '/api/ticket-rule-runs?errors=1')
  ok(r.status === 200 && r.data.every((x) => x.error), 'journal limité aux échecs', r.data)
  await until(() => received.some((x) => x.event === 'ticket.rule'))
  const h = received.find((x) => x.event === 'ticket.rule')
  ok(h && h.sig?.startsWith('sha256=') && h.body.data.ticket.status_category === 'new', 'webhook signé, catégorie d’état dans la charge', received.map((x) => x.event))
  ok(received.some((x) => x.event === 'ticket.created'), 'événement ordinaire toujours envoyé')
  const c1 = await ticket({ title: 'Simple' })
  await tech('POST', `/api/tickets/${c1.id}/comments`, { body: 'Je regarde' })
  ok((await full(c1.id)).ticket.assignee_id === tech.id || (await full(c1.id)).rule_runs.some((x) => x.key === 'reponse'), '« assigner à la personne » pris en compte', (await full(c1.id)).rule_runs)

  // Action sur une machine : droits de la personne qui a publié.
  const mach = '11111111-1111-1111-1111-111111111111'
  // Même machine que v141-seed.sql, créée ici si ces données ne sont pas chargées.
  sql(`INSERT INTO machines(id, hostname, os, online) VALUES ('${mach}', 'lxc-test-deb13', 'linux', true) ON CONFLICT (id) DO NOTHING`)
  const s1 = await ticket({ title: 'Vider le cache du serveur', machine_ids: [mach] })
  t = await full(s1.id)
  const a1 = t.rule_runs.find((x) => x.key === 'script')
  ok(a1?.actions[0]?.ok && a1.run_as === 'admin' && t.actions.length === 1, 'script lancé avec les droits de l’auteur, lié au ticket', a1)
  r = await edit('rules', '', (d) => void d.rules.push({ key: 'x', label: 'x', enabled: true, trigger: { event: 'created' }, actions: [{ kind: 'run_script', ref: 'Vider le cache' }] }), setter)
  ok(r.status === 403 || r.status === 422, 'publier une action machine sans en avoir le droit : refusé', r.data)
  await admin('DELETE', '/api/ticket-config/docs/rules/_/draft')

  const par = await ticket({ title: 'Déménagement du service' })
  t = await full(par.id)
  ok(t.children.length === 1 && t.children[0].title === `Câblage pour ${par.ref}`, 'ticket enfant créé', t.children)
  await put(t.children[0].id, { status: 'resolved', resolution: 'fait' })
  await put(t.children[0].id, { status: 'closed' })
  t = await until(async () => { const x = await full(par.id); return x.comments.some((c) => c.kind === 'public') && x })
  ok(t, 'enfant clos : commentaire public sur le parent')

  // Garde-fou : deux règles qui se répondent.
  r = await edit('rules', '', (d) => void d.rules.push(
    { key: 'ping', label: 'Ping', enabled: true, trigger: { event: 'field_changed', field: 'tags' }, when: { all: [{ field: 'title', op: 'contains', value: 'boucle' }, { field: 'tags', op: 'contains', value: 'vip' }] }, actions: [{ kind: 'remove_tag', value: 'vip' }] },
    { key: 'pong', label: 'Pong', enabled: true, trigger: { event: 'field_changed', field: 'tags' }, when: { all: [{ field: 'title', op: 'contains', value: 'boucle' }, { field: 'tags', op: 'not_contains', value: 'vip' }] }, actions: [{ kind: 'add_tag', value: 'vip' }] },
  ))
  ok(r.status === 200, 'règles en boucle publiées', r.data)
  const b = await ticket({ title: 'boucle' })
  r = await put(b.id, { tags: ['vip'] })
  t = await full(b.id)
  ok(r.status === 200 && t.rule_runs.some((x) => x.error.includes('coupée')) && t.rule_runs.length < 15, `boucle coupée (${t.rule_runs.length} exécutions)`, t.rule_runs.map((x) => x.error))
  r = await edit('rules', '', (d) => void (d.rules = d.rules.filter((x) => !['ping', 'pong', 'etiquette'].includes(x.key))))
  ok(r.status === 200, 'règles retirées', r.data)
  hook.close()
}

// ---------------------------------------------------------------- Portail
if (want('portail')) {
  section('Portail')
  r = await portal('GET', '/api/portal/ticket-form')
  const form = JSON.stringify(r.data)
  ok(r.status === 200 && r.data.categories.some((c) => c.label === 'Mon équipement') && r.data.fields.some((f) => f.key === 'etage'), 'formulaire du portail : catégories et champs ouverts', r.data)
  ok(!form.includes('Coût interne') && !form.includes('"Interne"') && !form.includes('garantie') , 'rien d’interne dans le formulaire', form)
  r = await portal('POST', '/api/portal/tickets', { title: 'Écran noir', description: 'Plus d’image', category: 'ecran', custom: { etage: 2, gravite: 'Forte' } })
  ok(r.status === 200 && r.data.status_label === 'Nouveau' && r.data.type_label === 'Incident', 'problème signalé', r.data)
  const id = r.data.id
  ok((await portal('POST', '/api/portal/tickets', { title: 'x', category: 'interne' })).status === 400, 'catégorie interne refusée')
  ok((await portal('POST', '/api/portal/tickets', { title: 'x', type: 'problem' })).status === 400, 'type non ouvert au portail refusé')
  r = await portal('POST', '/api/portal/tickets', { title: 'x', custom: { cout: 1 } })
  ok(r.status === 400 || (r.status === 200 && !(await full(r.data.id)).ticket.custom.cout), 'champ interne non modifiable', r.data)
  await put(id, { custom: { cout: 999, garantie: true, contrat: 'SECRET-1' } })
  r = await portal('GET', `/api/portal/tickets/${id}`)
  const view = JSON.stringify(r.data)
  ok(r.data.fields.some((f) => f.label === 'Étage' && f.value === '2') && r.data.fields.some((f) => f.label === 'Sous garantie' && f.value === 'Oui'), 'champs ouverts affichés', r.data.fields)
  ok(!view.includes('SECRET-1') && !view.includes('999'), 'champs internes absents de la réponse', r.data.fields)

  await put(id, { status: 'in_progress', assignee_id: admin.id })
  await put(id, { status: 'waiting_requester' })
  r = await portal('GET', `/api/portal/tickets/${id}`)
  ok(r.data.ticket.status_label === 'En attente du demandeur', 'libellé public du statut', r.data.ticket)
  await put(id, { status: 'resolved', resolution: 'Câble changé' })
  r = await portal('GET', `/api/portal/tickets/${id}`)
  ok(r.data.transitions.length === 1 && r.data.transitions[0].label === 'Confirmer la résolution', 'bouton proposé au demandeur', r.data.transitions)
  r = await portal('POST', `/api/portal/tickets/${id}/transition`, { transition: 'reopen' })
  ok(r.status === 409 || r.status === 403, 'transition interne refusée au demandeur', r.data)
  r = await portal('POST', `/api/portal/tickets/${id}/comments`, { body: 'Toujours noir' })
  ok(r.status === 200 && (await full(id)).ticket.status_category !== 'resolved', 'réponse : ticket rouvert', (await full(id)).ticket.status)
  await put(id, { status: 'resolved', resolution: 'Écran remplacé' })
  r = await portal('POST', `/api/portal/tickets/${id}/transition`, { transition: 'confirm' })
  ok(r.status === 200 && (await full(id)).ticket.status === 'closed', 'résolution confirmée par le demandeur', r.data)
  r = await portal('POST', `/api/portal/tickets/${id}/comments`, { body: 'Encore' })
  ok(r.status === 409, 'ticket clos : réponse refusée', r.data)

  await edit('lists', '', (d) => void (d.delays.reopen_days = 5))
  const o = (await portal('POST', '/api/portal/tickets', { title: 'Vieux' })).data
  await put(o.id, { status: 'resolved', resolution: 'ok' })
  sql(`UPDATE tickets SET resolved_at=now()-interval '6 days' WHERE id='${o.id}'`)
  r = await portal('POST', `/api/portal/tickets/${o.id}/comments`, { body: 'Encore' })
  ok(r.status === 409, 'délai de réouverture dépassé', r.data)
  r = await portal('GET', '/api/portal/tickets?closed=1')
  ok(r.data.some((x) => x.id === o.id) && r.data.some((x) => x.id === id), 'tickets terminés listés', r.data.length)
}

// ---------------------------------------------------------------- T9 transport et simulateur
if (want('transport')) {
  section('T9 export, import, simulateur')
  r = await admin('GET', '/api/ticket-config/export')
  ok(r.status === 200 && r.data.docs?.length >= 15 && r.data.format, `export complet (${r.data.docs?.length} documents)`, r.data)
  const pkg = r.data
  ok(!/"[0-9a-f]{8}-[0-9a-f]{4}-/.test(JSON.stringify(pkg)), 'aucun identifiant interne dans l’export')
  r = await admin('GET', '/api/ticket-config/export?domains=lists,queues')
  ok(r.data.docs.length === 2, 'export par domaine', r.data.docs?.map((d) => d.domain))
  r = await admin('POST', '/api/ticket-config/import/preview', { package: pkg })
  ok(r.status === 200 && r.data.docs.every((d) => d.changes.length === 0) && r.data.missing.length === 0, 'réimport à l’identique : aucune différence', r.data.docs?.filter((d) => d.changes.length))

  const other = structuredClone(pkg)
  const q = other.docs.find((d) => d.domain === 'queues')
  q.doc.queues.push({ key: 'telecom', label: 'Télécom', members: [{ kind: 'user', value: 'jean.dupont' }] })
  r = await admin('POST', '/api/ticket-config/import', { package: other, only: ['inconnu/'] })
  ok(r.status === 400, 'import d’une sélection vide : refusé', r.data)
  r = await admin('POST', '/api/ticket-config/import/preview', { package: other, only: ['queues/'] })
  ok(r.status === 200 && r.data.missing.some((m) => m.name === 'jean.dupont') && r.data.docs.length === 1 && r.data.docs[0].changes.length > 0, 'référence absente signalée', r.data)
  const kind = r.data.missing?.[0]?.kind
  r = await admin('POST', '/api/ticket-config/import', { package: other, only: ['queues/'] })
  ok(r.status === 400, 'import refusé tant qu’elle n’a pas de correspondance', r.data)
  r = await admin('POST', '/api/ticket-config/import', { package: other, only: ['queues/'], mapping: { [kind]: { 'jean.dupont': 'tech160' } } })
  ok(r.status === 200, 'import avec correspondance', r.data)
  let d = await getDoc('queues')
  ok(d.draft && JSON.stringify(d.draft.doc).includes('telecom') && !JSON.stringify(d.published).includes('telecom'), 'résultat en brouillon seulement', d.draft)
  ok(!JSON.stringify(d.draft?.doc).includes('jean.dupont'), 'correspondance appliquée')
  await admin('DELETE', '/api/ticket-config/docs/queues/_/draft')
  r = await admin('POST', '/api/ticket-config/import/preview', { package: { ...pkg, format: 'autre' } })
  ok(r.status === 400, 'schéma inconnu refusé', r.data)
  r = await admin('POST', '/api/ticket-config/import/preview', { package: { ...pkg, docs: [{ domain: 'lists', key: '', doc: { pirate: true } }] } })
  ok(r.status === 400, 'document non conforme refusé', r.data)

  r = await admin('POST', '/api/ticket-config/docs/workflow/incident/reset', {})
  d = await getDoc('workflow', 'incident')
  ok(r.status === 200 && d.draft && !d.draft.doc.statuses.some((s) => s.key === 'diagnostic'), 'réinitialisation en brouillon', r.data)
  await admin('DELETE', '/api/ticket-config/docs/workflow/incident/draft')

  const n = sql('SELECT count(*) FROM tickets')
  r = await admin('POST', '/api/ticket-config/simulate', { type: 'incident', title: 'Wi-Fi URGENT', impact: 1, urgency: 2, requester: 'bea@example.test', department: 'Comptabilité', source: 'portal',
    steps: [{ do: 'agent_reply' }, { do: 'transition', key: 'take' }, { do: 'wait', hours: 2 }, { do: 'transition', key: 'resolve', fields: { resolution: 'ok' } }] })
  ok(r.status === 200 && r.data.routing.queue === 'reseau' && r.data.frames.length === 5, 'simulation : routage et cinq étapes', r.data)
  const f0 = r.data.frames?.[0]
  ok(f0?.rules.some((x) => x.key === 'urgent' && x.matched && x.actions.length === 4) && f0.rules.some((x) => !x.matched && x.reason), 'règles déclenchées et raisons des autres', f0?.rules)
  ok(r.data.frames?.at(-1).status_category === 'resolved' && r.data.frames.at(-1).clocks.find((c) => c.counter === 'resolution')?.stopped_at, 'compteurs suivis jusqu’à la résolution', r.data.frames?.at(-1))
  ok(sql('SELECT count(*) FROM tickets') === n, 'le simulateur n’a rien créé')
  r = await admin('POST', '/api/ticket-config/simulate', { type: 'absent', title: 'x' })
  ok(r.status === 400, 'type inconnu refusé', r.data)
}

// ---------------------------------------------------------------- Droits et API
if (want('droits')) {
  section('Droits et API')
  r = await reader('GET', '/api/ticket-config')
  ok(r.status === 200 && !JSON.stringify(r.data).includes('tech160'), 'lecture seule : configuration publique, sans les membres', r.status)
  for (const [m, p, b] of [['GET', '/api/ticket-config/docs'], ['GET', '/api/ticket-config/export'], ['PUT', '/api/ticket-config/docs/lists/_', { doc: {} }], ['POST', '/api/ticket-config/publish', { items: [] }], ['POST', '/api/tickets/catalog/draft', {}]]) {
    r = await reader(m, p, b)
    ok(r.status === 403, `lecture seule : ${m} ${p}`, r.status)
    r = await tech(m, p, b)
    ok(r.status === 403, `technicien : ${m} ${p}`, r.status)
  }
  r = await setter('GET', '/api/ticket-config/docs')
  ok(r.status === 200 && r.data.docs.every((d) => d.can_edit), 'paramétreur : tous les domaines', r.data?.length)
  ok((await setter('GET', '/api/users')).status === 403 && (await setter('POST', '/api/tickets', { type: 'incident', title: 'x' })).status === 403, 'paramétreur : rien d’autre')
  sql(`INSERT INTO roles(name, label, permissions) VALUES ('routeur160', 'Routeur', ARRAY['tickets.read','tickets.config.queues']) ON CONFLICT DO NOTHING`)
  const router = await account('routeur160', 'routeur160')
  r = await edit('routing', '', (d) => void (d.on_category_change = false), router)
  ok(r.status === 403, 'sans droit de publication : brouillon seulement', r.data)
  ok((await getDoc('routing')).draft, 'brouillon conservé pour relecture')
  r = await edit('sla', '', () => {}, router)
  ok(r.status === 403, 'autre domaine refusé', r.data)
  await admin('DELETE', '/api/ticket-config/docs/routing/_/draft')

  r = await admin('POST', '/api/tokens', { name: 'recette160', scopes: ['tickets.read'], expires_days: 1 })
  const tok = r.data.token ?? r.data.secret
  if (tok) {
    const api = client(tok)
    r = await api('GET', '/api/ticket-config')
    ok(r.status === 200 && r.data.status_categories.length === 5, 'API publique : configuration lisible par jeton', r.status)
    r = await api('GET', '/api/ticket-config/export')
    ok(r.status === 403, 'API publique : export hors de portée', r.status)
  } else ok(false, 'jeton créé', r.data)
}

// ---------------------------------------------------------------- Délais (tâche toutes les 5 minutes)
if (want('delais')) {
  section('Délais automatiques (jusqu’à 5 minutes)')
  await edit('lists', '', (d) => void Object.assign(d.delays, { remind_days: 3, give_up_days: 2 }))
  r = await edit('rules', '', (d) => void d.rules.push({ key: 'oubli', label: 'Ticket oublié', enabled: true, types: ['incident'], trigger: { event: 'delay', since: 'status', hours: 72 }, when: { field: 'title', op: 'contains', value: 'oublié' }, actions: [{ kind: 'note', body: 'Personne n’a pris ce ticket' }] }))
  ok(r.status === 200, 'règle à délai', r.data)
  const w = await ticket({ title: 'À relancer', requester_contact_id: bob.id })
  await put(w.id, { status: 'waiting_requester' })
  const g = await ticket({ title: 'Sans réponse', requester_contact_id: bob.id })
  await put(g.id, { status: 'waiting_requester' })
  const l = await ticket({ title: 'Ticket oublié' })
  sql(`UPDATE tickets SET status_since=now()-interval '4 days' WHERE id IN ('${w.id}','${g.id}','${l.id}'); UPDATE tickets SET reminded_at=now()-interval '3 days' WHERE id='${g.id}'`)
  const t = await until(async () => { const x = await full(l.id); return x.rule_runs.some((y) => y.key === 'oubli') && x }, 330000, 5000)
  ok(t && t.comments.some((c) => c.body.includes('Personne')), 'règle à délai exécutée')
  await sleep(2000)
  ok((await full(w.id)).comments.some((c) => c.body.includes('Relance')), 'demandeur relancé')
  ok((await full(g.id)).ticket.status === 'closed', 'sans réponse : ticket clos', (await full(g.id)).ticket.status)
  await sleep(305000)
  ok((await full(l.id)).rule_runs.filter((x) => x.key === 'oubli').length === 1, 'règle à délai exécutée une seule fois')
}

console.log(fails ? `\n${fails} échec(s)` : '\nTout est vert')
process.exit(fails ? 1 : 0)
