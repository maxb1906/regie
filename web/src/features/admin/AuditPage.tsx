import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, qs, type Paged } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { DataTable, Pager } from '@/components/DataTable'
import { Button, ErrorBox, Input, Modal, Notice, PageHeader, Panel, SearchBox, useAction } from '@/components/ui'

export interface AuditEntry {
  id: number
  ts: string
  user_id?: string
  username: string
  ip: string
  action: string
  target: string
  machine_id?: string | null
  detail: any
  prev_hash: string
  hash: string
}

export function AuditTable({ rows, showMachine = true }: { rows: AuditEntry[]; showMachine?: boolean }) {
  const [open, setOpen] = useState<AuditEntry | null>(null)
  return (
    <>
      <DataTable
        dense
        rows={rows}
        rowKey={(e) => String(e.id)}
        onRowClick={setOpen}
        empty="Aucune entrée."
        columns={[
          { key: 'ts', label: 'Date', render: (e) => <span style={{ whiteSpace: 'nowrap' }}>{dateTime(e.ts)}</span> },
          { key: 'username', label: 'Auteur', render: (e) => e.username || <span className="muted">système</span> },
          { key: 'action', label: 'Action', render: (e) => <span className="mono small">{e.action}</span> },
          { key: 'target', label: 'Cible', render: (e) => <span className="small">{e.target}</span> },
          ...(showMachine
            ? [
                {
                  key: 'machine',
                  label: 'Machine',
                  render: (e: AuditEntry) =>
                    e.machine_id ? (
                      <Link className="link small" to={`/machines/${e.machine_id}`} onClick={(ev) => ev.stopPropagation()}>
                        voir
                      </Link>
                    ) : (
                      ''
                    ),
                },
              ]
            : []),
          { key: 'ip', label: 'Adresse', render: (e) => <span className="mono small muted">{e.ip}</span> },
        ]}
      />
      {open && (
        <Modal title={`Entrée n° ${open.id}`} size="lg" onClose={() => setOpen(null)}>
          <div className="stack">
            <pre className="console small">{JSON.stringify(open.detail ?? {}, null, 2)}</pre>
            <p className="muted small mono" style={{ wordBreak: 'break-all' }}>
              Empreinte {open.hash}
              <br />
              Précédente {open.prev_hash}
            </p>
          </div>
        </Modal>
      )}
    </>
  )
}

export default function AuditPage() {
  const [q, setQ] = useState('')
  const [username, setUsername] = useState('')
  const [action, setAction] = useState('')
  const dq = useDebounced(q)
  const du = useDebounced(username)
  const da = useDebounced(action)
  const [page, setPage] = useState(1)
  const [verify, setVerify] = useState<any>(null)
  const { run, busy } = useAction()
  const filters = { q: dq, username: du, action: da }
  const r = useApi<Paged<AuditEntry>>(`/api/audit${qs({ ...filters, page, per_page: 100 })}`)
  return (
    <div className="page">
      <PageHeader
        title="Journal d’audit"
        subtitle="Chaque action sensible est enregistrée et chaînée par empreinte : toute modification ou suppression d’une entrée est détectable."
        actions={
          <>
            <Button busy={busy} icon="check" onClick={() => run(async () => setVerify(await api.post('/api/audit/verify')))}>
              Vérifier l’intégrité
            </Button>
            <a className="btn" href={`/api/audit/export.csv${qs(filters)}`}>
              Exporter en CSV
            </a>
          </>
        }
      />
      {verify && <Notice tone={verify.ok ? 'ok' : 'bad'}>{verify.ok ? `Chaîne intacte : ${verify.checked.toLocaleString('fr-FR')} entrées vérifiées.` : `${verify.message} (entrée n° ${verify.broken_at})`}</Notice>}
      <Panel flush>
        <div className="panel-body toolbar">
          <SearchBox value={q} onChange={(v) => { setQ(v); setPage(1) }} placeholder="Cible ou détail" />
          <Input value={username} onChange={(e) => { setUsername(e.target.value); setPage(1) }} placeholder="Auteur" style={{ width: 160 }} aria-label="Auteur" />
          <Input value={action} onChange={(e) => { setAction(e.target.value); setPage(1) }} placeholder="Action (ex. remote.)" style={{ width: 200 }} aria-label="Action" />
        </div>
        <ErrorBox error={r.error} />
        <AuditTable rows={r.data?.items ?? []} />
        {r.data && <Pager page={page} perPage={100} total={r.data.total} onPage={setPage} />}
      </Panel>
    </div>
  )
}
