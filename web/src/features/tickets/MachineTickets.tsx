import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import type { Machine } from '@/app/registry'
import { qs } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { useAuth } from '@/app/auth'
import { Button, ErrorBox, Panel } from '@/components/ui'
import { NewTicket } from './NewTicket'
import { TicketTable } from './TicketsPage'

export default function MachineTickets({ machine }: { machine: Machine }) {
  const { can } = useAuth()
  const nav = useNavigate()
  const [creating, setCreating] = useState(false)
  const r = useApi<any>(`/api/tickets${qs({ machine_id: machine.id, type: 'incident,request,change', status: 'all', per_page: 50 })}`)
  return (
    <Panel
      flush
      title="Tickets de la machine"
      actions={
        can('tickets.write') && (
          <Button icon="plus" onClick={() => setCreating(true)}>
            Ouvrir un incident
          </Button>
        )
      }
    >
      <ErrorBox error={r.error} />
      <TicketTable rows={r.data?.items ?? []} loading={r.loading} onOpen={(t) => nav(`/tickets/${t.id}`)} />
      {creating && <NewTicket type="incident" machineId={machine.id} onClose={() => setCreating(false)} onCreated={(t) => nav(`/tickets/${t.id}`)} />}
    </Panel>
  )
}
