import type { Machine } from '@/app/registry'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { Badge, Empty, ErrorBox, Loading, Panel } from '@/components/ui'

export default function Services({ machine }: { machine: Machine }) {
  const r = useApi<any>(`/api/machines/${machine.id}/status`, { interval: 30000 })
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data) return <Loading />
  const services: any[] = r.data.services ?? []
  return (
    <Panel flush title="Services surveillés" actions={<span className="muted small">Relevé du {dateTime(r.data.updated_at)}</span>}>
      {services.length === 0 ? (
        <Empty title="Aucun service surveillé">Ajoutez des services à surveiller dans Alertes › Surveillance, pour le groupe de cette machine ou tout le parc.</Empty>
      ) : (
        <table className="table">
          <thead>
            <tr>
              <th>Service</th>
              <th>État</th>
            </tr>
          </thead>
          <tbody>
            {services.map((s) => (
              <tr key={s.name}>
                <td className="mono">{s.name}</td>
                <td>{!s.exists ? <Badge>Absent</Badge> : s.running ? <Badge tone="ok">Démarré</Badge> : <Badge tone="bad">Arrêté</Badge>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Panel>
  )
}
