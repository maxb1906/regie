import { useState } from 'react'
import type { Machine } from '@/app/registry'
import { useApi } from '@/lib/hooks'
import { LineChart } from '@/components/LineChart'
import { Empty, ErrorBox, Loading, Panel, Tabs } from '@/components/ui'

type Range = '1' | '6' | '24' | '168' | '720'

export default function Metrics({ machine }: { machine: Machine }) {
  const [hours, setHours] = useState<Range>('6')
  const r = useApi<any[]>(`/api/machines/${machine.id}/metrics?hours=${hours}`, { interval: 60000 })
  const pts = r.data ?? []
  const times = pts.map((p) => p.t)
  const hasTemp = pts.some((p) => p.temp != null && p.temp > 0)
  return (
    <div className="stack">
      <Tabs
        tabs={[
          { id: '1', label: '1 heure' },
          { id: '6', label: '6 heures' },
          { id: '24', label: '24 heures' },
          { id: '168', label: '7 jours' },
          { id: '720', label: '30 jours' },
        ]}
        value={hours}
        onChange={setHours}
      />
      <ErrorBox error={r.error} />
      {!r.data ? (
        <Loading />
      ) : pts.length === 0 ? (
        <Empty title="Pas encore de mesures">L’agent envoie ses mesures toutes les minutes une fois connecté.</Empty>
      ) : (
        <div className="grid-2">
          <Panel title="Processeur">
            <LineChart
              times={times}
              series={[
                { label: 'Moyenne', color: 'var(--info)', values: pts.map((p) => p.cpu) },
                { label: 'Pic', color: 'var(--projecteur)', values: pts.map((p) => p.cpu_max) },
              ]}
            />
          </Panel>
          <Panel title="Mémoire">
            <LineChart times={times} series={[{ label: 'Utilisée', color: 'var(--scene)', values: pts.map((p) => p.mem) }]} />
          </Panel>
          <Panel title="Disque le plus rempli">
            <LineChart times={times} series={[{ label: 'Occupation', color: 'var(--alarme)', values: pts.map((p) => p.disk) }]} />
          </Panel>
          {hasTemp && (
            <Panel title="Température maximale">
              <LineChart times={times} unit=" °C" max={110} series={[{ label: 'Capteur le plus chaud', color: 'var(--veille)', values: pts.map((p) => p.temp || null) }]} />
            </Panel>
          )}
        </div>
      )}
    </div>
  )
}
