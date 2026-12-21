// Écriture d'un geste du studio (1.7) sur le serveur.
//
// - placement : PUT /api/topology/studio/placement/{ci} ;
// - câble réseau : POST /api/topology/links, DELETE pour un câble saisi, PUT
//   { hidden } pour masquer ou réafficher un câble relevé ;
// - alimentation : POST et DELETE /api/topology/studio/power.
import { api } from '@/lib/api'
import type { Op } from './history'

const enc = encodeURIComponent

/** Exécute le geste. Rend l'identifiant du câble créé, s'il y en a un. */
export async function execute(op: Op): Promise<string | undefined> {
  switch (op.type) {
    case 'place':
      await api.put(`/api/topology/studio/placement/${enc(op.ci)}`, { placement: op.to })
      return undefined
    case 'connect': {
      const r = op.layer === 'power'
        ? await api.post<{ id: string }>('/api/topology/studio/power', {
          source_ci: op.a.ci, source_port: op.a.port, target_ci: op.b.ci, target_port: op.b.port,
        })
        : await api.post<{ id: string }>('/api/topology/links', {
          a_ci: op.a.ci, a_port: op.a.port, b_ci: op.b.ci, b_port: op.b.port, note: op.note,
        })
      return r.id
    }
    case 'disconnect':
      await api.del(op.layer === 'power' ? `/api/topology/studio/power/${enc(op.id)}` : `/api/topology/links/${enc(op.id)}`)
      return undefined
    case 'hide':
      await api.put(`/api/topology/links/${enc(op.id)}`, { hidden: op.hidden })
      return undefined
  }
}
