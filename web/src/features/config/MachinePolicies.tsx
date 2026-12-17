import { useState } from 'react'
import type { Machine } from '@/app/registry'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Badge, Button, Confirm, CopyText, Empty, ErrorBox, KV, Loading, Modal, Panel, useAction } from '@/components/ui'
import { providers } from './providers'

function LapsPanel({ machine }: { machine: Machine }) {
  const { can } = useAuth()
  const [confirm, setConfirm] = useState(false)
  const [secret, setSecret] = useState<any>(null)
  const { run, busy } = useAction()
  return (
    <Panel title="Mot de passe administrateur local">
      <div className="stack">
        <p className="muted">Mot de passe unique géré par Régie (LAPS). Sa consultation est enregistrée dans le journal d’audit.</p>
        <div className="row">
          {can('laps.read') && (
            <Button icon="key" onClick={() => setConfirm(true)}>
              Afficher le mot de passe
            </Button>
          )}
          {can('config.apply') && (
            <Button busy={busy} disabled={!machine.online} onClick={() => run(() => api.post(`/api/machines/${machine.id}/laps/rotate`), 'Rotation demandée')}>
              Changer maintenant
            </Button>
          )}
        </div>
      </div>
      {confirm && (
        <Confirm
          title="Afficher le mot de passe administrateur"
          confirmLabel="Afficher"
          onClose={() => setConfirm(false)}
          onConfirm={async () => setSecret(await api.post(`/api/machines/${machine.id}/laps/reveal`))}
        >
          Cette consultation sera tracée à votre nom dans le journal d’audit.
        </Confirm>
      )}
      {secret && (
        <Modal title={`Compte ${secret.account}`} size="sm" onClose={() => setSecret(null)}>
          <div className="stack">
            <CopyText text={secret.password} />
            <p className="muted small">Défini le {dateTime(secret.rotated_at)}. Pensez à le faire tourner après usage.</p>
          </div>
        </Modal>
      )}
    </Panel>
  )
}

export default function MachinePolicies({ machine }: { machine: Machine }) {
  const r = useApi<any[]>(`/api/machines/${machine.id}/policies`)
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data) return <Loading />
  return (
    <div className="grid-2">
      <Panel title="Politiques appliquées">
        {r.data.length === 0 ? (
          <Empty title="Aucune politique">Aucune politique ne cible cette machine, ou l’agent n’a pas encore envoyé son rapport.</Empty>
        ) : (
          <div className="stack">
            {r.data.map((c) => (
              <div key={c.policy_id} className="stack" style={{ gap: 6 }}>
                <div className="row">
                  <strong>{c.policy_name}</strong>
                  {c.compliant ? <Badge tone="ok">Conforme</Badge> : <Badge tone="bad">Non conforme</Badge>}
                  <span className="muted small">{dateTime(c.updated_at)}</span>
                </div>
                <KV
                  items={(c.results ?? []).map((x: any) => [
                    `${providers[x.provider]?.label ?? x.provider}${x.id ? ` ${x.id}` : ''}`,
                    x.error ? <span style={{ color: 'var(--alarme)' }}>{x.error}</span> : x.compliant ? (x.changed ? 'Corrigé' : 'Conforme') : 'Écart',
                  ])}
                />
              </div>
            ))}
          </div>
        )}
      </Panel>
      <LapsPanel machine={machine} />
    </div>
  )
}
