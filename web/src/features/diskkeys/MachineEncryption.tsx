// Onglet « Chiffrement » d'une machine (1.5) : état BitLocker / FileVault,
// clés de récupération séquestrées (consultation auditée), activation.
import { useState } from 'react'
import type { Machine } from '@/app/registry'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Confirm, CopyText, Empty, ErrorBox, Loading, Modal, Notice, Panel, useAction } from '@/components/ui'

const statusLabel: Record<string, [string, 'ok' | 'warn' | 'bad' | 'muted']> = {
  FullyEncrypted: ['Chiffré', 'ok'],
  On: ['Chiffré', 'ok'],
  EncryptionInProgress: ['Chiffrement en cours', 'warn'],
  DecryptionInProgress: ['Déchiffrement en cours', 'warn'],
  Deferred: ['Activation à la prochaine session', 'warn'],
  FullyDecrypted: ['Non chiffré', 'bad'],
  Off: ['Non chiffré', 'bad'],
}

export default function MachineEncryption({ machine }: { machine: Machine }) {
  const { can } = useAuth()
  const r = useApi<any>(`/api/machines/${machine.id}/diskkeys`, { interval: 30000 })
  const { run, busy } = useAction()
  const [ask, setAsk] = useState<any>(null)
  const [secret, setSecret] = useState<any>(null)
  const [enable, setEnable] = useState(false)
  if (r.error) return <ErrorBox error={r.error} onRetry={r.reload} />
  if (!r.data) return <Loading />
  const d = r.data
  const tech = machine.os === 'darwin' ? 'FileVault' : 'BitLocker'
  const covered = machine.os === 'windows' || machine.os === 'darwin'
  const sys = (d.volumes ?? []).find((v: any) => v.kind === 'OperatingSystem') ?? d.volumes?.[0]
  const encrypted = sys && ['FullyEncrypted', 'On', 'EncryptionInProgress', 'Deferred'].includes(sys.status)
  return (
    <div className="stack">
      <Panel
        title={`Chiffrement du disque (${tech})`}
        actions={
          covered &&
          can('config.apply') && (
            <>
              <Button icon="refresh" busy={busy} disabled={!machine.online} onClick={() => run(() => api.post(`/api/machines/${machine.id}/diskkeys/collect`), 'Relevé demandé')}>
                Relever maintenant
              </Button>
              {!encrypted && (
                <Button variant="primary" icon="lock" disabled={!machine.online} onClick={() => setEnable(true)}>
                  Activer {tech}
                </Button>
              )}
            </>
          )
        }
      >
        {!covered ? (
          <Empty title="Non couvert">Le séquestre des clés couvre BitLocker (Windows) et FileVault (macOS).</Empty>
        ) : !d.reported_at ? (
          <Empty title="Pas encore de rapport">L’agent envoie l’état du chiffrement chaque jour (agent 1.5 ou plus récent).</Empty>
        ) : (
          <div className="stack">
            <span className="muted small">Dernier rapport {ago(d.reported_at)}</span>
            {d.error && <Notice tone="warn">Dernière collecte en échec : {d.error}</Notice>}
            {d.supported === false && <Notice>Chiffrement non disponible sur ce système (édition Famille ?).</Notice>}
            <DataTable
              dense
              rows={d.volumes}
              rowKey={(v: any) => v.mount}
              empty="Aucun volume."
              columns={[
                { key: 'mount', label: 'Volume', render: (v: any) => <span className="mono">{v.mount}</span> },
                { key: 'kind', label: 'Type', render: (v: any) => (v.kind === 'OperatingSystem' ? 'Système' : v.kind === 'Data' ? 'Données' : v.kind || '—') },
                {
                  key: 'status',
                  label: 'État',
                  render: (v: any) => {
                    const [l, t] = statusLabel[v.status] ?? [v.status, 'muted']
                    return (
                      <Badge tone={t}>
                        {l}
                        {v.status.endsWith('InProgress') && ` ${Math.round(v.percent)} %`}
                      </Badge>
                    )
                  },
                },
                { key: 'method', label: 'Méthode', render: (v: any) => <span className="small">{v.method || '—'}</span> },
                { key: 'protection', label: 'Protection', render: (v: any) => (v.protection === 'On' ? <Badge tone="ok">active</Badge> : <Badge tone="warn">suspendue</Badge>) },
              ]}
            />
          </div>
        )}
      </Panel>
      {covered && (
        <Panel title="Clés de récupération" flush>
          <div className="panel-body muted small">Chiffrées sur le serveur. Chaque consultation est enregistrée à votre nom dans le journal d’audit ; une clé remplacée reste consultable 90 jours.</div>
          <DataTable
            dense
            rows={d.keys}
            rowKey={(k: any) => k.id}
            empty="Aucune clé séquestrée."
            columns={[
              { key: 'mount', label: 'Volume', render: (k: any) => <span className="mono">{k.mount}</span> },
              { key: 'key_id', label: 'Identifiant', render: (k: any) => <span className="mono small">{k.key_id}</span> },
              { key: 'first_seen', label: 'Reçue', render: (k: any) => dateTime(k.first_seen) },
              { key: 'state', label: 'État', render: (k: any) => (k.retired_at ? <Badge tone="muted">remplacée le {dateTime(k.retired_at)}</Badge> : <Badge tone="ok">en vigueur</Badge>) },
              ...(can('diskkeys.read')
                ? [
                    {
                      key: 'show',
                      label: '',
                      render: (k: any) => (
                        <Button icon="key" onClick={() => setAsk(k)}>
                          Afficher
                        </Button>
                      ),
                    },
                  ]
                : []),
            ]}
          />
        </Panel>
      )}
      {ask && (
        <Confirm
          title="Afficher la clé de récupération"
          confirmLabel="Afficher"
          onClose={() => setAsk(null)}
          onConfirm={async () => setSecret(await api.post(`/api/machines/${machine.id}/diskkeys/${ask.id}/reveal`))}
        >
          Cette consultation sera tracée à votre nom dans le journal d’audit.
        </Confirm>
      )}
      {secret && (
        <Modal title={`Clé de récupération ${secret.mount}`} size="sm" onClose={() => setSecret(null)}>
          <div className="stack">
            <CopyText text={secret.password} />
            <p className="muted small">Identifiant {secret.key_id}. À communiquer à l’utilisateur uniquement s’il est bloqué au démarrage.</p>
          </div>
        </Modal>
      )}
      {enable && (
        <Confirm
          title={`Activer ${tech}`}
          confirmLabel="Activer"
          onClose={() => setEnable(false)}
          onConfirm={async () => {
            await api.post(`/api/machines/${machine.id}/diskkeys/enable`)
            r.reload()
          }}
        >
          {machine.os === 'darwin'
            ? 'FileVault s’activera à la prochaine ouverture de session de l’utilisateur ; la clé personnelle sera alors envoyée au serveur.'
            : 'Le volume système sera chiffré en XTS-AES 256 (espace utilisé, puce TPM requise). Le poste reste utilisable pendant le chiffrement ; la clé de récupération est envoyée au serveur.'}
        </Confirm>
      )}
    </div>
  )
}
