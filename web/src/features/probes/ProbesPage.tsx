import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Modal, Notice, PageHeader, Panel, Select, Tabs, useAction } from '@/components/ui'
import { GroupSelect, kindLabel, MachinePicker, MaintenanceModal, ProbeStatus, ScopePicker, scopeLabel, useCanWrite, valueOf } from './common'

const intervals = [
  { value: '30', label: '30 secondes' },
  { value: '60', label: '1 minute' },
  { value: '120', label: '2 minutes' },
  { value: '300', label: '5 minutes' },
  { value: '900', label: '15 minutes' },
  { value: '1800', label: '30 minutes' },
  { value: '3600', label: '1 heure' },
]

const empty = {
  name: '',
  kind: 'ping',
  target: '',
  port: 0,
  params: {} as any,
  interval_seconds: 60,
  timeout_ms: 5000,
  failures_to_alert: 3,
  severity: 'warning',
  channel_ids: [] as string[],
  create_incident: false,
  incident_priority: 3,
  machine_id: '' as string | null,
  machine_name: '' as string | null,
  group_id: '' as string | null,
  enabled: true,
}

function SnmpFields({ f, setF }: { f: any; setF: (v: any) => void }) {
  const { can } = useAuth()
  const creds = useApi<any[]>(can('discovery.read') ? '/api/credentials' : null)
  const [ifaces, setIfaces] = useState<any[] | null>(null)
  const { run, busy } = useAction()
  const snmpCreds = (creds.data ?? []).filter((c) => c.kind === 'snmp')
  const p = f.params
  return (
    <>
      <Field label="Identifiant SNMP" hint="Identifiants enregistrés dans Découverte (SNMP v2c ou v3).">
        {can('discovery.read') ? (
          <Select
            value={p.credential_id ?? ''}
            onChange={(e) => setF({ ...f, params: { ...p, credential_id: e.target.value } })}
            options={[{ value: '', label: 'Choisir' }, ...snmpCreds.map((c) => ({ value: c.id, label: c.name }))]}
          />
        ) : (
          <Notice tone="warn">Le droit de consulter la découverte est nécessaire pour choisir un identifiant SNMP.</Notice>
        )}
      </Field>
      <Field label="Interface">
        <div className="row">
          <Input
            type="number"
            min={1}
            style={{ width: 110 }}
            aria-label="Index de l’interface (ifIndex)"
            value={p.if_index ?? ''}
            onChange={(e) => setF({ ...f, params: { ...p, if_index: Number(e.target.value) } })}
          />
          <Button
            busy={busy}
            disabled={!f.target || !p.credential_id}
            onClick={() => run(() => api.post<any[]>('/api/probes/snmp-interfaces', { target: f.target, credential_id: p.credential_id }).then(setIfaces))}
          >
            Lister les interfaces
          </Button>
        </div>
        {ifaces && (
          <Select
            aria-label="Interface de l’équipement"
            value={String(p.if_index ?? '')}
            onChange={(e) => setF({ ...f, params: { ...p, if_index: Number(e.target.value) } })}
            options={[
              { value: '', label: `${ifaces.length} interface(s) trouvée(s)` },
              ...ifaces.map((i) => ({ value: String(i.index), label: `${i.index} — ${i.name} (${i.status}${i.speed_bps ? `, ${Math.round(i.speed_bps / 1e6)} Mb/s` : ''})` })),
            ]}
          />
        )}
      </Field>
      <Field label="Seuil d’alerte" hint="Échec si l’entrée ou la sortie dépasse ce pourcentage de la vitesse de l’interface (0 = pas de seuil, simple relevé).">
        <Input type="number" min={0} max={100} style={{ width: 110 }} value={p.max_pct ?? 0} onChange={(e) => setF({ ...f, params: { ...p, max_pct: Number(e.target.value) } })} />
      </Field>
    </>
  )
}

function ProbeEditor({ probe, onClose, onSaved }: { probe: any | null; onClose: () => void; onSaved: (id: string) => void }) {
  const { user } = useAuth()
  const unrestricted = user?.all_groups || user?.permissions.includes('*')
  const channels = useApi<any[]>('/api/alerts/channels')
  const [f, setF] = useState<any>(() => (probe ? { ...probe, params: { ...probe.params } } : { ...empty }))
  const { run, busy } = useAction()
  const p = f.params
  const set = (k: string, v: any) => setF({ ...f, [k]: v })
  const save = () =>
    run(async () => {
      const body = { ...f, machine_id: f.machine_id || null, group_id: f.group_id || null }
      const r = probe ? await api.put<any>(`/api/probes/${probe.id}`, body) : await api.post<any>('/api/probes', body)
      onSaved(r?.id ?? probe?.id)
    }, probe ? 'Sonde enregistrée' : 'Sonde créée')
  const targetHint: Record<string, string> = {
    ping: 'Nom d’hôte ou adresse IP.',
    tcp: 'Nom d’hôte ou adresse IP.',
    http: 'Adresse complète, ex. https://intranet.exemple.be/sante',
    tls: 'Nom d’hôte du certificat (vérifié contre le certificat).',
    snmp_if: 'Adresse de l’équipement réseau.',
  }
  return (
    <Modal
      title={probe ? `Sonde ${probe.name}` : 'Nouvelle sonde'}
      onClose={onClose}
      size="lg"
      footer={
        <>
          <Button onClick={onClose}>Annuler</Button>
          <Button variant="primary" busy={busy} disabled={!f.name.trim() || !f.target.trim() || (!unrestricted && !f.group_id)} onClick={save}>
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="form">
        <Field label="Nom">
          <Input value={f.name} onChange={(e) => set('name', e.target.value)} placeholder="Ex. Site intranet, Commutateur 2e étage" />
        </Field>
        <Field label="Type">
          <Select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value, params: {} })} options={Object.entries(kindLabel).map(([value, label]) => ({ value, label }))} />
        </Field>
        <Field label="Cible" hint={targetHint[f.kind]}>
          <Input value={f.target} onChange={(e) => set('target', e.target.value)} />
        </Field>
        {(f.kind === 'tcp' || f.kind === 'tls') && (
          <Field label="Port" hint={f.kind === 'tls' ? '443 par défaut.' : undefined}>
            <Input type="number" min={1} max={65535} style={{ width: 110 }} value={f.port || ''} onChange={(e) => set('port', Number(e.target.value))} />
          </Field>
        )}
        {f.kind === 'http' && (
          <>
            <Field label="Code attendu" hint="Vide : toute réponse 2xx ou 3xx est un succès.">
              <Input type="number" style={{ width: 110 }} value={p.expect_status || ''} onChange={(e) => setF({ ...f, params: { ...p, expect_status: Number(e.target.value) } })} />
            </Field>
            <Field label="Mot-clé" hint="Facultatif : texte qui doit figurer dans la page.">
              <Input value={p.keyword ?? ''} onChange={(e) => setF({ ...f, params: { ...p, keyword: e.target.value } })} />
            </Field>
            <Check label="Accepter un certificat non valide (équipement interne)" checked={!!p.insecure} onChange={(v) => setF({ ...f, params: { ...p, insecure: v } })} />
          </>
        )}
        {f.kind === 'tls' && (
          <Field label="Alerter avant expiration" hint="Échec aussi si la chaîne de certificats n’est pas valide.">
            <div className="row">
              <Input type="number" min={1} max={365} style={{ width: 110 }} value={p.warn_days ?? 14} onChange={(e) => setF({ ...f, params: { ...p, warn_days: Number(e.target.value) } })} />
              <span>jours</span>
            </div>
          </Field>
        )}
        {f.kind === 'snmp_if' && <SnmpFields f={f} setF={setF} />}
        <Field label="Fréquence">
          <div className="row">
            <Select aria-label="Intervalle" style={{ width: 'auto' }} value={String(f.interval_seconds)} onChange={(e) => set('interval_seconds', Number(e.target.value))} options={intervals} />
            <Select
              aria-label="Échecs consécutifs avant alerte"
              style={{ width: 'auto' }}
              value={String(f.failures_to_alert)}
              onChange={(e) => set('failures_to_alert', Number(e.target.value))}
              options={[1, 2, 3, 5, 10].map((n) => ({ value: String(n), label: n === 1 ? 'Alerte au premier échec' : `Alerte après ${n} échecs consécutifs` }))}
            />
            <Select
              aria-label="Délai de réponse"
              style={{ width: 'auto' }}
              value={String(f.timeout_ms)}
              onChange={(e) => set('timeout_ms', Number(e.target.value))}
              options={[1000, 2000, 5000, 10000, 30000].map((n) => ({ value: String(n), label: `Délai ${n / 1000} s` }))}
            />
          </div>
        </Field>
        <Field label="Gravité">
          <Select
            value={f.severity}
            onChange={(e) => set('severity', e.target.value)}
            options={[
              { value: 'info', label: 'Information' },
              { value: 'warning', label: 'Avertissement' },
              { value: 'critical', label: 'Critique' },
            ]}
          />
        </Field>
        <Field label="Notifications">
          {(channels.data ?? []).length ? (
            <div className="stack">
              {(channels.data ?? []).map((c) => (
                <Check
                  key={c.id}
                  label={c.name}
                  checked={f.channel_ids.includes(c.id)}
                  onChange={(on) => set('channel_ids', on ? [...f.channel_ids, c.id] : f.channel_ids.filter((x: string) => x !== c.id))}
                />
              ))}
            </div>
          ) : (
            <p className="muted">Aucun canal : l’alerte apparaîtra seulement dans la console.</p>
          )}
        </Field>
        <Field label="Support">
          <div className="row">
            <Check label="Ouvrir un incident" checked={f.create_incident} onChange={(v) => set('create_incident', v)} />
            {f.create_incident && (
              <Select
                aria-label="Priorité de l’incident"
                style={{ width: 'auto' }}
                value={String(f.incident_priority)}
                onChange={(e) => set('incident_priority', Number(e.target.value))}
                options={[1, 2, 3, 4].map((n) => ({ value: String(n), label: `Priorité P${n}` }))}
              />
            )}
          </div>
        </Field>
        <Field label="Machine concernée" hint="Facultatif : rattache la sonde (et son incident) à une machine du parc.">
          <div className="stack">
            <MachinePicker value={f.machine_id ?? ''} label={f.machine_name ?? ''} onChange={(id, name) => setF({ ...f, machine_id: id, machine_name: name })} />
            {f.machine_id && (
              <Button variant="ghost" onClick={() => setF({ ...f, machine_id: '', machine_name: '' })}>
                Aucune machine
              </Button>
            )}
          </div>
        </Field>
        <Field label="Groupe" hint="Limite la sonde aux utilisateurs de ce groupe.">
          <GroupSelect value={f.group_id ?? ''} onChange={(v) => set('group_id', v)} allowNone={unrestricted ? 'Visible par tous' : undefined} />
        </Field>
        <Check label="Sonde active" checked={f.enabled} onChange={(v) => set('enabled', v)} />
      </div>
    </Modal>
  )
}

function ProbeList() {
  const write = useCanWrite()
  const r = useApi<any[]>('/api/probes', { interval: 15000 })
  const [edit, setEdit] = useState<any | null | undefined>(undefined)
  const [del, setDel] = useState<any | null>(null)
  const { run } = useAction()
  const list = r.data ?? []
  const down = list.filter((p) => p.alerting && !p.masked).length
  return (
    <>
      <Panel
        flush
        title={list.length ? `${list.length} sonde(s)${down ? ` · ${down} en panne` : ''}` : undefined}
        actions={
          write && (
            <Button variant="primary" icon="plus" onClick={() => setEdit(null)}>
              Nouvelle sonde
            </Button>
          )
        }
      >
        <ErrorBox error={r.error} />
        <DataTable
          rows={list}
          rowKey={(p) => p.id}
          empty="Aucune sonde. Une sonde vérifie depuis le serveur qu’un équipement répond (ping, port, site web, certificat, débit SNMP)."
          columns={[
            { key: 'status', label: 'État', render: (p) => <ProbeStatus p={p} /> },
            {
              key: 'name',
              label: 'Sonde',
              sortable: true,
              render: (p) => (
                <div>
                  <Link className="link cell-main" to={`/probes/${p.id}`}>
                    {p.name}
                  </Link>
                  <div className="cell-sub">
                    {kindLabel[p.kind]} · {p.target}
                    {p.port ? `:${p.port}` : ''}
                  </div>
                </div>
              ),
            },
            { key: 'last_message', label: 'Dernier résultat', render: (p) => <span className={p.status === 'fail' ? '' : 'muted'}>{p.last_message || '—'}</span> },
            { key: 'last_value', label: 'Mesure', render: (p) => valueOf(p.kind, p.last_value) },
            { key: 'last_check', label: 'Vérifiée', sortable: true, render: (p) => (p.last_check ? ago(p.last_check) : '—') },
            ...(write
              ? [
                  {
                    key: 'actions',
                    label: '',
                    render: (p: any) => (
                      <span className="row" style={{ flexWrap: 'nowrap' }}>
                        <IconButton icon="refresh" label="Vérifier maintenant" onClick={() => run(() => api.post<any>(`/api/probes/${p.id}/check`).then((x) => (r.reload(), x)), 'Vérification faite')} />
                        <IconButton icon="edit" label="Modifier" onClick={() => setEdit(p)} />
                        <IconButton icon="trash" label="Supprimer" onClick={() => setDel(p)} />
                      </span>
                    ),
                  },
                ]
              : []),
          ]}
        />
      </Panel>
      {edit !== undefined && (
        <ProbeEditor
          probe={edit}
          onClose={() => setEdit(undefined)}
          onSaved={() => {
            setEdit(undefined)
            r.reload()
          }}
        />
      )}
      {del && (
        <Confirm
          title={`Supprimer la sonde ${del.name} ?`}
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={() => run(() => api.del(`/api/probes/${del.id}`).then(() => (setDel(null), r.reload())), 'Sonde supprimée')}
        >
          Son historique et ses alertes sont supprimés.
        </Confirm>
      )}
    </>
  )
}

function DependencyModal({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const { run, busy } = useAction()
  const [c, setC] = useState({ kind: 'machine', id: '', name: '' })
  const [p, setP] = useState({ kind: 'probe', id: '', name: '' })
  return (
    <Modal
      title="Nouvelle dépendance"
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Annuler</Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!c.id || !p.id}
            onClick={() =>
              run(() => api.post('/api/monitoring/dependencies', { child_kind: c.kind, child_id: c.id, parent_kind: p.kind, parent_id: p.id }).then(onDone), 'Dépendance ajoutée')
            }
          >
            Ajouter
          </Button>
        </>
      }
    >
      <div className="form">
        <p className="muted">Quand le parent est en panne (sonde en échec ou machine hors ligne), les alertes de l’enfant sont enregistrées « masquées » : ni notification, ni incident. Elles redeviennent normales si l’enfant reste en panne après le retour du parent.</p>
        <Field label="Élément surveillé (enfant)">
          <ScopePicker kind={c.kind} id={c.id} name={c.name} kinds={['machine', 'probe']} onChange={(kind, id, name) => setC({ kind, id, name })} />
        </Field>
        <Field label="Dépend de (parent)" hint="Ex. le commutateur ou le lien internet du site.">
          <ScopePicker kind={p.kind} id={p.id} name={p.name} kinds={['probe', 'machine']} onChange={(kind, id, name) => setP({ kind, id, name })} />
        </Field>
      </div>
    </Modal>
  )
}

function link(kind: string, id: string, name: string) {
  const to = kind === 'machine' ? `/machines/${id}` : `/probes/${id}`
  return (
    <span>
      <span className="muted">{scopeLabel[kind]} </span>
      <Link className="link" to={to}>
        {name}
      </Link>
    </span>
  )
}

function Dependencies() {
  const write = useCanWrite()
  const r = useApi<any[]>('/api/monitoring/dependencies', { interval: 30000 })
  const [add, setAdd] = useState(false)
  const { run } = useAction()
  return (
    <>
      <Panel
        flush
        actions={
          write && (
            <Button variant="primary" icon="plus" onClick={() => setAdd(true)}>
              Nouvelle dépendance
            </Button>
          )
        }
      >
        <ErrorBox error={r.error} />
        <DataTable
          rows={r.data ?? []}
          rowKey={(d) => d.id}
          empty="Aucune dépendance. Exemple : les machines d’un site dépendent de la sonde ping de leur commutateur."
          columns={[
            { key: 'child', label: 'Élément', render: (d) => link(d.child_kind, d.child_id, d.child_name) },
            { key: 'parent', label: 'Dépend de', render: (d) => link(d.parent_kind, d.parent_id, d.parent_name) },
            { key: 'state', label: 'État du parent', render: (d) => (d.parent_down ? <Badge tone="bad">En panne</Badge> : <Badge tone="ok">En service</Badge>) },
            { key: 'created_by', label: 'Ajoutée par', render: (d) => <span className="muted">{d.created_by}</span> },
            ...(write
              ? [
                  {
                    key: 'del',
                    label: '',
                    render: (d: any) => (
                      <IconButton icon="trash" label="Retirer" onClick={() => run(() => api.del(`/api/monitoring/dependencies/${d.id}`).then(r.reload), 'Dépendance retirée')} />
                    ),
                  },
                ]
              : []),
          ]}
        />
      </Panel>
      {add && (
        <DependencyModal
          onClose={() => setAdd(false)}
          onDone={() => {
            setAdd(false)
            r.reload()
          }}
        />
      )}
    </>
  )
}

export function MaintenanceList({ all }: { all?: boolean }) {
  const write = useCanWrite()
  const r = useApi<any[]>(`/api/monitoring/maintenances${all ? '?all=1' : ''}`, { interval: 30000 })
  const [add, setAdd] = useState(false)
  const { run } = useAction()
  return (
    <>
      <Panel
        flush
        actions={
          write && (
            <Button variant="primary" icon="plus" onClick={() => setAdd(true)}>
              Planifier une maintenance
            </Button>
          )
        }
      >
        <ErrorBox error={r.error} />
        <DataTable
          rows={r.data ?? []}
          rowKey={(m) => m.id}
          empty="Aucune maintenance en cours ou à venir."
          columns={[
            {
              key: 'state',
              label: 'État',
              render: (m) =>
                m.active ? <Badge tone="info">En cours</Badge> : new Date(m.starts_at) > new Date() ? <Badge tone="muted">Planifiée</Badge> : <Badge tone="muted">Terminée</Badge>,
            },
            {
              key: 'scope',
              label: 'Élément',
              render: (m) => (m.scope_kind === 'group' ? <span><span className="muted">Groupe </span>{m.scope_name}</span> : link(m.scope_kind, m.scope_id, m.scope_name)),
            },
            { key: 'reason', label: 'Motif', render: (m) => m.reason },
            { key: 'starts_at', label: 'Du', render: (m) => dateTime(m.starts_at) },
            { key: 'ends_at', label: 'Au', sortable: true, render: (m) => dateTime(m.ends_at) },
            { key: 'created_by', label: 'Par', render: (m) => <span className="muted">{m.created_by}</span> },
            ...(write
              ? [
                  {
                    key: 'end',
                    label: '',
                    render: (m: any) =>
                      new Date(m.ends_at) > new Date() && (
                        <Button variant="ghost" onClick={() => run(() => api.post(`/api/monitoring/maintenances/${m.id}/end`).then(r.reload), m.active ? 'Maintenance terminée' : 'Maintenance annulée')}>
                          {m.active ? 'Terminer' : 'Annuler'}
                        </Button>
                      ),
                  },
                ]
              : []),
          ]}
        />
      </Panel>
      {add && (
        <MaintenanceModal
          onClose={() => setAdd(false)}
          onDone={() => {
            setAdd(false)
            r.reload()
          }}
        />
      )}
    </>
  )
}

type TabId = 'probes' | 'deps' | 'maint'

export default function ProbesPage() {
  const [params, setParams] = useSearchParams()
  const tabs: { id: TabId; label: string }[] = [
    { id: 'probes', label: 'Sondes' },
    { id: 'deps', label: 'Dépendances' },
    { id: 'maint', label: 'Maintenances' },
  ]
  const tab = (tabs.find((t) => t.id === params.get('tab'))?.id ?? 'probes') as TabId
  return (
    <div className="page">
      <PageHeader title="Sondes" subtitle="Vérifications exécutées par le serveur. Leurs alertes suivent les mêmes notifications et incidents que les règles." />
      <Tabs tabs={tabs} value={tab} onChange={(v) => setParams({ tab: v }, { replace: true })} />
      {tab === 'probes' && <ProbeList />}
      {tab === 'deps' && <Dependencies />}
      {tab === 'maint' && <MaintenanceList />}
    </div>
  )
}

export { ProbeEditor }
