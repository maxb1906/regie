import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { bytes, dateTime, duration } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { AddDevice, classType, type CIClass } from '@/features/cmdb/common'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, KV, Modal, Notice, PageHeader, Panel, SearchBox, Select, Tabs, Textarea, useAction, type Tone } from '@/components/ui'

/** Classe et type CMDB : ceux du CI, sinon ceux reconnus par le scan. */
const kind = (d: any) => (d.class_id ? classType(d.class_label, d.class_type) : 'Non identifié')

const hardware = [
  { id: 'workstation', label: 'Poste de travail' },
  { id: 'server', label: 'Serveur' },
  { id: 'network', label: 'Équipement réseau' },
  { id: 'peripheral', label: 'Périphérique' },
]

const statusTone: Record<string, [Tone, string]> = {
  running: ['info', 'En cours'],
  done: ['ok', 'Terminé'],
  success: ['ok', 'Réussi'],
  failed: ['bad', 'Échec'],
  pending: ['muted', 'En attente'],
}
function Status({ s }: { s: string }) {
  const [t, l] = statusTone[s] ?? ['muted', s]
  return <Badge tone={t}>{l}</Badge>
}

function ScanModal({ onClose, onStarted }: { onClose: () => void; onStarted: () => void }) {
  const creds = useApi<any[]>('/api/credentials')
  const [cidr, setCidr] = useState('192.168.1.0/24')
  const [snmp, setSnmp] = useState('')
  const { run, busy } = useAction()
  return (
    <Modal
      title="Scanner un réseau"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!cidr.trim()}
            onClick={() =>
              run(async () => {
                await api.post('/api/discovery/scans', { cidr: cidr.trim(), snmp_credential_id: snmp || null })
                onStarted()
                onClose()
              }, 'Scan lancé')
            }
          >
            Lancer le scan
          </Button>
        </>
      }
    >
      <div className="stack">
        <Field label="Plage réseau" hint="Notation CIDR, /16 au plus large. Le scan part du serveur Régie : ping, ports courants, NetBIOS, ARP.">
          <Input className="input mono" value={cidr} onChange={(e) => setCidr(e.target.value)} autoFocus />
        </Field>
        <Field label="Interroger aussi en SNMP">
          <Select value={snmp} onChange={(e) => setSnmp(e.target.value)} options={[{ value: '', label: 'Non' }, ...(creds.data ?? []).filter((c) => c.kind === 'snmp').map((c) => ({ value: c.id, label: c.name }))]} />
        </Field>
      </div>
    </Modal>
  )
}

function PushModal({ device, onClose }: { device: any; onClose: () => void }) {
  const creds = useApi<any[]>('/api/credentials')
  const groups = useApi<any[]>('/api/groups')
  const [cred, setCred] = useState('')
  const [group, setGroup] = useState('')
  const { run, busy } = useAction()
  const usable = (creds.data ?? []).filter((c) => c.kind === 'windows' || c.kind === 'ssh')
  return (
    <Modal
      title={`Installer l’agent sur ${device.hostname || device.ip}`}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!cred}
            onClick={() =>
              run(async () => {
                await api.post(`/api/discovery/devices/${device.id}/push`, { credential_id: cred, group_id: group || null })
                onClose()
              }, 'Déploiement lancé ; suivez-le dans l’onglet Déploiements')
            }
          >
            Installer
          </Button>
        </>
      }
    >
      <div className="stack">
        <p>
          Régie se connecte à <span className="mono">{device.ip}</span> ({device.device_type === 'windows' ? 'WinRM' : 'SSH'}) avec l’identifiant choisi, télécharge l’agent et l’enrôle avec un jeton à usage unique valable une heure.
        </p>
        {usable.length === 0 && <Notice tone="warn">Aucun identifiant Windows ou SSH enregistré. Ajoutez-en un dans l’onglet Identifiants.</Notice>}
        <Field label="Identifiant">
          <Select value={cred} onChange={(e) => setCred(e.target.value)} options={[{ value: '', label: 'Choisir…' }, ...usable.map((c) => ({ value: c.id, label: `${c.name} (${c.kind === 'ssh' ? 'SSH' : 'Windows'})` }))]} />
        </Field>
        <Field label="Groupe d’arrivée">
          <Select value={group} onChange={(e) => setGroup(e.target.value)} options={[{ value: '', label: 'Sans groupe' }, ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]} />
        </Field>
      </div>
    </Modal>
  )
}

function DeviceModal({ id, onClose }: { id: string; onClose: () => void }) {
  const { can } = useAuth()
  const r = useApi<any>(`/api/discovery/devices/${id}`)
  const creds = useApi<any[]>(can('discovery.run') ? '/api/credentials' : null)
  const [cred, setCred] = useState('')
  const { run, busy } = useAction()
  const d = r.data
  const s = d?.snmp && Object.keys(d.snmp).length ? d.snmp : null
  return (
    <Modal title={d ? d.hostname || d.ip : 'Équipement'} size="lg" onClose={onClose}>
      <ErrorBox error={r.error} />
      {d && (
        <div className="stack">
          <KV
            items={[
              ['Adresse IP', <span className="mono">{d.ip}</span>],
              ['Adresse MAC', <span className="mono">{d.mac || '—'}</span>],
              ['Nom', d.hostname || d.netbios],
              ['Classe', kind(d)],
              ['Système estimé', d.os_guess],
              ['Ports ouverts', d.open_ports?.join(', ')],
              ['Vu la première fois', dateTime(d.first_seen)],
              ['Vu la dernière fois', dateTime(d.last_seen)],
              [
                'Agent Régie',
                d.machine_id ? (
                  <Link className="link" to={`/machines/${d.machine_id}`}>
                    Machine gérée
                  </Link>
                ) : (
                  'Non'
                ),
              ],
            ]}
          />
          {s && (
            <>
              <h3>SNMP</h3>
              <KV
                items={[
                  ['Description', s.sys_descr],
                  ['Nom', s.sys_name],
                  ['Emplacement', s.sys_location],
                  ['Contact', s.sys_contact],
                  ['Allumé depuis', duration(s.uptime_seconds)],
                  ['Relevé', dateTime(s.collected_at)],
                ]}
              />
              {!!s.supplies?.length && (
                <table className="table table-dense">
                  <thead>
                    <tr>
                      <th>Consommable</th>
                      <th>Niveau</th>
                    </tr>
                  </thead>
                  <tbody>
                    {s.supplies.map((x: any) => (
                      <tr key={x.name}>
                        <td>{x.name}</td>
                        <td>{x.percent >= 0 ? `${x.percent} %` : 'inconnu'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
              {!!s.interfaces?.length && (
                <details>
                  <summary>Interfaces ({s.interfaces.length})</summary>
                  <table className="table table-dense">
                    <tbody>
                      {s.interfaces.map((x: any) => (
                        <tr key={x.index}>
                          <td>{x.name}</td>
                          <td>{x.status === 'up' ? <Badge tone="ok">Active</Badge> : <Badge>Inactive</Badge>}</td>
                          <td className="muted">{x.speed_bps ? `${Math.round(x.speed_bps / 1e6)} Mb/s` : ''}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </details>
              )}
              {!!s.storage?.length && (
                <table className="table table-dense">
                  <tbody>
                    {s.storage.map((x: any) => (
                      <tr key={x.name}>
                        <td>{x.name}</td>
                        <td>
                          {bytes(x.used_bytes)} / {bytes(x.size_bytes)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </>
          )}
          {can('discovery.run') && (
            <div className="row">
              <Select style={{ width: 'auto' }} aria-label="Identifiant SNMP" value={cred} onChange={(e) => setCred(e.target.value)} options={[{ value: '', label: 'Identifiant SNMP…' }, ...(creds.data ?? []).filter((c) => c.kind === 'snmp').map((c) => ({ value: c.id, label: c.name }))]} />
              <Button busy={busy} disabled={!cred} onClick={() => run(() => api.post(`/api/discovery/devices/${id}/snmp`, { credential_id: cred }).then(r.reload), 'Relevé SNMP effectué')}>
                Interroger en SNMP
              </Button>
            </div>
          )}
        </div>
      )}
    </Modal>
  )
}

function Devices() {
  const { can } = useAuth()
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [cls, setCls] = useState('')
  const [managed, setManaged] = useState('')
  const [open, setOpen] = useState<string | null>(null)
  const [push, setPush] = useState<any>(null)
  const [del, setDel] = useState<any>(null)
  const [add, setAdd] = useState<any>(null)
  const r = useApi<any[]>(`/api/discovery/devices${qs({ q: dq, class: cls, managed })}`, { interval: 30000 })
  const inCmdb = useApi<{ device_id: string; ci_id: string; ref: string; name: string }[]>(can('cmdb.read') ? '/api/cmdb/device-cis' : null)
  // Libellés de la CMDB (modifiables) si le compte peut la lire, sinon ceux livrés.
  const cmdbClasses = useApi<CIClass[]>(can('cmdb.read') ? '/api/cmdb/classes' : null)
  const classes = cmdbClasses.data?.filter((c) => c.family === 'materiel') ?? hardware
  const ciOf = new Map((inCmdb.data ?? []).map((x) => [x.device_id, x]))
  return (
    <Panel flush>
      <div className="panel-body toolbar">
        <SearchBox value={q} onChange={setQ} placeholder="IP, nom, MAC, système" />
        <Select aria-label="Classe" style={{ width: 'auto' }} value={cls} onChange={(e) => setCls(e.target.value)} options={[{ value: '', label: 'Toutes classes' }, ...classes.map((c) => ({ value: c.id, label: c.label })), { value: 'none', label: 'Non identifié' }]} />
        <Select
          aria-label="Agent"
          style={{ width: 'auto' }}
          value={managed}
          onChange={(e) => setManaged(e.target.value)}
          options={[
            { value: '', label: 'Avec ou sans agent' },
            { value: 'false', label: 'Sans agent' },
            { value: 'true', label: 'Avec agent' },
          ]}
        />
      </div>
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(d) => d.id}
        onRowClick={(d) => setOpen(d.id)}
        empty={r.loading ? 'Chargement…' : 'Aucun équipement découvert. Lancez un scan.'}
        columns={[
          { key: 'ip', label: 'Adresse', render: (d) => <span className="mono">{d.ip}</span> },
          {
            key: 'hostname',
            label: 'Nom',
            sortable: true,
            render: (d) => (
              <div>
                <div className="cell-main">{d.hostname || d.netbios || '—'}</div>
                <div className="cell-sub mono">{d.mac}</div>
              </div>
            ),
          },
          {
            key: 'class_label',
            label: 'Classe',
            sortable: true,
            render: (d) => (
              <span className={d.class_id ? undefined : 'muted'}>
                {d.class_label || 'Non identifié'}
                {d.class_type && <div className="cell-sub">{d.class_type}</div>}
              </span>
            ),
          },
          { key: 'os_guess', label: 'Système estimé', render: (d) => <span className="small">{d.os_guess}</span> },
          { key: 'ports', label: 'Ports', render: (d) => <span className="mono small">{(d.open_ports ?? []).slice(0, 6).join(' ')}</span> },
          { key: 'agent', label: 'Agent', render: (d) => (d.machine_id ? <Badge tone="ok">Géré</Badge> : <Badge>Non</Badge>) },
          ...(can('cmdb.read')
            ? [
                {
                  key: 'cmdb',
                  label: 'CMDB',
                  render: (d: any) => {
                    const c = ciOf.get(d.id)
                    if (c) return <span onClick={(e) => e.stopPropagation()}><Link className="link mono" to={`/cmdb/ci/${c.ci_id}`} title={c.name}>{c.ref}</Link></span>
                    if (d.machine_id) return <span className="muted small">par l’agent</span>
                    if (!can('cmdb.write')) return <span className="muted">—</span>
                    return (
                      <span onClick={(e) => e.stopPropagation()}>
                        <Button variant="ghost" icon="plus" onClick={() => setAdd(d)}>
                          Ajouter à la CMDB
                        </Button>
                      </span>
                    )
                  },
                },
              ]
            : []),
          { key: 'last_seen', label: 'Vu', sortable: true, render: (d) => <span className="muted">{dateTime(d.last_seen)}</span> },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (d) => (
              <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }} onClick={(e) => e.stopPropagation()}>
                {can('agents.enroll') && !d.machine_id && ['windows', 'linux', 'macos'].includes(d.device_type) && (
                  <Button variant="ghost" icon="enroll" onClick={() => setPush(d)}>
                    Installer l’agent
                  </Button>
                )}
                {can('discovery.run') && <IconButton icon="trash" label="Oublier" onClick={() => setDel(d)} />}
              </span>
            ),
          },
        ]}
      />
      {open && <DeviceModal id={open} onClose={() => setOpen(null)} />}
      {add && <AddDevice device={add} onClose={() => setAdd(null)} onSaved={() => { inCmdb.reload(); r.reload() }} />}
      {push && <PushModal device={push} onClose={() => setPush(null)} />}
      {del && (
        <Confirm
          title="Oublier l’équipement"
          confirmLabel="Oublier"
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/discovery/devices/${del.id}`)
            r.reload()
          }}
        >
          {del.ip} sera retiré de la liste ; il réapparaîtra au prochain scan s’il répond.
        </Confirm>
      )}
    </Panel>
  )
}

function Scans() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/discovery/scans', { interval: 5000 })
  const [scan, setScan] = useState(false)
  return (
    <Panel
      flush
      title="Scans"
      actions={
        can('discovery.run') && (
          <Button variant="primary" icon="discovery" onClick={() => setScan(true)}>
            Scanner un réseau
          </Button>
        )
      }
    >
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(s) => s.id}
        empty="Aucun scan."
        columns={[
          { key: 'cidr', label: 'Plage', render: (s) => <span className="mono">{s.cidr}</span> },
          { key: 'status', label: 'État', render: (s) => <Status s={s.status} /> },
          { key: 'progress', label: 'Avancement', render: (s) => (s.status === 'running' ? `${s.progress} %` : '') },
          { key: 'found', label: 'Trouvés', align: 'right' },
          { key: 'started_at', label: 'Lancé', render: (s) => `${s.created_by}, ${dateTime(s.started_at)}` },
          { key: 'error', label: '', render: (s) => s.error && <span className="small" style={{ color: 'var(--alarme)' }}>{s.error}</span> },
        ]}
      />
      {scan && <ScanModal onClose={() => setScan(false)} onStarted={r.reload} />}
    </Panel>
  )
}

function Pushes() {
  const r = useApi<any[]>('/api/discovery/pushes', { interval: 5000 })
  const [open, setOpen] = useState<any>(null)
  return (
    <Panel flush title="Déploiements de l’agent">
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(p) => p.id}
        onRowClick={setOpen}
        empty="Aucun déploiement."
        columns={[
          { key: 'ip', label: 'Adresse', render: (p) => <span className="mono">{p.ip}</span> },
          { key: 'method', label: 'Méthode', render: (p) => (p.method === 'winrm' ? 'WinRM' : 'SSH') },
          { key: 'status', label: 'État', render: (p) => <Status s={p.status} /> },
          { key: 'created_at', label: 'Lancé', render: (p) => `${p.created_by}, ${dateTime(p.created_at)}` },
          { key: 'finished_at', label: 'Terminé', render: (p) => dateTime(p.finished_at) },
        ]}
      />
      {open && (
        <Modal title={`Déploiement vers ${open.ip}`} size="lg" onClose={() => setOpen(null)}>
          <pre className="console">{open.output || '(aucune sortie)'}</pre>
        </Modal>
      )}
    </Panel>
  )
}

function CredentialModal({ cred, onClose, onSaved }: { cred: any; onClose: () => void; onSaved: () => void }) {
  const editing = !!cred.id
  const [f, setF] = useState({
    name: cred.name ?? '',
    kind: cred.kind ?? 'windows',
    username: cred.username ?? '',
    password: '',
    private_key: '',
    use_https: false,
    snmp: { version: '2c', community: '', username: '', auth_proto: 'SHA', auth_pass: '', priv_proto: 'AES', priv_pass: '' },
  })
  const { run, busy } = useAction()
  const sn = f.snmp
  const setSn = (patch: Partial<typeof sn>) => setF({ ...f, snmp: { ...sn, ...patch } })
  return (
    <Modal
      title={editing ? `Modifier ${cred.name}` : 'Nouvel identifiant'}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!f.name.trim()}
            onClick={() =>
              run(async () => {
                const body: any = { name: f.name, kind: f.kind, username: f.username, password: f.password, private_key: f.private_key, use_https: f.use_https, snmp: f.kind === 'snmp' && (!editing || sn.community || sn.username || sn.auth_pass || sn.priv_pass) ? f.snmp : null }
                if (editing) await api.put(`/api/credentials/${cred.id}`, body)
                else await api.post('/api/credentials', body)
                onSaved()
                onClose()
              }, 'Identifiant enregistré')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="stack">
        <Notice>Les secrets sont chiffrés sur le serveur et ne sont jamais réaffichés.{editing ? ' Laissez les champs secrets vides pour conserver les valeurs actuelles.' : ''}</Notice>
        <div className="form-grid">
          <Field label="Nom">
            <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} autoFocus />
          </Field>
          <Field label="Type">
            <Select
              value={f.kind}
              onChange={(e) => setF({ ...f, kind: e.target.value })}
              disabled={editing}
              options={[
                { value: 'windows', label: 'Windows (WinRM)' },
                { value: 'ssh', label: 'SSH (Linux / macOS)' },
                { value: 'snmp', label: 'SNMP' },
              ]}
            />
          </Field>
        </div>
        {f.kind !== 'snmp' ? (
          <div className="form-grid">
            <Field label="Utilisateur" hint={f.kind === 'windows' ? 'DOMAINE\\compte ou compte local administrateur' : 'Compte avec sudo sans mot de passe, ou root'}>
              <Input value={f.username} onChange={(e) => setF({ ...f, username: e.target.value })} autoComplete="off" />
            </Field>
            <Field label="Mot de passe">
              <Input type="password" value={f.password} onChange={(e) => setF({ ...f, password: e.target.value })} autoComplete="new-password" />
            </Field>
            {f.kind === 'ssh' && (
              <Field label="Clé privée (facultatif)" wide>
                <Textarea className="input textarea mono" value={f.private_key} onChange={(e) => setF({ ...f, private_key: e.target.value })} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" />
              </Field>
            )}
            {f.kind === 'windows' && <Check label="WinRM en HTTPS (port 5986)" checked={f.use_https} onChange={(v) => setF({ ...f, use_https: v })} />}
          </div>
        ) : (
          <div className="form-grid">
            <Field label="Version">
              <Select
                value={sn.version}
                onChange={(e) => setSn({ version: e.target.value })}
                options={[
                  { value: '2c', label: 'v2c' },
                  { value: '3', label: 'v3' },
                ]}
              />
            </Field>
            {sn.version === '2c' ? (
              <Field label="Communauté">
                <Input type="password" value={sn.community} onChange={(e) => setSn({ community: e.target.value })} autoComplete="off" />
              </Field>
            ) : (
              <>
                <Field label="Utilisateur">
                  <Input value={sn.username} onChange={(e) => setSn({ username: e.target.value })} />
                </Field>
                <Field label="Authentification">
                  <Select value={sn.auth_proto} onChange={(e) => setSn({ auth_proto: e.target.value })} options={['SHA', 'SHA256', 'MD5'].map((v) => ({ value: v, label: v }))} />
                </Field>
                <Field label="Mot de passe d’authentification">
                  <Input type="password" value={sn.auth_pass} onChange={(e) => setSn({ auth_pass: e.target.value })} autoComplete="new-password" />
                </Field>
                <Field label="Chiffrement">
                  <Select value={sn.priv_proto} onChange={(e) => setSn({ priv_proto: e.target.value })} options={['AES', 'DES'].map((v) => ({ value: v, label: v }))} />
                </Field>
                <Field label="Mot de passe de chiffrement">
                  <Input type="password" value={sn.priv_pass} onChange={(e) => setSn({ priv_pass: e.target.value })} autoComplete="new-password" />
                </Field>
              </>
            )}
          </div>
        )}
      </div>
    </Modal>
  )
}

function Credentials() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/credentials')
  const [edit, setEdit] = useState<any>(null)
  const [del, setDel] = useState<any>(null)
  const write = can('credentials.write')
  return (
    <Panel
      flush
      title="Identifiants"
      actions={
        write && (
          <Button variant="primary" icon="plus" onClick={() => setEdit({})}>
            Nouvel identifiant
          </Button>
        )
      }
    >
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(c) => c.id}
        empty="Aucun identifiant."
        columns={[
          { key: 'name', label: 'Nom', sortable: true, render: (c) => <span className="cell-main">{c.name}</span> },
          { key: 'kind', label: 'Type', render: (c) => ({ windows: 'Windows', ssh: 'SSH', snmp: 'SNMP' })[c.kind as string] ?? c.kind },
          { key: 'username', label: 'Utilisateur' },
          { key: 'created_by', label: 'Créé par', render: (c) => `${c.created_by}, ${dateTime(c.created_at)}` },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (c) =>
              write && (
                <span className="row" style={{ justifyContent: 'flex-end' }}>
                  <IconButton icon="edit" label="Modifier" onClick={() => setEdit(c)} />
                  <IconButton icon="trash" label="Supprimer" onClick={() => setDel(c)} />
                </span>
              ),
          },
        ]}
      />
      {edit && <CredentialModal cred={edit} onClose={() => setEdit(null)} onSaved={r.reload} />}
      {del && (
        <Confirm
          title="Supprimer l’identifiant"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/credentials/${del.id}`)
            r.reload()
          }}
        >
          L’identifiant « {del.name} » sera détruit.
        </Confirm>
      )}
    </Panel>
  )
}

type TabId = 'devices' | 'scans' | 'pushes' | 'credentials'

export default function DiscoveryPage() {
  const [params, setParams] = useSearchParams()
  const tab = (params.get('tab') as TabId) || 'devices'
  return (
    <div className="page">
      <PageHeader title="Découverte réseau" subtitle="Repérez les équipements de vos réseaux, interrogez imprimantes et switchs en SNMP, et installez l’agent à distance." />
      <Tabs
        tabs={[
          { id: 'devices', label: 'Équipements' },
          { id: 'scans', label: 'Scans' },
          { id: 'pushes', label: 'Déploiements' },
          { id: 'credentials', label: 'Identifiants' },
        ]}
        value={tab}
        onChange={(v) => setParams({ tab: v }, { replace: true })}
      />
      {tab === 'devices' && <Devices />}
      {tab === 'scans' && <Scans />}
      {tab === 'pushes' && <Pushes />}
      {tab === 'credentials' && <Credentials />}
    </div>
  )
}
