import { useEffect } from 'react'
import { emitChange } from './api'

/**
 * Abonnement au flux /api/live (1.5.1) : les changements faits par les autres
 * (autre technicien, portail, règle d'alerte) rechargent les listes et compteurs
 * ouverts. EventSource se reconnecte seul après une coupure.
 */
export function useLive(enabled: boolean) {
  useEffect(() => {
    if (!enabled || typeof EventSource === 'undefined') return
    const es = new EventSource('/api/live', { withCredentials: true })
    const on = (e: MessageEvent) => emitChange(String(e.data))
    es.addEventListener('change', on as EventListener)
    return () => {
      es.removeEventListener('change', on as EventListener)
      es.close()
    }
  }, [enabled])
}
