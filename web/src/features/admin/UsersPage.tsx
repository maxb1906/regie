import { useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Modal, Notice, PageHeader, Panel, Select, Tabs, useAction } from '@/components/ui'

interface User {
  id?: string
  username: string
  display_name: string
  email: string
  source?: string
  role: string
  all_groups: boolean
  group_ids: string[]
  totp_enabled?: boolean
  disabled: boolean
  last_login?: string | null
}

export const permLabel: Record<string, string> = {
  'machines.read': 'Voir les machines',
  'machines.write': 'Modifier les machines',
  'jobs.read': 'Voir l’historique des actions',
  'jobs.run': 'Annuler des actions',
  'scripts.read': 'Voir les scripts',
  'scripts.write': 'Écrire des scripts',
  'scripts.run': 'Exécuter des scripts',
  'terminal.use': 'Ouvrir un terminal',
  'files.read': 'Parcourir les fichiers',
  'files.write': 'Modifier les fichiers',
  'discovery.read': 'Voir la découverte réseau',
  'discovery.run': 'Lancer des scans',
  'credentials.write': 'Gérer les identifiants',
  'catalog.read': 'Voir le catalogue',
  'catalog.write': 'Gérer le catalogue',
  'catalog.deploy': 'Déployer des logiciels',
  'config.read': 'Voir la configuration',
  'config.write': 'Écrire des politiques',
  'config.apply': 'Appliquer la configuration',
  'laps.read': 'Afficher les mots de passe admin',
  'remote.use': 'Prendre la main',
  'monitoring.read': 'Voir la surveillance',
  'alerts.read': 'Voir les alertes',
  'alerts.write': 'Gérer les alertes',
  'patch.read': 'Voir les mises à jour',
  'patch.approve': 'Approuver et installer les mises à jour',
  'audit.read': 'Lire le journal d’audit',
  'users.admin': 'Gérer les utilisateurs',
  'settings.admin': 'Réglages du serveur',
  'agents.enroll': 'Installer des agents',
  '*': 'Tous les droits',
}

function UserModal({ user, roles, groups, onClose, onSaved }: { user: User; roles: any[]; groups: any[]; onClose: () => void; onSaved: () => void }) {
  const [u, setU] = useState<User & { password?: string }>({ ...user, password: '' })
  const { run, busy } = useAction()
  const editing = !!u.id
  return (
    <Modal
      title={editing ? `Modifier ${user.username}` : 'Nouvel utilisateur'}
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
            disabled={!u.username.trim() || (!editing && (u.password ?? '').length < 12)}
            onClick={() =>
              run(async () => {
                const body = { username: u.username, display_name: u.display_name, email: u.email, role: u.role, all_groups: u.all_groups, group_ids: u.group_ids, disabled: u.disabled, password: editing ? '' : u.password }
                if (editing) await api.put(`/api/users/${u.id}`, body)
                else await api.post('/api/users', body)
                onSaved()
                onClose()
              }, 'Utilisateur enregistré')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="stack">
        {u.source === 'ldap' && <Notice>Compte issu de l’annuaire : son rôle et son périmètre sont recalculés à chaque connexion depuis les correspondances LDAP.</Notice>}
        <div className="form-grid">
          <Field label="Identifiant">
            <Input value={u.username} disabled={editing} onChange={(e) => setU({ ...u, username: e.target.value })} autoFocus={!editing} autoComplete="off" />
          </Field>
          <Field label="Nom affiché">
            <Input value={u.display_name} onChange={(e) => setU({ ...u, display_name: e.target.value })} />
          </Field>
          <Field label="E-mail">
            <Input type="email" value={u.email} onChange={(e) => setU({ ...u, email: e.target.value })} />
          </Field>
          {!editing && (
            <Field label="Mot de passe initial" hint="12 caractères minimum, 3 types de caractères. À transmettre par votre gestionnaire de mots de passe.">
              <Input type="password" value={u.password} onChange={(e) => setU({ ...u, password: e.target.value })} autoComplete="new-password" />
            </Field>
          )}
          <Field label="Rôle">
            <Select value={u.role} onChange={(e) => setU({ ...u, role: e.target.value })} options={roles.map((r) => ({ value: r.name, label: r.label || r.name }))} />
          </Field>
          <div className="full">
            <Check label="Accès à tout le parc" hint="Sinon, uniquement aux machines des groupes cochés ci-dessous." checked={u.all_groups} onChange={(v) => setU({ ...u, all_groups: v })} />
          </div>
          {!u.all_groups && (
            <div className="full row">
              {groups.map((g) => (
                <Check key={g.id} label={g.name} checked={u.group_ids.includes(g.id)} onChange={(on) => setU({ ...u, group_ids: on ? [...u.group_ids, g.id] : u.group_ids.filter((x) => x !== g.id) })} />
              ))}
              {groups.length === 0 && <span className="muted">Aucun groupe défini.</span>}
            </div>
          )}
          {editing && (
            <div className="full">
              <Check label="Compte désactivé" hint="Ferme immédiatement ses sessions ouvertes." checked={u.disabled} onChange={(v) => setU({ ...u, disabled: v })} />
            </div>
          )}
        </div>
      </div>
    </Modal>
  )
}

function PasswordModal({ user, onClose }: { user: User; onClose: () => void }) {
  const [pw, setPw] = useState('')
  const { run, busy } = useAction()
  return (
    <Modal
      title={`Nouveau mot de passe pour ${user.username}`}
      size="sm"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={pw.length < 12} onClick={() => run(async () => { await api.post(`/api/users/${user.id}/password`, { password: pw }); onClose() }, 'Mot de passe changé')}>
            Changer
          </Button>
        </>
      }
    >
      <Field label="Mot de passe" hint="Ses sessions ouvertes seront fermées.">
        <Input type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="new-password" autoFocus />
      </Field>
    </Modal>
  )
}

function Users() {
  const { user: me } = useAuth()
  const users = useApi<User[]>('/api/users')
  const roles = useApi<any[]>('/api/roles')
  const groups = useApi<any[]>('/api/groups')
  const [edit, setEdit] = useState<User | null>(null)
  const [pw, setPw] = useState<User | null>(null)
  const [mfa, setMfa] = useState<User | null>(null)
  const [del, setDel] = useState<User | null>(null)
  const roleLabel = (n: string) => roles.data?.find((r) => r.name === n)?.label ?? n
  return (
    <Panel
      flush
      actions={
        <Button variant="primary" icon="plus" onClick={() => setEdit({ username: '', display_name: '', email: '', role: 'technician', all_groups: false, group_ids: [], disabled: false })}>
          Nouvel utilisateur
        </Button>
      }
      title="Comptes"
    >
      <ErrorBox error={users.error} />
      <DataTable
        rows={users.data ?? []}
        rowKey={(u) => u.id!}
        columns={[
          {
            key: 'username',
            label: 'Utilisateur',
            sortable: true,
            render: (u) => (
              <div>
                <div className="cell-main">{u.display_name || u.username}</div>
                <div className="cell-sub">
                  {u.username}
                  {u.email ? ` · ${u.email}` : ''}
                </div>
              </div>
            ),
          },
          { key: 'role', label: 'Rôle', sortable: true, render: (u) => roleLabel(u.role) },
          { key: 'scope', label: 'Périmètre', render: (u) => (u.all_groups ? 'Tout le parc' : `${u.group_ids.length} groupe(s)`) },
          { key: 'source', label: 'Origine', render: (u) => (u.source === 'ldap' ? <Badge tone="info">Annuaire</Badge> : 'Local') },
          { key: 'totp', label: 'Double auth.', render: (u) => (u.totp_enabled ? <Badge tone="ok">Active</Badge> : <Badge>Non</Badge>) },
          { key: 'state', label: 'État', render: (u) => (u.disabled ? <Badge tone="bad">Désactivé</Badge> : '') },
          { key: 'last_login', label: 'Dernière connexion', sortable: true, render: (u) => <span className="muted">{ago(u.last_login)}</span> },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (u) => (
              <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                <IconButton icon="edit" label="Modifier" onClick={() => setEdit(u)} />
                {u.source !== 'ldap' && <IconButton icon="key" label="Changer le mot de passe" onClick={() => setPw(u)} />}
                {u.totp_enabled && <IconButton icon="refresh" label="Réinitialiser la double authentification" onClick={() => setMfa(u)} />}
                {u.id !== me?.id && <IconButton icon="trash" label="Supprimer" onClick={() => setDel(u)} />}
              </span>
            ),
          },
        ]}
      />
      {edit && <UserModal user={edit} roles={roles.data ?? []} groups={groups.data ?? []} onClose={() => setEdit(null)} onSaved={users.reload} />}
      {pw && <PasswordModal user={pw} onClose={() => setPw(null)} />}
      {mfa && (
        <Confirm
          title="Réinitialiser la double authentification"
          confirmLabel="Réinitialiser"
          onClose={() => setMfa(null)}
          onConfirm={async () => {
            await api.post(`/api/users/${mfa.id}/reset-mfa`)
            users.reload()
          }}
        >
          {mfa.username} devra reconfigurer son application d’authentification à la prochaine connexion. À faire seulement après avoir vérifié son identité.
        </Confirm>
      )}
      {del && (
        <Confirm
          title="Supprimer l’utilisateur"
          confirmLabel="Supprimer"
          danger
          typed={del.username}
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/users/${del.id}`)
            users.reload()
          }}
        >
          Le compte sera supprimé et ses sessions fermées. Ses actions restent dans le journal d’audit.
        </Confirm>
      )}
    </Panel>
  )
}

function Roles() {
  const roles = useApi<any[]>('/api/roles')
  return (
    <div className="grid-2">
      {(roles.data ?? []).map((r) => (
        <Panel key={r.name} title={r.label || r.name}>
          <ul className="list-plain">
            {r.permissions.map((p: string) => (
              <li key={p}>
                <span>{permLabel[p] ?? p}</span>
                <span className="muted small mono">{p}</span>
              </li>
            ))}
          </ul>
        </Panel>
      ))}
    </div>
  )
}

function Ldap() {
  const s = useApi<any>('/api/settings/ldap')
  const maps = useApi<any[]>('/api/settings/ldap/mappings')
  const roles = useApi<any[]>('/api/roles')
  const groups = useApi<any[]>('/api/groups')
  const [f, setF] = useState<any>(null)
  const [test, setTest] = useState({ username: '', password: '' })
  const [result, setResult] = useState<any>(null)
  const [mapEdit, setMapEdit] = useState<any>(null)
  const { run, busy } = useAction()
  const v = f ?? (s.data ? { ...s.data, bind_password: '' } : null)
  if (s.error) return <ErrorBox error={s.error} />
  if (!v) return null
  const set = (patch: any) => setF({ ...v, ...patch })
  return (
    <div className="stack">
      <Panel title="Annuaire (Active Directory / LDAP)">
        <form
          className="form-grid"
          onSubmit={(e) => {
            e.preventDefault()
            const { has_bind_password, ...body } = v
            void has_bind_password
            run(async () => {
              await api.put('/api/settings/ldap', body)
              setF(null)
              s.reload()
            }, 'Réglages enregistrés')
          }}
        >
          <div className="full">
            <Check label="Autoriser la connexion avec un compte de l’annuaire" checked={v.enabled} onChange={(b) => set({ enabled: b })} />
          </div>
          <Field label="Serveur" hint="ldaps://dc.exemple.local:636, ou ldap:// (StartTLS obligatoire)">
            <Input className="input mono" value={v.url} onChange={(e) => set({ url: e.target.value })} />
          </Field>
          <Field label="Base de recherche">
            <Input className="input mono" value={v.base_dn} onChange={(e) => set({ base_dn: e.target.value })} placeholder="DC=exemple,DC=local" />
          </Field>
          <Field label="Compte de service (DN)">
            <Input className="input mono" value={v.bind_dn} onChange={(e) => set({ bind_dn: e.target.value })} />
          </Field>
          <Field label="Mot de passe du compte de service" hint={s.data?.has_bind_password ? 'Enregistré ; laissez vide pour le conserver.' : 'Stocké chiffré.'}>
            <Input type="password" value={v.bind_password} onChange={(e) => set({ bind_password: e.target.value })} autoComplete="new-password" />
          </Field>
          <Field label="Filtre utilisateur" hint="%s est remplacé par l’identifiant saisi" wide>
            <Input className="input mono" value={v.user_filter} onChange={(e) => set({ user_filter: e.target.value })} placeholder="(&(objectClass=user)(sAMAccountName=%s))" />
          </Field>
          <Field label="Certificat de l’autorité (PEM, facultatif)" wide>
            <textarea className="input textarea mono" value={v.ca_pem} onChange={(e) => set({ ca_pem: e.target.value })} />
          </Field>
          <div className="full">
            <Check label="Ne pas vérifier le certificat du serveur" hint="À éviter : uniquement pour un test." checked={v.insecure_skip_verify} onChange={(b) => set({ insecure_skip_verify: b })} />
          </div>
          <div className="row">
            <Button variant="primary" type="submit" busy={busy}>
              Enregistrer
            </Button>
          </div>
        </form>
      </Panel>
      <Panel title="Tester">
        <div className="stack">
          <div className="form-grid">
            <Field label="Identifiant (facultatif)" hint="Vide : teste seulement le compte de service">
              <Input value={test.username} onChange={(e) => setTest({ ...test, username: e.target.value })} autoComplete="off" />
            </Field>
            <Field label="Mot de passe">
              <Input type="password" value={test.password} onChange={(e) => setTest({ ...test, password: e.target.value })} autoComplete="new-password" />
            </Field>
          </div>
          <div className="row">
            <Button busy={busy} onClick={() => run(async () => setResult(await api.post('/api/settings/ldap/test', test)))}>
              Tester la connexion
            </Button>
          </div>
          {result && (
            <Notice tone={result.ok ? 'ok' : 'bad'}>
              <div>
                {result.ok ? result.message ?? `${result.display_name} (${result.dn}) : rôle ${result.role}, ${result.all_groups ? 'tout le parc' : `${result.group_ids?.length ?? 0} groupe(s)`}` : result.error}
                {result.member_of?.length > 0 && <div className="small muted">Membre de : {result.member_of.slice(0, 8).join(' ; ')}</div>}
              </div>
            </Notice>
          )}
        </div>
      </Panel>
      <Panel
        flush
        title="Correspondance groupes de l’annuaire › rôles"
        actions={
          <Button icon="plus" onClick={() => setMapEdit({ ad_group_dn: '', role: 'technician', all_groups: false, group_ids: [], priority: 100 })}>
            Ajouter
          </Button>
        }
      >
        <div className="panel-body">
          <p className="muted small">Un utilisateur sans groupe correspondant ne peut pas se connecter. S’il en a plusieurs, la priorité la plus basse l’emporte. Les groupes imbriqués sont pris en compte.</p>
        </div>
        <DataTable
          dense
          rows={maps.data ?? []}
          rowKey={(m) => m.id}
          empty="Aucune correspondance."
          columns={[
            { key: 'priority', label: 'Priorité', align: 'right' },
            { key: 'ad_group_dn', label: 'Groupe de l’annuaire', render: (m) => <span className="mono small">{m.ad_group_dn}</span> },
            { key: 'role', label: 'Rôle', render: (m) => roles.data?.find((r) => r.name === m.role)?.label ?? m.role },
            { key: 'scope', label: 'Périmètre', render: (m) => (m.all_groups ? 'Tout le parc' : `${m.group_ids?.length ?? 0} groupe(s)`) },
            {
              key: 'actions',
              label: '',
              align: 'right',
              render: (m) => (
                <span className="row" style={{ justifyContent: 'flex-end' }}>
                  <IconButton icon="edit" label="Modifier" onClick={() => setMapEdit(m)} />
                  <IconButton icon="trash" label="Supprimer" onClick={() => run(() => api.del(`/api/settings/ldap/mappings/${m.id}`).then(maps.reload), 'Correspondance supprimée')} />
                </span>
              ),
            },
          ]}
        />
      </Panel>
      {mapEdit && (
        <Modal
          title="Correspondance"
          onClose={() => setMapEdit(null)}
          footer={
            <>
              <Button variant="ghost" onClick={() => setMapEdit(null)}>
                Annuler
              </Button>
              <Button
                variant="primary"
                busy={busy}
                disabled={!mapEdit.ad_group_dn.trim()}
                onClick={() =>
                  run(async () => {
                    const body = { ad_group_dn: mapEdit.ad_group_dn, role: mapEdit.role, all_groups: mapEdit.all_groups, group_ids: mapEdit.group_ids ?? [], priority: Number(mapEdit.priority) }
                    if (mapEdit.id) await api.put(`/api/settings/ldap/mappings/${mapEdit.id}`, body)
                    else await api.post('/api/settings/ldap/mappings', body)
                    setMapEdit(null)
                    maps.reload()
                  }, 'Correspondance enregistrée')
                }
              >
                Enregistrer
              </Button>
            </>
          }
        >
          <div className="stack">
            <Field label="DN du groupe" hint="CN=Support,OU=Groupes,DC=exemple,DC=local">
              <Input className="input mono" value={mapEdit.ad_group_dn} onChange={(e) => setMapEdit({ ...mapEdit, ad_group_dn: e.target.value })} />
            </Field>
            <div className="form-grid">
              <Field label="Rôle">
                <Select value={mapEdit.role} onChange={(e) => setMapEdit({ ...mapEdit, role: e.target.value })} options={(roles.data ?? []).map((r) => ({ value: r.name, label: r.label || r.name }))} />
              </Field>
              <Field label="Priorité">
                <Input type="number" value={mapEdit.priority} onChange={(e) => setMapEdit({ ...mapEdit, priority: e.target.value })} />
              </Field>
            </div>
            <Check label="Accès à tout le parc" checked={mapEdit.all_groups} onChange={(b) => setMapEdit({ ...mapEdit, all_groups: b })} />
            {!mapEdit.all_groups && (
              <div className="row">
                {(groups.data ?? []).map((g) => (
                  <Check
                    key={g.id}
                    label={g.name}
                    checked={(mapEdit.group_ids ?? []).includes(g.id)}
                    onChange={(on) => setMapEdit({ ...mapEdit, group_ids: on ? [...(mapEdit.group_ids ?? []), g.id] : mapEdit.group_ids.filter((x: string) => x !== g.id) })}
                  />
                ))}
              </div>
            )}
          </div>
        </Modal>
      )}
    </div>
  )
}

type TabId = 'users' | 'roles' | 'ldap'

export default function UsersPage() {
  const { can } = useAuth()
  const [tab, setTab] = useState<TabId>('users')
  const tabs: { id: TabId; label: string }[] = [
    { id: 'users', label: 'Comptes' },
    { id: 'roles', label: 'Rôles' },
  ]
  if (can('settings.admin')) tabs.push({ id: 'ldap', label: 'Annuaire' })
  return (
    <div className="page">
      <PageHeader title="Utilisateurs" subtitle="Comptes de la console, rôles et périmètre. Chaque action est tracée au nom de son auteur." />
      <Tabs
        tabs={tabs}
        value={tab}
        onChange={setTab}
      />
      {tab === 'users' && <Users />}
      {tab === 'roles' && <Roles />}
      {tab === 'ldap' && <Ldap />}
    </div>
  )
}
