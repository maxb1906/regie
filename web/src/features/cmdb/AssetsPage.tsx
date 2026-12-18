import { useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, ErrorBox, Field, IconButton, Input, Modal, PageHeader, Panel, Select, Tabs, useAction } from '@/components/ui'
import { CILink } from '@/components/itsm'
import { CIForm, familyLabel, useClasses, type ClassField } from './common'

const licTone: Record<string, ['ok' | 'warn' | 'bad' | 'muted', string]> = {
  ok: ['ok', 'Conforme'],
  over: ['bad', 'Dépassement'],
  expired: ['bad', 'Expirée'],
  unused: ['muted', 'Inutilisée'],
}

function Licenses() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/cmdb/licenses')
  const [inst, setInst] = useState<any>(null)
  const [creating, setCreating] = useState<string | null>(null)
  const nav = useNavigate()
  return (
    <Panel
      flush
      title="Licences logicielles"
      actions={
        can('cmdb.write') && (
          <>
            <Button icon="plus" onClick={() => setCreating('contract')}>
              Nouveau contrat
            </Button>
            <Button variant="primary" icon="plus" onClick={() => setCreating('license')}>
              Nouvelle licence
            </Button>
          </>
        )
      }
    >
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(l) => l.id}
        empty="Aucune licence. Créez un CI de classe « Licence » avec le motif du logiciel détecté (ex. Microsoft Office*)."
        columns={[
          { key: 'name', label: 'Licence', sortable: true, render: (l) => <CILink id={l.id} name={l.name} ref={l.ref} /> },
          { key: 'software_match', label: 'Logiciel', render: (l) => <span className="mono small">{l.software_match}</span> },
          { key: 'seats', label: 'Droits', align: 'right', sortable: true },
          {
            key: 'installed',
            label: 'Installations',
            align: 'right',
            sortable: true,
            render: (l) => (
              <button className="link" onClick={() => setInst(l)}>
                {l.installed}
              </button>
            ),
          },
          { key: 'end_date', label: 'Expiration', sortable: true, render: (l) => (l.end_date ? new Date(l.end_date).toLocaleDateString('fr-FR') : '—') },
          { key: 'supplier', label: 'Fournisseur', render: (l) => l.supplier ?? '—' },
          { key: 'status', label: 'État', sortable: true, render: (l) => { const [t, x] = licTone[l.status] ?? ['muted', l.status]; return <Badge tone={t}>{x}</Badge> } },
        ]}
      />
      {inst && <Installations lic={inst} onClose={() => setInst(null)} />}
      {creating && <CIForm defaultClass={creating} onClose={() => setCreating(null)} onSaved={(id) => nav(`/cmdb/ci/${id}`)} />}
    </Panel>
  )
}

function Installations({ lic, onClose }: { lic: any; onClose: () => void }) {
  const r = useApi<any[]>(`/api/cmdb/licenses/${lic.id}/installations`)
  return (
    <Modal title={`Installations — ${lic.name}`} size="lg" onClose={onClose}>
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(x, ) => x.machine_id + x.software + x.version}
        empty={r.loading ? 'Chargement…' : 'Aucune installation détectée.'}
        columns={[
          { key: 'hostname', label: 'Machine', render: (x) => <Link className="link" to={`/machines/${x.machine_id}`}>{x.hostname}</Link> },
          { key: 'software', label: 'Logiciel' },
          { key: 'version', label: 'Version', render: (x) => <span className="mono small">{x.version}</span> },
          { key: 'user', label: 'Utilisateur' },
        ]}
      />
    </Modal>
  )
}

function Expiring() {
  const [days, setDays] = useState('90')
  const r = useApi<any[]>(`/api/cmdb/expiring?days=${days}`)
  return (
    <Panel
      flush
      title="Échéances à venir"
      actions={<Select aria-label="Horizon" style={{ width: 'auto' }} value={days} onChange={(e) => setDays(e.target.value)} options={['30', '60', '90', '180', '365'].map((d) => ({ value: d, label: `${d} jours` }))} />}
    >
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(x) => x.id + x.kind}
        empty="Aucune échéance sur cette période."
        columns={[
          { key: 'end_date', label: 'Échéance', sortable: true, render: (x) => new Date(x.end_date).toLocaleDateString('fr-FR') },
          { key: 'days_left', label: 'Jours restants', align: 'right', sortable: true, render: (x) => <Badge tone={x.days_left < 0 ? 'bad' : x.days_left <= 30 ? 'warn' : 'info'}>{x.days_left < 0 ? 'dépassée' : x.days_left}</Badge> },
          { key: 'kind', label: 'Nature' },
          { key: 'name', label: 'CI', render: (x) => <CILink id={x.id} name={x.name} ref={x.ref} /> },
          { key: 'class_label', label: 'Classe' },
          { key: 'supplier', label: 'Fournisseur' },
        ]}
      />
    </Panel>
  )
}

function Duplicates() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/cmdb/duplicates')
  const { run, busy } = useAction()
  const side = (x: any) => (
    <span>
      <CILink id={x.id} name={x.name} ref={x.ref} />
      <div className="cell-sub">
        {x.class_id} · {x.serial || 'sans série'} {x.has_machine && <Badge tone="info">agent</Badge>}
      </div>
    </span>
  )
  return (
    <Panel flush title="Doublons probables" actions={<span className="muted small">Même numéro de série, même MAC ou même nom</span>}>
      <DataTable
        rows={r.data ?? []}
        rowKey={(d) => d.id}
        empty="Aucun doublon à traiter."
        columns={[
          { key: 'a', label: 'CI A', render: (d) => side(d.a) },
          { key: 'b', label: 'CI B', render: (d) => side(d.b) },
          { key: 'reason', label: 'Motif' },
          { key: 'created_at', label: 'Détecté', render: (d) => <span className="small">{dateTime(d.created_at)}</span> },
          {
            key: 'act',
            label: '',
            align: 'right',
            render: (d) =>
              can('cmdb.write') && (
                <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                  <Button variant="ghost" busy={busy} onClick={() => run(() => api.post(`/api/cmdb/duplicates/${d.id}/merge`, { keep: d.a.id }), 'Fusion effectuée').then(r.reload)}>
                    Garder A
                  </Button>
                  <Button variant="ghost" busy={busy} onClick={() => run(() => api.post(`/api/cmdb/duplicates/${d.id}/merge`, { keep: d.b.id }), 'Fusion effectuée').then(r.reload)}>
                    Garder B
                  </Button>
                  <Button variant="ghost" busy={busy} onClick={() => run(() => api.post(`/api/cmdb/duplicates/${d.id}/ignore`)).then(r.reload)}>
                    Ignorer
                  </Button>
                </span>
              ),
          },
        ]}
      />
    </Panel>
  )
}

const fieldTypes = [
  { value: 'text', label: 'Texte' },
  { value: 'textarea', label: 'Texte long' },
  { value: 'number', label: 'Nombre' },
  { value: 'date', label: 'Date' },
  { value: 'bool', label: 'Oui / non' },
  { value: 'select', label: 'Liste' },
  { value: 'url', label: 'Lien' },
]

function ClassEditor({ cls, onClose, onSaved }: { cls?: any; onClose: () => void; onSaved: () => void }) {
  const [v, setV] = useState<any>(cls ? { ...cls, fields: cls.fields.map((f: ClassField) => ({ ...f, optionsText: (f.options ?? []).join(', ') })) } : { id: '', label: '', family: 'materiel', fields: [] })
  const { run, busy } = useAction()
  const setField = (i: number, k: string, x: any) => setV((o: any) => ({ ...o, fields: o.fields.map((f: any, j: number) => (j === i ? { ...f, [k]: x } : f)) }))
  const fields = () =>
    v.fields.map((f: any) => {
      const { optionsText, ...rest } = f
      return { ...rest, options: f.type === 'select' ? String(optionsText ?? '').split(',').map((s: string) => s.trim()).filter(Boolean) : undefined }
    })
  return (
    <Modal
      title={cls ? `Classe ${cls.label}` : 'Nouvelle classe'}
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
            onClick={() =>
              run(async () => {
                if (cls) await api.put(`/api/cmdb/classes/${cls.id}`, { label: v.label, fields: fields() })
                else await api.post('/api/cmdb/classes', { id: v.id, label: v.label, family: v.family, fields: fields() })
                onSaved()
                onClose()
              }, 'Classe enregistrée')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="stack">
        <div className="form-grid">
          {!cls && (
            <Field label="Identifiant" hint="Minuscules, sans espace (ex. telephone_ip)">
              <Input value={v.id} onChange={(e) => setV({ ...v, id: e.target.value })} />
            </Field>
          )}
          <Field label="Libellé">
            <Input value={v.label} onChange={(e) => setV({ ...v, label: e.target.value })} />
          </Field>
          {!cls && (
            <Field label="Famille">
              <Select value={v.family} onChange={(e) => setV({ ...v, family: e.target.value })} options={Object.entries(familyLabel).map(([value, label]) => ({ value, label }))} />
            </Field>
          )}
        </div>
        <h3>Champs</h3>
        {v.fields.map((f: any, i: number) => (
          <div key={i} className="row" style={{ alignItems: 'flex-end' }}>
            <Field label="Clé">
              <Input value={f.key} disabled={f.builtin} onChange={(e) => setField(i, 'key', e.target.value)} />
            </Field>
            <Field label="Libellé">
              <Input value={f.label} disabled={f.builtin} onChange={(e) => setField(i, 'label', e.target.value)} />
            </Field>
            <Field label="Type">
              <Select value={f.type} disabled={f.builtin} onChange={(e) => setField(i, 'type', e.target.value)} options={fieldTypes} />
            </Field>
            {f.type === 'select' && (
              <Field label="Valeurs (virgules)">
                <Input value={f.optionsText ?? ''} disabled={f.builtin} onChange={(e) => setField(i, 'optionsText', e.target.value)} />
              </Field>
            )}
            <Check label="Obligatoire" checked={!!f.required} onChange={(x) => setField(i, 'required', x)} />
            {!f.builtin && <IconButton icon="trash" label="Retirer le champ" onClick={() => setV({ ...v, fields: v.fields.filter((_: any, j: number) => j !== i) })} />}
          </div>
        ))}
        <div>
          <Button icon="plus" onClick={() => setV({ ...v, fields: [...v.fields, { key: '', label: '', type: 'text' }] })}>
            Ajouter un champ
          </Button>
        </div>
      </div>
    </Modal>
  )
}

function Classes() {
  const { can } = useAuth()
  const r = useClasses()
  const [edit, setEdit] = useState<any>(null)
  const admin = can('cmdb.write')
  return (
    <Panel
      flush
      title="Classes de CI"
      actions={
        admin && (
          <Button icon="plus" onClick={() => setEdit({})}>
            Nouvelle classe
          </Button>
        )
      }
    >
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(c) => c.id}
        onRowClick={admin ? (c) => setEdit(c) : undefined}
        columns={[
          { key: 'label', label: 'Classe', render: (c) => <span className="cell-main">{c.label}</span> },
          { key: 'id', label: 'Identifiant', render: (c) => <span className="mono small">{c.id}</span> },
          { key: 'family', label: 'Famille', render: (c) => familyLabel[c.family] ?? c.family },
          { key: 'fields', label: 'Champs', align: 'right', render: (c) => c.fields.length },
          { key: 'count', label: 'CI', align: 'right' },
          { key: 'builtin', label: '', render: (c) => c.builtin && <Badge>intégrée</Badge> },
        ]}
      />
      {edit && <ClassEditor cls={edit.id ? edit : undefined} onClose={() => setEdit(null)} onSaved={r.reload} />}
    </Panel>
  )
}

function Settings() {
  const { can } = useAuth()
  const r = useApi<any>('/api/cmdb/settings')
  const channels = useApi<any[]>(can('alerts.read') || can('settings.admin') ? '/api/alerts/channels' : null)
  const portal = useApi<any>('/api/portal-admin/settings')
  const { run, busy } = useAction()
  const [v, setV] = useState<any>(null)
  const [p, setP] = useState<any>(null)
  const s = v ?? r.data
  const ps = p ?? portal.data
  const admin = can('settings.admin')
  if (!s || !ps) return <ErrorBox error={r.error ?? portal.error} />
  return (
    <div className="grid-2">
      <Panel title="CMDB">
        <div className="stack">
          <Field label="Machine absente de l’inventaire depuis (jours)" hint="Au-delà, le CI passe « à vérifier »">
            <Input type="number" min={1} value={s.missing_days} disabled={!admin} onChange={(e) => setV({ ...s, missing_days: Number(e.target.value) })} />
          </Field>
          <Field label="Rappels d’échéance (jours avant, séparés par des virgules)">
            <Input
              value={(s.expiry_thresholds ?? []).join(', ')}
              disabled={!admin}
              onChange={(e) => setV({ ...s, expiry_thresholds: e.target.value.split(',').map((x) => Number(x.trim())).filter((x) => !Number.isNaN(x)) })}
            />
          </Field>
          <Field label="Canaux de notification des échéances">
            <div className="stack">
              {(channels.data ?? []).map((c) => (
                <Check
                  key={c.id}
                  label={c.name}
                  checked={(s.expiry_channel_ids ?? []).includes(c.id)}
                  onChange={(x) => setV({ ...s, expiry_channel_ids: x ? [...(s.expiry_channel_ids ?? []), c.id] : s.expiry_channel_ids.filter((y: string) => y !== c.id) })}
                />
              ))}
              {(channels.data ?? []).length === 0 && <span className="muted small">Aucun canal d’alerte configuré.</span>}
            </div>
          </Field>
          <p className="muted small">La CMDB ne contient que les machines du parc (avec agent) et les éléments ajoutés à la main ; un équipement découvert s’y ajoute depuis <Link className="link" to="/discovery">Découverte réseau</Link>.</p>
          {admin && (
            <div>
              <Button variant="primary" busy={busy} disabled={!v} onClick={() => run(() => api.put('/api/cmdb/settings', s), 'Réglages enregistrés').then(() => { setV(null); r.reload() })}>
                Enregistrer
              </Button>
            </div>
          )}
        </div>
      </Panel>
      <Panel title="Portail utilisateur">
        <div className="stack">
          <Check label="Portail ouvert" hint="Accessible à l’adresse /portal pour les contacts invités" checked={ps.enabled} onChange={(x) => admin && setP({ ...ps, enabled: x })} />
          <Check label="Double authentification obligatoire" checked={ps.require_mfa} onChange={(x) => admin && setP({ ...ps, require_mfa: x })} />
          <Field label="Titre">
            <Input value={ps.title} disabled={!admin} onChange={(e) => setP({ ...ps, title: e.target.value })} />
          </Field>
          <Field label="Message d’accueil">
            <Input value={ps.welcome} disabled={!admin} onChange={(e) => setP({ ...ps, welcome: e.target.value })} />
          </Field>
          {admin && (
            <div className="row">
              <Button variant="primary" busy={busy} disabled={!p} onClick={() => run(() => api.put('/api/portal-admin/settings', ps), 'Portail enregistré').then(() => { setP(null); portal.reload() })}>
                Enregistrer
              </Button>
              <a className="link" href="/portal/" target="_blank" rel="noreferrer">
                Ouvrir le portail
              </a>
            </div>
          )}
        </div>
      </Panel>
    </div>
  )
}

type Tab = 'licenses' | 'expiring' | 'duplicates' | 'classes' | 'settings'

export default function AssetsPage() {
  const [sp, setSp] = useSearchParams()
  const tab = (sp.get('tab') as Tab) || 'licenses'
  return (
    <div className="page">
      <PageHeader title="Licences et contrats" subtitle="Conformité des licences, échéances de contrats et de garanties, qualité de la CMDB." />
      <Tabs
        value={tab}
        onChange={(t) => setSp({ tab: t }, { replace: true })}
        tabs={[
          { id: 'licenses', label: 'Licences' },
          { id: 'expiring', label: 'Échéances' },
          { id: 'duplicates', label: 'Doublons' },
          { id: 'classes', label: 'Classes' },
          { id: 'settings', label: 'Réglages' },
        ]}
      />
      {tab === 'licenses' && <Licenses />}
      {tab === 'expiring' && <Expiring />}
      {tab === 'duplicates' && <Duplicates />}
      {tab === 'classes' && <Classes />}
      {tab === 'settings' && <Settings />}
    </div>
  )
}
