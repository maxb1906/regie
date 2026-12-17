import { useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { bytes, dateTime, osLabel } from '@/lib/format'
import { DataTable } from '@/components/DataTable'
import { TargetPicker, targetsEmpty, type Targets } from '@/components/TargetPicker'
import { Badge, Button, Confirm, CopyText, ErrorBox, Field, IconButton, Input, KV, Modal, Notice, PageHeader, Panel, Select, Tabs, useAction } from '@/components/ui'

function Commands({ commands }: { commands: Record<string, string> }) {
  const [os, setOs] = useState<'windows' | 'linux' | 'macos' | 'manual'>('windows')
  const help: Record<string, string> = {
    windows: 'Dans une console PowerShell ouverte en administrateur :',
    linux: 'Dans un terminal (Debian, Ubuntu, RHEL, Fedora…) :',
    macos: 'Dans le Terminal, avec un compte administrateur :',
    manual: 'Si le binaire est déjà copié sur la machine :',
  }
  return (
    <div className="stack">
      <Tabs
        tabs={[
          { id: 'windows', label: 'Windows' },
          { id: 'linux', label: 'Linux' },
          { id: 'macos', label: 'macOS' },
          { id: 'manual', label: 'Manuel' },
        ]}
        value={os}
        onChange={setOs}
      />
      <p>{help[os]}</p>
      <CopyText text={commands[os]} />
    </div>
  )
}

function NewToken({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const groups = useApi<any[]>('/api/groups')
  const [f, setF] = useState({ description: '', group_id: '', max_uses: 10, expires_hours: 24 })
  const [created, setCreated] = useState<{ token: string; commands: Record<string, string> } | null>(null)
  const { run, busy } = useAction()
  return (
    <Modal
      title={created ? 'Jeton créé' : 'Nouveau jeton d’enrôlement'}
      onClose={onClose}
      size="lg"
      footer={
        created ? (
          <Button variant="primary" onClick={onClose}>
            Terminé
          </Button>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>
              Annuler
            </Button>
            <Button
              variant="primary"
              busy={busy}
              onClick={() =>
                run(async () => {
                  const r = await api.post('/api/enrollment-tokens', { ...f, group_id: f.group_id || null })
                  setCreated(r)
                  onCreated()
                })
              }
            >
              Créer le jeton
            </Button>
          </>
        )
      }
    >
      {created ? (
        <div className="stack">
          <Notice tone="warn">Ce jeton ne sera plus affiché. Copiez la commande maintenant ; si besoin, rangez le jeton dans votre gestionnaire de mots de passe.</Notice>
          <Field label="Jeton">
            <CopyText text={created.token} />
          </Field>
          <Commands commands={created.commands} />
        </div>
      ) : (
        <div className="form-grid">
          <Field label="Description" hint="Ex. « Postes de l’accueil » ou « Serveurs Proxmox »" wide>
            <Input value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} autoFocus />
          </Field>
          <Field label="Groupe d’arrivée" hint="Les machines enrôlées avec ce jeton y sont placées.">
            <Select value={f.group_id} onChange={(e) => setF({ ...f, group_id: e.target.value })} options={[{ value: '', label: 'Sans groupe' }, ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]} />
          </Field>
          <Field label="Nombre d’utilisations">
            <Input type="number" min={1} max={1000} value={f.max_uses} onChange={(e) => setF({ ...f, max_uses: Number(e.target.value) })} />
          </Field>
          <Field label="Validité (heures)" hint="90 jours maximum">
            <Input type="number" min={1} max={2160} value={f.expires_hours} onChange={(e) => setF({ ...f, expires_hours: Number(e.target.value) })} />
          </Field>
        </div>
      )}
    </Modal>
  )
}

function UpdateModal({ version, onClose }: { version: string; onClose: () => void }) {
  const [targets, setTargets] = useState<Targets>({ all: true })
  const [result, setResult] = useState<any>(null)
  const { run, busy } = useAction()
  return (
    <Modal
      title={`Mettre à jour les agents en ${version}`}
      onClose={onClose}
      footer={
        result ? (
          <Button variant="primary" onClick={onClose}>
            Fermer
          </Button>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>
              Annuler
            </Button>
            <Button variant="primary" busy={busy} disabled={targetsEmpty(targets)} onClick={() => run(async () => setResult(await api.post('/api/agents/update', targets)))}>
              Envoyer la mise à jour
            </Button>
          </>
        )
      }
    >
      {result ? (
        <Notice tone="ok">
          Mise à jour envoyée à {result.sent} agent(s). {result.skipped} ignoré(s) (déjà à jour, hors ligne ou binaire absent pour leur plateforme).
        </Notice>
      ) : (
        <div className="stack">
          <p>Seuls les agents en ligne reçoivent la mise à jour. Chacun vérifie la signature du binaire avant de le remplacer puis redémarre.</p>
          <TargetPicker value={targets} onChange={setTargets} />
        </div>
      )}
    </Modal>
  )
}

export default function AgentsPage() {
  const info = useApi<any>('/api/agents/install-info')
  const tokens = useApi<any[]>('/api/enrollment-tokens')
  const [create, setCreate] = useState(false)
  const [update, setUpdate] = useState(false)
  const [revoke, setRevoke] = useState<any>(null)
  const now = Date.now()

  return (
    <div className="page">
      <PageHeader
        title="Installer l’agent"
        subtitle="L’agent s’installe en service sur chaque machine et se connecte au serveur en TLS mutuel. Un jeton d’enrôlement autorise son premier contact."
        actions={
          <>
            {info.data?.agent_version && (
              <Button icon="upload" onClick={() => setUpdate(true)}>
                Mettre à jour les agents
              </Button>
            )}
            <Button variant="primary" icon="plus" onClick={() => setCreate(true)}>
              Nouveau jeton
            </Button>
          </>
        }
      />
      <ErrorBox error={info.error ?? tokens.error} />
      <div className="grid-2">
        <Panel title="Serveur">
          <KV
            items={[
              ['Adresse pour les agents', info.data && <span className="mono">{info.data.agent_url}</span>],
              ['Empreinte de l’autorité', info.data && <span className="mono small" style={{ wordBreak: 'break-all' }}>{info.data.ca_fingerprint}</span>],
              ['Version publiée', info.data?.agent_version || <span className="muted">aucune</span>],
              ['Agents connectés', info.data?.online],
            ]}
          />
        </Panel>
        <Panel title="Binaires disponibles">
          {info.data?.binaries?.length ? (
            <table className="table table-dense">
              <tbody>
                {info.data.binaries.map((b: any) => (
                  <tr key={b.os + b.arch}>
                    <td>
                      {osLabel[b.os] ?? b.os} {b.arch}
                    </td>
                    <td>{bytes(b.size)}</td>
                    <td>
                      <a className="link" href={`/download/agent/${b.os}/${b.arch}`}>
                        Télécharger
                      </a>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : (
            <Notice tone="warn">Aucun binaire d’agent publié sur le serveur. Copiez-les dans le dossier agents/ du répertoire de données (voir la documentation d’installation).</Notice>
          )}
        </Panel>
      </div>
      <Panel flush title="Jetons d’enrôlement">
        <DataTable
          rows={tokens.data ?? []}
          rowKey={(t) => t.id}
          empty="Aucun jeton. Créez-en un pour installer l’agent sur vos machines."
          columns={[
            {
              key: 'description',
              label: 'Jeton',
              render: (t) => (
                <div>
                  <div className="cell-main">{t.description || 'Sans description'}</div>
                  <div className="cell-sub mono">{t.hint}…</div>
                </div>
              ),
            },
            { key: 'group_name', label: 'Groupe', render: (t) => t.group_name ?? <span className="muted">—</span> },
            { key: 'uses', label: 'Utilisations', render: (t) => `${t.uses} / ${t.max_uses}` },
            { key: 'expires_at', label: 'Expire', render: (t) => dateTime(t.expires_at) },
            {
              key: 'state',
              label: 'État',
              render: (t) =>
                t.revoked ? <Badge tone="bad">Révoqué</Badge> : new Date(t.expires_at).getTime() < now ? <Badge>Expiré</Badge> : t.uses >= t.max_uses ? <Badge>Épuisé</Badge> : <Badge tone="ok">Actif</Badge>,
            },
            { key: 'created_by', label: 'Créé par', render: (t) => `${t.created_by}, ${dateTime(t.created_at)}` },
            {
              key: 'actions',
              label: '',
              align: 'right',
              render: (t) => !t.revoked && <IconButton icon="close" label="Révoquer" onClick={() => setRevoke(t)} />,
            },
          ]}
        />
      </Panel>
      {create && <NewToken onClose={() => setCreate(false)} onCreated={tokens.reload} />}
      {update && <UpdateModal version={info.data.agent_version} onClose={() => setUpdate(false)} />}
      {revoke && (
        <Confirm
          title="Révoquer le jeton"
          confirmLabel="Révoquer"
          danger
          onClose={() => setRevoke(null)}
          onConfirm={async () => {
            await api.del(`/api/enrollment-tokens/${revoke.id}`)
            tokens.reload()
          }}
        >
          Le jeton ne permettra plus d’enrôler de machine. Les machines déjà enrôlées ne sont pas affectées.
        </Confirm>
      )}
    </div>
  )
}
