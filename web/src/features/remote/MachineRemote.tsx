import { useState } from 'react'
import type { Machine } from '@/app/registry'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { JobOutput } from '@/components/JobOutput'
import { Badge, Button, CopyText, ErrorBox, Field, KV, Loading, Modal, Notice, Panel, Textarea, useAction } from '@/components/ui'

export default function MachineRemote({ machine }: { machine: Machine }) {
  const { can } = useAuth()
  const r = useApi<any>(`/api/machines/${machine.id}/remote`)
  const [reason, setReason] = useState('')
  const [session, setSession] = useState<any>(null)
  const [ask, setAsk] = useState(false)
  const [setupJob, setSetupJob] = useState<string | null>(null)
  const { run, busy } = useAction()
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data) return <Loading />
  const s = r.data
  const use = can('remote.use')

  return (
    <div className="grid-2">
      <Panel title="Prise en main à distance (RustDesk)">
        <div className="stack">
          {!s.enabled && <Notice tone="warn">La prise en main n’est pas configurée sur le serveur. Un administrateur doit renseigner le serveur RustDesk dans Prise en main › Réglages.</Notice>}
          <KV
            items={[
              ['Client RustDesk', s.installed ? <Badge tone="ok">Installé</Badge> : <Badge>Non installé</Badge>],
              ['Identifiant', s.rustdesk_id ? <span className="mono">{s.rustdesk_id}</span> : '—'],
              ['Configuré le', dateTime(s.configured_at)],
              ['Accord de l’utilisateur', 'Non demandé : logo Régie affiché pendant la connexion (Windows)'],
            ]}
          />
          {use && s.enabled && (
            <div className="row">
              {s.rustdesk_id ? (
                <Button variant="primary" icon="remote" disabled={!machine.online} onClick={() => setAsk(true)}>
                  Prendre la main
                </Button>
              ) : null}
              <Button
                busy={busy}
                disabled={!machine.online}
                onClick={() => run(async () => setSetupJob((await api.post(`/api/machines/${machine.id}/remote/setup`)).job_id))}
              >
                {s.installed ? 'Reconfigurer RustDesk' : 'Installer et configurer RustDesk'}
              </Button>
            </div>
          )}
          {setupJob && <JobOutput jobId={setupJob} compact />}
        </div>
      </Panel>
      <Panel flush title="Dernières sessions">
        <table className="table table-dense">
          <thead>
            <tr>
              <th>Date</th>
              <th>Opérateur</th>
              <th>Motif</th>
            </tr>
          </thead>
          <tbody>
            {(s.sessions ?? []).map((x: any, i: number) => (
              <tr key={i}>
                <td>{dateTime(x.started_at)}</td>
                <td>{x.username}</td>
                <td>{x.reason}</td>
              </tr>
            ))}
            {!s.sessions?.length && (
              <tr>
                <td colSpan={3} className="table-empty">
                  Aucune session.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </Panel>

      {ask && !session && (
        <Modal
          title={`Prendre la main sur ${machine.hostname}`}
          onClose={() => setAsk(false)}
          footer={
            <>
              <Button variant="ghost" onClick={() => setAsk(false)}>
                Annuler
              </Button>
              <Button
                variant="primary"
                busy={busy}
                disabled={reason.trim().length < 3}
                onClick={() =>
                  run(async () => {
                    const x = await api.post(`/api/machines/${machine.id}/remote/session`, { reason })
                    setSession(x)
                    r.reload()
                    window.location.href = x.uri
                  })
                }
              >
                Ouvrir RustDesk
              </Button>
            </>
          }
        >
          <div className="stack">
            <Field label="Motif de l’intervention" hint="Obligatoire, enregistré dans le journal d’audit.">
              <Textarea value={reason} onChange={(e) => setReason(e.target.value)} autoFocus placeholder="Ex. ticket 1234 : imprimante qui ne répond plus" />
            </Field>
            <Notice>
              La connexion s’établit sans demande d’accord. Sous Windows, un logo Régie « Prise de main en cours » reste affiché dans le coin de l’écran de l’utilisateur pendant toute la session, et la session est inscrite au journal d’audit. Les utilisateurs doivent être informés de cette possibilité (CCT n°81, RGPD).
            </Notice>
          </div>
        </Modal>
      )}
      {session && (
        <Modal
          title="Session prête"
          onClose={() => {
            setSession(null)
            setAsk(false)
            setReason('')
          }}
        >
          <div className="stack">
            <p>Le client RustDesk de votre poste devrait s’ouvrir. Sinon, connectez-vous manuellement :</p>
            <Field label="Identifiant">
              <CopyText text={session.rustdesk_id} />
            </Field>
            <Field label="Mot de passe à usage unique">
              <CopyText text={session.password} />
            </Field>
            <p className="muted small">
              Votre client doit utiliser le serveur d’ID <span className="mono">{session.id_server}</span> et la clé du serveur (voir Prise en main › Configuration du client).
            </p>
            <Button onClick={() => (window.location.href = session.uri)}>Relancer RustDesk</Button>
          </div>
        </Modal>
      )}
    </div>
  )
}
