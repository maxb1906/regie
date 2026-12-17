import { useState } from 'react'
import type { Machine } from '@/app/registry'
import { qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { DataTable } from '@/components/DataTable'
import { Badge, ErrorBox, Panel, SearchBox, Select } from '@/components/ui'

const levels: Record<string, ['bad' | 'warn' | 'info', string]> = {
  critical: ['bad', 'Critique'],
  error: ['bad', 'Erreur'],
  warning: ['warn', 'Avertissement'],
}

export default function Events({ machine }: { machine: Machine }) {
  const [q, setQ] = useState('')
  const [level, setLevel] = useState('')
  const dq = useDebounced(q)
  const r = useApi<any[]>(`/api/machines/${machine.id}/events${qs({ q: dq, level })}`)
  return (
    <Panel flush>
      <div className="panel-body toolbar">
        <SearchBox value={q} onChange={setQ} placeholder="Message ou source" />
        <Select
          aria-label="Niveau"
          style={{ width: 'auto' }}
          value={level}
          onChange={(e) => setLevel(e.target.value)}
          options={[
            { value: '', label: 'Tous les niveaux' },
            { value: 'critical', label: 'Critique' },
            { value: 'error', label: 'Erreur' },
            { value: 'warning', label: 'Avertissement' },
          ]}
        />
        <span className="muted small">500 derniers événements collectés (erreurs et avertissements des journaux système).</span>
      </div>
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(e) => `${e.ts}|${e.source}|${e.event_id}|${e.message.slice(0, 40)}`}
        empty={r.loading ? 'Chargement…' : 'Aucun événement collecté.'}
        columns={[
          { key: 'ts', label: 'Date', render: (e) => <span style={{ whiteSpace: 'nowrap' }}>{dateTime(e.ts)}</span> },
          {
            key: 'level',
            label: 'Niveau',
            render: (e) => {
              const [t, l] = levels[e.level] ?? ['info', e.level]
              return <Badge tone={t}>{l}</Badge>
            },
          },
          {
            key: 'source',
            label: 'Source',
            render: (e) => (
              <div>
                <div>{e.source}</div>
                <div className="cell-sub">
                  {e.log}
                  {e.event_id ? ` · ${e.event_id}` : ''}
                </div>
              </div>
            ),
          },
          { key: 'message', label: 'Message', render: (e) => <span className="small" style={{ whiteSpace: 'pre-wrap' }}>{e.message.length > 600 ? e.message.slice(0, 600) + '…' : e.message}</span> },
        ]}
      />
    </Panel>
  )
}
