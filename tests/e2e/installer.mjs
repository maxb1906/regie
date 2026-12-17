// Installeur d'agent téléchargé depuis la console (1.3.1) : binaire + configuration embarquée.
// À lancer contre une instance de test dont agents/ contient regie-agent-windows-amd64.exe :
//   REGIE_URL=http://localhost:8091 REGIE_ADMIN_PASSWORD=… node tests/e2e/installer.mjs
// Sous Windows, le fichier téléchargé est aussi exécuté (« enroll » dans un dossier
// temporaire, sans service) pour prouver qu'il reste un exécutable valide et que
// son jeton enrôle la machine.
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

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

const jar = new Map()
let csrf = ''
async function call(method, path, body) {
  const h = { Cookie: [...jar].map(([k, v]) => `${k}=${v}`).join('; ') }
  if (method !== 'GET') h['X-CSRF-Token'] = csrf
  if (body !== undefined) h['Content-Type'] = 'application/json'
  const r = await fetch(BASE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) })
  for (const sc of r.headers.getSetCookie?.() ?? []) {
    const [kv] = sc.split(';')
    const i = kv.indexOf('=')
    jar.set(kv.slice(0, i), kv.slice(i + 1))
  }
  return r
}
const json = async (r) => {
  const d = await r.json().catch(() => null)
  if (d?.csrf_token) csrf = d.csrf_token
  if (d?.csrf) csrf = d.csrf
  return d
}

// Lecture de la configuration embarquée (même format que proto/installer.go).
function readTrailer(buf) {
  const magic = 'REGIE-INSTALL-v1'
  if (buf.subarray(buf.length - magic.length).toString() !== magic) return null
  const n = Number(buf.readBigUInt64LE(buf.length - magic.length - 8))
  const start = buf.length - magic.length - 8 - n
  return { cfg: JSON.parse(buf.subarray(start, start + n).toString()), binSize: start }
}

let r = await call('POST', '/api/agents/installer', { os: 'windows', arch: 'amd64' })
ok(r.status === 401 || r.status === 403, `sans session : refusé (${r.status})`)

r = await call('POST', '/api/auth/login', { username: 'admin', password: PW })
ok(r.status === 200, 'connexion admin', await json(r))
const info = await json(await call('GET', '/api/agents/install-info'))
ok(info?.binaries?.some((b) => b.os === 'windows' && b.arch === 'amd64'), 'binaire windows/amd64 publié', info?.binaries)

r = await call('POST', '/api/agents/installer', { os: 'plan9', arch: 'amd64' })
ok(r.status === 400, `système invalide refusé (${r.status})`)
r = await call('POST', '/api/agents/installer', { os: 'linux', arch: 'arm64' })
ok(r.status === 404, `binaire absent : 404 (${r.status})`)
r = await call('POST', '/api/agents/installer', { os: 'windows', arch: 'amd64', max_uses: 5000 })
ok(r.status === 400, `plus de 1000 utilisations refusé (${r.status})`)

r = await call('POST', '/api/agents/installer', { os: 'windows', arch: 'amd64', description: 'E2E installeur', max_uses: 2, expires_hours: 2 })
ok(r.status === 200, `installeur téléchargé (${r.status})`)
ok(r.headers.get('content-disposition') === 'attachment; filename="regie-agent-setup-windows-amd64.exe"', 'nom de fichier', r.headers.get('content-disposition'))
ok(r.headers.get('cache-control') === 'no-store', 'pas de mise en cache')
const file = Buffer.from(await r.arrayBuffer())
ok(Number(r.headers.get('content-length')) === file.length, 'Content-Length exact')
const t = readTrailer(file)
ok(!!t, 'configuration embarquée présente')
ok(t?.cfg.server === info.agent_url, 'adresse du serveur', t?.cfg)
ok(t?.cfg.ca_fingerprint === info.ca_fingerprint, 'empreinte de l’AC')
ok(/^rg_/.test(t?.cfg.token ?? ''), 'jeton d’enrôlement présent')
const bin = info.binaries.find((b) => b.os === 'windows' && b.arch === 'amd64')
ok(t?.binSize === bin.size, `binaire intact avant la configuration (${t?.binSize} / ${bin.size})`)

const tokens = await json(await call('GET', '/api/enrollment-tokens'))
const tok = tokens?.find((x) => x.description === 'E2E installeur')
ok(tok && tok.max_uses === 2 && tok.uses === 0 && t.cfg.token.startsWith(tok.hint), 'jeton listé (2 utilisations, aucune consommée)', tok)

if (process.platform === 'win32') {
  const dir = mkdtempSync(join(tmpdir(), 'regie-installer-'))
  const exe = join(dir, 'regie-agent-setup-windows-amd64.exe')
  writeFileSync(exe, file)
  try {
    const out = execFileSync(exe, ['enroll', '--server', t.cfg.server, '--token', t.cfg.token, '--ca-fingerprint', t.cfg.ca_fingerprint, '--dir', join(dir, 'data')], { encoding: 'utf8' })
    ok(/Agent enrôlé : machine /.test(out), 'le fichier téléchargé s’exécute et son jeton enrôle', out)
    const cfg = JSON.parse(readFileSync(join(dir, 'data', 'config.json'), 'utf8'))
    const m = (await json(await call('GET', `/api/machines/${cfg.machine_id}`)))?.machine
    ok(m?.id === cfg.machine_id, `machine visible dans la console (${m?.hostname})`, m)
    const after = (await json(await call('GET', '/api/enrollment-tokens')))?.find((x) => x.id === tok.id)
    ok(after?.uses === 1, 'une utilisation consommée', after)
    if (m?.id) await call('DELETE', `/api/machines/${m.id}`)
  } catch (e) {
    ok(false, 'exécution du fichier téléchargé', String(e.stdout ?? e.message))
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

console.log(fails ? `${fails} échec(s)` : 'Tout est bon.')
process.exit(fails ? 1 : 0)
