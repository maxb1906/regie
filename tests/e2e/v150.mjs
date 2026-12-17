// Recette 1.5 : base de connaissances, annonces, rapports, CVE Windows / tiers,
// séquestre des clés, sondes, API publique, assistant, alimentation…
// À lancer contre une instance de test VIDE (schéma isolé) :
//   REGIE_URL=http://localhost:8095 REGIE_ADMIN_PASSWORD=… node tests/e2e/v150.mjs [section…]
// Sections : kb, ann, reports, vuln, keys, probes, api, ai, power, misc (toutes par défaut).
// Crée un compte « lecteur150 » (lecture seule) et un contact « bob@example.test ».
const BASE = process.env.REGIE_URL ?? 'http://localhost:8080'
const PW = process.env.REGIE_ADMIN_PASSWORD ?? ''
if (!PW) {
  console.error('Définir REGIE_ADMIN_PASSWORD (compte admin de l’instance de test)')
  process.exit(2)
}
const only = new Set(process.argv.slice(2))
const want = (s) => only.size === 0 || only.has(s)
let fails = 0
const ok = (cond, msg, extra) => {
  console.log(`${cond ? 'OK  ' : 'FAIL'} ${msg}${!cond && extra !== undefined ? ' → ' + JSON.stringify(extra).slice(0, 400) : ''}`)
  if (!cond) fails++
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

function client(bearer) {
  const jar = new Map()
  let csrf = ''
  const c = async (method, path, body, raw) => {
    const h = { Cookie: [...jar].map(([k, v]) => `${k}=${v}`).join('; ') }
    if (bearer) h.Authorization = 'Bearer ' + bearer
    if (method !== 'GET' && !bearer) h['X-CSRF-Token'] = csrf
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
    const data = ct.includes('json') ? await r.json() : ct.includes('pdf') ? Buffer.from(await r.arrayBuffer()) : await r.text()
    if (data && typeof data === 'object' && !Buffer.isBuffer(data)) {
      if (data.csrf_token) csrf = data.csrf_token
      if (data.csrf) csrf = data.csrf
    }
    return { status: r.status, data, ct, headers: r.headers }
  }
  return c
}

const admin = client()
let r = await admin('POST', '/api/auth/login', { username: 'admin', password: PW })
ok(r.status === 200, 'connexion admin', r.data)

// Compte lecture seule et contact du portail (créés une fois).
const reader = client()
r = await admin('POST', '/api/users', { username: 'lecteur150', display_name: 'Lecteur', email: '', role: 'readonly', all_groups: true, password: 'Lecteur-Test-2026!' })
r = await reader('POST', '/api/auth/login', { username: 'lecteur150', password: 'Lecteur-Test-2026!' })
ok(r.status === 200, 'connexion lecteur', r.data)

async function portalClient() {
  let rr = await admin('GET', '/api/cmdb/contacts?q=bob@example.test')
  let bob = rr.data.items?.find((c) => c.email === 'bob@example.test')
  if (!bob) {
    rr = await admin('POST', '/api/cmdb/contacts', { name: 'Bob Test', email: 'bob@example.test', department: 'Accueil', phone: '', job_title: '', username: 'bob', notes: '' })
    bob = rr.data
  }
  rr = await admin('GET', '/api/portal-admin/settings')
  await admin('PUT', '/api/portal-admin/settings', { ...rr.data, enabled: true, require_mfa: false })
  rr = await admin('POST', `/api/contacts/${bob.id}/portal/invite`, {})
  const token = new URL(rr.data.link).searchParams.get('token')
  const p = client()
  const ppw = 'Portail-' + Math.random().toString(36).slice(2) + 'X7'
  await p('POST', '/api/portal/reset', { token, password: ppw })
  rr = await p('POST', '/api/portal/login', { email: 'bob@example.test', password: ppw })
  ok(rr.status === 200, 'connexion au portail (bob)', rr.data)
  await p('GET', '/api/portal/me')
  return { p, bob }
}

// ---------------------------------------------------------------- Base de connaissances
if (want('kb')) {
  const { p: portal, bob } = await portalClient()
  r = await admin('POST', '/api/kb', { title: 'Imprimante : bourrage papier au bac 2', body: '## Solution\n\n1. Ouvrir le capot\n2. Retirer la feuille', category: 'Impression', tags: ['imprimante', 'Bac'], public: true, status: 'published' })
  ok(r.status === 201 && /^KB-\d{6}$/.test(r.data.ref) && r.data.tags.join() === 'imprimante,bac', `article public créé (${r.data.ref})`, r.data)
  const pub = r.data
  r = await admin('POST', '/api/kb', { title: 'Mot de passe du Wi-Fi invités', body: 'Voir le coffre.', public: false, status: 'published' })
  ok(r.status === 201 && !r.data.public, 'article interne créé', r.data)
  const internal = r.data
  r = await admin('POST', '/api/kb', { kind: 'known_error', title: 'VPN : déconnexion toutes les 10 minutes', symptoms: 'Le VPN se coupe toutes les 10 minutes', cause: 'Bail DHCP trop court', workaround: 'Reconnecter', public: true, status: 'published' })
  ok(r.status === 201 && r.data.kind === 'known_error' && r.data.ke_status === 'open', 'erreur connue créée', r.data)
  const ke = r.data
  r = await admin('POST', '/api/kb', { title: '' })
  ok(r.status === 400, 'titre vide refusé', r.status)
  r = await admin('POST', '/api/kb', { title: 'x', kind: 'faq' })
  ok(r.status === 400, 'type inconnu refusé', r.status)

  r = await admin('GET', '/api/kb?q=imprimante')
  ok(r.status === 200 && r.data.items[0]?.id === pub.id, 'recherche plein texte', r.data)
  r = await admin('GET', '/api/kb?q=KB-')
  ok(r.data.total >= 3, 'recherche par référence', r.data.total)
  r = await admin('GET', '/api/kb/suggest?q=' + encodeURIComponent('mon imprimante a un bourrage'))
  ok(r.status === 200 && r.data[0]?.id === pub.id, 'suggestion à partir d’une phrase', r.data)
  r = await admin('GET', '/api/kb?kind=known_error')
  ok(r.data.items.length === 1 && r.data.items[0].id === ke.id, 'filtre erreurs connues', r.data)

  // Ticket rattaché à l'erreur connue, puis article tiré d'un ticket résolu.
  r = await admin('POST', '/api/tickets', { type: 'incident', title: 'VPN qui coupe', description: 'Le VPN se déconnecte sans arrêt', impact: 3, urgency: 2, requester_contact_id: bob.id })
  ok(r.status < 300, 'incident créé', r.data)
  const inc = r.data
  r = await admin('GET', `/api/kb/ticket/${inc.id}`)
  ok(r.status === 200 && r.data.suggested.some((s) => s.id === ke.id), 'erreur connue suggérée sur le ticket', r.data)
  r = await admin('POST', `/api/kb/${ke.id}/tickets/${inc.id}`, {})
  ok(r.status === 200, 'incident rattaché à l’erreur connue', r.data)
  r = await admin('GET', `/api/kb/${ke.id}`)
  ok(r.data.article.ticket_count === 1 && r.data.article.open_ticket_count === 1 && r.data.tickets[0]?.ref === inc.ref, 'incident compté sur l’erreur connue', r.data.article)
  r = await admin('GET', `/api/kb/ticket/${inc.id}`)
  ok(r.data.linked.length === 1 && !r.data.suggested.some((s) => s.id === ke.id), 'article lié retiré des suggestions', r.data)
  r = await admin('POST', `/api/kb/from-ticket/${inc.id}`, {})
  ok(r.status === 409, 'article refusé tant que le ticket n’est pas résolu', r.data)
  r = await admin('PUT', `/api/tickets/${inc.id}`, { status: 'resolved', resolution: 'Bail DHCP allongé à 8 h' })
  ok(r.status === 200, 'incident résolu', r.data)
  r = await admin('POST', `/api/kb/from-ticket/${inc.id}`, {})
  ok(r.status === 201 && r.data.status === 'draft' && !r.data.public && r.data.source_ticket_ref === inc.ref && r.data.body.includes('Bail DHCP allongé'), 'brouillon tiré du ticket résolu', r.data)
  const draft = r.data
  r = await admin('PUT', `/api/kb/${ke.id}`, { kind: ke.kind, title: ke.title, symptoms: ke.symptoms, cause: ke.cause, workaround: ke.workaround, public: true, status: 'published', ke_status: 'fixed' })
  ok(r.status === 200 && r.data.ke_status === 'fixed', 'erreur connue corrigée', r.data)

  // Droits.
  r = await reader('GET', '/api/kb')
  ok(r.status === 200, 'lecture seule : consultation', r.status)
  r = await reader('POST', '/api/kb', { title: 'non' })
  ok(r.status === 403, 'lecture seule : création refusée', r.status)
  r = await reader('POST', `/api/kb/${pub.id}/tickets/${inc.id}`, {})
  ok(r.status === 403, 'lecture seule : rattachement refusé', r.status)

  // Portail : articles publics et publiés seulement.
  r = await portal('GET', '/api/portal/kb?q=imprimante bourrage')
  ok(r.status === 200 && r.data.some((s) => s.id === pub.id), 'portail : recherche', r.data)
  r = await portal('GET', '/api/portal/kb?q=wifi invités')
  ok(r.status === 200 && !r.data.some((s) => s.id === internal.id), 'portail : article interne absent des résultats', r.data)
  r = await portal('GET', `/api/portal/kb/${internal.id}`)
  ok(r.status === 404, 'portail : article interne introuvable par identifiant', r.status)
  r = await portal('GET', `/api/portal/kb/${draft.id}`)
  ok(r.status === 404, 'portail : brouillon introuvable', r.status)
  r = await portal('GET', `/api/portal/kb/${pub.ref}`)
  ok(r.status === 200 && r.data.title === pub.title && r.data.voted === undefined, 'portail : article public', r.data)
  r = await portal('POST', `/api/portal/kb/${pub.id}/vote`, { helpful: true })
  r = await portal('POST', `/api/portal/kb/${pub.id}/vote`, { helpful: true })
  r = await admin('GET', `/api/kb/${pub.id}`)
  ok(r.data.article.helpful === 1, 'un seul vote par contact', r.data.article)
  r = await portal('POST', `/api/portal/kb/${pub.id}/vote`, { helpful: false })
  r = await admin('GET', `/api/kb/${pub.id}`)
  ok(r.data.article.helpful === 0 && r.data.article.unhelpful === 1, 'vote changé', r.data.article)
  r = await portal('POST', `/api/portal/kb/${internal.id}/vote`, { helpful: true })
  ok(r.status === 404, 'portail : vote sur un article interne refusé', r.status)
  r = await client()('GET', '/api/portal/kb')
  ok(r.status === 401, 'portail : sans session refusé', r.status)
  r = await admin('DELETE', `/api/kb/${draft.id}`)
  ok(r.status === 200, 'article supprimé', r.data)
}

// ---------------------------------------------------------------- Annonces
if (want('ann')) {
  const { p: portal } = await portalClient()
  r = await admin('POST', '/api/cmdb/cis', { class_id: 'application', name: 'Messagerie 150', criticality: 'high' })
  ok(r.status < 300, 'CI de service créé', r.data)
  const svc = r.data
  r = await admin('POST', '/api/tickets', { type: 'incident', title: 'Pas de mails', description: 'Rien ne part', impact: 2, urgency: 2, ci_ids: [svc.id] })
  const inc = r.data
  const now = Date.now()
  r = await admin('POST', '/api/announcements', { kind: 'outage', title: 'Messagerie indisponible', body: 'Nous y travaillons', published: true, ci_ids: [svc.id] })
  ok(r.status === 200 && r.data.state === 'active' && r.data.cis[0]?.id === svc.id, 'panne annoncée', r.data)
  const outage = r.data
  r = await admin('POST', '/api/announcements', { kind: 'maintenance', title: 'Redémarrage des serveurs', starts_at: new Date(now + 86400e3).toISOString(), ends_at: new Date(now + 90000e3).toISOString(), published: true })
  ok(r.status === 200 && r.data.state === 'upcoming', 'maintenance prévue', r.data)
  const maint = r.data
  r = await admin('POST', '/api/announcements', { kind: 'info', title: 'Nouvelle imprimante', starts_at: new Date(now + 86400e3).toISOString(), published: true })
  const futureInfo = r.data
  r = await admin('POST', '/api/announcements', { kind: 'info', title: 'Brouillon', published: false })
  const draft = r.data
  r = await admin('POST', '/api/announcements', { kind: 'outage', title: 'x', starts_at: new Date(now).toISOString(), ends_at: new Date(now - 1000).toISOString() })
  ok(r.status === 400, 'fin avant le début refusée', r.status)
  r = await admin('POST', '/api/announcements', { kind: 'panic', title: 'x' })
  ok(r.status === 400, 'type inconnu refusé', r.status)

  r = await portal('GET', '/api/portal/announcements')
  const ids = (r.data ?? []).map((a) => a.id)
  ok(r.status === 200 && ids.includes(outage.id) && ids.includes(maint.id), 'portail : panne et maintenance prévue affichées', r.data)
  ok(!ids.includes(futureInfo.id) && !ids.includes(draft.id), 'portail : information future et brouillon masqués', ids)
  ok(r.data.every((a) => a.created_by === ''), 'portail : auteur non divulgué', r.data)
  r = await admin('GET', '/api/announcements?filter=outage')
  ok(r.data.length >= 1 && r.data.some((a) => a.id === outage.id), 'console : bandeau des pannes', r.data)
  r = await admin('GET', `/api/announcements/ticket/${inc.id}`)
  ok(r.data.length === 1 && r.data[0].id === outage.id, 'annonce affichée sur le ticket du CI touché', r.data)
  r = await admin('GET', `/api/announcements/ci/${svc.id}`)
  ok(r.data.some((a) => a.id === outage.id), 'annonce affichée sur la fiche CI', r.data)
  r = await reader('GET', '/api/announcements')
  ok(r.status === 200, 'lecture seule : consultation', r.status)
  r = await reader('POST', '/api/announcements', { kind: 'info', title: 'non' })
  ok(r.status === 403, 'lecture seule : publication refusée', r.status)
  r = await admin('PUT', `/api/announcements/${outage.id}`, { kind: 'outage', title: outage.title, body: '', starts_at: outage.starts_at, ends_at: new Date().toISOString(), published: true, ci_ids: [svc.id] })
  ok(r.status === 200 && r.data.state === 'ended', 'panne terminée', r.data)
  r = await portal('GET', '/api/portal/announcements')
  ok(!r.data.some((a) => a.id === outage.id), 'portail : panne terminée retirée', r.data)
  for (const a of [maint, futureInfo, draft, outage]) await admin('DELETE', `/api/announcements/${a.id}`)
}

console.log(fails ? `\n${fails} échec(s)` : '\nTout est vert')
process.exit(fails ? 1 : 0)
