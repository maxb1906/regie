import { useState } from 'react'
import { api } from '@/lib/api'
import { JobOutput } from '@/components/JobOutput'
import { Badge, Button, Field, Modal, Select, useAction } from '@/components/ui'
import type { Targets } from '@/components/TargetPicker'

export const categoryLabel: Record<string, string> = {
  security: 'Sécurité',
  critical: 'Critique',
  feature: 'Fonctionnalité',
  driver: 'Pilote',
  thirdparty: 'Application tierce',
  other: 'Autre',
}

export function Decision({ d }: { d: string }) {
  if (d === 'approved') return <Badge tone="ok">Approuvée</Badge>
  if (d === 'declined') return <Badge tone="bad">Refusée</Badge>
  return <Badge>À décider</Badge>
}

export const rebootOptions = [
  { value: 'if_required', label: 'Redémarrer si nécessaire (préavis de 2 min)' },
  { value: 'never', label: 'Ne jamais redémarrer' },
  { value: 'always', label: 'Toujours redémarrer' },
]

/** Installation immédiate : ids vides = toutes les mises à jour approuvées. */
export function InstallModal({ targets, ids, label, onClose }: { targets: Targets; ids?: string[]; label: string; onClose: () => void }) {
  const [reboot, setReboot] = useState('if_required')
  const [jobs, setJobs] = useState<string[] | null>(null)
  const { run, busy } = useAction()
  return (
    <Modal
      title="Installer des mises à jour"
      size="lg"
      onClose={onClose}
      footer={
        jobs ? (
          <Button variant="primary" onClick={onClose}>
            Fermer
          </Button>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>
              Annuler
            </Button>
            <Button variant="primary" busy={busy} onClick={() => run(async () => setJobs((await api.post('/api/patches/install', { targets, ids: ids ?? [], reboot })).job_ids ?? []))}>
              Lancer l’installation
            </Button>
          </>
        )
      }
    >
      {jobs ? (
        jobs.length ? (
          <div className="stack">
            {jobs.map((j) => (
              <JobOutput key={j} jobId={j} compact />
            ))}
          </div>
        ) : (
          <p>Aucune mise à jour approuvée à installer sur ces machines.</p>
        )
      ) : (
        <div className="stack">
          <p>{label}</p>
          <Field label="Redémarrage">
            <Select value={reboot} onChange={(e) => setReboot(e.target.value)} options={rebootOptions} />
          </Field>
          <p className="muted small">Les machines hors ligne installeront à leur reconnexion (pendant 7 jours). Une nouvelle recherche est lancée automatiquement après l’installation.</p>
        </div>
      )}
    </Modal>
  )
}
