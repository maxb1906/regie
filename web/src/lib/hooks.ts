import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from './api'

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
