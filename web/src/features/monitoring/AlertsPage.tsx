import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, qs } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { describeTargets, TargetPicker, targetsEmpty, type Targets } from '@/components/TargetPicker'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Modal, Notice, PageHeader, Panel, Select, Tabs, Textarea, useAction, type Tone } from '@/components/ui'

const sevTone: Record<string, [Tone, string]> = {
  critical: ['bad', 'Critique'],
  warning: ['warn', 'Avertissement'],
  info: ['info', 'Information'],
}
function Severity({ s }: { s: string }) {
  const [t, l] = sevTone[s] ?? ['muted', s]
  return <Badge tone={t}>{l}</Badge>
}

// ---------- Alertes ----------

function AlertList({ state }: { state: 'open' | 'resolved' }) {
  const { can } = useAuth()
  const r = useApi<any[]>(`/api/alerts${qs({ state })}`, { interval: 30000 })
  const { run } = useAction()
  return (
    <Panel flush>
      <ErrorBox error={r.error} />
      <DataTable
        rows={r.data ?? []}
        rowKey={(a) => a.id}
        empty={state === 'open' ? 'Aucune alerte ouverte. Tout est au vert.' : 'Aucune alerte résolue sur les 90 derniers jours.'}
        columns={[
          { key: 'severity', label: 'Gravité', sortable: true, render: (a) => <Severity s={a.severity} /> },
          {
            key: 'message',
            label: 'Alerte',
            render: (a) => (
              <div>
                <div className="cell-main">
                  {a.message}
                  {a.masked && (
                    <>
                      {' '}
                      <Badge tone="muted">Masquée</Badge>
                    </>
                  )}
                </div>
                <div className="cell-sub">
                  {a.probe_id ? (
                    <Link className="link" to={`/probes/${a.probe_id}`}>
                      Sonde {a.probe_name}
                    </Link>
                  ) : (
                    a.rule_name
                  )}
                  {a.masked && a.masked_reason ? ` · ${a.masked_reason}` : ''}
                </div>
              </div>
            ),
          },
          {
            key: 'hostname',
            label: 'Machine',
            sortable: true,
            render: (a) =>
              a.machine_id ? (
                <Link className="link" to={`/machines/${a.machine_id}`}>
                  {a.hostname}
                </Link>
              ) : (
                '—'
              ),
          },
          { key: 'opened_at', label: 'Depuis', sortable: true, render: (a) => dateTime(a.opened_at) },
          state === 'resolved'
            ? { key: 'resolved_at', label: 'Résolue', render: (a) => dateTime(a.resolved_at) }
            : {
                key: 'ack',
                label: 'Prise en compte',
                render: (a) =>
                  a.acknowledged ? (
                    <span className="muted">par {a.acknowledged_by}</span>
                  ) : can('alerts.write') ? (
                    <Button variant="ghost" icon="check" onClick={() => run(() => api.post(`/api/alerts/${a.id}/ack`).then(r.reload), 'Alerte prise en compte')}>
                      Prendre en compte
                    </Button>
                  ) : (
                    '—'
                  ),
              },
        ]}
      />
    </Panel>
  )
}

// ---------- Règles ----------

interface Rule {
  id?: string
  name: string
  kind: 'metric' | 'offline' | 'service' | 'security' | 'event'
  metric: string
  operator: string
  threshold: number
  duration_minutes: number
  param: string
  severity: string
  targets: Targets
  channel_ids: string[]
  enabled: boolean
  create_incident?: boolean
  incident_priority?: number
  incident_auto_resolve?: boolean
  remediation_script_id?: string | null
  remediation_max_runs?: number
  remediation_delay_seconds?: number
}

const kindLabel: Record<string, string> = {
  metric: 'Seuil de mesure',
  offline: 'Machine injoignable',
  service: 'Service arrêté',
  security: 'Point de sécurité',
  event: 'Événement des journaux',
}
const metricLabel: Record<string, string> = { cpu: 'Processeur (%)', mem: 'Mémoire (%)', disk: 'Disque le plus rempli (%)', temp: 'Température (°C)' }
const securityChecks = [
  { value: 'firewall_off', label: 'Pare-feu désactivé' },
  { value: 'antivirus_off', label: 'Antivirus absent ou désactivé' },
  { value: 'antivirus_outdated', label: 'Signatures antivirus anciennes' },
  { value: 'disk_unencrypted', label: 'Disque système non chiffré' },
  { value: 'autoupdate_off', label: 'Mises à jour automatiques désactivées' },
  { value: 'pending_reboot', label: 'Redémarrage en attente' },
]

function describeRule(r: Rule) {
  switch (r.kind) {
    case 'metric':
      return `${metricLabel[r.metric] ?? r.metric} ${r.operator} ${r.threshold} pendant ${r.duration_minutes} min`
    case 'offline':
      return `Sans contact depuis ${r.duration_minutes} min`
    case 'service':
      return `Service « ${r.param} » arrêté depuis ${r.duration_minutes} min`
    case 'security':
      return securityChecks.find((c) => c.value === r.param)?.label ?? r.param
    case 'event':
      return `Événement « ${r.param} »`
  }
}

function RuleModal({ rule, channels, onClose, onSaved }: { rule: Rule; channels: any[]; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState<Rule>(rule)
  const { run, busy } = useAction()
  const needsParam = f.kind === 'service' || f.kind === 'security' || f.kind === 'event'
  const valid = f.name.trim() && !targetsEmpty(f.targets) && (!needsParam || f.param.trim())
  return (
    <Modal
      title={f.id ? 'Modifier la règle' : 'Nouvelle règle d’alerte'}
      onClose={onClose}
      size="lg"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!valid}
            onClick={() =>
              run(async () => {
                if (f.id) await api.put(`/api/alerts/rules/${f.id}`, f)
                else await api.post('/api/alerts/rules', f)
                onSaved()
                onClose()
              }, 'Règle enregistrée')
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
            <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} autoFocus />
          </Field>
          <Field label="Type">
            <Select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value as Rule['kind'], param: '' })} options={Object.entries(kindLabel).map(([value, label]) => ({ value, label }))} />
          </Field>
          <Field label="Gravité">
            <Select
              value={f.severity}
              onChange={(e) => setF({ ...f, severity: e.target.value })}
              options={[
                { value: 'critical', label: 'Critique' },
                { value: 'warning', label: 'Avertissement' },
                { value: 'info', label: 'Information' },
              ]}
            />
          </Field>
          {f.kind === 'metric' && (
            <>
              <Field label="Mesure">
                <Select value={f.metric} onChange={(e) => setF({ ...f, metric: e.target.value })} options={Object.entries(metricLabel).map(([value, label]) => ({ value, label }))} />
              </Field>
              <Field label="Condition">
                <Select
                  value={f.operator}
                  onChange={(e) => setF({ ...f, operator: e.target.value })}
                  options={[
                    { value: '>', label: 'supérieure à' },
                    { value: '<', label: 'inférieure à' },
                  ]}
                />
              </Field>
              <Field label="Seuil">
                <Input type="number" value={f.threshold} onChange={(e) => setF({ ...f, threshold: Number(e.target.value) })} />
              </Field>
            </>
          )}
          {f.kind === 'service' && (
            <Field label="Nom du service" hint="Nom technique (ex. Spooler, sshd, nginx). Il doit aussi être surveillé (onglet Surveillance).">
              <Input value={f.param} onChange={(e) => setF({ ...f, param: e.target.value })} className="input mono" />
            </Field>
          )}
          {f.kind === 'security' && (
            <Field label="Point vérifié">
              <Select value={f.param} onChange={(e) => setF({ ...f, param: e.target.value })} options={[{ value: '', label: 'Choisir…' }, ...securityChecks]} />
            </Field>
          )}
          {f.kind === 'event' && (
            <Field label="Identifiant ou texte de l’événement" hint="Un numéro (ex. 41 = arrêt brutal) ou un texte contenu dans le message.">
              <Input value={f.param} onChange={(e) => setF({ ...f, param: e.target.value })} />
            </Field>
          )}
          {f.kind !== 'security' && f.kind !== 'event' && (
            <Field label="Durée avant déclenchement (minutes)">
              <Input type="number" min={1} value={f.duration_minutes} onChange={(e) => setF({ ...f, duration_minutes: Number(e.target.value) })} />
            </Field>
          )}
          <div className="full">
            <Check label="Règle active" checked={f.enabled} onChange={(v) => setF({ ...f, enabled: v })} />
          </div>
        </div>
        <Field label="Notifier">
          {channels.length ? (
            <div className="row">
              {channels.map((c) => (
                <Check
                  key={c.id}
                  label={c.name}
                  checked={f.channel_ids.includes(c.id)}
                  onChange={(on) => setF({ ...f, channel_ids: on ? [...f.channel_ids, c.id] : f.channel_ids.filter((x) => x !== c.id) })}
                />
              ))}
            </div>
          ) : (
            <p className="muted">Aucun canal de notification. L’alerte apparaîtra seulement dans la console.</p>
          )}
        </Field>
        <Field label="Support" hint="Le ticket est rattaché au CI de la machine et suit les délais de service.">
          <div className="stack">
            <Check label="Ouvrir un incident à chaque déclenchement" checked={!!f.create_incident} onChange={(v) => setF({ ...f, create_incident: v })} />
            {f.create_incident && (
              <div className="row">
                <Select
                  aria-label="Priorité de l’incident"
                  style={{ width: "auto" }}
                  value={String(f.incident_priority ?? 3)}
                  onChange={(e) => setF({ ...f, incident_priority: Number(e.target.value) })}
                  options={[1, 2, 3, 4].map((p) => ({ value: String(p), label: `Priorité P${p}` }))}
                />
                <Check label="Résoudre l’incident au retour à la normale" checked={!!f.incident_auto_resolve} onChange={(v) => setF({ ...f, incident_auto_resolve: v })} />
              </div>
            )}
          </div>
        </Field>
        <Remediation f={f} setF={setF} />
        <Field label="Machines concernées">
          <TargetPicker value={f.targets} onChange={(targets) => setF({ ...f, targets })} />
        </Field>
      </div>
    </Modal>
  )
}

function Remediation({ f, setF }: { f: Rule; setF: (r: Rule) => void }) {
  const { can } = useAuth()
  const scripts = useApi<any[]>(can('scripts.read') ? '/api/scripts' : null)
  if (!can('scripts.run')) {
    return f.remediation_script_id ? <Notice tone="info">Remédiation automatique configurée (modifiable avec le droit d’exécuter des scripts).</Notice> : null
  }
  return (
    <Field
      label="Remédiation automatique"
      hint="Le script est lancé sur la machine à l’ouverture de l’alerte, sous l’acteur « Régie (remédiation) ». Le résultat est noté dans l’incident lié. Rien n’est lancé pour une alerte masquée ou en maintenance."
    >
      <div className="stack">
        <Select
          aria-label="Script de remédiation"
          value={f.remediation_script_id ?? ''}
          onChange={(e) => setF({ ...f, remediation_script_id: e.target.value || null })}
          options={[{ value: '', label: 'Aucune' }, ...(scripts.data ?? []).map((s) => ({ value: s.id, label: s.name }))]}
        />
        {f.remediation_script_id && (
          <div className="row">
            <Select
              aria-label="Exécutions maximales par machine sur 24 heures"
              style={{ width: 'auto' }}
              value={String(f.remediation_max_runs ?? 1)}
              onChange={(e) => setF({ ...f, remediation_max_runs: Number(e.target.value) })}
              options={[1, 2, 3, 4, 5].map((n) => ({ value: String(n), label: `${n} fois max. par machine sur 24 h` }))}
            />
            <Select
              aria-label="Délai avant exécution"
              style={{ width: 'auto' }}
              value={String(f.remediation_delay_seconds ?? 0)}
              onChange={(e) => setF({ ...f, remediation_delay_seconds: Number(e.target.value) })}
              options={[
                { value: '0', label: 'Immédiatement' },
                { value: '60', label: 'Après 1 minute' },
                { value: '300', label: 'Après 5 minutes' },
                { value: '900', label: 'Après 15 minutes' },
                { value: '3600', label: 'Après 1 heure' },
              ]}
            />
          </div>
        )}
      </div>
    </Field>
  )
}

function Rules() {
  const { can } = useAuth()
  const rules = useApi<Rule[]>('/api/alerts/rules')
  const channels = useApi<any[]>('/api/alerts/channels')
  const [edit, setEdit] = useState<Rule | null>(null)
  const [del, setDel] = useState<Rule | null>(null)
  const write = can('alerts.write')
  return (
    <Panel
      flush
      title="Règles d’alerte"
      actions={
        write && (
          <Button
            variant="primary"
            icon="plus"
            onClick={() =>
              setEdit({ name: '', kind: 'metric', metric: 'disk', operator: '>', threshold: 90, duration_minutes: 10, param: '', severity: 'warning', targets: { all: true }, channel_ids: [], enabled: true })
            }
          >
            Nouvelle règle
          </Button>
        )
      }
    >
      <ErrorBox error={rules.error} />
      <DataTable
        rows={rules.data ?? []}
        rowKey={(r) => r.id!}
        empty="Aucune règle."
        columns={[
          {
            key: 'name',
            label: 'Règle',
            sortable: true,
            render: (r) => (
              <div>
                <div className="cell-main">{r.name}</div>
                <div className="cell-sub">{describeRule(r)}</div>
              </div>
            ),
          },
          { key: 'severity', label: 'Gravité', render: (r) => <Severity s={r.severity} /> },
          { key: 'targets', label: 'Cibles', render: (r) => describeTargets(r.targets) },
          { key: 'channels', label: 'Notifications', render: (r) => (r.channel_ids?.length ? `${r.channel_ids.length} canal(aux)` : <span className="muted">console seule</span>) },
          { key: 'enabled', label: 'État', render: (r) => (r.enabled ? <Badge tone="ok">Active</Badge> : <Badge>Désactivée</Badge>) },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (r) =>
              write && (
                <span className="row" style={{ justifyContent: 'flex-end' }}>
                  <IconButton icon="edit" label="Modifier" onClick={() => setEdit(r)} />
                  <IconButton icon="trash" label="Supprimer" onClick={() => setDel(r)} />
                </span>
              ),
          },
        ]}
      />
      {edit && <RuleModal rule={edit} channels={channels.data ?? []} onClose={() => setEdit(null)} onSaved={rules.reload} />}
      {del && (
        <Confirm
          title="Supprimer la règle"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/alerts/rules/${del.id}`)
            rules.reload()
          }}
        >
          La règle « {del.name} » et ses alertes ouvertes seront supprimées.
        </Confirm>
      )}
    </Panel>
  )
}

// ---------- Canaux ----------

const channelKinds = [
  { value: 'email', label: 'E-mail' },
  { value: 'teams', label: 'Microsoft Teams' },
  { value: 'ntfy', label: 'ntfy' },
  { value: 'homeassistant', label: 'Home Assistant (webhook)' },
  { value: 'webhook', label: 'Webhook JSON' },
]

function ChannelModal({ channel, onClose, onSaved }: { channel: any; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState({ name: channel.name ?? '', kind: channel.kind ?? 'email', enabled: channel.enabled ?? true, url: '', token: '', recipients: '' })
  const { run, busy } = useAction()
  const editing = !!channel.id
  return (
    <Modal
      title={editing ? 'Modifier le canal' : 'Nouveau canal de notification'}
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
                const body = {
                  name: f.name,
                  kind: f.kind,
                  enabled: f.enabled,
                  config: { url: f.url, token: f.token, recipients: f.recipients.split(/[,;\s]+/).filter(Boolean) },
                }
                if (editing) await api.put(`/api/alerts/channels/${channel.id}`, body)
                else await api.post('/api/alerts/channels', body)
                onSaved()
                onClose()
              }, 'Canal enregistré')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="stack">
        <Field label="Nom">
          <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} autoFocus />
        </Field>
        <Field label="Type">
          <Select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })} options={channelKinds} />
        </Field>
        {editing && <Notice>Laissez la destination vide pour conserver celle déjà enregistrée ({channel.target}).</Notice>}
        {f.kind === 'email' ? (
          <Field label="Destinataires" hint="Adresses séparées par des virgules. Le serveur d’envoi se règle dans l’onglet E-mail.">
            <Textarea value={f.recipients} onChange={(e) => setF({ ...f, recipients: e.target.value })} />
          </Field>
        ) : (
          <>
            <Field
              label="URL"
              hint={
                f.kind === 'ntfy'
                  ? 'Ex. https://ntfy.sh/mon-sujet'
                  : f.kind === 'homeassistant'
                    ? 'URL du webhook Home Assistant (http://…/api/webhook/<id>)'
                    : f.kind === 'teams'
                      ? 'URL du webhook entrant (Workflows) du canal Teams'
                      : 'Reçoit un POST JSON par alerte'
              }
            >
              <Input value={f.url} onChange={(e) => setF({ ...f, url: e.target.value })} className="input mono" />
            </Field>
            {(f.kind === 'ntfy' || f.kind === 'webhook') && (
              <Field label="Jeton d’accès (facultatif)" hint="Envoyé en en-tête Authorization: Bearer. Stocké chiffré.">
                <Input type="password" value={f.token} onChange={(e) => setF({ ...f, token: e.target.value })} autoComplete="off" />
              </Field>
            )}
          </>
        )}
        <Check label="Canal actif" checked={f.enabled} onChange={(v) => setF({ ...f, enabled: v })} />
      </div>
    </Modal>
  )
}

function Channels() {
  const { can } = useAuth()
  const admin = can('settings.admin')
  const list = useApi<any[]>('/api/alerts/channels')
  const [edit, setEdit] = useState<any>(null)
  const [del, setDel] = useState<any>(null)
  const { run } = useAction()
  return (
    <Panel
      flush
      title="Canaux de notification"
      actions={
        admin && (
          <Button variant="primary" icon="plus" onClick={() => setEdit({})}>
            Nouveau canal
          </Button>
        )
      }
    >
      <ErrorBox error={list.error} />
      <DataTable
        rows={list.data ?? []}
        rowKey={(c) => c.id}
        empty="Aucun canal : les alertes restent visibles dans la console uniquement."
        columns={[
          { key: 'name', label: 'Canal', sortable: true, render: (c) => <span className="cell-main">{c.name}</span> },
          { key: 'kind', label: 'Type', render: (c) => channelKinds.find((k) => k.value === c.kind)?.label ?? c.kind },
          { key: 'target', label: 'Destination', render: (c) => <span className="mono small">{c.target}</span> },
          { key: 'enabled', label: 'État', render: (c) => (c.enabled ? <Badge tone="ok">Actif</Badge> : <Badge>Inactif</Badge>) },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (c) =>
              admin && (
                <span className="row" style={{ justifyContent: 'flex-end' }}>
                  <Button variant="ghost" onClick={() => run(() => api.post(`/api/alerts/channels/${c.id}/test`), 'Notification de test envoyée')}>
                    Tester
                  </Button>
                  <IconButton icon="edit" label="Modifier" onClick={() => setEdit(c)} />
                  <IconButton icon="trash" label="Supprimer" onClick={() => setDel(c)} />
                </span>
              ),
          },
        ]}
      />
      {edit && <ChannelModal channel={edit} onClose={() => setEdit(null)} onSaved={list.reload} />}
      {del && (
        <Confirm
          title="Supprimer le canal"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/alerts/channels/${del.id}`)
            list.reload()
          }}
        >
          Les règles qui utilisent « {del.name} » ne notifieront plus par ce canal.
        </Confirm>
      )}
    </Panel>
  )
}

// ---------- Surveillance (services et journaux) ----------

function WatchModal({ watch, onClose, onSaved }: { watch: any; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState({ name: watch.name ?? '', targets: (watch.targets ?? { all: true }) as Targets, services: (watch.services ?? []).join('\n'), event_level: watch.event_level ?? 'error' })
  const { run, busy } = useAction()
  return (
    <Modal
      title={watch.id ? 'Modifier la surveillance' : 'Nouvelle surveillance'}
      onClose={onClose}
      size="lg"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!f.name.trim() || targetsEmpty(f.targets)}
            onClick={() =>
              run(async () => {
                const body = { name: f.name, targets: f.targets, services: f.services.split(/[\n,]+/).map((s: string) => s.trim()).filter(Boolean), event_level: f.event_level }
                if (watch.id) await api.put(`/api/monitoring/watch/${watch.id}`, body)
                else await api.post('/api/monitoring/watch', body)
                onSaved()
                onClose()
              }, 'Surveillance enregistrée, envoyée aux agents connectés')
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
            <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} autoFocus />
          </Field>
          <Field label="Événements collectés">
            <Select
              value={f.event_level}
              onChange={(e) => setF({ ...f, event_level: e.target.value })}
              options={[
                { value: 'error', label: 'Erreurs et critiques' },
                { value: 'warning', label: 'Avertissements, erreurs et critiques' },
              ]}
            />
          </Field>
        </div>
        <Field label="Services à surveiller" hint="Un nom technique par ligne (ex. Spooler, W32Time, sshd, docker).">
          <Textarea className="input textarea mono" value={f.services} onChange={(e) => setF({ ...f, services: e.target.value })} />
        </Field>
        <Field label="Machines concernées">
          <TargetPicker value={f.targets} onChange={(targets) => setF({ ...f, targets })} />
        </Field>
      </div>
    </Modal>
  )
}

function Watch() {
  const { can } = useAuth()
  const list = useApi<any[]>('/api/monitoring/watch')
  const [edit, setEdit] = useState<any>(null)
  const [del, setDel] = useState<any>(null)
  const write = can('alerts.write')
  return (
    <Panel
      flush
      title="Ce que les agents surveillent"
      actions={
        write && (
          <Button variant="primary" icon="plus" onClick={() => setEdit({})}>
            Nouvelle surveillance
          </Button>
        )
      }
    >
      <ErrorBox error={list.error} />
      <DataTable
        rows={list.data ?? []}
        rowKey={(w) => w.id}
        empty="Aucune surveillance définie : seules les mesures (CPU, mémoire, disque) et les erreurs des journaux sont collectées."
        columns={[
          { key: 'name', label: 'Nom', sortable: true, render: (w) => <span className="cell-main">{w.name}</span> },
          { key: 'services', label: 'Services', render: (w) => (w.services?.length ? <span className="mono small">{w.services.join(', ')}</span> : '—') },
          { key: 'event_level', label: 'Journaux', render: (w) => (w.event_level === 'warning' ? 'Avertissements et plus' : 'Erreurs et plus') },
          { key: 'targets', label: 'Cibles', render: (w) => describeTargets(w.targets) },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (w) =>
              write && (
                <span className="row" style={{ justifyContent: 'flex-end' }}>
                  <IconButton icon="edit" label="Modifier" onClick={() => setEdit(w)} />
                  <IconButton icon="trash" label="Supprimer" onClick={() => setDel(w)} />
                </span>
              ),
          },
        ]}
      />
      {edit && <WatchModal watch={edit} onClose={() => setEdit(null)} onSaved={list.reload} />}
      {del && (
        <Confirm
          title="Supprimer la surveillance"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/monitoring/watch/${del.id}`)
            list.reload()
          }}
        >
          Les agents cesseront de surveiller ces services.
        </Confirm>
      )}
    </Panel>
  )
}

// ---------- SMTP ----------

function Smtp() {
  const r = useApi<any>('/api/settings/smtp')
  const [f, setF] = useState<any>(null)
  const { run, busy } = useAction()
  const v = f ?? (r.data ? { ...r.data, password: '' } : null)
  if (r.error) return <ErrorBox error={r.error} />
  if (!v) return null
  const set = (patch: any) => setF({ ...v, ...patch })
  return (
    <Panel title="Serveur d’envoi des e-mails">
      <form
        className="form-grid"
        onSubmit={(e) => {
          e.preventDefault()
          const { has_password, ...body } = v
          void has_password
          run(async () => {
            await api.put('/api/settings/smtp', { ...body, port: Number(body.port) })
            setF(null)
            r.reload()
          }, 'Réglages enregistrés')
        }}
      >
        <Field label="Serveur SMTP">
          <Input value={v.host} onChange={(e) => set({ host: e.target.value })} placeholder="smtp.example.org" />
        </Field>
        <Field label="Port">
          <Input type="number" value={v.port || ''} onChange={(e) => set({ port: e.target.value })} placeholder="587" />
        </Field>
        <Field label="Sécurité">
          <Select
            value={v.security || 'starttls'}
            onChange={(e) => set({ security: e.target.value })}
            options={[
              { value: 'starttls', label: 'STARTTLS (port 587)' },
              { value: 'tls', label: 'TLS implicite (port 465)' },
              { value: 'none', label: 'Aucune (réseau local uniquement)' },
            ]}
          />
        </Field>
        <Field label="Expéditeur">
          <Input value={v.from} onChange={(e) => set({ from: e.target.value })} placeholder="regie@example.org" />
        </Field>
        <Field label="Identifiant">
          <Input value={v.username} onChange={(e) => set({ username: e.target.value })} autoComplete="off" />
        </Field>
        <Field label="Mot de passe" hint={r.data?.has_password ? 'Un mot de passe est enregistré ; laissez vide pour le conserver.' : 'Stocké chiffré sur le serveur.'}>
          <Input type="password" value={v.password} onChange={(e) => set({ password: e.target.value })} autoComplete="new-password" />
        </Field>
        <div className="row">
          <Button variant="primary" type="submit" busy={busy}>
            Enregistrer
          </Button>
        </div>
      </form>
    </Panel>
  )
}

type TabId = 'open' | 'resolved' | 'rules' | 'watch' | 'channels' | 'smtp'

export default function AlertsPage() {
  const { can } = useAuth()
  const [params, setParams] = useSearchParams()
  const tabs: { id: TabId; label: string }[] = [
    { id: 'open', label: 'Ouvertes' },
    { id: 'resolved', label: 'Résolues' },
    { id: 'rules', label: 'Règles' },
    { id: 'watch', label: 'Surveillance' },
    { id: 'channels', label: 'Notifications' },
  ]
  if (can('settings.admin')) tabs.push({ id: 'smtp', label: 'E-mail' })
  const tab = (tabs.find((t) => t.id === params.get('tab'))?.id ?? 'open') as TabId
  return (
    <div className="page">
      <PageHeader title="Alertes" subtitle="Évaluées toutes les 30 secondes. Une alerte se résout d’elle-même quand la condition disparaît." />
      <Tabs tabs={tabs} value={tab} onChange={(v) => setParams({ tab: v }, { replace: true })} />
      {tab === 'open' && <AlertList state="open" />}
      {tab === 'resolved' && <AlertList state="resolved" />}
      {tab === 'rules' && <Rules />}
      {tab === 'watch' && <Watch />}
      {tab === 'channels' && <Channels />}
      {tab === 'smtp' && <Smtp />}
    </div>
  )
}
