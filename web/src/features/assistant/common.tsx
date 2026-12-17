import { Icon } from '@/components/Icon'
import { useApi } from '@/lib/hooks'

export interface AssistantStatus {
  enabled: boolean
  provider?: string
  label?: string
  destination?: string
}

/** État de l'assistant (activé, fournisseur, destination des données). */
export function useAssistant() {
  return useApi<AssistantStatus>('/api/assistant').data
}

/** Ligne qui dit où partent les données. */
export function Destination({ status }: { status?: { destination?: string; label?: string } }) {
  if (!status?.destination) return null
  return (
    <p className="muted small row" style={{ gap: 6, margin: 0 }}>
      <Icon name="sparkle" size={14} />
      <span>
        Contenu {status.destination}
        {status.label ? ` (${status.label})` : ''}
      </span>
    </p>
  )
}
