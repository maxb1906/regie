// Recette 1.4.1 : préférences par utilisateur, colonnes des machines, CVE (base OSV, accès internet requis).
// À lancer contre une instance de test contenant les deux machines de tests/e2e/v141-seed.sql :
//   REGIE_URL=http://localhost:8091 REGIE_ADMIN_PASSWORD=… node tests/e2e/v141.mjs
// Il crée aussi un compte « lecteur141 » (lecture seule).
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
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
let r = await admin('POST', '/api/auth/login', { username: 'admin', password: PW })
ok(r.status === 200, 'connexion admin', r.data)

// --- Préférences par utilisateur
r = await admin('GET', '/api/prefs/machines.columns')
ok(r.status === 200 && r.data.value === null, 'préférence absente au départ', r.data)
r = await admin('PUT', '/api/prefs/machines.columns', { value: ['hostname', 'serial', 'disk'] })
ok(r.status === 200, 'préférence enregistrée', r.data)
r = await admin('GET', '/api/prefs/machines.columns')
ok(JSON.stringify(r.data.value) === '["hostname","serial","disk"]', 'préférence relue', r.data)
r = await admin('PUT', '/api/prefs/Bad%20Key', { value: 1 })
ok(r.status === 400, 'clé invalide refusée', r.status)
r = await admin('PUT', '/api/prefs/machines.columns', { nope: 1 })
ok(r.status === 400, 'valeur absente refusée', r.data)
const reader = client()
r = await admin('POST', '/api/users', { username: 'lecteur141', display_name: 'Lecteur', email: '', role: 'readonly', all_groups: true, password: 'Lecteur-Test-2026!' })
ok(r.status === 200 || r.status === 201, 'compte lecture seule créé', r.data)
r = await reader('POST', '/api/auth/login', { username: 'lecteur141', password: 'Lecteur-Test-2026!' })
ok(r.status === 200, 'connexion lecteur', r.data)
r = await reader('GET', '/api/prefs/machines.columns')
ok(r.status === 200 && r.data.value === null, 'le lecteur ne voit pas la préférence de l’admin', r.data)
r = await reader('PUT', '/api/prefs/machines.columns', { value: ['hostname', 'ip'] })
ok(r.status === 200, 'le lecteur enregistre la sienne', r.data)
r = await admin('GET', '/api/prefs/machines.columns')
ok(JSON.stringify(r.data.value) === '["hostname","serial","disk"]', 'celle de l’admin est intacte', r.data)
r = await admin('DELETE', '/api/prefs/machines.columns')
r = await admin('GET', '/api/prefs/machines.columns')
ok(r.data.value === null, 'retour aux colonnes par défaut', r.data)

// --- Colonnes supplémentaires et tri
r = await admin('GET', '/api/machines?sort=disk&dir=desc')
const deb = r.data.items?.find((m) => m.hostname === 'lxc-test-deb13')
ok(r.status === 200 && deb, 'liste des machines', r.data)
ok(deb?.disk_max_pct === 87.5 && deb?.memory_bytes === 2147483648 && deb?.is_virtual === true && deb?.domain === 'home.lan' && deb?.cpu_model === 'Intel(R) N100' && deb?.manufacturer === 'QEMU' && deb?.boot_time === 1797000000, 'nouvelles colonnes remplies', deb)
ok(r.data.items?.[0]?.hostname === 'lxc-test-deb13', 'tri par disque le plus plein', r.data.items?.map((m) => m.hostname))
for (const s of ['site', 'manufacturer', 'model', 'serial', 'cpu_model', 'memory', 'virtual', 'domain', 'boot_time', 'agent_version', 'enrolled_at', 'arch']) {
  r = await admin('GET', `/api/machines?sort=${s}`)
  ok(r.status === 200 && r.data.total === 2, `tri ${s}`, r.data)
}
r = await admin('GET', '/api/machines/export.csv')
ok(r.status === 200 && String(r.data).includes('lxc-test-deb13'), 'export CSV inchangé', r.status)

// --- CVE
r = await reader('POST', '/api/vulns/scan')
ok(r.status === 403, 'lecture seule : pas de lancement d’analyse', r.status)
r = await reader('PUT', '/api/vulns/settings', { enabled: false })
ok(r.status === 403, 'lecture seule : pas de réglage', r.status)
r = await admin('POST', '/api/vulns/scan')
ok(r.status === 200, 'analyse lancée', r.data)
let st
for (let i = 0; i < 90; i++) {
  await sleep(2000)
  st = (await admin('GET', '/api/vulns/status')).data
  if (st?.status?.last_run && !st.running) break
}
ok(st?.status?.last_run && !st.status.last_error, 'analyse OSV terminée sans erreur', st)
ok(st?.packages === 3 && st?.pending === 0, '3 paquets source vérifiés (openssh, openssl, bash)', st)
r = await admin('GET', '/api/machines/11111111-1111-1111-1111-111111111111/vulns')
const mv = r.data
ok(r.status === 200 && mv.supported && mv.ecosystem === 'Debian:13', 'machine Debian prise en charge', mv)
const ssh = mv.items?.find((x) => x.cve === 'CVE-2024-6387')
ok(!!ssh && ssh.package === 'openssh' && ssh.fixed === '1:9.7p1-7' && ssh.severity === 'high' && Math.abs(ssh.score - 8.1) < 0.01, 'CVE-2024-6387 détectée, corrigée en 1:9.7p1-7, gravité 8,1', ssh)
console.log(`     ${mv.items?.length} CVE sur la machine Debian, dont ${mv.items?.filter((x) => x.fixed).length} corrigeables`)
r = await admin('GET', '/api/machines/22222222-2222-2222-2222-222222222222/vulns')
ok(r.status === 200 && !r.data.supported && r.data.reason.includes('OSV'), 'Windows : non couvert, explication donnée', r.data)
r = await admin('GET', '/api/vulns?fixable=true')
ok(r.status === 200 && r.data.items.some((x) => x.cve === 'CVE-2024-6387' && x.machines === 1 && x.fixable), 'liste du parc', r.data.items?.slice(0, 3))
ok(r.data.items.every((x) => x.fixable), 'filtre « avec correctif »', r.data.items.filter((x) => !x.fixable).slice(0, 2))
r = await admin('GET', '/api/vulns?q=openssh&severity=high')
ok(r.data.items.length > 0 && r.data.items.every((x) => x.severity === 'high'), 'recherche et gravité', r.data.items.slice(0, 2))
r = await admin('GET', '/api/vulns/CVE-2024-6387/machines')
ok(r.status === 200 && r.data.length === 1 && r.data[0].hostname === 'lxc-test-deb13' && r.data[0].version === '1:9.7p1-6', 'machines exposées à une CVE', r.data)
r = await reader('GET', '/api/vulns?fixable=true')
ok(r.status === 200, 'lecture seule : consultation des CVE', r.status)
r = await admin('PUT', '/api/vulns/settings', { enabled: false })
r = await admin('POST', '/api/vulns/scan')
ok(r.status === 409, 'analyse refusée quand désactivée', r.status)
r = await admin('PUT', '/api/vulns/settings', { enabled: true })
ok(r.status === 200 && r.data.enabled, 'réactivation', r.data)
console.log(fails ? `\n${fails} échec(s)` : '\nTout est bon.')
process.exit(fails ? 1 : 0)
