import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Button, Field, Modal, Notice, Select, useAction } from '@/components/ui'
import { oemActions, runOEM, type OEMAction, type OEMTargets } from './common'

/** Action pilotes et BIOS sur une sélection ou un groupe. */
export function OEMModal({ targets, title, onClose }: { targets: OEMTargets; title: string; onClose: () => void }) {
  const [action, setAction] = useState<OEMAction>('scan')
  const [res, setRes] = useState<any>(null)
  const { run, busy } = useAction()
  return (
    <Modal
      title={`Pilotes et BIOS — ${title}`}
      onClose={onClose}
      footer={
        res ? (
          <Button onClick={onClose}>Fermer</Button>
        ) : (
          <>
            <Button onClick={onClose}>Annuler</Button>
            <Button variant="primary" busy={busy} onClick={() => run(async () => setRes(await runOEM(action, targets)))}>Lancer</Button>
          </>
        )
      }
    >
      {res ? (
        <Notice tone="ok">
          Demandé sur {res.machines} poste(s) Windows{res.skipped > 0 ? ` (${res.skipped} autre(s) ignoré(s))` : ''}. <Link to={`/jobs/${res.job_id}`}>Suivre le job</Link>
        </Notice>
      ) : (
        <div className="stack">
          <Field label="Action">
            <Select value={action} onChange={(e) => setAction(e.target.value as OEMAction)} options={Object.entries(oemActions).map(([value, label]) => ({ value, label }))} />
          </Field>
          <Notice>Seuls les postes Windows Dell, HP et Lenovo sont concernés. Aucun redémarrage n’est forcé ; le résultat de chaque poste apparaît dans son onglet « Pilotes et BIOS ».</Notice>
        </div>
      )}
    </Modal>
  )
}
