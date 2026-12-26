import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, qs } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, KV, Loading, Modal, PageHeader, Panel, SearchBox, Select, Tabs, useAction } from '@/components/ui'
import { CILink, CIPicker } from '@/components/itsm'
import { TopoMap, type ViewKind } from './TopoMap'

function useCredentials() {
  return useApi<any[]>('/api/credentials')
}

function DeviceForm({ dev, onClose, onSaved }: { dev?: any; onClose: () => void; onSaved: () => void }) {
  const creds = useCredentials()
  const [ci, setCi] = useState<{ id: string; name: string } | null>(dev ? { id: dev.ci_id, name: dev.name } : null)
  const [ip, setIp] = useState(dev?.ip ?? '')
  const [cred, setCred] = useState(dev?.credential_id ?? '')
  const [enabled, setEnabled] = useState(dev?.enabled ?? true)
  const { run, busy } = useAction()
  const snmp = (creds.data ?? []).filter((c) => !c.kind || String(c.kind).startsWith('snmp'))
  return (
    <Modal
      title={dev ? `Équipement ${dev.name}` : 'Nouvel équipement SNMP'}
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          busy={busy}
          disabled={!ci || !ip}
          onClick={() =>
            run(async () => {
              const body = { ci_id: ci!.id, ip, credential_id: cred || null, enabled }
              if (dev) await api.put(`/api/topology/devices/${dev.ci_id}`, body)
              else await api.post('/api/topology/devices', body)
              onSaved()
              onClose()
            }, 'Équipement enregistré')
          }
        >
          Enregistrer
        </Button>
      }
    >
      <div className="stack">
        {!dev && (
          <Field label="CI réseau">
            <CIPicker value={ci} onChange={(c) => { setCi(c); if (c) api.get(`/api/cmdb/cis/${c.id}`).then((x) => x.ci.ip && setIp(x.ci.ip)).catch(() => {}) }} classFilter="network" />
          </Field>
        )}
        <Field label="Adresse IP d’administration">
          <Input value={ip} onChange={(e) => setIp(e.target.value)} placeholder="192.168.1.2" />
        </Field>
        <Field label="Identifiants SNMP" hint="Coffre des identifiants (découverte). Vide : identifiants par défaut des réglages.">
          <Select value={cred} onChange={(e) => setCred(e.target.value)} options={[{ value: '', label: 'Par défaut' }, ...snmp.map((c) => ({ value: c.id, label: c.name }))]} />
        </Field>
        <Check label="Collecte active" checked={enabled} onChange={setEnabled} />
      </div>
    </Modal>
  )
}

function DeviceDetail({ id, onClose }: { id: string; onClose: () => void }) {
  const r = useApi<any>(`/api/topology/devices/${id}`)
  const d = r.data
  return (
    <Modal title={d?.device?.name ?? 'Équipement'} size="xl" onClose={onClose}>
      {!d ? (
        <Loading />
      ) : (
        <div className="stack">
          <KV
            items={[
              ['Nom système', d.device.sys_name],
              ['Description', <span className="small">{d.device.sys_descr}</span>],
              ['Châssis', d.device.chassis_id && <span className="mono">{d.device.chassis_id}</span>],
              ['Dernière collecte', d.device.last_poll ? dateTime(d.device.last_poll) : 'jamais'],
              ['Erreur', d.device.last_error && <span style={{ color: 'var(--alarme)' }}>{d.device.last_error}</span>],
              ['VLAN', d.vlans.map((v: any) => `${v.vlan_id}${v.name ? ` ${v.name}` : ''}`).join(', ')],
            ]}
          />
          <h3>Ports</h3>
          <DataTable
            dense
            rows={d.ports}
            rowKey={(p: any) => String(p.if_index)}
            empty="Aucun port collecté."
            columns={[
              { key: 'name', label: 'Port', render: (p: any) => <span className="mono small">{p.name}</span> },
              { key: 'alias', label: 'Description' },
              { key: 'oper_up', label: 'État', render: (p: any) => <Badge tone={p.oper_up ? 'ok' : 'muted'}>{p.oper_up ? 'actif' : 'inactif'}</Badge> },
              { key: 'speed_mbps', label: 'Débit', align: 'right', render: (p: any) => (p.speed_mbps ? `${p.speed_mbps >= 1000 ? p.speed_mbps / 1000 + ' G' : p.speed_mbps + ' M'}` : '') },
              { key: 'pvid', label: 'VLAN', align: 'right' },
              { key: 'mac_count', label: 'MAC', align: 'right' },
              { key: 'is_uplink', label: '', render: (p: any) => p.is_uplink && <Badge tone="info">liaison montante</Badge> },
              { key: 'links', label: 'Relié à', render: (p: any) => (p.links ?? []).join(', ') },
            ]}
          />
          <h3>Voisins LLDP / CDP</h3>
          <DataTable
            dense
            rows={d.neighbors}
            rowKey={(n: any) => `${n.if_index}-${n.remote_chassis}-${n.remote_port}`}
            empty="Aucun voisin annoncé."
            columns={[
              { key: 'protocol', label: 'Protocole', render: (n: any) => String(n.protocol).toUpperCase() },
              { key: 'remote_name', label: 'Voisin', render: (n: any) => (n.remote_ci_id ? <CILink id={n.remote_ci_id} name={n.remote_ci_name ?? n.remote_name} /> : n.remote_name || <span className="mono small">{n.remote_chassis}</span>) },
              { key: 'remote_port', label: 'Port distant', render: (n: any) => <span className="mono small">{n.remote_port_desc || n.remote_port}</span> },
              { key: 'remote_addr', label: 'Adresse' },
              { key: 'last_seen', label: 'Vu', render: (n: any) => <span className="muted small">{ago(n.last_seen)}</span> },
            ]}
          />
        </div>
      )}
    </Modal>
  )
}

function Devices() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/topology/devices', { interval: 30000 })
  const status = useApi<any>('/api/topology/status', { interval: 10000 })
  const cand = useApi<any[]>(can('topology.edit') ? '/api/topology/candidates' : null)
  const [edit, setEdit] = useState<any>(null)
  const [detail, setDetail] = useState<string | null>(null)
  const [del, setDel] = useState<any>(null)
  const { run, busy } = useAction()
  const editable = can('topology.edit')
  return (
    <div className="stack">
      <Panel
        flush
        title="Équipements interrogés en SNMP"
        actions={
          <>
            <span className="muted small">
              {status.data?.running ? 'Collecte en cours…' : status.data?.last_run ? `Dernière collecte ${ago(status.data.last_run)}` : 'Aucune collecte'}
            </span>
            {editable && (
              <>
                <Button icon="refresh" busy={busy || status.data?.running} onClick={() => run(() => api.post('/api/topology/collect'), 'Collecte lancée').then(status.reload)}>
                  Collecter maintenant
                </Button>
                <Button variant="primary" icon="plus" onClick={() => setEdit({})}>
                  Ajouter
                </Button>
              </>
            )}
          </>
        }
      >
        <ErrorBox error={r.error} />
        <DataTable
          dense
          rows={r.data ?? []}
          rowKey={(d) => d.ci_id}
          onRowClick={(d) => setDetail(d.ci_id)}
          empty="Aucun équipement. Ajoutez vos switchs et routeurs administrables pour cartographier le réseau."
          columns={[
            { key: 'name', label: 'Équipement', render: (d) => <span><span className="cell-main">{d.name}</span><div className="cell-sub">{d.sys_name}</div></span> },
            { key: 'ip', label: 'IP', render: (d) => <span className="mono small">{d.ip}</span> },
            { key: 'credential_name', label: 'Identifiants', render: (d) => d.credential_name ?? <span className="muted">par défaut</span> },
            { key: 'ports', label: 'Ports actifs', align: 'right', render: (d) => `${d.ports_up}/${d.ports}` },
            { key: 'neighbors', label: 'Voisins', align: 'right' },
            { key: 'macs', label: 'MAC', align: 'right' },
            { key: 'last_poll', label: 'Collecte', render: (d) => (d.last_error ? <Badge tone="bad">{d.last_error.slice(0, 40)}</Badge> : d.last_poll ? <span className="muted small">{ago(d.last_poll)}</span> : <span className="muted">jamais</span>) },
            { key: 'enabled', label: '', render: (d) => !d.enabled && <Badge>désactivé</Badge> },
            {
              key: 'act',
              label: '',
              align: 'right',
              render: (d) =>
                editable && (
                  <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }} onClick={(e) => e.stopPropagation()}>
                    <IconButton icon="edit" label="Modifier" onClick={() => setEdit(d)} />
                    <IconButton icon="trash" label="Retirer" onClick={() => setDel(d)} />
                  </span>
                ),
            },
          ]}
        />
      </Panel>
      {editable && (cand.data ?? []).length > 0 && (
        <Panel flush title="CI réseau non encore interrogés">
          <DataTable
            dense
            rows={cand.data ?? []}
            rowKey={(c) => c.id}
            columns={[
              { key: 'name', label: 'CI', render: (c) => <CILink id={c.id} name={c.name} /> },
              { key: 'class_label', label: 'Classe' },
              { key: 'ip', label: 'IP', render: (c) => <span className="mono small">{c.ip}</span> },
              {
                key: 'act',
                label: '',
                align: 'right',
                render: (c) =>
                  c.ip && (
                    <Button variant="ghost" onClick={() => run(() => api.post('/api/topology/devices', { ci_id: c.id, ip: c.ip, credential_id: null, enabled: true }), 'Équipement ajouté').then(() => { r.reload(); cand.reload() })}>
                      Interroger
                    </Button>
                  ),
              },
            ]}
          />
        </Panel>
      )}
      {edit && <DeviceForm dev={edit.ci_id ? edit : undefined} onClose={() => setEdit(null)} onSaved={() => { r.reload(); cand.reload() }} />}
      {detail && <DeviceDetail id={detail} onClose={() => setDetail(null)} />}
      {del && (
        <Confirm title="Retirer l’équipement" danger confirmLabel="Retirer" onClose={() => setDel(null)} onConfirm={() => api.del(`/api/topology/devices/${del.ci_id}`).then(r.reload)}>
          {del.name} ne sera plus interrogé. Ses données collectées et ses liens déduits sont supprimés ; le CI reste dans la CMDB.
        </Confirm>
      )}
    </div>
  )
}

function Links() {
  const { can } = useAuth()
  const [conflicts, setConflicts] = useState(false)
  const r = useApi<any[]>(`/api/topology/links${qs({ conflicts: conflicts ? '1' : '' })}`)
  const { run } = useAction()
  const editable = can('topology.edit')
  return (
    <Panel flush title="Liens physiques" actions={<Check label="Conflits seulement" checked={conflicts} onChange={setConflicts} />}>
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(l) => l.id}
        empty="Aucun lien."
        columns={[
          { key: 'a_name', label: 'De', render: (l) => <span><CILink id={l.a_ci} name={l.a_name} /> <span className="mono small muted">{l.a_port}</span></span> },
          { key: 'b_name', label: 'Vers', render: (l) => <span><CILink id={l.b_ci} name={l.b_name} /> <span className="mono small muted">{l.b_port}</span></span> },
          { key: 'kind', label: 'Origine', render: (l) => (l.manual ? <Badge tone="info">manuel</Badge> : <Badge>{String(l.kind).toUpperCase()}</Badge>) },
          { key: 'conflict', label: 'Conflit', render: (l) => l.conflict && <span className="small" style={{ color: 'var(--alarme)' }}>{l.conflict}</span> },
          { key: 'last_seen', label: 'Vu', render: (l) => <span className="muted small">{ago(l.last_seen)}</span> },
          { key: 'hidden', label: '', render: (l) => l.hidden && <Badge>masqué</Badge> },
          {
            key: 'act',
            label: '',
            align: 'right',
            render: (l) =>
              editable &&
              (l.manual ? (
                <IconButton icon="trash" label="Supprimer" onClick={() => run(() => api.del(`/api/topology/links/${l.id}`), 'Lien supprimé').then(r.reload)} />
              ) : (
                <Button variant="ghost" onClick={() => run(() => api.put(`/api/topology/links/${l.id}`, { hidden: !l.hidden })).then(r.reload)}>
                  {l.hidden ? 'Réafficher' : 'Masquer'}
                </Button>
              )),
          },
        ]}
      />
    </Panel>
  )
}

function Racks({ site }: { site: string }) {
  const r = useApi<any[]>(`/api/topology/racks${qs({ site })}`)
  if (r.loading) return <Loading />
  if (!(r.data ?? []).length)
    return (
      <Panel>
        <p className="muted">Aucune baie. Créez un CI de classe « Baie », puis reliez-y les équipements par « situé dans » en renseignant leur position (U).</p>
      </Panel>
    )
  return (
    <div className="racks">
      {(r.data ?? []).map((k) => {
        const units = Math.max(1, k.units)
        const cells: any[] = []
        const occupied = new Map<number, any>()
        for (const it of k.items) for (let u = it.u; u < it.u + (it.height || 1); u++) occupied.set(u, it)
        for (let u = units; u >= 1; u--) {
          const it = occupied.get(u)
          if (it && u === it.u + (it.height || 1) - 1) cells.push({ u, it, span: it.height || 1 })
          else if (!it) cells.push({ u })
        }
        return (
          <Panel key={k.id} title={<Link className="link" to={`/cmdb/ci/${k.id}`}>{k.name}</Link>} actions={<span className="muted small">{k.site ?? ''} · {units} U</span>}>
            <div className="rack" style={{ gridTemplateRows: `repeat(${units}, 22px)` }}>
              {cells.map((c) =>
                c.it ? (
                  <Link key={c.u} to={`/cmdb/ci/${c.it.node.id}`} className={`rack-item ${c.it.node.online === false ? 'rack-off' : ''}`} style={{ gridRow: `span ${c.span}` }} title={c.it.node.class_label}>
                    <span className="rack-u">{c.it.u}</span> {c.it.node.label}
                  </Link>
                ) : (
                  <div key={c.u} className="rack-empty">
                    <span className="rack-u">{c.u}</span>
                  </div>
                ),
              )}
            </div>
            {k.unplaced.length > 0 && (
              <p className="muted small" style={{ marginTop: 8 }}>
                Sans position : {k.unplaced.map((x: any) => x.node.label).join(', ')}
              </p>
            )}
          </Panel>
        )
      })}
    </div>
  )
}

function Where() {
  const [q, setQ] = useState('')
  const [go, setGo] = useState('')
  const r = useApi<any>(go ? `/api/topology/where${qs({ q: go })}` : null)
  return (
    <Panel title="Où est branché… ?">
      <form
        className="row"
        onSubmit={(e) => {
          e.preventDefault()
          setGo(q.trim())
        }}
      >
        <SearchBox value={q} onChange={setQ} placeholder="Adresse MAC, adresse IP ou nom de CI" />
        <Button variant="primary" type="submit" disabled={!q.trim()}>
          Chercher
        </Button>
      </form>
      {r.loading && <Loading />}
      <ErrorBox error={r.error} />
      {r.data && (
        <div className="stack" style={{ marginTop: 12 }}>
          {r.data.macs?.length > 0 && <p className="muted small">MAC recherchées : {r.data.macs.join(', ')}</p>}
          <DataTable
            dense
            rows={r.data.locations ?? []}
            rowKey={(x: any) => `${x.mac}-${x.switch_id}-${x.port}`}
            empty="Introuvable dans les tables MAC collectées."
            columns={[
              { key: 'mac', label: 'MAC', render: (x: any) => <span className="mono small">{x.mac}</span> },
              { key: 'switch', label: 'Switch', render: (x: any) => <CILink id={x.switch_id} name={x.switch} /> },
              { key: 'port', label: 'Port', render: (x: any) => <span className="mono">{x.port ?? '?'}</span> },
              { key: 'vlan', label: 'VLAN', align: 'right' },
              { key: 'is_uplink', label: '', render: (x: any) => (x.is_uplink ? <Badge tone="warn">liaison montante : vu à travers</Badge> : <Badge tone="ok">port d’accès</Badge>) },
              { key: 'mac_count', label: 'MAC sur le port', align: 'right' },
              { key: 'last_seen', label: 'Vu', render: (x: any) => <span className="muted small">{ago(x.last_seen)}</span> },
            ]}
          />
        </div>
      )}
    </Panel>
  )
}

function Settings() {
  const { can } = useAuth()
  const r = useApi<any>('/api/topology/settings')
  const creds = useCredentials()
  const [v, setV] = useState<any>(null)
  const { run, busy } = useAction()
  const s = v ?? r.data
  const admin = can('settings.admin')
  if (!s) return <ErrorBox error={r.error} />
  return (
    <Panel title="Collecte de topologie">
      <div className="stack" style={{ maxWidth: 520 }}>
        <Field label="Intervalle de collecte (minutes)">
          <Input type="number" min={5} value={s.interval_minutes} disabled={!admin} onChange={(e) => setV({ ...s, interval_minutes: Number(e.target.value) })} />
        </Field>
        <Field label="Identifiants SNMP par défaut">
          <Select value={s.default_credential_id ?? ''} disabled={!admin} onChange={(e) => setV({ ...s, default_credential_id: e.target.value || null })} options={[{ value: '', label: '—' }, ...(creds.data ?? []).map((c) => ({ value: c.id, label: c.name }))]} />
        </Field>
        <Field label="Supprimer les liens déduits non revus depuis (jours)">
          <Input type="number" min={1} value={s.stale_days} disabled={!admin} onChange={(e) => setV({ ...s, stale_days: Number(e.target.value) })} />
        </Field>
        <Check label="Ajouter automatiquement les CI réseau administrables ayant une IP" checked={s.auto_add} onChange={(x) => admin && setV({ ...s, auto_add: x })} />
        {admin && (
          <div>
            <Button variant="primary" busy={busy} disabled={!v} onClick={() => run(() => api.put('/api/topology/settings', s), 'Réglages enregistrés').then(() => { setV(null); r.reload() })}>
              Enregistrer
            </Button>
          </div>
        )}
      </div>
    </Panel>
  )
}

type Tab = ViewKind | 'racks' | 'devices' | 'links' | 'where' | 'settings'

export default function TopologyPage() {
  const [sp, setSp] = useSearchParams()
  const tab = (sp.get('tab') as Tab) || 'physical'
  const site = sp.get('site') ?? ''
  const sites = useApi<any[]>('/api/sites')
  const set = (k: string, v: string) => {
    const n = new URLSearchParams(sp)
    if (v) n.set(k, v)
    else n.delete(k)
    setSp(n, { replace: true })
  }
  return (
    <div className="page">
      <PageHeader
        title="Topologie"
        subtitle="Cartes du réseau physique, des sous-réseaux et des services, construites depuis SNMP, l’inventaire et la CMDB."
        actions={
          (sites.data ?? []).length > 0 && (
            <Select aria-label="Site" style={{ width: 'auto' }} value={site} onChange={(e) => set('site', e.target.value)} options={[{ value: '', label: 'Tous les sites' }, ...(sites.data ?? []).map((s) => ({ value: s.id, label: s.name }))]} />
          )
        }
      />
      <Tabs
        value={tab}
        onChange={(t) => set('tab', t)}
        tabs={[
          { id: 'physical', label: 'Physique' },
          { id: 'logical', label: 'Logique' },
          { id: 'services', label: 'Services' },
          { id: 'racks', label: 'Baies' },
          { id: 'devices', label: 'Équipements' },
          { id: 'links', label: 'Liens' },
          { id: 'where', label: 'Où est ?' },
          { id: 'settings', label: 'Réglages' },
        ]}
      />
      {(tab === 'physical' || tab === 'logical' || tab === 'services') && <TopoMap kind={tab} site={site} />}
      {tab === 'racks' && <Racks site={site} />}
      {tab === 'devices' && <Devices />}
      {tab === 'links' && <Links />}
      {tab === 'where' && <Where />}
      {tab === 'settings' && <Settings />}
    </div>
  )
}
