import { useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, upload } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { bytes, dateTime, osLabel } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { JobOutput } from '@/components/JobOutput'
import { describeTargets, TargetPicker, targetsEmpty, type Targets } from '@/components/TargetPicker'
import { Badge, Button, Check, Confirm, Empty, ErrorBox, Field, IconButton, Input, Modal, Notice, PageHeader, Panel, Select, Tabs, Textarea, useAction, useToast, type Tone } from '@/components/ui'

interface App {
  id?: string
  name: string
  version: string
  publisher: string
  os: string
  package_id: string | null
  package_name?: string | null
  installer_type: string
  install_args: string
  uninstall_cmd: string
  detection: { type: string; value: string; name?: string; version?: string }
  success_codes: number[]
  notes: string
  installed?: number
  failed?: number
}

const installerHints: Record<string, string> = {
  msi: 'Installé avec msiexec /i … /qn. Arguments ajoutés à la suite (ex. ALLUSERS=1).',
  exe: 'Arguments silencieux de l’installeur, ex. /S, /quiet /norestart, /VERYSILENT.',
  ps1: 'Script PowerShell exécuté en SYSTEM ; arguments passés au script.',
  zip: 'Archive extraite dans un dossier temporaire ; « arguments » = commande à lancer depuis ce dossier.',
  pkg: 'Installé avec installer -pkg … -target /.',
  dmg: 'Image montée ; le .pkg ou le .app qu’elle contient est installé.',
  deb: 'Installé avec apt-get install ./paquet.deb (dépendances résolues).',
  rpm: 'Installé avec dnf/yum install ./paquet.rpm.',
  sh: 'Script shell exécuté en root ; arguments passés au script.',
}

const stateTone: Record<string, [Tone, string]> = {
  installed: ['ok', 'Installée'],
  not_installed: ['muted', 'Absente'],
  failed: ['bad', 'Échec'],
  pending: ['info', 'En cours'],
  unknown: ['muted', 'Inconnu'],
}

function AppEditor({ app, packages, onClose, onSaved }: { app: App; packages: any[]; onClose: () => void; onSaved: () => void }) {
  const [a, setA] = useState<App>(app)
  const { run, busy } = useAction()
  const setDet = (patch: Partial<App['detection']>) => setA({ ...a, detection: { ...a.detection, ...patch } })
  return (
    <Modal
      title={a.id ? `Modifier ${app.name}` : 'Nouvelle application'}
      size="lg"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!a.name.trim() || !a.package_id || !a.detection.value.trim()}
            onClick={() =>
              run(async () => {
                const body = { ...a, success_codes: a.success_codes.length ? a.success_codes : [0, 3010, 1641] }
                if (a.id) await api.put(`/api/catalog/apps/${a.id}`, body)
                else await api.post('/api/catalog/apps', body)
                onSaved()
                onClose()
              }, 'Application enregistrée')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="stack">
        <div className="form-grid">
          <Field label="Nom">
            <Input value={a.name} onChange={(e) => setA({ ...a, name: e.target.value })} autoFocus />
          </Field>
          <Field label="Version">
            <Input value={a.version} onChange={(e) => setA({ ...a, version: e.target.value })} />
          </Field>
          <Field label="Éditeur">
            <Input value={a.publisher} onChange={(e) => setA({ ...a, publisher: e.target.value })} />
          </Field>
          <Field label="Système">
            <Select
              value={a.os}
              onChange={(e) => setA({ ...a, os: e.target.value })}
              options={[
                { value: 'windows', label: 'Windows' },
                { value: 'linux', label: 'Linux' },
                { value: 'darwin', label: 'macOS' },
              ]}
            />
          </Field>
          <Field label="Paquet">
            <Select value={a.package_id ?? ''} onChange={(e) => setA({ ...a, package_id: e.target.value || null })} options={[{ value: '', label: 'Choisir un paquet envoyé…' }, ...packages.map((p) => ({ value: p.id, label: p.file_name }))]} />
          </Field>
          <Field label="Type d’installeur">
            <Select value={a.installer_type} onChange={(e) => setA({ ...a, installer_type: e.target.value })} options={Object.keys(installerHints).map((v) => ({ value: v, label: v }))} />
          </Field>
          <Field label="Arguments d’installation" hint={installerHints[a.installer_type]} wide>
            <Input className="input mono" value={a.install_args} onChange={(e) => setA({ ...a, install_args: e.target.value })} />
          </Field>
          <Field label="Commande de désinstallation" hint="Vide : msiexec /x pour un MSI, gestionnaire de paquets pour deb/rpm." wide>
            <Input className="input mono" value={a.uninstall_cmd} onChange={(e) => setA({ ...a, uninstall_cmd: e.target.value })} />
          </Field>
          <Field label="Codes de retour acceptés" hint="Séparés par des virgules (défaut 0, 3010, 1641)">
            <Input value={a.success_codes.join(', ')} onChange={(e) => setA({ ...a, success_codes: e.target.value.split(/[,\s]+/).filter(Boolean).map(Number).filter((n) => !isNaN(n)) })} />
          </Field>
        </div>
        <h3>Détection</h3>
        <p className="muted small">Comment savoir si l’application est déjà installée : vérifié avant et après chaque installation.</p>
        <div className="form-grid">
          <Field label="Méthode">
            <Select
              value={a.detection.type}
              onChange={(e) => setDet({ type: e.target.value })}
              options={[
                { value: 'software', label: 'Nom dans la liste des logiciels' },
                { value: 'file', label: 'Présence d’un fichier' },
                { value: 'registry', label: 'Clé de registre (Windows)' },
                { value: 'command', label: 'Commande (code 0 = installée)' },
              ]}
            />
          </Field>
          <Field
            label={a.detection.type === 'software' ? 'Nom contient' : a.detection.type === 'file' ? 'Chemin' : a.detection.type === 'registry' ? 'Clé' : 'Commande'}
            hint={a.detection.type === 'registry' ? 'HKLM\\SOFTWARE\\…' : undefined}
          >
            <Input className="input mono" value={a.detection.value} onChange={(e) => setDet({ value: e.target.value })} />
          </Field>
          {a.detection.type === 'registry' && (
            <Field label="Valeur (facultatif)">
              <Input value={a.detection.name ?? ''} onChange={(e) => setDet({ name: e.target.value })} />
            </Field>
          )}
          {(a.detection.type === 'software' || a.detection.type === 'registry') && (
            <Field label="Version attendue (facultatif)" hint="Exacte, préfixe, ou « >=1.2 »">
              <Input value={a.detection.version ?? ''} onChange={(e) => setDet({ version: e.target.value })} />
            </Field>
          )}
        </div>
        <Field label="Notes">
          <Textarea value={a.notes} onChange={(e) => setA({ ...a, notes: e.target.value })} />
        </Field>
      </div>
    </Modal>
  )
}

function DeployModal({ app, onClose }: { app: App; onClose: () => void }) {
  const [targets, setTargets] = useState<Targets>({})
  const [action, setAction] = useState('install')
  const [assign, setAssign] = useState(true)
  const [job, setJob] = useState<string | null>(null)
  const { run, busy } = useAction()
  return (
    <Modal
      title={`Déployer ${app.name} ${app.version}`}
      size="lg"
      onClose={onClose}
      footer={
        job ? (
          <Button variant="primary" onClick={onClose}>
            Fermer
          </Button>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>
              Annuler
            </Button>
            <Button variant="primary" busy={busy} disabled={targetsEmpty(targets)} onClick={() => run(async () => setJob((await api.post(`/api/catalog/apps/${app.id}/deploy`, { targets, action, assign: assign && action !== 'detect' })).job_id))}>
              Lancer
            </Button>
          </>
        )
      }
    >
      {job ? (
        <JobOutput jobId={job} compact />
      ) : (
        <div className="stack">
          <Field label="Action">
            <Select
              value={action}
              onChange={(e) => setAction(e.target.value)}
              options={[
                { value: 'install', label: 'Installer' },
                { value: 'uninstall', label: 'Désinstaller' },
                { value: 'detect', label: 'Vérifier la présence seulement' },
              ]}
            />
          </Field>
          {action !== 'detect' && (
            <Check
              label="Enregistrer comme affectation"
              hint={action === 'install' ? 'Les machines ciblées, y compris les futures du groupe, devront avoir l’application ; les écarts sont visibles et corrigeables.' : 'L’application devra rester absente de ces machines.'}
              checked={assign}
              onChange={setAssign}
            />
          )}
          <Field label="Cibles" hint={`Seules les machines ${osLabel[app.os]} sont concernées.`}>
            <TargetPicker value={targets} onChange={setTargets} />
          </Field>
        </div>
      )}
    </Modal>
  )
}

function StatusModal({ app, onClose }: { app: App; onClose: () => void }) {
  const { can } = useAuth()
  const r = useApi<any[]>(`/api/catalog/apps/${app.id}/status`)
  const [job, setJob] = useState<string | null>(null)
  const { run, busy } = useAction()
  const toFix = (r.data ?? []).filter((s) => s.assigned && s.state !== 'installed' && s.state !== 'pending').length
  return (
    <Modal title={`${app.name} sur le parc`} size="xl" onClose={onClose}>
      <div className="stack">
        {can('catalog.deploy') && toFix > 0 && !job && (
          <Notice tone="warn">
            <span>{toFix} machine(s) affectée(s) n’ont pas l’application.</span>
            <Button variant="primary" busy={busy} onClick={() => run(async () => setJob((await api.post(`/api/catalog/apps/${app.id}/remediate`)).job_id))}>
              Corriger
            </Button>
          </Notice>
        )}
        {job && <JobOutput jobId={job} compact />}
        <DataTable
          dense
          rows={r.data ?? []}
          rowKey={(s) => s.machine_id}
          empty={r.loading ? 'Chargement…' : 'Aucune machine concernée.'}
          columns={[
            {
              key: 'hostname',
              label: 'Machine',
              sortable: true,
              render: (s) => (
                <Link className="link" to={`/machines/${s.machine_id}`}>
                  {s.hostname}
                </Link>
              ),
            },
            {
              key: 'state',
              label: 'État',
              sortable: true,
              render: (s) => {
                const [t, l] = stateTone[s.state] ?? ['muted', s.state]
                return <Badge tone={t}>{l}</Badge>
              },
            },
            { key: 'assigned', label: 'Affectée', render: (s) => (s.assigned ? 'Oui' : '') },
            { key: 'detail', label: 'Détail', render: (s) => <span className="small">{s.detail}</span> },
            {
              key: 'updated_at',
              label: 'Mise à jour',
              render: (s) =>
                s.job_id ? (
                  <Link className="link" to={`/jobs/${s.job_id}`}>
                    {dateTime(s.updated_at)}
                  </Link>
                ) : (
                  dateTime(s.updated_at)
                ),
            },
          ]}
        />
      </div>
    </Modal>
  )
}

function Apps() {
  const { can } = useAuth()
  const apps = useApi<App[]>('/api/catalog/apps')
  const packages = useApi<any[]>('/api/catalog/packages')
  const [edit, setEdit] = useState<App | null>(null)
  const [deploy, setDeploy] = useState<App | null>(null)
  const [status, setStatus] = useState<App | null>(null)
  const [del, setDel] = useState<App | null>(null)
  const write = can('catalog.write')
  const blank: App = { name: '', version: '', publisher: '', os: 'windows', package_id: null, installer_type: 'msi', install_args: '', uninstall_cmd: '', detection: { type: 'software', value: '' }, success_codes: [0, 3010, 1641], notes: '' }
  return (
    <Panel
      flush
      title="Applications"
      actions={
        write && (
          <Button variant="primary" icon="plus" onClick={() => setEdit(blank)}>
            Nouvelle application
          </Button>
        )
      }
    >
      <ErrorBox error={apps.error} />
      {apps.data?.length === 0 ? (
        <Empty title="Catalogue vide">Envoyez d’abord un installeur dans l’onglet Paquets, puis décrivez l’application : arguments silencieux et règle de détection.</Empty>
      ) : (
        <DataTable
          rows={apps.data ?? []}
          rowKey={(a) => a.id!}
          columns={[
            {
              key: 'name',
              label: 'Application',
              sortable: true,
              render: (a) => (
                <div>
                  <div className="cell-main">
                    {a.name} <span className="muted">{a.version}</span>
                  </div>
                  <div className="cell-sub">{a.publisher}</div>
                </div>
              ),
            },
            { key: 'os', label: 'Système', sortable: true, render: (a) => osLabel[a.os] },
            { key: 'installer_type', label: 'Installeur', render: (a) => <Badge>{a.installer_type}</Badge> },
            { key: 'package_name', label: 'Paquet', render: (a) => <span className="small mono">{a.package_name ?? '—'}</span> },
            {
              key: 'state',
              label: 'Parc',
              render: (a) => (
                <button className="link" style={{ border: 0, background: 'none', cursor: 'pointer', font: 'inherit' }} onClick={() => setStatus(a)}>
                  {a.installed ?? 0} installée(s){a.failed ? <span style={{ color: 'var(--alarme)' }}>, {a.failed} échec(s)</span> : ''}
                </button>
              ),
            },
            {
              key: 'actions',
              label: '',
              align: 'right',
              render: (a) => (
                <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                  {can('catalog.deploy') && (
                    <Button variant="ghost" icon="play" onClick={() => setDeploy(a)}>
                      Déployer
                    </Button>
                  )}
                  {write && <IconButton icon="edit" label="Modifier" onClick={() => setEdit(a)} />}
                  {write && <IconButton icon="trash" label="Supprimer" onClick={() => setDel(a)} />}
                </span>
              ),
            },
          ]}
        />
      )}
      {edit && <AppEditor app={edit} packages={packages.data ?? []} onClose={() => setEdit(null)} onSaved={apps.reload} />}
      {deploy && <DeployModal app={deploy} onClose={() => { setDeploy(null); apps.reload() }} />}
      {status && <StatusModal app={status} onClose={() => setStatus(null)} />}
      {del && (
        <Confirm
          title="Supprimer l’application"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/catalog/apps/${del.id}`)
            apps.reload()
          }}
        >
          « {del.name} » et ses affectations seront retirées du catalogue. Rien n’est désinstallé des machines.
        </Confirm>
      )}
    </Panel>
  )
}

function Packages() {
  const { can } = useAuth()
  const toast = useToast()
  const list = useApi<any[]>('/api/catalog/packages')
  const input = useRef<HTMLInputElement>(null)
  const [progress, setProgress] = useState<{ name: string; pct: number } | null>(null)
  const [del, setDel] = useState<any>(null)
  const send = async (files: FileList | null) => {
    for (const f of Array.from(files ?? [])) {
      const fd = new FormData()
      fd.append('file', f, f.name)
      setProgress({ name: f.name, pct: 0 })
      try {
        await upload('/api/catalog/packages', fd, (pct) => setProgress({ name: f.name, pct }))
        toast(`${f.name} envoyé`)
      } catch (e) {
        toast(`${f.name} : ${(e as Error).message}`, 'bad')
      }
    }
    setProgress(null)
    if (input.current) input.current.value = ''
    list.reload()
  }
  return (
    <Panel
      flush
      title="Paquets"
      actions={
        can('catalog.write') && (
          <>
            <Button variant="primary" icon="upload" onClick={() => input.current?.click()} disabled={!!progress}>
              Envoyer un installeur
            </Button>
            <input ref={input} type="file" multiple hidden onChange={(e) => send(e.target.files)} />
          </>
        )
      }
    >
      {progress && (
        <div className="panel-body">
          <div className="small">
            Envoi de {progress.name} : {progress.pct} %
          </div>
          <div className="progress">
            <span style={{ width: `${progress.pct}%` }} />
          </div>
        </div>
      )}
      <ErrorBox error={list.error} />
      <DataTable
        dense
        rows={list.data ?? []}
        rowKey={(p) => p.id}
        empty="Aucun paquet. Les installeurs (.msi, .exe, .pkg, .deb…) sont stockés sur le serveur et téléchargés par les agents en TLS mutuel, avec vérification de l’empreinte."
        columns={[
          { key: 'file_name', label: 'Fichier', sortable: true, render: (p) => <span className="mono">{p.file_name}</span> },
          { key: 'size_bytes', label: 'Taille', sortable: true, align: 'right', render: (p) => bytes(p.size_bytes) },
          { key: 'sha256', label: 'SHA-256', render: (p) => <span className="mono small" title={p.sha256}>{p.sha256.slice(0, 16)}…</span> },
          { key: 'used_by', label: 'Utilisé par', align: 'right', render: (p) => `${p.used_by} app(s)` },
          { key: 'uploaded_at', label: 'Envoyé', render: (p) => `${p.uploaded_by}, ${dateTime(p.uploaded_at)}` },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (p) => can('catalog.write') && p.used_by === 0 && <IconButton icon="trash" label="Supprimer" onClick={() => setDel(p)} />,
          },
        ]}
      />
      {del && (
        <Confirm
          title="Supprimer le paquet"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/catalog/packages/${del.id}`)
            list.reload()
          }}
        >
          Le fichier {del.file_name} sera supprimé du serveur.
        </Confirm>
      )}
    </Panel>
  )
}

function Assignments() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/catalog/assignments')
  const [del, setDel] = useState<any>(null)
  return (
    <Panel flush title="Affectations">
      <div className="panel-body">
        <p className="muted small">Une affectation déclare qu’une application doit être présente (ou absente) sur des machines. Les nouvelles machines d’un groupe affecté sont traitées à leur arrivée.</p>
      </div>
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(a) => a.id}
        empty="Aucune affectation."
        columns={[
          { key: 'app_name', label: 'Application', sortable: true, render: (a) => <span className="cell-main">{a.app_name}</span> },
          { key: 'intent', label: 'Intention', render: (a) => (a.intent === 'uninstall' ? <Badge tone="bad">Absente</Badge> : <Badge tone="ok">Présente</Badge>) },
          { key: 'targets', label: 'Cibles', render: (a) => describeTargets(a.targets) },
          { key: 'created_by', label: 'Par', render: (a) => `${a.created_by}, ${dateTime(a.created_at)}` },
          { key: 'actions', label: '', align: 'right', render: (a) => can('catalog.write') && <IconButton icon="trash" label="Retirer" onClick={() => setDel(a)} /> },
        ]}
      />
      {del && (
        <Confirm
          title="Retirer l’affectation"
          confirmLabel="Retirer"
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/catalog/assignments/${del.id}`)
            r.reload()
          }}
        >
          L’application ne sera plus exigée sur ces machines. Rien n’est désinstallé.
        </Confirm>
      )}
    </Panel>
  )
}

type TabId = 'apps' | 'packages' | 'assignments'

export default function CatalogPage() {
  const [params, setParams] = useSearchParams()
  const tab = (params.get('tab') as TabId) || 'apps'
  return (
    <div className="page">
      <PageHeader title="Catalogue logiciel" subtitle="Installeurs hébergés sur votre serveur, déployés silencieusement avec détection avant et après installation." />
      <Tabs
        tabs={[
          { id: 'apps', label: 'Applications' },
          { id: 'packages', label: 'Paquets' },
          { id: 'assignments', label: 'Affectations' },
        ]}
        value={tab}
        onChange={(v) => setParams({ tab: v }, { replace: true })}
      />
      {tab === 'apps' && <Apps />}
      {tab === 'packages' && <Packages />}
      {tab === 'assignments' && <Assignments />}
    </div>
  )
}
