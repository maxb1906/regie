import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '@/lib/api'
import { Icon } from '@/components/Icon'
import { pickUpward, stepLabel, type Rel } from './trail'

interface Step {
  id: string
  name: string
  ref: string
  rel?: string
}

/**
 * Fil d'Ariane des relations (1.5.1) : remonte depuis le CI vers ce qui le porte
 * (VM → hôte Proxmox → switch → onduleur), quatre niveaux au plus.
 */
export function CITrail({ ci }: { ci: { id: string; name: string; ref: string } }) {
  const [steps, setSteps] = useState<Step[] | null>(null)
  useEffect(() => {
    let alive = true
    ;(async () => {
      const out: Step[] = [{ id: ci.id, name: ci.name, ref: ci.ref }]
      const seen = new Set([ci.id])
      let cur = ci.id
      for (let i = 0; i < 4; i++) {
        const rels = await api.get<Rel[]>(`/api/cmdb/cis/${cur}/relations`).catch(() => [] as Rel[])
        const up = pickUpward(rels ?? [], seen)
        if (!up) break
        seen.add(up.other.id)
        out.push({ id: up.other.id, name: up.other.name, ref: up.other.ref, rel: stepLabel(up) })
        cur = up.other.id
      }
      if (alive) setSteps(out)
    })()
    return () => {
      alive = false
    }
  }, [ci.id, ci.name, ci.ref])
  if (!steps || steps.length < 2) return null
  return (
    <nav className="ci-trail" aria-label="Infrastructure qui porte ce CI">
      {steps.map((s, i) => (
        <span key={s.id} className="row" style={{ gap: 4 }}>
          {s.rel && (
            <span className="ci-trail-rel">
              <Icon name="chevron" size={13} />
              {s.rel}
              <Icon name="chevron" size={13} />
            </span>
          )}
          {i === 0 ? (
            <span className="ci-trail-step current" aria-current="true">
              <span>{s.name}</span>
            </span>
          ) : (
            <Link className="ci-trail-step" to={`/cmdb/ci/${s.id}`} title={s.ref}>
              <span>{s.name}</span>
            </Link>
          )}
        </span>
      ))}
    </nav>
  )
}
