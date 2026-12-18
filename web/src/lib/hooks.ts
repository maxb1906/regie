import { useCallback, useEffect, useRef, useState } from 'react'
import { api, onChange, topicOf, touches } from './api'

/** Charge une ressource GET ; recharge quand l'URL change. url = null : rien. */
export function useApi<T = any>(url: string | null, opts: { interval?: number } = {}) {
  const [data, setData] = useState<T | undefined>(undefined)
  const [error, setError] = useState<Error | null>(null)
  const [loading, setLoading] = useState(!!url)
  const seq = useRef(0)

  const reload = useCallback(async () => {
    if (!url) return
    const n = ++seq.current
    setLoading(true)
    try {
      const d = await api.get<T>(url)
      if (n === seq.current) {
        setData(d)
        setError(null)
      }
    } catch (e) {
      if (n === seq.current) setError(e as Error)
    } finally {
      if (n === seq.current) setLoading(false)
    }
  }, [url])

  useEffect(() => {
    setData(undefined)
    reload()
  }, [reload])

  useEffect(() => {
    if (!opts.interval || !url) return
    const t = window.setInterval(() => {
      if (document.visibilityState === 'visible') reload()
    }, opts.interval)
    return () => window.clearInterval(t)
  }, [opts.interval, url, reload])

  // 1.5.1 : rechargement quand le domaine change (écriture locale ou flux /api/live)
  // et au retour sur l'onglet ; plusieurs annonces rapprochées ne font qu'un rechargement.
  useEffect(() => {
    if (!url) return
    const topic = topicOf(url)
    let t = 0
    const later = () => {
      window.clearTimeout(t)
      t = window.setTimeout(() => reload(), 250)
    }
    const off = onChange((x) => {
      if (touches(x, topic)) later()
    })
    const vis = () => {
      if (document.visibilityState === 'visible' && opts.interval) later()
    }
    document.addEventListener('visibilitychange', vis)
    return () => {
      off()
      window.clearTimeout(t)
      document.removeEventListener('visibilitychange', vis)
    }
  }, [url, reload, opts.interval])

  return { data, error, loading, reload, setData }
}

/** Valeur différée (recherche à la frappe). */
export function useDebounced<T>(value: T, ms = 300) {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = window.setTimeout(() => setV(value), ms)
    return () => window.clearTimeout(t)
  }, [value, ms])
  return v
}

/** État persistant dans localStorage. */
export function useStored<T>(key: string, initial: T) {
  const [v, setV] = useState<T>(() => {
    try {
      const s = localStorage.getItem(key)
      return s ? (JSON.parse(s) as T) : initial
    } catch {
      return initial
    }
  })
  useEffect(() => {
    localStorage.setItem(key, JSON.stringify(v))
  }, [key, v])
  return [v, setV] as const
}

/**
 * Préférence d'affichage enregistrée sur le serveur, propre au compte connecté
 * (1.4.1). `value` vaut `undefined` tant qu'elle n'est pas chargée, `null` si
 * jamais enregistrée. `save(null)` revient au choix par défaut.
 */
export function usePref<T>(key: string) {
  const [value, setValue] = useState<T | null | undefined>(undefined)
  useEffect(() => {
    let live = true
    api
      .get<{ value: T | null }>(`/api/prefs/${encodeURIComponent(key)}`)
      .then((r) => live && setValue(r.value ?? null))
      .catch(() => live && setValue(null))
    return () => {
      live = false
    }
  }, [key])
  const save = useCallback(
    async (v: T | null) => {
      setValue(v)
      const url = `/api/prefs/${encodeURIComponent(key)}`
      if (v === null) await api.del(url)
      else await api.put(url, { value: v })
    },
    [key],
  )
  return [value, save] as const
}
