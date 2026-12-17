import { useMemo, useState } from 'react'
import type { Machine } from '@/app/registry'
import { DataTable } from '@/components/DataTable'
import { ErrorBox, Loading, Panel, SearchBox } from '@/components/ui'
import { useMachineFull } from '../useMachine'

export default function Software({ machine }: { machine: Machine }) {
  const r = useMachineFull(machine.id)
  const [q, setQ] = useState('')
  const rows = useMemo(() => {
    const list: any[] = r.data?.inventory?.software ?? []
    const s = q.toLowerCase()
    return s ? list.filter((x) => `${x.name} ${x.publisher ?? ''} ${x.version ?? ''}`.toLowerCase().includes(s)) : list
  }, [r.data, q])
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data) return <Loading />
  return (
    <Panel
      flush
      title={`${rows.length} logiciel(s)`}
      actions={<SearchBox value={q} onChange={setQ} placeholder="Filtrer les logiciels" />}
    >
      <DataTable
        dense
        rows={rows}
        rowKey={(s) => `${s.name}|${s.version}|${s.source}`}
        columns={[
          { key: 'name', label: 'Nom', sortable: true },
          { key: 'version', label: 'Version', sortable: true, render: (s) => <span className="mono">{s.version || '—'}</span> },
          { key: 'publisher', label: 'Éditeur', sortable: true },
          { key: 'source', label: 'Source', sortable: true, render: (s) => <span className="muted">{s.source}</span> },
        ]}
      />
    </Panel>
  )
}
