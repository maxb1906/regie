// Balayage des droits sur toutes les routes /api déclarées dans server/internal :
//   - sans session : 401 partout, sauf les routes publiques ;
//   - compte en lecture seule : toute écriture refusée (403, ou 404 si l'objet n'existe pas) ;
//   - session du portail (facultative) : aucune route de la console accessible.
// À lancer contre une instance de TEST :
//   REGIE_URL=http://localhost:8081 REGIE_ADMIN_PASSWORD=… [REGIE_PORTAL_EMAIL=… REGIE_PORTAL_PASSWORD=…] node tests/e2e/rbac-sweep.mjs
// Le script crée (une fois) un compte « balayage » en lecture seule avec un mot de passe aléatoire.
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { randomBytes } from 'node:crypto'

const B = process.env.REGIE_URL ?? 'http://localhost:8080'
const ADMIN_PW = process.env.REGIE_ADMIN_PASSWORD ?? ''
if (!ADMIN_PW) {
  console.error('Définir REGIE_ADMIN_PASSWORD (compte admin de l’instance de test)')
  process.exit(2)
}

// Routes publiques assumées (écran de connexion, portail anonyme).
const PUBLIC = new Set([
  'GET /api/version', 'POST /api/auth/login', 'POST /api/auth/mfa', 'POST /api/auth/logout', 'GET /api/auth/me', 'GET /api/settings/general',
  'GET /api/portal/info', 'POST /api/portal/login', 'POST /api/portal/mfa', 'POST /api/portal/logout', 'GET /api/portal/me',
  'POST /api/portal/forgot', 'POST /api/portal/reset',
])

// Écritures personnelles permises en lecture seule (toujours 401 sans session) :
// préférences d'affichage du compte, jeton d'API limité aux droits du compte,
// rapport PDF construit à partir de données que le compte peut déjà lire,
// résumé IA d'un ticket lisible (rien n'est écrit ; droit tickets.read voulu),
// simulation « Et si ça tombe ? » du studio (rien n'est écrit ; droit cmdb.read voulu, cadrage 1.7 §4.2).
const SELF = new Set(['PUT /api/prefs/{key}', 'DELETE /api/prefs/{key}', 'POST /api/tokens', 'POST /api/reports/generate', 'POST /api/assistant/tickets/{id}/summary', 'POST /api/topology/studio/simulate'])

function routes() {
  const root = new URL('../../server/internal/', import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, '$1')
  const out = new Set()
  const walk = (d) => {
    for (const e of readdirSync(d, { withFileTypes: true })) {
      const p = join(d, e.name)
      if (e.isDirectory()) walk(p)
      else if (e.name.endsWith('.go') && !e.name.endsWith('_test.go')) {
        for (const m of readFileSync(p, 'utf8').matchAll(/r(?:\.With\(.*\))?\.(Get|Post|Put|Delete|Patch)\("(\/api[^"]*)"/g)) out.add(`${m[1].toUpperCase()} ${m[2]}`)
      }
    }
  }
  walk(root)
  return [...out].sort().map((s) => s.split(' '))
}

async function login(path, body) {
  const r = await fetch(B + path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
  const d = await r.json().catch(() => ({}))
  return { ok: r.ok, cookie: r.headers.getSetCookie().map((c) => c.split(';')[0]).join('; '), csrf: d.csrf_token ?? d.csrf }
}

async function call(method, path, s) {
  const h = { 'Content-Type': 'application/json' }
  if (s) Object.assign(h, { Cookie: s.cookie, 'X-CSRF-Token': s.csrf })
  const url = B + path.replace(/\{[^}]+\}/g, '00000000-0000-0000-0000-000000000000')
  const r = await fetch(url, { method, headers: h, body: method === 'GET' || method === 'DELETE' ? undefined : '{}' })
  await r.arrayBuffer()
  return r.status
}

const admin = await login('/api/auth/login', { username: 'admin', password: ADMIN_PW })
if (!admin.ok) throw new Error('connexion admin impossible')
const roPW = 'Balayage-' + randomBytes(9).toString('base64url') + '7!'
const users = await (await fetch(B + '/api/users', { headers: { Cookie: admin.cookie } })).json()
const existing = (users.items ?? users).find?.((u) => u.username === 'balayage')
const ah = { Cookie: admin.cookie, 'X-CSRF-Token': admin.csrf, 'Content-Type': 'application/json' }
if (existing) await fetch(B + `/api/users/${existing.id}/password`, { method: 'POST', headers: ah, body: JSON.stringify({ password: roPW }) })
else await fetch(B + '/api/users', { method: 'POST', headers: ah, body: JSON.stringify({ username: 'balayage', display_name: 'Balayage des droits', email: '', role: 'readonly', all_groups: true, password: roPW }) })
const ro = await login('/api/auth/login', { username: 'balayage', password: roPW })
if (!ro.ok) throw new Error('connexion du compte lecture seule impossible')
const portal = process.env.REGIE_PORTAL_EMAIL ? await login('/api/portal/login', { email: process.env.REGIE_PORTAL_EMAIL, password: process.env.REGIE_PORTAL_PASSWORD }) : null

let gaps = 0
let n = 0
const gap = (msg) => {
  gaps++
  console.log('  ÉCART ' + msg)
}
for (const [m, p] of routes()) {
  if (p.startsWith('/api/agent') || p.endsWith('/*')) continue
  n++
  const key = `${m} ${p}`
  const s0 = await call(m, p, null)
  if (!PUBLIC.has(key) && s0 !== 401) gap(`sans session ${key} → ${s0}`)
  if (m !== 'GET' && !SELF.has(key) && !p.startsWith('/api/portal/') && !p.startsWith('/api/auth/')) {
    const s1 = await call(m, p, ro)
    if (s1 !== 403 && s1 !== 404) gap(`lecture seule ${key} → ${s1}`)
  }
  if (portal?.ok && !p.startsWith('/api/portal/') && !PUBLIC.has(key)) {
    const s2 = await call(m, p, portal)
    if (s2 !== 401) gap(`session portail ${key} → ${s2}`)
  }
}
console.log(`${n} routes vérifiées, ${gaps} écart(s)${portal?.ok ? '' : ' (session portail non testée)'}`)
process.exit(gaps ? 1 : 0)
