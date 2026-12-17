import { useState } from 'react'
import type { Machine } from '@/app/registry'
import { qs, type Paged } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { DataTable, Pager } from '@/components/DataTable'
import { Badge, ErrorBox, Panel } from '@/components/ui'

const changeLabel: Record<string, ['ok' | 'bad' | 'info', string]> = {
  added: ['ok', 'Ajout'],
  removed: ['bad', 'Retrait'],
  modified: ['info', 'Modification'],
}
const catLabel: Record<string, string> = { software: 'Logiciel', hardware: 'Matériel', os: 'Système', disk: 'Disque', network: 'Réseau', security: 'Sécurité' }

export default function Changes({ machine }: { machine: Machine }) {
  const [page, setPage] = useState(1)
  const r = useApi<Paged<any>>(`/api/machines/${machine.id}/changes${qs({ page, per_page: 50 })}`)
  return (
    <Panel flush title="Changements détectés par l’inventaire">
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data?.items ?? []}
        rowKey={(c) => `${c.ts}|${c.category}|${c.item}|${c.change}`}
        empty="Aucun changement enregistré depuis le premier inventaire."
        columns={[
          { key: 'ts', label: 'Date', render: (c) => dateTime(c.ts) },
          { key: 'category', label: 'Catégorie', render: (c) => catLabel[c.category] ?? c.category },
          {
            key: 'change',
            label: 'Type',
            render: (c) => {
              const [t, l] = changeLabel[c.change] ?? ['info', c.change]
              return <Badge tone={t}>{l}</Badge>
            },
          },
          { key: 'item', label: 'Élément' },
          {
            key: 'values',
            label: 'Valeur',
            render: (c) =>
              c.change === 'modified' ? (
                <span className="mono small">
                  {c.old_value} › {c.new_value}
                </span>
              ) : (
                <span className="mono small">{c.new_value || c.old_value}</span>
              ),
          },
        ]}
      />
      {r.data && <Pager page={page} perPage={50} total={r.data.total} onPage={setPage} />}
    </Panel>
  )
}
