// Lecture de la scène du studio (1.7) : GET /api/topology/studio?site=.
//
// Relue après chaque écriture (y compris celles qui n'émettent pas d'événement en
// direct : câbles d'alimentation, façades) et à chaque annonce du flux /api/live
// qui touche la topologie ou la CMDB. Plusieurs annonces rapprochées ne font
// qu'une lecture. Une lecture déjà affichée n'est jamais remplacée par une plus
// ancienne.
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, onChange, qs, touches } from '@/lib/api'
import type { StudioScene } from '../types'

export interface Loaded {
  scene: StudioScene
  /** Numéro de la lecture, compté à son début (voir optimistic.ts). */
  index: number
}

const DEBOUNCE = 250

export function useScene(site: string) {
  const [loaded, setLoaded] = useState<Loaded | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const started = useRef(0)
  const shown = useRef(0)
  const timer = useRef(0)

  const load = useCallback(async () => {
    const index = ++started.current
    try {
      const scene = await api.get<StudioScene>(`/api/topology/studio${qs({ site })}`)
      if (index < shown.current) return
      shown.current = index
      setLoaded({ scene, index })
      setError(null)
    } catch (e) {
      if (index >= shown.current) setError(e as Error)
    }
  }, [site])

  /** Relecture différée : plusieurs demandes rapprochées n'en font qu'une. */
  const reload = useCallback(() => {
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => void load(), DEBOUNCE)
  }, [load])

  useEffect(() => {
    // Changer de site repart d'une scène vide : les gestes en cours n'y ont pas de sens.
    shown.current = started.current
    setLoaded(null)
    setError(null)
    void load()
    const off = onChange((topic) => {
      if (touches(topic, 'topology')) reload()
    })
    const visible = () => {
      if (document.visibilityState === 'visible') reload()
    }
    document.addEventListener('visibilitychange', visible)
    return () => {
      off()
      window.clearTimeout(timer.current)
      document.removeEventListener('visibilitychange', visible)
    }
  }, [load, reload])

  /** Nombre de lectures commencées : sert à dater la fin d'un geste. */
  const startedCount = useCallback(() => started.current, [])

  return { loaded, error, reload, retry: load, startedCount }
}
