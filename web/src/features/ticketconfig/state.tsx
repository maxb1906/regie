// Chargement, modification locale et enregistrement d'un document de configuration.
import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { api, ApiError, onChange } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import type { Change, Count, DocInfo, Issue, Model } from './model'

export interface ServerDoc {
  domain: string
  key: string
  immediate: boolean
  version: number
  published: any
  draft: { rev: number; doc: any; author: string; updated_at: string; base_version: number; comment: string } | null
  can_edit: boolean
  changes: Change[]
  issues: Issue[]
}

// Modifications non enregistrées, gardées en mémoire : changer d'onglet ne les perd pas.
interface Local { doc: any; rev: number; version: number; past: any[] }
const locals = new Map<string, Local>()
const localListeners = new Set<() => void>()
const announce = () => localListeners.forEach((fn) => fn())
window.addEventListener('beforeunload', (e) => {
  if (locals.size) e.preventDefault()
})

const idOf = (domain: string, key: string) => `${domain}/${key || '_'}`

/** Documents ayant des modifications non enregistrées dans cet onglet du navigateur. */
export function useUnsaved(): Set<string> {
  const [, tick] = useState(0)
  useEffect(() => {
    const fn = () => tick((n) => n + 1)
    localListeners.add(fn)
    return () => {
      localListeners.delete(fn)
    }
  }, [])
  return new Set(locals.keys())
}

/** Document à créer : pas encore connu du serveur (nouveau workflow). */
export function startDoc(domain: string, key: string, doc: any) {
  locals.set(idOf(domain, key), { doc, rev: 0, version: 0, past: [] })
  announce()
}

export interface DocState<T> {
  doc: T | undefined
  server: ServerDoc | undefined
  error: Error | null
  dirty: boolean
  /** Quelqu'un d'autre a enregistré ce document depuis qu'on le modifie. */
  stale: boolean
  canEdit: boolean
  canUndo: boolean
  issues: Issue[]
  set: (next: T | ((cur: T) => T), opts?: { merge?: string }) => void
  undo: () => void
  revert: () => void
  save: (comment?: string) => Promise<void>
  reload: () => Promise<void>
}

export function useDoc<T>(domain: string, key = ''): DocState<T> {
  const id = idOf(domain, key)
  const url = `/api/ticket-config/docs/${domain}/${key || '_'}`
  const [server, setServer] = useState<ServerDoc>()
  const [error, setError] = useState<Error | null>(null)
  const [failed, setFailed] = useState<Issue[] | null>(null)
  const [, tick] = useState(0)
  const last = useRef({ merge: '', at: 0 })
  const seq = useRef(0)

  const reload = useCallback(async () => {
    const n = ++seq.current
    try {
      const d = await api.get<ServerDoc>(url)
      if (n !== seq.current) return
      setServer(d)
      setError(null)
    } catch (e) {
      if (n !== seq.current) return
      // Un workflow pas encore enregistré n'existe que dans cet onglet.
      if (e instanceof ApiError && e.status === 404 && locals.has(id)) setServer({ domain, key, immediate: false, version: 0, published: null, draft: null, can_edit: true, changes: [], issues: [] })
      else setError(e as Error)
    }
  }, [url, id, domain, key])

  useEffect(() => {
    setServer(undefined)
    setFailed(null)
    reload()
    const off = onChange((topic) => {
      if (topic === 'ticket-config') reload()
    })
    return () => {
      off()
      seq.current++
    }
  }, [reload])

  const local = locals.get(id)
  const stored = server ? (server.draft?.doc ?? server.published) : undefined
  const doc = (local?.doc ?? stored) as T | undefined
  const update = (l: Local | null) => {
    if (l) locals.set(id, l)
    else locals.delete(id)
    tick((n) => n + 1)
    announce()
  }

  const set: DocState<T>['set'] = (next, opts) => {
    const cur = locals.get(id)
    const base = (cur?.doc ?? stored) as T
    const doc = typeof next === 'function' ? (next as (c: T) => T)(base) : next
    if (doc === base) return
    // Une saisie continue dans le même champ ne fait qu'une étape d'annulation.
    const merge = opts?.merge ?? ''
    const same = !!merge && last.current.merge === merge && Date.now() - last.current.at < 1500 && !!cur
    last.current = { merge, at: Date.now() }
    update({ doc, rev: cur?.rev ?? server?.draft?.rev ?? 0, version: cur?.version ?? server?.version ?? 0, past: same ? cur!.past : [...(cur?.past ?? []), base].slice(-50) })
  }
  const undo = () => {
    const cur = locals.get(id)
    if (!cur) return
    const past = [...cur.past]
    const doc = past.pop()
    update(doc === undefined || !past.length ? null : { ...cur, doc, past })
  }
  const save = async (comment = '') => {
    const cur = locals.get(id)
    if (!cur) return
    try {
      await api.put(url, { doc: cur.doc, rev: cur.rev, version: cur.version, comment })
      setFailed(null)
      // Saisie poursuivie pendant l'enregistrement : elle reste à enregistrer, sur la nouvelle révision.
      const now = locals.get(id)
      const d = await api.get<ServerDoc>(url)
      seq.current++
      setServer(d)
      update(now && now.doc !== cur.doc ? { ...now, rev: d.draft?.rev ?? 0, version: d.version } : null)
    } catch (e) {
      if (e instanceof ApiError && Array.isArray(e.body?.issues)) setFailed(e.body.issues)
      throw e
    }
  }

  return {
    doc,
    server,
    error,
    dirty: !!local,
    stale: !!local && !!server && (server.immediate && !server.draft ? server.version !== local.version : (server.draft?.rev ?? 0) !== local.rev),
    canEdit: !!server?.can_edit,
    canUndo: !!local?.past.length,
    issues: failed ?? server?.issues ?? [],
    set,
    undo,
    revert: () => {
      setFailed(null)
      update(null)
    },
    save,
    reload,
  }
}

// ---------- Contexte des éditeurs ----------

export interface Refs {
  permissions: string[]
  template_vars: { key: string; label: string }[]
  recipients: string[]
  settable: string[]
  facts: { key: string; label: string }[]
  ops: string[]
  actions: string[]
  machine_actions: Record<string, string>
  events: string[]
  auto_events: string[]
  user: string[]
  role: string[]
  script: string[]
  app: string[]
  policy: string[]
  webhook: string[]
  article: string[]
  class: string[]
}

export interface Ctx {
  model: Model
  refs: Refs
  usage: Record<string, Record<string, Count>>
  docs: DocInfo[]
  canPublish: boolean
  reloadDocs: () => void
}

const CtxC = createContext<Ctx | null>(null)

/** Modèle complet, références de l'instance et usage, communs à tous les éditeurs. */
export function ConfigProvider({ children, fallback }: { children: ReactNode; fallback: (error: Error | null) => ReactNode }) {
  const docs = useApi<{ docs: DocInfo[]; can_publish: boolean }>('/api/ticket-config/docs')
  const model = useApi<Model>('/api/ticket-config/model')
  const refs = useApi<Refs>('/api/ticket-config/refs')
  const usage = useApi<Ctx['usage']>('/api/ticket-config/usage')
  if (!docs.data || !model.data || !refs.data || !usage.data) return <>{fallback(docs.error ?? model.error ?? refs.error ?? usage.error)}</>
  return (
    <CtxC.Provider value={{ model: model.data, refs: refs.data, usage: usage.data, docs: docs.data.docs, canPublish: docs.data.can_publish, reloadDocs: docs.reload }}>
      {children}
    </CtxC.Provider>
  )
}

export function useConfig(): Ctx {
  const c = useContext(CtxC)
  if (!c) throw new Error('useConfig hors de ConfigProvider')
  return c
}
