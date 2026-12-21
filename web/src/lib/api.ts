// Client HTTP de la console : cookies de session + jeton CSRF, erreurs typées.

export class ApiError extends Error {
  status: number
  code: string
  /** Corps complet de la réponse (problèmes de validation, par exemple). */
  body?: any
  constructor(status: number, code: string, message: string, body?: any) {
    super(message)
    this.status = status
    this.code = code
    this.body = body
  }
}

let csrf = ''
export function setCSRF(token: string) {
  csrf = token
}

type Listener = () => void
const unauthorizedListeners = new Set<Listener>()
/** Appelé quand le serveur répond 401 (session expirée). */
export function onUnauthorized(fn: Listener) {
  unauthorizedListeners.add(fn)
  return () => {
    unauthorizedListeners.delete(fn)
  }
}

async function parse(res: Response) {
  const text = await res.text()
  let body: any = null
  if (text) {
    try {
      body = JSON.parse(text)
    } catch {
      body = text
    }
  }
  if (!res.ok) {
    const e = body?.error
    if (res.status === 401) unauthorizedListeners.forEach((fn) => fn())
    throw new ApiError(res.status, e?.code ?? 'error', e?.message ?? (typeof body === 'string' && body ? body : `Erreur ${res.status}`), body)
  }
  return body
}

export async function request<T = any>(method: string, url: string, body?: unknown, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (method !== 'GET' && method !== 'HEAD') headers['X-CSRF-Token'] = csrf
  let payload: BodyInit | undefined
  if (body instanceof FormData || body instanceof Blob) {
    payload = body
  } else if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
    payload = JSON.stringify(body)
  }
  const res = await fetch(url, { method, headers, body: payload, credentials: 'same-origin', ...init })
  const out = await parse(res)
  if (method !== 'GET' && method !== 'HEAD' && !readOnly.test(url)) emitChange(topicOf(url))
  return out
}

/** Appels qui calculent sans rien enregistrer : ils n’annoncent aucun changement. */
const readOnly = /\/(ticket-config\/(check|simulate|import\/preview)|topology\/studio\/simulate)$/

export const api = {
  get: <T = any>(url: string) => request<T>('GET', url),
  post: <T = any>(url: string, body?: unknown) => request<T>('POST', url, body ?? {}),
  put: <T = any>(url: string, body?: unknown) => request<T>('PUT', url, body ?? {}),
  del: <T = any>(url: string) => request<T>('DELETE', url),
}

/** POST dont la réponse est un fichier : le navigateur l'enregistre sous le nom donné par le serveur. */
export async function download(url: string, body: unknown): Promise<void> {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
    body: JSON.stringify(body),
    credentials: 'same-origin',
  })
  if (!res.ok) await parse(res)
  const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? 'telechargement'
  const href = URL.createObjectURL(await res.blob())
  const a = document.createElement('a')
  a.href = href
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(href), 60_000)
}

/** Construit une chaîne de requête en ignorant les valeurs vides. */
export function qs(params: Record<string, string | number | boolean | undefined | null>) {
  const u = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '' && v !== false) u.set(k, String(v))
  }
  const s = u.toString()
  return s ? `?${s}` : ''
}

export interface Paged<T> {
  items: T[]
  total: number
  page: number
  per_page: number
}

/** Téléversement avec progression (XMLHttpRequest, pour les gros fichiers). */
export function upload(url: string, data: Blob | FormData, onProgress?: (pct: number) => void, method = 'POST'): Promise<any> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open(method, url)
    xhr.setRequestHeader('X-CSRF-Token', csrf)
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress?.(Math.round((e.loaded * 100) / e.total))
    xhr.onload = () => {
      let body: any = null
      try {
        body = JSON.parse(xhr.responseText)
      } catch {
        body = xhr.responseText
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        emitChange(topicOf(url))
        resolve(body)
      }
      else reject(new ApiError(xhr.status, body?.error?.code ?? 'error', body?.error?.message ?? `Erreur ${xhr.status}`))
    }
    xhr.onerror = () => reject(new ApiError(0, 'network', 'Connexion au serveur impossible'))
    xhr.send(data)
  })
}

// ---------- Changements (1.5.1) ----------
// Toute écriture réussie annonce son domaine (« tickets », « cmdb »…) ; le flux
// /api/live annonce aussi ceux des autres utilisateurs. Les listes et compteurs
// chargés par useApi sur le même domaine se rechargent d'eux-mêmes.

type ChangeListener = (topic: string) => void
const changeListeners = new Set<ChangeListener>()

/** Domaine d'une adresse d'API : premier segment après /api/ (« /api/tickets/12 » → « tickets »). */
export function topicOf(url: string): string {
  const path = url.split('?')[0]
  const m = /^\/api\/([^/]+)/.exec(path)
  return m ? m[1] : ''
}

export function onChange(fn: ChangeListener) {
  changeListeners.add(fn)
  return () => {
    changeListeners.delete(fn)
  }
}

export function emitChange(topic: string) {
  if (topic) changeListeners.forEach((fn) => fn(topic))
}

/**
 * Domaines dont les écrans affichent aussi les données d'un autre : un ticket
 * créé change les compteurs du tableau de bord, des changements et des
 * approbations.
 */
const alsoShows: Record<string, string[]> = {
  tickets: ['dashboard', 'changes', 'approvals', 'cmdb', 'machines'],
  changes: ['tickets', 'dashboard'],
  approvals: ['tickets', 'dashboard'],
  cmdb: ['dashboard', 'topology'],
  alerts: ['dashboard', 'machines', 'topology'],
}

/** Vrai si une écriture dans le domaine `changed` doit recharger un écran du domaine `shown`. */
export function touches(changed: string, shown: string): boolean {
  return changed === shown || !!alsoShows[changed]?.includes(shown)
}
