import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { Button, Field, Input, Modal, Select, Textarea, useAction } from '@/components/ui'
import { CIPicker, ContactPicker, impactOptions, priorityLabel, urgencyOptions, useTicketUsers } from '@/components/itsm'

/** Création d'un incident, d'une demande ou d'un changement normal / urgent. */
export function NewTicket({ type: initialType, ciId, requesterId, machineId, onClose, onCreated }: {
  type?: string
  ciId?: string | null
  requesterId?: string | null
  machineId?: string
  onClose: () => void
  onCreated: (t: any) => void
}) {
  const settings = useApi<any>('/api/tickets/settings')
  const queues = useApi<any[]>('/api/tickets/queues')
  const users = useTicketUsers()
  const [type, setType] = useState(initialType ?? 'incident')
  const [v, setV] = useState<any>({ title: '', description: '', impact: '3', urgency: '3', category: '', queue_id: '', assignee_id: '', change_type: 'normal', risk: 'medium', justification: '', impl_plan: '', backout_plan: '', test_plan: '', planned_start: '', planned_end: '' })
  const [requester, setRequester] = useState<{ id: string; name: string } | null>(null)
  const [cis, setCis] = useState<{ id: string; name: string }[]>([])
  const { run, busy } = useAction()
  const set = (k: string, x: any) => setV((o: any) => ({ ...o, [k]: x }))

  useEffect(() => {
    if (ciId) api.get(`/api/cmdb/cis/${ciId}`).then((r) => setCis([{ id: r.ci.id, name: r.ci.name }])).catch(() => {})
    if (requesterId) api.get(`/api/cmdb/contacts/${requesterId}`).then((r) => setRequester({ id: r.contact.id, name: r.contact.name })).catch(() => {})
  }, [ciId, requesterId])

  const prio = settings.data?.matrix?.[Number(v.impact) - 1]?.[Number(v.urgency) - 1]
  const isChange = type === 'change'

  const submit = () =>
    run(async () => {
      const body: any = {
        type,
        title: v.title,
        description: v.description,
        impact: Number(v.impact),
        urgency: Number(v.urgency),
        category: v.category,
        requester_contact_id: requester?.id ?? null,
        queue_id: v.queue_id || null,
        assignee_id: v.assignee_id || null,
        ci_ids: cis.map((c) => c.id),
        machine_ids: machineId ? [machineId] : [],
      }
      if (isChange) {
        Object.assign(body, {
          change_type: v.change_type,
          risk: v.risk,
          justification: v.justification,
          impl_plan: v.impl_plan,
          backout_plan: v.backout_plan,
          test_plan: v.test_plan,
          planned_start: v.planned_start ? new Date(v.planned_start).toISOString() : null,
          planned_end: v.planned_end ? new Date(v.planned_end).toISOString() : null,
        })
      }
      const t = await api.post('/api/tickets', body)
      onCreated(t)
      onClose()
    }, 'Ticket créé')

  return (
    <Modal
      title="Nouveau ticket"
      size="lg"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={!v.title.trim()} onClick={submit}>
            Créer
          </Button>
        </>
      }
    >
      <div className="form-grid">
        <Field label="Type">
          <Select
            value={type}
            onChange={(e) => setType(e.target.value)}
            options={[
              { value: 'incident', label: 'Incident — quelque chose ne fonctionne pas' },
              { value: 'request', label: 'Demande — besoin d’un service' },
              { value: 'change', label: 'Changement — modification planifiée' },
            ]}
          />
        </Field>
        <Field label="Catégorie">
          <Select value={v.category} onChange={(e) => set('category', e.target.value)} options={[{ value: '', label: '—' }, ...(settings.data?.categories ?? []).map((c: string) => ({ value: c, label: c }))]} />
        </Field>
        <Field label="Titre" wide>
          <Input value={v.title} onChange={(e) => set('title', e.target.value)} autoFocus maxLength={200} />
        </Field>
        <Field label="Description" wide>
          <Textarea rows={5} value={v.description} onChange={(e) => set('description', e.target.value)} />
        </Field>
        {!isChange && (
          <>
            <Field label="Impact">
              <Select value={v.impact} onChange={(e) => set('impact', e.target.value)} options={impactOptions} />
            </Field>
            <Field label="Urgence" hint={prio ? `Priorité calculée : ${priorityLabel[prio]}` : undefined}>
              <Select value={v.urgency} onChange={(e) => set('urgency', e.target.value)} options={urgencyOptions} />
            </Field>
            <Field label="Demandeur">
              <ContactPicker value={requester} onChange={setRequester} />
            </Field>
          </>
        )}
        {isChange && (
          <>
            <Field label="Type de changement">
              <Select
                value={v.change_type}
                onChange={(e) => set('change_type', e.target.value)}
                options={[
                  { value: 'normal', label: 'Normal — évalué par le CAB' },
                  { value: 'emergency', label: 'Urgent — CAB d’urgence, gel ignoré' },
                ]}
              />
            </Field>
            <Field label="Risque">
              <Select value={v.risk} onChange={(e) => set('risk', e.target.value)} options={[{ value: 'low', label: 'Faible' }, { value: 'medium', label: 'Moyen' }, { value: 'high', label: 'Élevé' }]} />
            </Field>
            <Field label="Début prévu">
              <Input type="datetime-local" value={v.planned_start} onChange={(e) => set('planned_start', e.target.value)} />
            </Field>
            <Field label="Fin prévue">
              <Input type="datetime-local" value={v.planned_end} onChange={(e) => set('planned_end', e.target.value)} />
            </Field>
            <Field label="Justification" wide>
              <Textarea value={v.justification} onChange={(e) => set('justification', e.target.value)} />
            </Field>
            <Field label="Plan de mise en œuvre" wide>
              <Textarea value={v.impl_plan} onChange={(e) => set('impl_plan', e.target.value)} />
            </Field>
            <Field label="Plan de retour arrière" wide>
              <Textarea value={v.backout_plan} onChange={(e) => set('backout_plan', e.target.value)} />
            </Field>
            <Field label="Plan de test" wide>
              <Textarea value={v.test_plan} onChange={(e) => set('test_plan', e.target.value)} />
            </Field>
          </>
        )}
        <Field label="File">
          <Select value={v.queue_id} onChange={(e) => set('queue_id', e.target.value)} options={[{ value: '', label: 'File par défaut' }, ...(queues.data ?? []).map((q) => ({ value: q.id, label: q.name }))]} />
        </Field>
        <Field label="Assigné à">
          <Select
            value={v.assignee_id}
            onChange={(e) => set('assignee_id', e.target.value)}
            options={[{ value: '', label: 'Personne' }, ...(users.data ?? []).filter((u: any) => u.can_assign).map((u: any) => ({ value: u.id, label: u.display_name || u.username }))]}
          />
        </Field>
        <Field label="CI concernés" wide>
          <div className="stack">
            {cis.length > 0 && (
              <div className="chips">
                {cis.map((c) => (
                  <span key={c.id} className="chip">
                    {c.name}
                    <button type="button" className="icon-btn" aria-label="Retirer" onClick={() => setCis(cis.filter((x) => x.id !== c.id))}>
                      ×
                    </button>
                  </span>
                ))}
              </div>
            )}
            <CIPicker value={null} exclude={cis.map((c) => c.id)} onChange={(c) => c && setCis([...cis, c])} />
          </div>
        </Field>
      </div>
    </Modal>
  )
}
