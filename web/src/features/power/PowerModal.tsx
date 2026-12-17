import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '@/lib/api'
import { Button, Field, Input, Modal, Notice, Select, useAction } from '@/components/ui'

export interface PowerTargets {
  machine_ids?: string[]
  group_ids?: string[]
}

const actions = [
  { value: 'wake', label: 'Réveiller (Wake-on-LAN)' },
  { value: 'reboot', label: 'Redémarrer' },
  { value: 'shutdown', label: 'Éteindre' },
]

/** Réveil, redémarrage ou arrêt d'une machine, d'une sélection ou d'un groupe. */
export function PowerModal({ targets, title, onClose, initial = 'reboot' }: { targets: PowerTargets; title: string; onClose: () => void; initial?: string }) {
  const [action, setAction] = useState(initial)
  const [delay, setDelay] = useState(60)
  const [message, setMessage] = useState('')
  const [res, setRes] = useState<any>(null)
  const { run, busy } = useAction()
  const go = () =>
    run(async () => {
      setRes({ action, ...(await api.post<any>('/api/power', { action, targets, delay_seconds: delay, message })) })
    })
  return (
    <Modal
      title={`Alimentation — ${title}`}
      onClose={onClose}
      footer={
        res ? (
          <Button onClick={onClose}>Fermer</Button>
        ) : (
          <>
            <Button onClick={onClose}>Annuler</Button>
            <Button variant={action === 'wake' ? 'primary' : 'danger'} icon="power" busy={busy} onClick={go}>
              {actions.find((a) => a.value === action)?.label.replace(' (Wake-on-LAN)', '')}
            </Button>
          </>
        )
      }
    >
      {res ? (
        <PowerResult res={res} />
      ) : (
        <div className="stack">
          <Field label="Action">
            <Select value={action} onChange={(e) => setAction(e.target.value)} options={actions} />
          </Field>
          {action === 'wake' ? (
            <Notice>
              Le serveur diffuse le paquet magique et le fait relayer par une machine en ligne du même sous-réseau. Le réveil doit être activé dans le BIOS et sur la carte réseau ; les machines déjà en ligne sont ignorées.
            </Notice>
          ) : (
            <>
              <Field label="Délai avant l’action (secondes)" hint="0 à 3600. L’utilisateur connecté voit l’avertissement de Windows pendant ce délai.">
                <Input type="number" min={0} max={3600} value={delay} onChange={(e) => setDelay(Math.max(0, Math.min(3600, Number(e.target.value))))} />
              </Field>
              <Field label="Message affiché à l’utilisateur (facultatif)">
                <Input value={message} maxLength={200} onChange={(e) => setMessage(e.target.value)} placeholder="Ex. : redémarrage pour terminer les mises à jour" />
              </Field>
              <Notice tone="warn">Les machines hors ligne ne recevront pas l’ordre si elles ne se reconnectent pas dans les 15 minutes. Les documents non enregistrés seront perdus.</Notice>
            </>
          )}
        </div>
      )}
    </Modal>
  )
}

function PowerResult({ res }: { res: any }) {
  if (res.action !== 'wake') {
    return (
      <Notice tone="ok">
        Ordre envoyé à {res.machines} machine(s). <Link to={`/jobs/${res.job_id}`}>Suivre le job</Link>
      </Notice>
    )
  }
  return (
    <div className="stack">
      <Notice tone={res.sent > 0 || res.relays.length > 0 ? 'ok' : 'warn'}>
        {res.sent} paquet(s) magique(s) diffusé(s) par le serveur
        {res.relays.length > 0 ? `, relayés par ${res.relays.join(', ')}` : ', aucun relais disponible dans le sous-réseau'}.
      </Notice>
      {res.already_online.length > 0 && <p className="muted small">Déjà en ligne : {res.already_online.join(', ')}</p>}
      {res.without_mac.length > 0 && <Notice tone="warn">Adresse MAC inconnue (inventaire absent) : {res.without_mac.join(', ')}</Notice>}
    </div>
  )
}

/** Bouton « Alimentation » (droit power.use). */
export function PowerButton({ targets, title, label = 'Alimentation', initial }: { targets: PowerTargets; title: string; label?: string; initial?: string }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button icon="power" onClick={() => setOpen(true)}>
        {label}
      </Button>
      {open && <PowerModal targets={targets} title={title} initial={initial} onClose={() => setOpen(false)} />}
    </>
  )
}
