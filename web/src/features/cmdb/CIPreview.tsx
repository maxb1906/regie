import { useApi } from '@/lib/hooks'
import { Drawer } from '@/components/ui'
import { CIStatus, Crit } from '@/components/itsm'
import { CIView } from './CIDetail'

/** Aperçu d'un CI dans le tiroir latéral (1.5.1) : la fiche, sans quitter la liste. */
export function CIPreview({ id, onClose }: { id: string; onClose: () => void }) {
  const r = useApi<any>(`/api/cmdb/cis/${id}`)
  const ci = r.data?.ci
  return (
    <Drawer
      title={ci?.name ?? 'Élément de configuration'}
      subtitle={
        ci && (
          <span className="row">
            <span className="mono">{ci.ref}</span>
            <span>{ci.class_label}</span>
            <CIStatus s={ci.status} />
            <Crit c={ci.criticality} />
          </span>
        )
      }
      href={`/cmdb/ci/${id}`}
      onClose={onClose}
    >
      <CIView id={id} embedded />
    </Drawer>
  )
}
