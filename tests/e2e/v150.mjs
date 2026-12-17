// Recette 1.5 : base de connaissances, annonces, rapports, CVE Windows / tiers,
// séquestre des clés, sondes, API publique, assistant, alimentation…
// À lancer contre une instance de test VIDE (schéma isolé) :
//   REGIE_URL=http://localhost:8095 REGIE_ADMIN_PASSWORD=… node tests/e2e/v150.mjs [section…]
// Sections : kb, ann, reports, vuln, keys, sup, api, ai, power, diag (toutes par défaut).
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

// Faux serveur SMTP local (sans TLS ni authentification) : garde les messages reçus.
async function fakeSMTP() {
  const net = await import('node:net')
  const messages = []
  const server = net.createServer((sock) => {
    let data = false
    let buf = ''
    let msg = ''
    sock.write('220 faux-smtp\r\n')
    sock.on('data', (chunk) => {
      buf += chunk.toString('latin1')
      let i
      while ((i = buf.indexOf('\r\n')) >= 0) {
        const line = buf.slice(0, i)
        buf = buf.slice(i + 2)
        if (data) {
          if (line === '.') {
            data = false
            messages.push(msg)
            msg = ''
            sock.write('250 OK\r\n')
          } else msg += line + '\r\n'
          continue
        }
        const cmd = line.slice(0, 4).toUpperCase()
        if (cmd === 'EHLO' || cmd === 'HELO') sock.write('250-faux-smtp\r\n250 8BITMIME\r\n')
        else if (cmd === 'DATA') {
          data = true
          sock.write('354 go\r\n')
        } else if (cmd === 'QUIT') {
          sock.write('221 bye\r\n')
          sock.end()
        } else sock.write('250 OK\r\n')
      }
    })
    sock.on('error', () => {})
  })
  await new Promise((res) => server.listen(0, '127.0.0.1', res))
  return { port: server.address().port, messages, close: () => server.close() }
}

// ---------------------------------------------------------------- Rapports PDF
if (want('reports')) {
  const smtp = await fakeSMTP()
  r = await admin('PUT', '/api/settings/smtp', { host: '127.0.0.1', port: smtp.port, username: '', password: '', from: 'Régie <regie@test.local>', security: 'none' })
  ok(r.status === 200, 'SMTP de test configuré', r.data)
  r = await admin('GET', '/api/reports/kinds')
  ok(r.status === 200 && r.data.map((k) => k.id).join() === 'fleet,patches,cves,sla,licenses', 'cinq rapports proposés', r.data)
  for (const k of ['fleet', 'patches', 'cves', 'sla', 'licenses']) {
    r = await admin('POST', '/api/reports/generate', { kind: k })
    ok(r.status === 200 && r.data.size_bytes > 500, `rapport ${k} généré (${r.data?.size_bytes} octets)`, r.data)
    const id = r.data?.id
    r = await admin('GET', `/api/reports/runs/${id}/pdf`)
    ok(r.status === 200 && r.ct === 'application/pdf' && Buffer.isBuffer(r.data) && r.data.subarray(0, 8).toString() === '%PDF-1.4' && r.data.subarray(-6).toString() === '%%EOF\n', `PDF ${k} téléchargeable`, r.ct)
    ok(/attachment; filename="regie-[a-z]+-\d{4}-\d{2}-\d{2}\.pdf"/.test(r.headers.get('content-disposition') ?? ''), `nom de fichier ${k}`, r.headers.get('content-disposition'))
  }
  r = await admin('POST', '/api/reports/generate', { kind: 'secret' })
  ok(r.status === 400, 'type de rapport inconnu refusé', r.status)
  r = await admin('POST', '/api/reports/generate', { kind: 'fleet', email_to: ['moi@test.local'] })
  ok(r.status === 200 && r.data.emailed_to?.[0] === 'moi@test.local', 'rapport envoyé par e-mail', r.data)
  await sleep(300)
  const m = smtp.messages.at(-1) ?? ''
  ok(m.includes('Content-Type: application/pdf') && m.includes('filename="regie-fleet-') && m.includes('multipart/mixed'), 'e-mail avec le PDF en pièce jointe', m.slice(0, 600))
  r = await admin('POST', '/api/reports/schedules', { name: 'Patchs du lundi', kind: 'patches', frequency: 'weekly', weekday: 1, hour: 7, recipients: ['pas une adresse'], enabled: true })
  ok(r.status === 400, 'destinataire invalide refusé', r.data)
  r = await admin('POST', '/api/reports/schedules', { name: 'Patchs du lundi', kind: 'patches', frequency: 'weekly', weekday: 1, hour: 7, recipients: [], enabled: true })
  ok(r.status === 400, 'planification sans destinataire refusée', r.data)
  r = await admin('POST', '/api/reports/schedules', { name: 'Patchs du lundi', kind: 'patches', frequency: 'weekly', weekday: 1, hour: 7, recipients: ['Moi <moi@test.local>'], enabled: true })
  ok(r.status === 200 && new Date(r.data.next_run_at).getDay() === 1 && new Date(r.data.next_run_at).getHours() === 7 && r.data.recipients[0] === 'moi@test.local', 'planification hebdomadaire (lundi 7 h)', r.data)
  const sched = r.data
  const before = smtp.messages.length
  r = await admin('POST', `/api/reports/schedules/${sched.id}/run`, {})
  ok(r.status === 200 && r.data.emailed_to?.length === 1, 'envoi immédiat de la planification', r.data)
  await sleep(300)
  ok(smtp.messages.length === before + 1, 'e-mail planifié reçu', smtp.messages.length)
  r = await admin('GET', '/api/reports/runs')
  ok(r.data.some((x) => x.schedule_id === sched.id && x.emailed_to[0] === 'moi@test.local'), 'historique : rapport planifié', r.data.slice(0, 2))
  // SMTP injoignable : l'erreur est gardée sur la planification.
  smtp.close()
  await admin('PUT', '/api/settings/smtp', { host: '127.0.0.1', port: 1, username: '', password: '', from: 'regie@test.local', security: 'none' })
  r = await admin('POST', `/api/reports/schedules/${sched.id}/run`, {})
  ok(r.status === 200 && r.data.email_error, 'échec d’envoi signalé', r.data)
  r = await admin('GET', '/api/reports/schedules')
  ok(r.data.find((s) => s.id === sched.id)?.last_error.startsWith('Envoi impossible'), 'erreur gardée sur la planification', r.data)
  // Droits.
  r = await reader('POST', '/api/reports/generate', { kind: 'fleet' })
  ok(r.status === 200, 'lecture seule : rapport à la demande', r.status)
  r = await reader('POST', '/api/reports/generate', { kind: 'fleet', email_to: ['x@test.local'] })
  ok(r.status === 403, 'lecture seule : envoi par e-mail refusé', r.status)
  r = await reader('GET', '/api/reports/schedules')
  ok(r.status === 403, 'lecture seule : planifications refusées', r.status)
  r = await admin('DELETE', `/api/reports/schedules/${sched.id}`)
  ok(r.status === 200, 'planification supprimée', r.data)
}

// SQL direct dans le schéma de test (données de CVE impossibles à obtenir sans vrais postes).
// REGIE_PSQL (chemin de psql), REGIE_TEST_SCHEMA (regie15), PG* (connexion).
async function sql(script) {
  const { execFileSync } = await import('node:child_process')
  const schema = process.env.REGIE_TEST_SCHEMA ?? 'regie15'
  return execFileSync(process.env.REGIE_PSQL ?? 'psql', ['-X', '-q', '-t', '-A', '-v', 'ON_ERROR_STOP=1', '-h', process.env.PGHOST ?? 'localhost', '-U', process.env.PGUSER ?? 'regie', '-d', process.env.PGDATABASE ?? 'regie'], {
    input: `SET search_path=${schema};\n${script}`,
    encoding: 'utf8',
  }).trim()
}

// ---------------------------------------------------------------- CVE Windows / tiers, KEV / EPSS, correctifs, exceptions
if (want('vuln')) {
  const WIN = '22222222-2222-2222-2222-222222222222'
  const DEB = '11111111-1111-1111-1111-111111111111'
  // Sources externes coupées pendant le test (pas de téléchargement MSRC / KEV qui écraserait les données injectées).
  r = await admin('PUT', '/api/vulns/settings', { windows: false, priority: false, third_party: false })
  ok(r.status === 200 && r.data.windows === false && !('nvd_key_enc' in r.data), 'sources externes coupées', r.data)
  const eco = (await sql(`SELECT ecosystem FROM vuln_machine_pkgs WHERE machine_id='${DEB}' LIMIT 1;`)) || 'Debian:13'
  await sql(`
    INSERT INTO machines(id, hostname, os, os_name, os_version, arch, agent_version, ip, online) VALUES
      ('${DEB}','lxc-test-deb13','linux','Debian GNU/Linux 13 (trixie)','13','amd64','1.4.1','192.168.1.240',true),
      ('${WIN}','pc-test-win11','windows','Windows 11 Pro','10.0.26100','amd64','1.4.0','192.168.1.241',false) ON CONFLICT DO NOTHING;
    DELETE FROM patches_missing WHERE machine_id IN ('${WIN}','${DEB}');
    INSERT INTO patches_missing(machine_id, patch_id, title, kb, category) VALUES
      ('${WIN}','kb-test-1','2026-11 Mise à jour cumulative pour Windows 11 (KB5131085)','KB5131085','security'),
      ('${WIN}','winget:7zip.7zip','7-Zip 24.09 (24.08)','','thirdparty'),
      ('${DEB}','openssh-server','openssh-server 1:9.7p1-7','','security'),
      ('${DEB}','openssh-client','openssh-client 1:9.7p1-7','','security'),
      ('${DEB}','bash','bash 5.2.21-3','','other');
    INSERT INTO vuln_kb_cves(kb, cve, doc_id) VALUES ('5131085','CVE-2026-100223','test'), ('5131085','CVE-2026-102200','test') ON CONFLICT DO NOTHING;
    INSERT INTO vuln_cves(cve, summary, score, severity) VALUES
      ('CVE-2026-100223','Windows NTFS Elevation of Privilege Vulnerability',7.8,'high'),
      ('CVE-2026-102200','Windows NTFS Tampering Vulnerability',4.7,'medium'),
      ('CVE-2024-11477','7-Zip Zstandard integer underflow',7.8,'high'),
      ('CVE-2024-6387','regreSSHion',8.1,'high') ON CONFLICT (cve) DO NOTHING;
    DELETE FROM vuln_kev; DELETE FROM vuln_epss;
    INSERT INTO vuln_kev(cve, name) VALUES ('CVE-2026-102200','Test KEV');
    INSERT INTO vuln_epss(cve, epss, percentile) VALUES ('CVE-2024-11477',0.42,0.98);
    DELETE FROM inventory_software WHERE machine_id='${WIN}';
    INSERT INTO inventory_software(machine_id, name, version) VALUES ('${WIN}','7-Zip 24.08 (x64)','24.08'), ('${WIN}','GitHub Desktop','3.4.9');
    INSERT INTO vuln_nvd_products(cpe, synced_at, cves) VALUES ('7-zip:7-zip', now(), 1) ON CONFLICT (cpe) DO UPDATE SET synced_at=now();
    DELETE FROM vuln_nvd_matches WHERE cpe='7-zip:7-zip';
    INSERT INTO vuln_nvd_matches(cpe, cve, version, end_excl) VALUES ('7-zip:7-zip','CVE-2024-11477','*','24.09'), ('7-zip:7-zip','CVE-2018-10115','*','18.05');
    INSERT INTO vuln_machine_pkgs(machine_id, ecosystem, name, version) VALUES ('${DEB}','${eco}','openssh','1:9.7p1-6') ON CONFLICT DO NOTHING;
    INSERT INTO vuln_matches(ecosystem, name, version, cve, osv_id, fixed) VALUES ('${eco}','openssh','1:9.7p1-6','CVE-2024-6387','TEST-1','1:9.7p1-7') ON CONFLICT DO NOTHING;
    DELETE FROM vuln_exceptions;`)
  // Logiciels tiers : activation, puis calcul des CVE probables (passage des sources).
  r = await admin('PUT', '/api/vulns/settings', { third_party: true, nvd_key: 'cle-nvd-de-test' })
  ok(r.status === 200 && r.data.third_party && r.data.nvd_key_set, 'logiciels tiers activés, clé NVD enregistrée', r.data)
  ok(!(await sql(`SELECT value::text FROM settings WHERE key='vuln.settings';`)).includes('cle-nvd-de-test'), 'clé NVD chiffrée en base')
  let nvd = []
  for (let i = 0; i < 40 && !nvd.length; i++) {
    await sleep(1500)
    nvd = (await admin('GET', '/api/vulns?source=nvd')).data.items ?? []
  }
  ok(nvd.length === 1 && nvd[0].cve === 'CVE-2024-11477' && nvd[0].probable && nvd[0].fixes[0] === '7-Zip 24.09 (24.08)', '7-Zip 24.08 : CVE probable, corrigée par winget', nvd)
  r = await admin('GET', '/api/vulns')
  const items = r.data.items
  const win = items.find((x) => x.cve === 'CVE-2026-100223')
  ok(win && win.sources.join() === 'msrc' && win.fixes[0] === 'KB5131085' && !win.probable, 'KB manquant → CVE Windows', win)
  ok(items[0]?.cve === 'CVE-2026-102200' && items[0].kev, 'CVE exploitée (KEV) en tête malgré un score bas', items.slice(0, 3).map((x) => x.cve))
  ok(items[1]?.cve === 'CVE-2024-11477' && items[1].epss > 0.4, 'EPSS ≥ 10 % ensuite', items.slice(0, 3).map((x) => x.cve))
  ok(items.some((x) => x.cve === 'CVE-2024-6387' && x.sources.includes('osv')), 'CVE Linux (OSV) toujours listée', null)
  ok(!items.some((x) => x.cve === 'CVE-2018-10115'), 'version corrigée (7-Zip ≥ 18.05) non signalée', null)
  r = await admin('GET', '/api/vulns?kev=true')
  ok(r.data.items.length === 1, 'filtre « exploitées »', r.data.items.map((x) => x.cve))
  r = await admin('GET', `/api/machines/${WIN}/vulns`)
  ok(r.data.supported && r.data.items.length === 3 && r.data.items[0].kev, 'onglet machine Windows : 3 CVE, KEV d’abord', r.data)
  r = await admin('GET', '/api/vulns/fixes')
  const fx = Object.fromEntries((r.data ?? []).map((f) => [f.id, f]))
  ok(fx['kb:5131085']?.cves === 2 && fx['kb:5131085'].kev === 1 && fx['kb:5131085'].label === 'KB5131085', 'correctif KB5131085 : ferme 2 CVE dont 1 exploitée', fx['kb:5131085'])
  ok(fx['winget:7zip.7zip']?.cves === 1 && fx['winget:7zip.7zip'].probable, 'correctif winget 7-Zip (probable)', fx['winget:7zip.7zip'])
  ok(fx['pkg:openssh']?.label === 'Paquet openssh', 'correctif paquet openssh', fx['pkg:openssh'])
  ok(r.data[0]?.id === 'kb:5131085', 'correctif avec CVE exploitée en tête', r.data.map((f) => f.id))
  // Déploiement : un job par ensemble de mises à jour.
  r = await admin('POST', '/api/vulns/fixes/deploy', { fixes: ['kb:5131085', 'winget:7zip.7zip', 'pkg:openssh'], reboot: 'never' })
  ok(r.status === 200 && r.data.job_ids.length === 2 && r.data.machines === 2, 'déploiement : 2 jobs pour 2 machines', r.data)
  const payloads = (await sql(`SELECT string_agg(payload::text, ' | ' ORDER BY payload::text) FROM jobs WHERE id::text IN ('${r.data.job_ids.join("','")}');`))
  ok(payloads.includes('"kb-test-1"') && payloads.includes('"winget:7zip.7zip"') && payloads.includes('"openssh-client"') && payloads.includes('"openssh-server"') && !payloads.includes('"bash"'), 'paquets binaires issus d’openssh, KB et winget', payloads)
  r = await admin('POST', '/api/vulns/fixes/deploy', { fixes: ['kb:9999999'] })
  ok(r.status === 409, 'correctif proposé nulle part : refusé', r.data)
  r = await admin('POST', '/api/vulns/fixes/deploy', { fixes: ['rm -rf'] })
  ok(r.status === 400, 'identifiant de correctif invalide', r.data)
  // Exceptions.
  const in3m = new Date(Date.now() + 90 * 864e5).toISOString()
  r = await admin('POST', '/api/vulns/exceptions', { kind: 'cve', value: 'CVE-2026-100223', reason: '', expires_at: in3m })
  ok(r.status === 400, 'exception sans motif refusée', r.data)
  r = await admin('POST', '/api/vulns/exceptions', { kind: 'cve', value: 'CVE-2026-100223', reason: 'test', expires_at: new Date(Date.now() + 400 * 864e5).toISOString() })
  ok(r.status === 400, 'exception à plus d’un an refusée', r.data)
  r = await admin('POST', '/api/vulns/exceptions', { kind: 'cve', value: 'CVE-2026-100223', reason: 'test', expires_at: new Date(Date.now() - 864e5).toISOString() })
  ok(r.status === 400, 'exception déjà échue refusée', r.data)
  r = await admin('POST', '/api/vulns/exceptions', { kind: 'cve', value: 'cve-2026-100223', reason: 'Poste isolé', expires_at: in3m })
  ok(r.status === 200, 'exception sur une CVE', r.data)
  const exc1 = r.data.id
  r = await admin('GET', '/api/vulns')
  ok(!r.data.items.some((x) => x.cve === 'CVE-2026-100223'), 'CVE masquée par l’exception', null)
  r = await admin('GET', '/api/vulns/fixes')
  ok(r.data.find((f) => f.id === 'kb:5131085')?.cves === 1, 'le correctif ne compte plus la CVE acceptée', r.data[0])
  r = await admin('POST', '/api/vulns/exceptions', { kind: 'fix', value: 'winget:7zip.7zip', reason: 'Version imposée par le logiciel métier', expires_at: in3m })
  ok(r.status === 200, 'exception sur un correctif', r.data)
  r = await admin('GET', '/api/vulns/fixes')
  ok(!r.data.some((f) => f.id === 'winget:7zip.7zip'), 'correctif accepté masqué', r.data.map((f) => f.id))
  // Échéance passée : la CVE réapparaît.
  await sql(`UPDATE vuln_exceptions SET expires_at = now() - interval '1 minute' WHERE id='${exc1}';`)
  r = await admin('GET', '/api/vulns')
  ok(r.data.items.some((x) => x.cve === 'CVE-2026-100223'), 'exception échue : la CVE réapparaît', null)
  r = await admin('GET', '/api/vulns/exceptions')
  ok(r.data.length === 2 && r.data.some((x) => !x.active), 'liste des exceptions (une échue)', r.data)
  // Droits.
  r = await reader('GET', '/api/vulns/fixes')
  ok(r.status === 200, 'lecture seule : correctifs visibles', r.status)
  r = await reader('POST', '/api/vulns/fixes/deploy', { fixes: ['kb:5131085'] })
  ok(r.status === 403, 'lecture seule : déploiement refusé', r.status)
  r = await reader('POST', '/api/vulns/exceptions', { kind: 'cve', value: 'CVE-2026-100223', reason: 'x', expires_at: in3m })
  ok(r.status === 403, 'lecture seule : exception refusée', r.status)
  r = await reader('GET', '/api/vulns/cpe-rules')
  ok(r.status === 403, 'lecture seule : règles CPE refusées', r.status)
  // Règles CPE.
  r = await admin('GET', '/api/vulns/cpe-rules')
  ok(r.status === 200 && r.data.rules.length >= 40 && !r.data.custom, 'règles CPE par défaut', r.data.rules?.length)
  r = await admin('PUT', '/api/vulns/cpe-rules', { rules: [{ pattern: 'X', cpe: 'pas un cpe', winget_id: '' }] })
  ok(r.status === 400, 'règle CPE invalide refusée', r.data)
  r = await admin('PUT', '/api/vulns/cpe-rules', { rules: [...(await admin('GET', '/api/vulns/cpe-rules')).data.rules, { pattern: 'GitHub Desktop', cpe: 'github:desktop', winget_id: 'GitHub.GitHubDesktop' }] })
  ok(r.status === 200 && r.data.rules.at(-1).cpe === 'github:desktop', 'règle CPE ajoutée', r.data.rules?.at(-1))
  await sleep(1500)
  ok((await sql(`SELECT count(*) FROM vuln_nvd_products WHERE cpe='github:desktop';`)) === '1', 'nouveau produit suivi sur NVD', null)
  r = await admin('PUT', '/api/vulns/cpe-rules', { reset: true })
  ok(r.status === 200 && r.data.rules.length === (await admin('GET', '/api/vulns/cpe-rules')).data.rules.length, 'règles par défaut rétablies', null)
  // Rapport PDF des CVE.
  r = await admin('POST', '/api/reports/generate', { kind: 'cves' })
  ok(r.status === 200 && r.data.size_bytes > 1200, 'rapport PDF des CVE', r.data)
  // Nettoyage : sources rétablies (MSRC, KEV et EPSS se synchronisent ensuite pour de vrai).
  await sql(`DELETE FROM vuln_exceptions; DELETE FROM vuln_nvd_products WHERE cpe='github:desktop';`)
  r = await admin('PUT', '/api/vulns/settings', { windows: true, priority: true, third_party: false, nvd_key: '' })
  ok(r.status === 200 && r.data.windows && !r.data.nvd_key_set, 'sources rétablies, clé NVD effacée', r.data)
}

// ---------------------------------------------------------------- Séquestre BitLocker / FileVault
// (l'enregistrement et le chiffrement des clés : test Go TestReportEscrowAndRetire, base réelle)
if (want('keys')) {
  const WIN = '22222222-2222-2222-2222-222222222222'
  const DEB = '11111111-1111-1111-1111-111111111111'
  r = await admin('GET', `/api/machines/${WIN}/diskkeys`)
  ok(r.status === 200 && Array.isArray(r.data.keys) && Array.isArray(r.data.volumes), 'état du chiffrement (sans clé)', r.data)
  ok(!JSON.stringify(r.data).includes('password'), 'aucune valeur de clé dans l’état', r.data)
  r = await admin('POST', `/api/machines/${WIN}/diskkeys/00000000-0000-0000-0000-000000000000/reveal`, {})
  ok(r.status === 404, 'clé inconnue : 404', r.status)
  r = await admin('POST', `/api/machines/${DEB}/diskkeys/enable`, {})
  ok(r.status === 400, 'activation refusée sous Linux', r.data)
  r = await admin('POST', `/api/machines/${WIN}/diskkeys/enable`, {})
  ok(r.status === 200 && r.data.job_id, 'activation BitLocker : job créé', r.data)
  const job = r.data.job_id
  ok((await sql(`SELECT module || '/' || action FROM jobs WHERE id='${job}';`)) === 'diskkeys/enable', 'job diskkeys/enable', null)
  r = await admin('GET', `/api/audit?action=diskkeys.enable`)
  ok(r.status === 200 && JSON.stringify(r.data).includes('diskkeys.enable'), 'activation tracée dans l’audit', r.status)
  r = await reader('GET', `/api/machines/${WIN}/diskkeys`)
  ok(r.status === 200, 'lecture seule : état visible', r.status)
  r = await reader('POST', `/api/machines/${WIN}/diskkeys/00000000-0000-0000-0000-000000000000/reveal`, {})
  ok(r.status === 403, 'lecture seule : consultation des clés refusée', r.status)
  r = await reader('POST', `/api/machines/${WIN}/diskkeys/collect`, {})
  ok(r.status === 403, 'lecture seule : relevé refusé', r.status)
}

// ---------------------------------------------------------------- Supervision : sondes, dépendances, maintenance, remédiation
async function until(fn, ms = 90000, step = 2000) {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v || Date.now() > end) return v
    await sleep(step)
  }
}
if (want('sup')) {
  const net = await import('node:net')
  const http = await import('node:http')
  const tcp = net.createServer((c) => c.end()).listen(0, '127.0.0.1')
  const web = http.createServer((q, s) => s.end('<h1>Intranet Régie OK</h1>')).listen(0, '127.0.0.1')
  await sleep(200)
  const openPort = tcp.address().port
  const webURL = `http://127.0.0.1:${web.address().port}/`
  const closed = await new Promise((res) => { const x = net.createServer().listen(0, '127.0.0.1', () => { const p = x.address().port; x.close(() => res(p)) }) })
  await sql(`DELETE FROM probes WHERE name LIKE 'e2e-%'; DELETE FROM alert_rules WHERE name LIKE 'e2e-%'; DELETE FROM maintenances;`)
  const mk = async (p) => (await admin('POST', '/api/probes', { interval_seconds: 3600, failures_to_alert: 1, ...p })).data.id
  // Validation.
  r = await admin('POST', '/api/probes', { name: 'e2e-x', kind: 'http', target: 'intranet.local' })
  ok(r.status === 400, 'sonde HTTP sans schéma refusée', r.data)
  r = await admin('POST', '/api/probes', { name: 'e2e-x', kind: 'tcp', target: '127.0.0.1', port: 0 })
  ok(r.status === 400, 'sonde TCP sans port refusée', r.data)
  r = await reader('POST', '/api/probes', { name: 'e2e-x', kind: 'ping', target: '127.0.0.1' })
  ok(r.status === 403, 'lecture seule : création de sonde refusée', r.status)
  // Sondes saines.
  const tcpOK = await mk({ name: 'e2e-tcp', kind: 'tcp', target: '127.0.0.1', port: openPort })
  const webOK = await mk({ name: 'e2e-web', kind: 'http', target: webURL, params: { keyword: 'Régie OK' } })
  const ping = await mk({ name: 'e2e-ping', kind: 'ping', target: '127.0.0.1' })
  for (const [id, label] of [[tcpOK, 'TCP'], [webOK, 'HTTP + mot-clé'], [ping, 'ping']]) {
    r = await admin('POST', `/api/probes/${id}/check`)
    ok(r.status === 200 && r.data.ok, `sonde ${label} OK`, r.data)
  }
  r = await admin('GET', `/api/probes/${webOK}/results?hours=1`)
  ok(r.status === 200 && r.data.points.length >= 1 && r.data.availability === 100, 'historique et disponibilité', r.data)
  // Panne : alerte de sonde + incident.
  const down = await mk({ name: 'e2e-down', kind: 'tcp', target: '127.0.0.1', port: closed, create_incident: true, severity: 'critical' })
  r = await admin('POST', `/api/probes/${down}/check`)
  ok(r.status === 200 && !r.data.ok, 'port fermé : échec', r.data)
  r = await admin('GET', '/api/alerts?state=open')
  const al = r.data.find((a) => a.probe_id === down)
  ok(al && !al.masked && al.probe_name === 'e2e-down', 'alerte de sonde ouverte', al)
  ok(await until(async () => (await sql(`SELECT count(*) FROM tickets WHERE alert_rule_id='${down}' AND status NOT IN ('resolved','closed');`)) === '1', 10000, 500), 'incident ouvert pour la sonde', null)
  // Retour : alerte résolue, incident résolu.
  r = await admin('PUT', `/api/probes/${down}`, { name: 'e2e-down', kind: 'tcp', target: '127.0.0.1', port: openPort, interval_seconds: 3600, failures_to_alert: 1, create_incident: true, severity: 'critical' })
  r = await admin('POST', `/api/probes/${down}/check`)
  ok(r.data.ok && !(await admin('GET', '/api/alerts?state=open')).data.some((a) => a.probe_id === down), 'retour à la normale : alerte résolue', r.data)
  ok(await until(async () => (await sql(`SELECT status FROM tickets WHERE alert_rule_id='${down}' ORDER BY created_at DESC LIMIT 1;`)) === 'resolved', 10000, 500), 'incident résolu automatiquement', null)
  // Dépendance : enfant masqué tant que le parent est en panne.
  const parent = await mk({ name: 'e2e-parent', kind: 'tcp', target: '127.0.0.1', port: closed })
  const child = await mk({ name: 'e2e-child', kind: 'tcp', target: '127.0.0.1', port: closed, create_incident: true })
  r = await admin('POST', '/api/monitoring/dependencies', { child_kind: 'probe', child_id: child, parent_kind: 'probe', parent_id: parent })
  ok(r.status === 200, 'dépendance ajoutée', r.data)
  r = await admin('POST', '/api/monitoring/dependencies', { child_kind: 'probe', child_id: parent, parent_kind: 'probe', parent_id: child })
  ok(r.status === 400, 'dépendance circulaire refusée', r.data)
  await admin('POST', `/api/probes/${parent}/check`)
  await admin('POST', `/api/probes/${child}/check`)
  let ca = (await admin('GET', '/api/alerts?state=open')).data.find((a) => a.probe_id === child)
  ok(ca && ca.masked && ca.masked_reason.includes('e2e-parent'), 'alerte de l’enfant masquée', ca)
  await sleep(1500)
  ok((await sql(`SELECT count(*) FROM tickets WHERE alert_rule_id='${child}';`)) === '0', 'pas d’incident pour une alerte masquée', null)
  r = await admin('PUT', `/api/probes/${parent}`, { name: 'e2e-parent', kind: 'tcp', target: '127.0.0.1', port: openPort, interval_seconds: 3600, failures_to_alert: 1 })
  await admin('POST', `/api/probes/${parent}/check`)
  await admin('POST', `/api/probes/${child}/check`)
  ca = (await admin('GET', '/api/alerts?state=open')).data.find((a) => a.probe_id === child)
  ok(ca && !ca.masked, 'parent revenu, enfant toujours en panne : alerte démasquée', ca)
  ok(await until(async () => (await sql(`SELECT count(*) FROM tickets WHERE alert_rule_id='${child}';`)) === '1', 10000, 500), 'incident ouvert après démasquage', null)
  // Maintenance.
  const maintP = await mk({ name: 'e2e-maint', kind: 'tcp', target: '127.0.0.1', port: closed })
  r = await admin('POST', '/api/monitoring/maintenances', { scope_kind: 'probe', scope_id: maintP, reason: '', ends_at: new Date(Date.now() + 3600e3).toISOString() })
  ok(r.status === 400, 'maintenance sans motif refusée', r.data)
  r = await admin('POST', '/api/monitoring/maintenances', { scope_kind: 'probe', scope_id: maintP, reason: 'test', ends_at: new Date(Date.now() - 60e3).toISOString() })
  ok(r.status === 400, 'maintenance terminée dans le passé refusée', r.data)
  r = await admin('POST', '/api/monitoring/maintenances', { scope_kind: 'probe', scope_id: maintP, reason: 'Remplacement du commutateur', ends_at: new Date(Date.now() + 3600e3).toISOString() })
  ok(r.status === 200, 'maintenance planifiée', r.data)
  const mid = r.data.id
  await admin('POST', `/api/probes/${maintP}/check`)
  ok(!(await admin('GET', '/api/alerts?state=open')).data.some((a) => a.probe_id === maintP), 'en maintenance : aucune alerte', null)
  r = await admin('GET', '/api/probes')
  ok(r.data.find((p) => p.id === maintP)?.maintenance === true, 'sonde marquée en maintenance', null)
  r = await reader('POST', `/api/monitoring/maintenances/${mid}/end`)
  ok(r.status === 403, 'lecture seule : fin de maintenance refusée', r.status)
  r = await admin('POST', `/api/monitoring/maintenances/${mid}/end`)
  ok(r.status === 200, 'maintenance terminée', r.data)
  await admin('POST', `/api/probes/${maintP}/check`)
  ok((await admin('GET', '/api/alerts?state=open')).data.some((a) => a.probe_id === maintP), 'après la maintenance : alerte levée', null)
  r = await admin('GET', '/api/audit?action=monitoring.maintenance_add')
  ok(r.status === 200 && JSON.stringify(r.data).includes('Remplacement du commutateur'), 'maintenance tracée dans l’audit', r.status)

  // Remédiation automatique sur une règle (machine Windows de test, hors ligne : le job attend).
  const WIN = '22222222-2222-2222-2222-222222222222'
  await sql(`UPDATE machines SET online=false, last_seen=now()-interval '2 hours' WHERE id='${WIN}'; DELETE FROM remediation_runs;`)
  r = await admin('POST', '/api/scripts', { name: 'e2e-redemarrer-service', language: 'powershell', content: 'Restart-Service Spooler', context: 'system', timeout_seconds: 60, params: [], os_filter: [] })
  ok(r.status === 200, 'script de remédiation créé', r.data)
  const scriptID = r.data.id
  r = await admin('POST', '/api/alerts/rules', { name: 'e2e-hors-ligne', kind: 'offline', duration_minutes: 1, severity: 'warning', targets: { machine_ids: [WIN] }, channel_ids: [], enabled: true,
    create_incident: true, incident_priority: 3, remediation_script_id: scriptID, remediation_max_runs: 1, remediation_delay_seconds: 0 })
  ok(r.status === 200, 'règle avec remédiation', r.data)
  const ruleID = r.data.id
  r = await reader('POST', '/api/alerts/rules', { name: 'e2e-x', kind: 'offline', remediation_script_id: scriptID })
  ok(r.status === 403, 'lecture seule : règle refusée', r.status)
  r = await admin('GET', '/api/alerts/rules')
  ok(r.data.find((x) => x.id === ruleID)?.remediation_script_id === scriptID, 'remédiation enregistrée sur la règle', null)
  ok(await until(async () => (await sql(`SELECT count(*) FROM remediation_runs WHERE rule_id='${ruleID}' AND job_id IS NOT NULL;`)) === '1', 100000), 'remédiation lancée à l’ouverture de l’alerte', null)
  ok((await sql(`SELECT created_by_name FROM jobs WHERE id=(SELECT job_id FROM remediation_runs WHERE rule_id='${ruleID}');`)).includes('remédiation'), 'job lancé sous l’acteur « Régie (remédiation) »', null)
  ok(await until(async () => (await sql(`SELECT count(*) FROM ticket_comments c JOIN tickets t ON t.id=c.ticket_id WHERE t.alert_rule_id='${ruleID}' AND c.body LIKE 'Remédiation automatique lancée%';`)) === '1', 15000, 1000), 'note de remédiation dans l’incident', null)
  // Nouvelle ouverture dans les 24 h : plafond atteint.
  await sql(`UPDATE alerts SET state='resolved', resolved_at=now() WHERE rule_id='${ruleID}' AND state='open';`)
  ok(await until(async () => (await sql(`SELECT count(*) FROM remediation_runs WHERE rule_id='${ruleID}' AND skipped;`)) === '1', 100000), 'plafond sur 24 h : pas de nouvelle exécution', null)
  ok(await until(async () => (await sql(`SELECT count(*) FROM ticket_comments c JOIN tickets t ON t.id=c.ticket_id WHERE t.alert_rule_id='${ruleID}' AND c.body LIKE '%plafond%';`)) === '1', 15000, 1000), 'note « plafond atteint » dans l’incident', null)
  // Machine en maintenance : alerte non relevée.
  r = await admin('POST', '/api/monitoring/maintenances', { scope_kind: 'machine', scope_id: WIN, reason: 'Réinstallation', ends_at: new Date(Date.now() + 3600e3).toISOString() })
  ok(r.status === 200, 'maintenance de machine', r.data)
  r = await admin('GET', `/api/machines/${WIN}/supervision`)
  ok(r.status === 200 && r.data.maintenances[0]?.active, 'maintenance visible sur la fiche', r.data)
  await sql(`UPDATE alerts SET state='resolved', resolved_at=now() WHERE rule_id='${ruleID}' AND state='open';`)
  await sleep(65000)
  ok((await sql(`SELECT count(*) FROM alerts WHERE rule_id='${ruleID}' AND state='open';`)) === '0', 'machine en maintenance : alerte non relevée', null)
  // Nettoyage.
  await admin('DELETE', `/api/alerts/rules/${ruleID}`)
  await admin('DELETE', `/api/scripts/${scriptID}`)
  await sql(`DELETE FROM maintenances; DELETE FROM probes WHERE name LIKE 'e2e-%'; DELETE FROM jobs WHERE source LIKE 'remediation:%';`)
  tcp.close()
  web.close()
}

// ---------------------------------------------------------------- API publique : jetons, OpenAPI, webhooks
if (want('api')) {
  const http = await import('node:http')
  const crypto = await import('node:crypto')
  // Jeton en lecture seule.
  r = await admin('POST', '/api/tokens', { name: 'e2e-lecture', scopes: ['machines.read', 'tickets.read'], expires_days: 30 })
  ok(r.status === 200 && /^rg_[A-Za-z0-9_-]{40}$/.test(r.data.token), 'jeton créé (affiché une fois)', r.data)
  const roToken = r.data.token
  const ro = client(roToken)
  const roID = r.data.id
  r = await admin('GET', '/api/tokens')
  const listed = r.data.find((t) => t.id === roID)
  ok(listed && !JSON.stringify(r.data).includes(roToken) && listed.hint.startsWith('rg_'), 'jeton listé sans sa valeur', listed)
  ok(!(await sql(`SELECT count(*) FROM api_tokens WHERE hash LIKE 'rg_%';`)).startsWith('1'), 'seul le hachage est stocké', null)
  r = await ro('GET', '/api/machines?per_page=5')
  ok(r.status === 200 && Array.isArray(r.data.items), 'jeton : lecture des machines', r.status)
  r = await ro('POST', '/api/tickets', { type: 'incident', title: 'e2e via jeton' })
  ok(r.status === 403, 'jeton lecture seule : création de ticket refusée', r.status)
  r = await ro('POST', '/api/auth/totp/setup', {})
  ok(r.status === 403, 'jeton : routes de compte refusées', r.status)
  r = await ro('POST', '/api/tokens', { name: 'x', scopes: ['machines.read'] })
  ok(r.status === 403, 'jeton : création de jeton refusée', r.status)
  r = await client('rg_' + 'A'.repeat(40))('GET', '/api/machines')
  ok(r.status === 401, 'jeton inconnu : 401', r.status)
  r = await client('pas-un-jeton')('GET', '/api/machines')
  ok(r.status === 401, 'jeton mal formé : 401', r.status)
  r = await admin('POST', '/api/tokens', { name: 'x', scopes: ['machines.read'], expires_days: 400 })
  ok(r.status === 400, 'validité de plus d’un an refusée', r.data)
  r = await reader('POST', '/api/tokens', { name: 'x', scopes: ['settings.admin'] })
  ok(r.status === 403, 'portée au-delà de ses droits refusée', r.data)
  r = await reader('GET', '/api/tokens/scopes')
  ok(r.status === 200 && !r.data.includes('settings.admin') && r.data.includes('machines.read'), 'portées proposées = droits de l’utilisateur', r.data)
  // OpenAPI.
  r = await ro('GET', '/api/openapi.json')
  ok(r.status === 200 && r.data.openapi === '3.1.0' && Object.keys(r.data.paths).length > 150, 'OpenAPI 3.1 servie', Object.keys(r.data.paths ?? {}).length)
  ok(r.data.paths['/api/tickets']?.post?.['x-regie-permission'] === 'tickets.write' && !r.data.paths['/api/tokens'] && !r.data.paths['/api/auth/login'], 'routes principales décrites, routes de compte exclues', null)

  // Webhooks : récepteur local qui vérifie la signature.
  const got = []
  let fail = false
  const recv = http.createServer((q, res) => {
    let b = ''
    q.on('data', (c) => (b += c))
    q.on('end', () => {
      got.push({ headers: q.headers, body: b })
      res.statusCode = fail ? 500 : 200
      res.end('ok')
    })
  }).listen(0, '127.0.0.1')
  await sleep(200)
  const url = `http://127.0.0.1:${recv.address().port}/hook`
  r = await reader('POST', '/api/webhooks', { name: 'x', url, events: ['ticket.created'] })
  ok(r.status === 403, 'lecture seule : webhooks refusés', r.status)
  r = await admin('POST', '/api/webhooks', { name: 'e2e-hook', url: 'ftp://x', events: ['ticket.created'] })
  ok(r.status === 400, 'adresse de webhook invalide refusée', r.data)
  r = await admin('POST', '/api/webhooks', { name: 'e2e-hook', url, events: ['ticket.created', 'ticket.commented', 'ticket.status_changed'] })
  ok(r.status === 200 && r.data.secret?.startsWith('whsec_'), 'webhook créé, secret affiché une fois', r.data)
  const hookID = r.data.id
  const secret = r.data.secret
  r = await admin('GET', '/api/webhooks')
  ok(!JSON.stringify(r.data).includes(secret), 'secret jamais renvoyé ensuite', null)
  r = await admin('POST', `/api/webhooks/${hookID}/test`)
  ok(r.status === 200 && r.data.ok && r.data.status === 200, 'bouton Tester', r.data)
  // Jeton en écriture : ticket créé → webhook signé, action auditée « via le jeton ».
  r = await admin('POST', '/api/tokens', { name: 'e2e-ecriture', scopes: ['tickets.read', 'tickets.write'] })
  const rw = client(r.data.token)
  const rwID = r.data.id
  got.length = 0
  r = await rw('POST', '/api/tickets', { type: 'incident', title: 'e2e créé via l’API', description: 'test' })
  ok(r.status === 200 && r.data.ref, 'jeton : ticket créé sans CSRF', r.data)
  const tid = r.data.id
  const ev = await until(async () => got.find((g) => g.headers['x-regie-event'] === 'ticket.created'), 10000, 300)
  ok(ev, 'webhook ticket.created reçu', got.map((g) => g.headers['x-regie-event']))
  if (ev) {
    const sig = 'sha256=' + crypto.createHmac('sha256', secret).update(ev.body).digest('hex')
    ok(ev.headers['x-regie-signature'] === sig, 'signature HMAC valide', ev.headers['x-regie-signature'])
    const body = JSON.parse(ev.body)
    ok(body.event === 'ticket.created' && body.data.ticket.id === tid && body.delivery_id === ev.headers['x-regie-delivery'], 'contenu de l’événement', body)
  }
  r = await rw('POST', `/api/tickets/${tid}/comments`, { body: 'Message via l’API', internal: false })
  ok(r.status === 200, 'jeton : message ajouté', r.data)
  ok(await until(async () => got.some((g) => g.headers['x-regie-event'] === 'ticket.commented'), 10000, 300), 'webhook ticket.commented reçu', null)
  r = await admin('GET', '/api/audit?action=ticket.create')
  ok(JSON.stringify(r.data).includes('jeton e2e-ecriture'), 'audit : action « via le jeton »', null)
  // Échec du destinataire : livraison en échec notée, nouvelle tentative prévue.
  fail = true
  await rw('POST', '/api/tickets', { type: 'incident', title: 'e2e webhook en échec' })
  const failed = await until(async () => {
    const d = (await admin('GET', `/api/webhooks/${hookID}/deliveries`)).data
    return d.find((x) => x.event === 'ticket.created' && !x.ok && x.status === 500)
  }, 10000, 500)
  ok(failed && failed.attempts === 1 && !failed.finished_at, 'livraison en échec, nouvel essai prévu', failed)
  fail = false
  // Révocation.
  r = await admin('DELETE', `/api/tokens/${roID}`)
  ok(r.status === 200, 'jeton révoqué', r.data)
  r = await ro('GET', '/api/machines')
  ok(r.status === 401, 'jeton révoqué : 401', r.status)
  r = await reader('DELETE', `/api/tokens/${rwID}`)
  ok(r.status === 404, 'révocation du jeton d’un autre refusée', r.status)
  // Nettoyage.
  await admin('DELETE', `/api/tokens/${rwID}`)
  await admin('DELETE', `/api/webhooks/${hookID}`)
  await sql(`DELETE FROM tickets WHERE title LIKE 'e2e%';`)
  recv.close()
}

if (want('ai')) {
  const http = await import('node:http')
  // Faux serveur compatible OpenAI : la réponse dépend de la consigne système.
  const calls = []
  const srv = http.createServer((q, res) => {
    let b = ''
    q.on('data', (c) => (b += c))
    q.on('end', () => {
      const body = JSON.parse(b || '{}')
      calls.push({ path: q.url, auth: q.headers.authorization, body })
      const sys = body.messages?.[0]?.content ?? ''
      let text = 'OK'
      if (sys.includes('catégorie la plus adaptée')) text = 'Catégorie : Réseau.'
      else if (sys.includes('scripts d')) text = "Voici :\n```powershell\nWrite-Output 'ok'\nexit 0\n```"
      else if (sys.includes('brouillon de réponse')) text = 'Bonjour, pouvez-vous redémarrer le client VPN ?'
      else if (sys.includes('Résume')) text = 'Résumé : VPN instable depuis ce matin.'
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify({ choices: [{ message: { role: 'assistant', content: text }, finish_reason: 'stop' }] }))
    })
  })
  await new Promise((ok) => srv.listen(0, '127.0.0.1', ok))
  const url = `http://127.0.0.1:${srv.address().port}/v1`

  r = await admin('PUT', '/api/assistant/settings', { enabled: false, provider: 'ollama', url: '', model: '' })
  r = await admin('GET', '/api/assistant')
  ok(r.status === 200 && r.data.enabled === false, 'assistant désactivé : aucun panneau', r.data)
  r = await admin('POST', '/api/assistant/script', { language: 'powershell', description: 'x' })
  ok(r.status === 409, 'désactivé : appel refusé', r.status)
  r = await admin('PUT', '/api/assistant/settings', { enabled: true, provider: 'anthropic', url: '', model: '' })
  ok(r.status === 400, 'Anthropic sans clé refusé', r.data)
  r = await admin('PUT', '/api/assistant/settings', { enabled: true, provider: 'openai', url: 'https://user:pw@api.example/v1', model: 'x', key: 'sk-e2e-secret' })
  ok(r.status === 400, 'adresse avec identifiant refusée', r.data)
  r = await admin('PUT', '/api/assistant/settings', { enabled: true, provider: 'openai_compat', url, model: 'local-model', key: 'sk-e2e-secret' })
  ok(r.status === 200 && r.data.has_key === true && !JSON.stringify(r.data).includes('sk-e2e-secret'), 'réglage enregistré, clé jamais renvoyée', r.data)
  ok(!(await sql(`SELECT value::text FROM settings WHERE key='assistant';`)).includes('sk-e2e-secret'), 'clé chiffrée en base', null)
  r = await reader('GET', '/api/assistant/settings')
  ok(r.status === 403, 'réglage réservé aux administrateurs', r.status)
  r = await admin('POST', '/api/assistant/test', {})
  ok(r.status === 200 && r.data.ok && r.data.reply === 'OK' && calls.at(-1).auth === 'Bearer sk-e2e-secret', 'bouton Tester', r.data)
  r = await admin('GET', '/api/assistant')
  ok(r.data.enabled && r.data.destination === `envoyé à 127.0.0.1:${srv.address().port}`, 'destination des données affichée', r.data)

  // Ticket : résumé, catégorie, brouillon.
  r = await admin('POST', '/api/tickets', { type: 'incident', title: 'e2e IA VPN', description: 'Le VPN coupe toutes les dix minutes', impact: 2, urgency: 2 })
  const tk = r.data
  await admin('POST', `/api/tickets/${tk.id}/comments`, { body: 'Note : pilote réseau en cause probable', internal: true })
  r = await admin('POST', `/api/assistant/tickets/${tk.id}/summary`, {})
  const sent = calls.at(-1).body.messages[1].content
  ok(r.status === 200 && r.data.text.startsWith('Résumé'), 'résumé du ticket', r.data)
  ok(sent.includes('<ticket') && sent.includes('dix minutes') && sent.includes('pilote réseau') && sent.includes('note interne'), 'description et fil (notes internes comprises) transmis', sent.slice(0, 300))
  r = await admin('POST', `/api/assistant/tickets/${tk.id}/category`, {})
  ok(r.status === 200 && r.data.category === 'Réseau', 'catégorie proposée parmi la liste', r.data)
  ok(calls.at(-1).body.messages[1].content.includes('- Matériel'), 'liste des catégories fournie au modèle', null)
  r = await reader('POST', `/api/assistant/tickets/${tk.id}/category`, {})
  ok(r.status === 403, 'lecteur : catégorie refusée', r.status)
  r = await admin('POST', `/api/assistant/tickets/${tk.id}/reply`, { hint: 'demander de redémarrer' })
  ok(r.status === 200 && r.data.text.startsWith('Bonjour') && calls.at(-1).body.messages[1].content.includes('demander de redémarrer'), 'brouillon de réponse (avec consigne)', r.data)
  r = await admin('GET', `/api/tickets/${tk.id}`)
  ok(r.data.comments.length === 1, 'rien n’est envoyé au demandeur sans le technicien', r.data.comments.length)
  r = await admin('POST', `/api/assistant/tickets/00000000-0000-0000-0000-000000000000/summary`, {})
  ok(r.status === 404, 'ticket inconnu : 404', r.status)

  // Script.
  r = await admin('POST', '/api/assistant/script', { language: 'powershell', description: 'Afficher ok' })
  ok(r.status === 200 && r.data.script === "Write-Output 'ok'\nexit 0", 'script généré, balises retirées', r.data)
  r = await admin('POST', '/api/assistant/script', { language: 'cobol', description: 'x' })
  ok(r.status === 400, 'langage inconnu refusé', r.status)

  // Audit : référence et fonction, jamais le contenu.
  r = await admin('GET', '/api/audit?action=assistant.summary')
  const a = JSON.stringify(r.data)
  ok(r.status === 200 && a.includes(tk.ref) && a.includes('openai_compat') && !a.includes('dix minutes') && !a.includes('Résumé'), 'appel audité sans son contenu', a.slice(0, 300))
  r = await admin('GET', '/api/audit?action=assistant.settings')
  ok(!JSON.stringify(r.data).includes('sk-e2e-secret'), 'clé absente du journal', null)

  // Fournisseur en panne : message clair.
  srv.close()
  r = await admin('POST', `/api/assistant/tickets/${tk.id}/summary`, {})
  ok(r.status === 503 && JSON.stringify(r.data).includes('injoignable : connexion refusée'), 'fournisseur injoignable : erreur lisible', r.data)

  await admin('PUT', '/api/assistant/settings', { enabled: false, provider: 'ollama', url: '', model: '', clear_key: true })
  await sql(`DELETE FROM tickets WHERE title LIKE 'e2e%';`)
}

// ---------------------------------------------------------------- Alimentation et pilotes / BIOS
if (want('power')) {
  const LX = '11111111-1111-1111-1111-111111111111'
  const WIN = '22222222-2222-2222-2222-222222222222'
  r = await reader('POST', '/api/power', { action: 'reboot', targets: { machine_ids: [WIN] } })
  ok(r.status === 403, 'alimentation : lecteur refusé', r.status)
  r = await admin('POST', '/api/power', { action: 'format', targets: { machine_ids: [WIN] } })
  ok(r.status === 400, 'action inconnue refusée', r.data)
  r = await admin('POST', '/api/power', { action: 'reboot', delay_seconds: 5000, targets: { machine_ids: [WIN] } })
  ok(r.status === 400, 'délai hors limites refusé', r.data)
  r = await admin('POST', '/api/power', { action: 'shutdown', targets: { all: true } })
  ok(r.status === 400, 'cible « tout le parc » refusée', r.data)

  // Réveil : relais = machine en ligne du même sous-réseau.
  await sql(`UPDATE machines SET online = true WHERE id = '${LX}';
    UPDATE inventory SET data = jsonb_set(data, '{network}', '[{"name":"eth0","mac":"bc:24:11:aa:bb:cc","ips":["192.168.1.240"],"prefixes":[24]}]') WHERE machine_id = '${LX}';
    INSERT INTO inventory(machine_id, data) VALUES ('${WIN}', '{"network":[{"name":"Ethernet","mac":"00-15-5D-01-02-03","ips":["192.168.1.241"],"prefixes":[24]}]}')
    ON CONFLICT (machine_id) DO UPDATE SET data = jsonb_set(inventory.data, '{network}', '[{"name":"Ethernet","mac":"00-15-5D-01-02-03","ips":["192.168.1.241"],"prefixes":[24]}]');`)
  r = await admin('POST', '/api/power', { action: 'wake', targets: { machine_ids: [WIN, LX] } })
  ok(r.status === 200 && r.data.sent >= 1, 'réveil : paquet diffusé par le serveur', r.data)
  ok(r.data.relays?.[0] === 'lxc-test-deb13' && r.data.already_online?.[0] === 'lxc-test-deb13', 'relais du même sous-réseau, machine en ligne ignorée', r.data)
  r = await admin('GET', '/api/jobs?limit=5')
  const relay = (r.data.items ?? r.data).find((j) => j.module === 'power' && j.action === 'wake')
  ok(relay && JSON.stringify(relay).includes('Relais Wake-on-LAN'), 'job relais créé', (r.data.items ?? r.data).slice?.(0, 2))
  if (relay) await admin('POST', `/api/jobs/${relay.id}/cancel`)
  await sql(`UPDATE machines SET online = false WHERE id = '${LX}';
    UPDATE inventory SET data = jsonb_set(data, '{network}', '[{"name":"eth0","mac":"bc:24:11:aa:bb:cc","ips":["192.168.1.240"]}]') WHERE machine_id = '${LX}';
    UPDATE inventory SET data = jsonb_set(data, '{network}', '[]') WHERE machine_id = '${WIN}';`)
  r = await admin('POST', '/api/power', { action: 'wake', targets: { machine_ids: [WIN] } })
  ok(r.status === 200 && r.data.without_mac?.[0] === 'pc-test-win11' && r.data.sent === 0, 'sans adresse MAC : signalé', r.data)

  // Redémarrage différé avec message (machine fictive hors ligne : le job expire).
  r = await admin('POST', '/api/power', { action: 'reboot', delay_seconds: 120, message: 'Mises à jour', targets: { machine_ids: [WIN] } })
  ok(r.status === 200 && r.data.job_id && r.data.machines === 1, 'redémarrage programmé', r.data)
  const job = r.data.job_id
  const exp = await sql(`SELECT round(extract(epoch from expires_at - created_at)) FROM jobs WHERE id = '${job}'`)
  ok(exp === '900', 'ordre valable 15 minutes seulement', exp)
  r = await admin('GET', '/api/audit?action=power.reboot')
  ok(JSON.stringify(r.data).includes('Mises à jour'), 'redémarrage audité avec son message', null)
  await admin('POST', `/api/jobs/${job}/cancel`)

  // Pilotes et BIOS.
  r = await reader('POST', '/api/oemupdate', { action: 'scan', targets: { machine_ids: [WIN] } })
  ok(r.status === 403, 'pilotes : lecteur refusé', r.status)
  r = await admin('POST', '/api/oemupdate', { action: 'scan', targets: { machine_ids: [LX] } })
  ok(r.status === 400, 'pilotes : poste Linux refusé', r.data)
  r = await admin('POST', '/api/oemupdate', { action: 'scan', targets: { machine_ids: [WIN, LX] } })
  ok(r.status === 200 && r.data.machines === 1 && r.data.skipped === 1, 'pilotes : seuls les postes Windows', r.data)
  await admin('POST', `/api/jobs/${r.data.job_id}/cancel`)
  r = await reader('GET', `/api/machines/${WIN}/oemupdate`)
  ok(r.status === 200 && r.data === null, 'état inconnu avant analyse', r.data)
  r = await admin('GET', '/api/scripts')
  const names = JSON.stringify(r.data)
  ok(['Dell Command Update', 'HP Image Assistant', 'Lenovo System Update'].every((n) => names.includes(n)), '3 scripts modèles constructeurs', null)
}

// ---------------------------------------------------------------- Diagnostic
if (want('diag')) {
  const LX = '11111111-1111-1111-1111-111111111111'
  const WIN = '22222222-2222-2222-2222-222222222222'
  r = await reader('GET', '/api/diag')
  ok(r.status === 403, 'diagnostic : lecteur refusé', r.status)
  r = await admin('GET', '/api/diag')
  ok(r.status === 200 && r.data.windows && 'smtp' in r.data && r.data.rustdesk.id_server, 'diagnostic : synthèse', r.data)

  // E-mail de test vers un faux serveur SMTP.
  const before = (await admin('GET', '/api/settings/smtp')).data
  const smtp = await fakeSMTP()
  await admin('PUT', '/api/settings/smtp', { host: '127.0.0.1', port: smtp.port, username: '', password: '', from: 'Régie <regie@test.local>', security: 'none' })
  r = await admin('POST', '/api/diag/smtp', { to: 'pas-une-adresse' })
  ok(r.status === 400, 'e-mail de test : adresse invalide refusée', r.data)
  r = await admin('POST', '/api/diag/smtp', { to: 'tech@example.test' })
  await sleep(300)
  ok(r.status === 200 && r.data.ok && smtp.messages.some((m) => m.includes('tech@example.test')), 'e-mail de test remis', r.data)
  smtp.close()
  r = await admin('POST', '/api/diag/smtp', { to: 'tech@example.test' })
  ok(r.status === 200 && r.data.ok === false && r.data.error, 'SMTP injoignable : erreur lisible', r.data)
  await admin('PUT', '/api/settings/smtp', { ...before, password: '' })

  // Ports RustDesk : 21115 et 21116 ouverts localement, 21117 fermé.
  const net = await import('node:net')
  const listen = (port) => new Promise((res) => { const s = net.createServer((c) => c.end()); s.once('error', () => res(null)); s.listen(port, '127.0.0.1', () => res(s)) })
  const l1 = await listen(21115), l2 = await listen(21116)
  const savedRemote = (await admin('GET', '/api/settings/remote')).data
  await admin('PUT', '/api/settings/remote', { ...savedRemote, enabled: false, id_server: '127.0.0.1', relay_server: '127.0.0.1:21117' })
  r = await admin('POST', '/api/diag/rustdesk', {})
  const ports = r.data?.ports ?? []
  if (l1 && l2) ok(ports.length === 3 && ports[0].ok && ports[1].ok && !ports[2].ok && ports[2].error, 'ports RustDesk : ouverts et fermé distingués', r.data)
  else ok(ports.length === 3, 'ports RustDesk testés (ports locaux déjà pris)', r.data)
  l1?.close()
  l2?.close()
  await sql(`DELETE FROM settings WHERE key = 'remote';`)

  // SNMP : IP invalide, puis équipement muet.
  r = await admin('POST', '/api/diag/snmp', { ip: 'routeur' })
  ok(r.status === 400, 'SNMP : IP invalide refusée', r.data)
  r = await admin('POST', '/api/diag/snmp', { ip: '127.0.0.1', community: 'public' })
  ok(r.status === 200 && r.data.ok === false && r.data.error, 'SNMP sans réponse : échec lisible', r.data)

  // Poste Windows.
  r = await admin('POST', '/api/diag/windows', { machine_id: LX })
  ok(r.status === 400, 'contrôle Windows refusé sur Linux', r.data)
  r = await admin('POST', '/api/diag/windows', { machine_id: WIN })
  ok(r.status === 200 && r.data.job_id, 'contrôle Windows envoyé', r.data)
  if (r.data?.job_id) await admin('POST', `/api/jobs/${r.data.job_id}/cancel`)
}

console.log(fails ? `\n${fails} échec(s)` : '\nTout est vert')
process.exit(fails ? 1 : 0)
