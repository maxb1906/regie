import { useEffect, useState } from 'react'
import { api, qs } from '@/lib/api'
import { Button, Field, Input, Modal, Select, useAction } from '@/components/ui'
import { relationLabels } from '@/components/itsm'

interface LinkFormProps {
  c: { source: string; target: string }
  names: [string, string]
  onClose: () => void
  onDone: () => void
}

/**
 * Sens suggéré par le type des deux appareils. `null` : pas encore de réponse.
 * '' : indécidable, ou suggestion indisponible (le formulaire reste utilisable).
 */
function useDirection(a: string, b: string, enabled: boolean): 'a' | 'b' | '' | null {
  const [up, setUp] = useState<'a' | 'b' | '' | null>(null)
  useEffect(() => {
    if (!enabled) return
    let live = true
    setUp(null)
    api
      .get<{ upstream: 'a' | 'b' | '' }>(`/api/cmdb/relations/direction${qs({ a, b })}`)
      .then((r) => live && setUp(r.upstream === 'a' || r.upstream === 'b' ? r.upstream : ''))
      .catch(() => live && setUp(''))
    return () => {
      live = false
    }
  }, [a, b, enabled])
  return up
}

function Phrase({ from, verb, to, unsure, onInvert }: { from: string; verb: string; to: string; unsure?: boolean; onInvert: () => void }) {
  return (
    <div className="topo-direction">
      <p className="topo-phrase" aria-live="polite">
        <strong>{from}</strong> {verb} <strong>{to}</strong>
      </p>
      <Button icon="refresh" onClick={onInvert}>
        Inverser
      </Button>
      {unsure && <p className="muted small">Le type des deux appareils ne suffit pas à deviner le sens : vérifiez la phrase.</p>}
    </div>
  )
}

/** Lien réseau tracé à la main (vue Physique). */
export function ManualLink({ c, names, onClose, onDone }: LinkFormProps) {
  const [v, setV] = useState({ a_port: '', b_port: '', note: '' })
  const [chosen, setChosen] = useState<'a' | 'b' | null>(null)
  const hint = useDirection(c.source, c.target, true)
  const { run, busy } = useAction()
  // Sans suggestion : le premier appareil cliqué est branché sur le second.
  const up = chosen ?? (hint || 'b')
  const upstream = up === 'a' ? c.source : c.target
  const create = async () => {
    const ok = await run(async () => (await api.post('/api/topology/links', { a_ci: c.source, b_ci: c.target, ...v, upstream_ci: upstream }), true), 'Lien créé')
    if (!ok) return
    onDone()
    onClose()
  }
  return (
    <Modal
      title="Nouveau lien réseau"
      size="sm"
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} onClick={create}>
          Créer le lien
        </Button>
      }
    >
      <div className="stack">
        <Phrase from={up === 'a' ? names[1] : names[0]} verb="branché sur" to={up === 'a' ? names[0] : names[1]} unsure={hint === '' && !chosen} onInvert={() => setChosen(up === 'a' ? 'b' : 'a')} />
        <Field label={`Port côté ${names[0]}`} hint="Facultatif">
          <Input value={v.a_port} onChange={(e) => setV({ ...v, a_port: e.target.value })} placeholder="Gi1/0/24" className="input mono" />
        </Field>
        <Field label={`Port côté ${names[1]}`} hint="Facultatif">
          <Input value={v.b_port} onChange={(e) => setV({ ...v, b_port: e.target.value })} className="input mono" />
        </Field>
        <Field label="Note">
          <Input value={v.note} onChange={(e) => setV({ ...v, note: e.target.value })} />
        </Field>
      </div>
    </Modal>
  )
}

const relationChoices = ['depends_on', 'hosts', 'connected_to', 'installed_on', 'located_in']

/** Relation de la CMDB (vue Services). La suggestion de sens ne vaut que pour « branché sur ». */
export function RelationLink({ c, names, onClose, onDone }: LinkFormProps) {
  const [type, setType] = useState('depends_on')
  const [chosen, setChosen] = useState<boolean | null>(null)
  const plugged = type === 'connected_to'
  const hint = useDirection(c.source, c.target, plugged)
  const { run, busy } = useAction()
  const reverse = chosen ?? (plugged && hint === 'a')
  const [a, b] = reverse ? [c.target, c.source] : [c.source, c.target]
  const [na, nb] = reverse ? [names[1], names[0]] : names
  const create = async () => {
    const ok = await run(async () => (await api.post('/api/cmdb/relations', { type, source_id: a, target_id: b }), true), 'Relation créée')
    if (!ok) return
    onDone()
    onClose()
  }
  return (
    <Modal
      title="Nouvelle relation"
      size="sm"
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} onClick={create}>
          Créer la relation
        </Button>
      }
    >
      <div className="stack">
        <Field label="Relation">
          <Select
            value={type}
            onChange={(e) => {
              setType(e.target.value)
              setChosen(null)
            }}
            options={relationChoices.map((t) => ({ value: t, label: relationLabels[t]?.[0] ?? t }))}
          />
        </Field>
        <Phrase from={na} verb={relationLabels[type]?.[0] ?? type} to={nb} unsure={plugged && hint === '' && chosen === null} onInvert={() => setChosen(!reverse)} />
      </div>
    </Modal>
  )
}
