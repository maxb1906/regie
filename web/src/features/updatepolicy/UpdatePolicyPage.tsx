import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Meter, Modal, Notice, PageHeader, Panel, SearchBox, Select, Tabs, Textarea, useAction } from '@/components/ui'
import { CILink, Figure, Figures, TicketStatus } from '@/components/itsm'
import { categoryLabel, rebootOptions } from '@/features/patch/common'

const waveState: Record<string, ['ok' | 'warn' | 'bad' | 'info' | 'muted', string]> = {
  awaiting_change: ['warn', 'Attend le changement'],
  approved: ['info', 'En déploiement'],
  done: ['ok', 'Terminée'],
  cancelled: ['muted', 'Annulée'],
}

function WaveState({ s }: { s: string }) {
  const [t, l] = waveState[s] ?? ['muted', s]
  return <Badge tone={t}>{l}</Badge>
}

const managerLabel: Record<string, string> = { winget: 'winget (Windows)', brew: 'Homebrew', 'brew-cask': 'Homebrew Cask' }

// ---------- Vue d'ensemble ----------

function Overview() {
  const { can } = useAuth()
  const r = useApi<any>('/api/updatepolicy/overview', { interval: 60000 })
  const { run, busy } = useAction()
  const d = r.data
  if (!d) return <ErrorBox error={r.error} onRetry={r.reload} />
  return (
    <div className="stack">
      {!d.enabled && <Notice tone="warn">La politique automatique est désactivée : aucune vague n’est créée. Activez-la dans les réglages.</Notice>}
      <Figures>
        <Figure label="Anneaux" value={d.rings.length} />
        <Figure label="Machines hors anneau" value={d.machines_without_ring} tone="warn" />
        <Figure label="Applications tierces à jour en attente" value={d.thirdparty_pending} tone="warn" to="/updates?tab=apps" />
        <Figure label="Firmwares obsolètes" value={d.firmware_outdated} tone="bad" to="/updates?tab=firmware" />
      </Figures>
      <Panel
        flush
        title="Progression par anneau"
        actions={
          can('updatepolicy.manage') && (
            <Button icon="play" busy={busy} onClick={() => run(() => api.post('/api/updatepolicy/evaluate'), 'Évaluation lancée').then(r.reload)}>
              Évaluer maintenant
            </Button>
          )
        }
      >
        <DataTable
          rows={d.rings}
          rowKey={(x: any) => x.id}
          empty="Aucun anneau : créez d’abord un anneau pilote puis un anneau général."
          columns={[
            { key: 'position', label: '#', align: 'right' },
            { key: 'name', label: 'Anneau', render: (x: any) => <span><span className="cell-main">{x.name}</span>{!x.enabled && <Badge>inactif</Badge>}<div className="cell-sub">{x.group_names.join(', ')}</div></span> },
            { key: 'machines', label: 'Machines', align: 'right' },
            { key: 'compliance', label: 'À jour', render: (x: any) => <Meter value={x.machines ? (x.up_to_date * 100) / x.machines : null} higherIsBetter /> },
            { key: 'missing', label: 'Correctifs manquants', align: 'right' },
            { key: 'delay_days', label: 'Délai', align: 'right', render: (x: any) => `${x.delay_days} j` },
            { key: 'success_pct', label: 'Taux de réussite', align: 'right', render: (x: any) => (x.success_pct == null ? '—' : `${x.success_pct} %`) },
            { key: 'waves', label: 'Vagues', render: (x: any) => <span className="small">{x.waves_waiting ? `${x.waves_waiting} en attente · ` : ''}{x.waves_active} en cours</span> },
            { key: 'last_wave_at', label: 'Dernière vague', render: (x: any) => <span className="muted small">{x.last_wave_at ? ago(x.last_wave_at) : 'jamais'}</span> },
          ]}
        />
      </Panel>
      <p className="muted small">
        Chaque anneau reçoit les mises à jour des catégories choisies après son délai, si l’anneau précédent a atteint son seuil de réussite. Chaque vague crée un changement (standard ou soumis au CAB) puis approuve et installe les correctifs dans la fenêtre de maintenance de l’anneau.
      </p>
    </div>
  )
}

// ---------- Anneaux ----------

function RingForm({ ring, onClose, onSaved }: { ring?: any; onClose: () => void; onSaved: () => void }) {
  const groups = useApi<any[]>('/api/groups')
  const windows = useApi<any[]>('/api/patches/windows')
  const [v, setV] = useState<any>(
    ring ?? { name: '', position: 10, group_ids: [], delay_days: 0, auto_categories: ['security', 'critical'], deadline_days: 7, reboot: 'if_required', window_id: null, min_success_pct: 90, require_cab: false, enabled: true },
  )
  const { run, busy } = useAction()
  const set = (k: string, x: any) => setV((o: any) => ({ ...o, [k]: x }))
  const toggle = (k: string, id: string, on: boolean) => set(k, on ? [...v[k], id] : v[k].filter((x: string) => x !== id))
  return (
    <Modal
      title={ring ? `Anneau ${ring.name}` : 'Nouvel anneau'}
      size="lg"
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          busy={busy}
          onClick={() =>
            run(async () => {
              const body = {
                name: v.name,
                position: Number(v.position),
                group_ids: v.group_ids,
                delay_days: Number(v.delay_days),
                auto_categories: v.auto_categories,
                deadline_days: Number(v.deadline_days),
                reboot: v.reboot,
                window_id: v.window_id || null,
                min_success_pct: Number(v.min_success_pct),
                require_cab: v.require_cab,
                enabled: v.enabled,
              }
              if (ring) await api.put(`/api/updatepolicy/rings/${ring.id}`, body)
              else await api.post('/api/updatepolicy/rings', body)
              onSaved()
              onClose()
            }, 'Anneau enregistré')
          }
        >
          Enregistrer
        </Button>
      }
    >
      <div className="form-grid">
        <Field label="Nom">
          <Input value={v.name} onChange={(e) => set('name', e.target.value)} placeholder="Pilote, Général, Serveurs…" />
        </Field>
        <Field label="Ordre" hint="Les anneaux se suivent par ordre croissant">
          <Input type="number" value={v.position} onChange={(e) => set('position', e.target.value)} />
        </Field>
        <Field label="Groupes de machines" wide hint="Un groupe n’appartient qu’à un anneau">
          <div className="chips">
            {(groups.data ?? []).map((g) => (
              <Check key={g.id} label={g.name} checked={v.group_ids.includes(g.id)} onChange={(x) => toggle('group_ids', g.id, x)} />
            ))}
          </div>
        </Field>
        <Field label="Catégories déployées automatiquement" wide>
          <div className="chips">
            {Object.entries(categoryLabel).map(([c, l]) => (
              <Check key={c} label={l} checked={v.auto_categories.includes(c)} onChange={(x) => toggle('auto_categories', c, x)} />
            ))}
          </div>
        </Field>
        <Field label="Délai après publication (jours)" hint="Pour l’anneau suivant : après la vague précédente">
          <Input type="number" min={0} max={90} value={v.delay_days} onChange={(e) => set('delay_days', e.target.value)} />
        </Field>
        <Field label="Échéance d’installation forcée (jours)" hint="0 : installation immédiate">
          <Input type="number" min={0} max={90} value={v.deadline_days} onChange={(e) => set('deadline_days', e.target.value)} />
        </Field>
        <Field label="Redémarrage">
          <Select value={v.reboot} onChange={(e) => set('reboot', e.target.value)} options={rebootOptions} />
        </Field>
        <Field label="Fenêtre de maintenance">
          <Select value={v.window_id ?? ''} onChange={(e) => set('window_id', e.target.value)} options={[{ value: '', label: 'Aucune (dès approbation)' }, ...(windows.data ?? []).map((w) => ({ value: w.id, label: w.name }))]} />
        </Field>
        <Field label="Seuil de réussite pour débloquer l’anneau suivant (%)">
          <Input type="number" min={0} max={100} value={v.min_success_pct} onChange={(e) => set('min_success_pct', e.target.value)} />
        </Field>
        <div className="field">
          <Check label="Soumettre chaque vague au CAB" hint="Sinon : changement standard pré-approuvé (modèle « Patchs mensuels »)" checked={v.require_cab} onChange={(x) => set('require_cab', x)} />
          <Check label="Actif" checked={v.enabled} onChange={(x) => set('enabled', x)} />
        </div>
      </div>
    </Modal>
  )
}

function Rings() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/updatepolicy/rings')
  const [edit, setEdit] = useState<any>(null)
  const [del, setDel] = useState<any>(null)
  const manage = can('updatepolicy.manage')
  return (
    <Panel
      flush
      title="Anneaux de déploiement"
      actions={
        manage && (
          <Button variant="primary" icon="plus" onClick={() => setEdit({})}>
            Nouvel anneau
          </Button>
        )
      }
    >
      <DataTable
        rows={r.data ?? []}
        rowKey={(x) => x.id}
        onRowClick={manage ? (x) => setEdit(x) : undefined}
        empty="Aucun anneau."
        columns={[
          { key: 'position', label: '#', align: 'right' },
          { key: 'name', label: 'Anneau', render: (x) => <span className="cell-main">{x.name}</span> },
          { key: 'group_names', label: 'Groupes', render: (x) => x.group_names.join(', ') },
          { key: 'machines', label: 'Machines', align: 'right' },
          { key: 'auto_categories', label: 'Catégories', render: (x) => x.auto_categories.map((c: string) => categoryLabel[c] ?? c).join(', ') },
          { key: 'delay_days', label: 'Délai', align: 'right', render: (x) => `${x.delay_days} j` },
          { key: 'deadline_days', label: 'Échéance', align: 'right', render: (x) => `${x.deadline_days} j` },
          { key: 'window_name', label: 'Fenêtre', render: (x) => x.window_name ?? '—' },
          { key: 'require_cab', label: 'CAB', render: (x) => (x.require_cab ? <Badge tone="info">oui</Badge> : 'standard') },
          { key: 'enabled', label: '', render: (x) => !x.enabled && <Badge>inactif</Badge> },
          { key: 'del', label: '', align: 'right', render: (x) => manage && <IconButton icon="trash" label="Supprimer" onClick={(e) => { e.stopPropagation(); setDel(x) }} /> },
        ]}
      />
      {edit && <RingForm ring={edit.id ? edit : undefined} onClose={() => setEdit(null)} onSaved={r.reload} />}
      {del && (
        <Confirm title="Supprimer l’anneau" danger confirmLabel="Supprimer" onClose={() => setDel(null)} onConfirm={() => api.del(`/api/updatepolicy/rings/${del.id}`).then(r.reload)}>
          L’anneau « {del.name} » sera supprimé. Ses vagues passées restent consultables.
        </Confirm>
      )}
    </Panel>
  )
}

// ---------- Vagues ----------

function WaveDetail({ id, onClose }: { id: string; onClose: () => void }) {
  const { can } = useAuth()
  const r = useApi<any>(`/api/updatepolicy/waves/${id}`)
  const { run, busy } = useAction()
  const d = r.data
  return (
    <Modal
      title="Vague de déploiement"
      size="xl"
      onClose={onClose}
      footer={
        d &&
        can('updatepolicy.manage') &&
        (d.wave.state === 'approved' || d.wave.state === 'awaiting_change') && (
          <>
            <Button variant="danger" busy={busy} onClick={() => run(() => api.post(`/api/updatepolicy/waves/${id}/cancel`), 'Vague annulée').then(() => { r.reload(); onClose() })}>
              Annuler la vague
            </Button>
            {d.wave.state === 'approved' && (
              <Button variant="primary" busy={busy} onClick={() => run(() => api.post(`/api/updatepolicy/waves/${id}/force`), 'Installation forcée lancée').then(r.reload)}>
                Forcer l’installation maintenant
              </Button>
            )}
          </>
        )
      }
    >
      {!d ? (
        <ErrorBox error={r.error} />
      ) : (
        <div className="stack">
          <div className="row">
            <strong>{d.wave.ring_name || 'Vague manuelle'}</strong> <WaveState s={d.wave.state} />
            {d.wave.change_id && (
              <Link className="link" to={`/tickets/${d.wave.change_id}`}>
                Changement associé
              </Link>
            )}
            <span className="muted small">
              Échéance {d.wave.deadline_at ? dateTime(d.wave.deadline_at) : '—'}
              {d.wave.forced_at && ` · forcée ${dateTime(d.wave.forced_at)}`}
            </span>
          </div>
          <h3>Correctifs</h3>
          <DataTable
            dense
            rows={d.patches}
            rowKey={(p: any) => p.id}
            columns={[
              { key: 'title', label: 'Correctif' },
              { key: 'category', label: 'Catégorie', render: (p: any) => categoryLabel[p.category] ?? p.category },
              { key: 'missing', label: 'Manquant sur', align: 'right' },
              { key: 'installed', label: 'Installé', align: 'right' },
              { key: 'failed', label: 'Échecs', align: 'right', render: (p: any) => (p.failed ? <strong style={{ color: 'var(--alarme)' }}>{p.failed}</strong> : 0) },
            ]}
          />
          {d.results.length > 0 && (
            <>
              <h3>Résultats par machine</h3>
              <DataTable
                dense
                rows={d.results}
                rowKey={(x: any) => `${x.machine_id}-${x.patch_id}`}
                columns={[
                  { key: 'hostname', label: 'Machine', render: (x: any) => <Link className="link" to={`/machines/${x.machine_id}`}>{x.hostname}</Link> },
                  { key: 'patch_id', label: 'Correctif', render: (x: any) => <span className="mono small">{x.patch_id}</span> },
                  { key: 'status', label: 'Résultat', render: (x: any) => <Badge tone={x.status === 'installed' ? 'ok' : x.status === 'failed' ? 'bad' : 'muted'}>{x.status === 'installed' ? 'installé' : x.status === 'failed' ? 'échec' : x.status}</Badge> },
                  { key: 'job_id', label: '', render: (x: any) => x.job_id && <Link className="link small" to={`/jobs/${x.job_id}`}>job</Link> },
                ]}
              />
            </>
          )}
        </div>
      )}
    </Modal>
  )
}

function ManualWave({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const groups = useApi<any[]>('/api/groups')
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const patches = useApi<any[]>(`/api/patches${qs({ q: dq })}`)
  const [sel, setSel] = useState<Set<string>>(new Set())
  const [gids, setGids] = useState<string[]>([])
  const [v, setV] = useState({ title: '', justification: '', reboot: 'if_required', emergency: false })
  const { run, busy } = useAction()
  return (
    <Modal
      title="Vague manuelle"
      size="xl"
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          busy={busy}
          disabled={!sel.size || !gids.length || !v.justification.trim()}
          onClick={() => run(() => api.post('/api/updatepolicy/waves', { ...v, patch_ids: [...sel], group_ids: gids }), 'Vague créée').then(() => { onDone(); onClose() })}
        >
          Créer la vague
        </Button>
      }
    >
      <div className="stack">
        <p className="muted small">Pour déployer hors calendrier (correctif zero-day…). Un changement normal, ou urgent, est créé et soumis au CAB.</p>
        <div className="form-grid">
          <Field label="Titre">
            <Input value={v.title} onChange={(e) => setV({ ...v, title: e.target.value })} placeholder="Correctif hors cycle" />
          </Field>
          <Field label="Redémarrage">
            <Select value={v.reboot} onChange={(e) => setV({ ...v, reboot: e.target.value })} options={rebootOptions} />
          </Field>
          <Field label="Justification" wide>
            <Textarea value={v.justification} onChange={(e) => setV({ ...v, justification: e.target.value })} />
          </Field>
          <div className="field">
            <Check label="Urgent (CAB d’urgence, gel ignoré)" checked={v.emergency} onChange={(x) => setV({ ...v, emergency: x })} />
          </div>
        </div>
        <Field label="Groupes ciblés">
          <div className="chips">
            {(groups.data ?? []).map((g) => (
              <Check key={g.id} label={g.name} checked={gids.includes(g.id)} onChange={(x) => setGids(x ? [...gids, g.id] : gids.filter((y) => y !== g.id))} />
            ))}
          </div>
        </Field>
        <SearchBox value={q} onChange={setQ} placeholder="Chercher un correctif (titre, KB, paquet)" />
        <DataTable
          dense
          rows={(patches.data ?? []).slice(0, 200)}
          rowKey={(p) => p.id}
          selectable
          selected={sel}
          onSelect={setSel}
          empty={patches.loading ? 'Chargement…' : 'Aucun correctif manquant.'}
          columns={[
            { key: 'title', label: 'Correctif' },
            { key: 'category', label: 'Catégorie', render: (p) => categoryLabel[p.category] ?? p.category },
            { key: 'machines', label: 'Machines', align: 'right' },
          ]}
        />
      </div>
    </Modal>
  )
}

function Waves() {
  const { can } = useAuth()
  const [state, setState] = useState('')
  const r = useApi<any[]>(`/api/updatepolicy/waves${qs({ state })}`, { interval: 30000 })
  const [open, setOpen] = useState<string | null>(null)
  const [manual, setManual] = useState(false)
  return (
    <Panel
      flush
      title="Vagues"
      actions={
        <>
          <Select
            aria-label="État"
            style={{ width: 'auto' }}
            value={state}
            onChange={(e) => setState(e.target.value)}
            options={[{ value: '', label: 'Tous états' }, ...Object.entries(waveState).map(([value, [, label]]) => ({ value, label }))]}
          />
          {can('updatepolicy.manage') && (
            <Button icon="plus" onClick={() => setManual(true)}>
              Vague manuelle
            </Button>
          )}
        </>
      }
    >
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(w) => w.id}
        onRowClick={(w) => setOpen(w.id)}
        empty={r.loading ? 'Chargement…' : 'Aucune vague pour l’instant.'}
        columns={[
          { key: 'created_at', label: 'Créée', render: (w) => <span className="small">{dateTime(w.created_at)}</span> },
          { key: 'ring_name', label: 'Anneau', render: (w) => w.ring_name || <Badge tone="info">manuelle</Badge> },
          { key: 'patches', label: 'Correctifs', align: 'right' },
          { key: 'state', label: 'État', render: (w) => <WaveState s={w.state} /> },
          { key: 'change', label: 'Changement', render: (w) => w.change_id && <span className="row"><Link className="link mono small" to={`/tickets/${w.change_id}`} onClick={(e) => e.stopPropagation()}>{w.change_ref}</Link><TicketStatus s={w.change_status} /></span> },
          { key: 'progress', label: 'Installés / échecs / restants', render: (w) => <span className="small">{w.installed} / <span style={{ color: w.failed ? 'var(--alarme)' : undefined }}>{w.failed}</span> / {w.remaining}</span> },
          { key: 'deadline_at', label: 'Échéance', render: (w) => (w.deadline_at ? <span className="small">{dateTime(w.deadline_at)}</span> : '—') },
        ]}
      />
      {open && <WaveDetail id={open} onClose={() => { setOpen(null); r.reload() }} />}
      {manual && <ManualWave onClose={() => setManual(false)} onDone={r.reload} />}
    </Panel>
  )
}

// ---------- Applications tierces ----------

function Apps() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/updatepolicy/apps')
  const seen = useApi<any[]>('/api/updatepolicy/apps/seen')
  const [edit, setEdit] = useState<any>(null)
  const { run, busy } = useAction()
  const manage = can('updatepolicy.manage')
  const managed = new Set((r.data ?? []).map((a) => `${a.manager}:${a.package_id}`))
  return (
    <div className="stack">
      <Notice>
        Les agents recherchent les mises à jour des applications installées avec winget (Windows) et Homebrew (macOS). Elles apparaissent dans la catégorie « Application tierce » et suivent les anneaux si cette catégorie y est cochée. Ici, vous pouvez épingler une version ou exclure une application.
      </Notice>
      <Panel
        flush
        title="Règles par application"
        actions={
          manage && (
            <Button icon="plus" onClick={() => setEdit({ manager: 'winget', package_id: '', name: '', pinned_version: '', enabled: true })}>
              Nouvelle règle
            </Button>
          )
        }
      >
        <DataTable
          dense
          rows={r.data ?? []}
          rowKey={(a) => a.id}
          onRowClick={manage ? (a) => setEdit(a) : undefined}
          empty="Aucune règle : toutes les applications détectées sont mises à jour normalement."
          columns={[
            { key: 'name', label: 'Application', render: (a) => <span className="cell-main">{a.name || a.package_id}</span> },
            { key: 'manager', label: 'Gestionnaire', render: (a) => managerLabel[a.manager] ?? a.manager },
            { key: 'package_id', label: 'Paquet', render: (a) => <span className="mono small">{a.package_id}</span> },
            { key: 'pinned_version', label: 'Version épinglée', render: (a) => a.pinned_version || '—' },
            { key: 'pending', label: 'Postes en retard', align: 'right' },
            { key: 'enabled', label: 'Mises à jour', render: (a) => (a.enabled ? <Badge tone="ok">autorisées</Badge> : <Badge tone="bad">bloquées</Badge>) },
            {
              key: 'del',
              label: '',
              align: 'right',
              render: (a) => manage && <IconButton icon="trash" label="Supprimer" onClick={(e) => { e.stopPropagation(); run(() => api.del(`/api/updatepolicy/apps/${a.id}`), 'Règle supprimée').then(r.reload) }} />,
            },
          ]}
        />
      </Panel>
      <Panel flush title="Mises à jour tierces détectées">
        <DataTable
          dense
          rows={seen.data ?? []}
          rowKey={(a) => a.patch_id}
          empty="Aucune mise à jour tierce détectée sur le parc."
          columns={[
            { key: 'title', label: 'Mise à jour' },
            { key: 'manager', label: 'Gestionnaire', render: (a) => managerLabel[a.manager] ?? a.manager },
            { key: 'package_id', label: 'Paquet', render: (a) => <span className="mono small">{a.package_id}</span> },
            { key: 'machines', label: 'Postes', align: 'right' },
            {
              key: 'act',
              label: '',
              align: 'right',
              render: (a) =>
                manage &&
                !managed.has(`${a.manager}:${a.package_id}`) && (
                  <Button variant="ghost" onClick={() => setEdit({ manager: a.manager, package_id: a.package_id, name: a.title.replace(/ \S+ → .*/, ''), pinned_version: '', enabled: false })}>
                    Règle…
                  </Button>
                ),
            },
          ]}
        />
      </Panel>
      {edit && (
        <Modal
          title={edit.id ? 'Modifier la règle' : 'Nouvelle règle'}
          onClose={() => setEdit(null)}
          footer={
            <Button
              variant="primary"
              busy={busy}
              disabled={!edit.package_id.trim()}
              onClick={() =>
                run(async () => {
                  const body = { manager: edit.manager, package_id: edit.package_id, name: edit.name, pinned_version: edit.pinned_version, enabled: edit.enabled }
                  if (edit.id) await api.put(`/api/updatepolicy/apps/${edit.id}`, body)
                  else await api.post('/api/updatepolicy/apps', body)
                  setEdit(null)
                  r.reload()
                  seen.reload()
                }, 'Règle enregistrée')
              }
            >
              Enregistrer
            </Button>
          }
        >
          <div className="stack">
            <Field label="Gestionnaire">
              <Select value={edit.manager} onChange={(e) => setEdit({ ...edit, manager: e.target.value })} options={Object.entries(managerLabel).map(([value, label]) => ({ value, label }))} />
            </Field>
            <Field label="Identifiant du paquet" hint="Ex. Mozilla.Firefox (winget) ou firefox (Homebrew)">
              <Input value={edit.package_id} onChange={(e) => setEdit({ ...edit, package_id: e.target.value })} />
            </Field>
            <Field label="Nom affiché">
              <Input value={edit.name} onChange={(e) => setEdit({ ...edit, name: e.target.value })} />
            </Field>
            <Field label="Version épinglée" hint="Vide : dernière version. Sinon les versions plus récentes ne sont pas proposées.">
              <Input value={edit.pinned_version} onChange={(e) => setEdit({ ...edit, pinned_version: e.target.value })} />
            </Field>
            <Check label="Autoriser les mises à jour" checked={edit.enabled} onChange={(x) => setEdit({ ...edit, enabled: x })} />
          </div>
        </Modal>
      )}
    </div>
  )
}

// ---------- Firmwares ----------

function Firmware() {
  const { can } = useAuth()
  const targets = useApi<any[]>('/api/updatepolicy/firmware')
  const comp = useApi<any[]>('/api/updatepolicy/firmware/compliance')
  const [edit, setEdit] = useState<any>(null)
  const [only, setOnly] = useState(true)
  const { run, busy } = useAction()
  const manage = can('updatepolicy.manage')
  const rows = (comp.data ?? []).filter((x) => !only || x.state !== 'ok')
  return (
    <div className="stack">
      <Panel
        flush
        title="Versions de référence"
        actions={
          manage && (
            <Button icon="plus" onClick={() => setEdit({ manufacturer: '', model: '', kind: 'firmware', target_version: '', notes: '' })}>
              Nouvelle référence
            </Button>
          )
        }
      >
        <DataTable
          dense
          rows={targets.data ?? []}
          rowKey={(t) => t.id}
          onRowClick={manage ? (t) => setEdit(t) : undefined}
          empty="Aucune référence : indiquez la version attendue par fabricant et modèle (le joker * est accepté)."
          columns={[
            { key: 'manufacturer', label: 'Fabricant' },
            { key: 'model', label: 'Modèle', render: (t) => <span className="mono small">{t.model}</span> },
            { key: 'kind', label: 'Type', render: (t) => (t.kind === 'bios' ? 'BIOS / UEFI' : 'Firmware') },
            { key: 'target_version', label: 'Version attendue', render: (t) => <strong>{t.target_version}</strong> },
            { key: 'notes', label: 'Notes' },
            { key: 'del', label: '', align: 'right', render: (t) => manage && <IconButton icon="trash" label="Supprimer" onClick={(e) => { e.stopPropagation(); run(() => api.del(`/api/updatepolicy/firmware/${t.id}`)).then(() => { targets.reload(); comp.reload() }) }} /> },
          ]}
        />
      </Panel>
      <Panel flush title="Conformité" actions={<Check label="Écarts seulement" checked={only} onChange={setOnly} />}>
        <DataTable
          dense
          rows={rows}
          rowKey={(x) => x.ci_id + x.kind}
          empty="Aucun écart détecté."
          columns={[
            { key: 'ci_name', label: 'Équipement', render: (x) => <CILink id={x.ci_id} name={x.ci_name} /> },
            { key: 'model', label: 'Modèle', render: (x) => <span className="small">{x.manufacturer} {x.model}</span> },
            { key: 'kind', label: 'Type', render: (x) => (x.kind === 'bios' ? 'BIOS' : 'Firmware') },
            { key: 'current', label: 'Version actuelle', render: (x) => <span className="mono small">{x.current || '?'}</span> },
            { key: 'target', label: 'Attendue', render: (x) => <span className="mono small">{x.target}</span> },
            { key: 'state', label: 'État', render: (x) => <Badge tone={x.state === 'ok' ? 'ok' : x.state === 'outdated' ? 'bad' : 'muted'}>{x.state === 'ok' ? 'à jour' : x.state === 'outdated' ? 'obsolète' : 'inconnue'}</Badge> },
          ]}
        />
      </Panel>
      {edit && (
        <Modal
          title={edit.id ? 'Modifier la référence' : 'Nouvelle référence'}
          onClose={() => setEdit(null)}
          footer={
            <Button
              variant="primary"
              busy={busy}
              onClick={() =>
                run(async () => {
                  const body = { manufacturer: edit.manufacturer, model: edit.model, kind: edit.kind, target_version: edit.target_version, notes: edit.notes }
                  if (edit.id) await api.put(`/api/updatepolicy/firmware/${edit.id}`, body)
                  else await api.post('/api/updatepolicy/firmware', body)
                  setEdit(null)
                  targets.reload()
                  comp.reload()
                }, 'Référence enregistrée')
              }
            >
              Enregistrer
            </Button>
          }
        >
          <div className="stack">
            <Field label="Fabricant">
              <Input value={edit.manufacturer} onChange={(e) => setEdit({ ...edit, manufacturer: e.target.value })} placeholder="TP-Link" />
            </Field>
            <Field label="Modèle" hint="Motif, * accepté (ex. TL-SG2*)">
              <Input value={edit.model} onChange={(e) => setEdit({ ...edit, model: e.target.value })} />
            </Field>
            <Field label="Type">
              <Select value={edit.kind} onChange={(e) => setEdit({ ...edit, kind: e.target.value })} options={[{ value: 'firmware', label: 'Firmware (équipements)' }, { value: 'bios', label: 'BIOS / UEFI (postes, serveurs)' }]} />
            </Field>
            <Field label="Version attendue">
              <Input value={edit.target_version} onChange={(e) => setEdit({ ...edit, target_version: e.target.value })} />
            </Field>
            <Field label="Notes">
              <Input value={edit.notes} onChange={(e) => setEdit({ ...edit, notes: e.target.value })} placeholder="Lien vers la note de version…" />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}

// ---------- Réglages ----------

function Settings() {
  const { can } = useAuth()
  const r = useApi<any>('/api/updatepolicy/settings')
  const tpl = useApi<any[]>('/api/changes/templates')
  const channels = useApi<any[]>('/api/alerts/channels')
  const [v, setV] = useState<any>(null)
  const { run, busy } = useAction()
  const s = v ?? r.data
  const manage = can('updatepolicy.manage')
  if (!s) return <ErrorBox error={r.error} />
  return (
    <Panel title="Réglages de la politique">
      <div className="stack" style={{ maxWidth: 560 }}>
        <Check label="Politique automatique active" hint="Évaluée toutes les 10 minutes" checked={s.enabled} onChange={(x) => manage && setV({ ...s, enabled: x })} />
        <Field label="Modèle de changement des vagues">
          <Select value={s.template_name} disabled={!manage} onChange={(e) => setV({ ...s, template_name: e.target.value })} options={(tpl.data ?? []).map((t) => ({ value: t.name, label: t.name }))} />
        </Field>
        <Check label="Ouvrir un incident pour chaque poste en échec" checked={s.incident_on_failure} onChange={(x) => manage && setV({ ...s, incident_on_failure: x })} />
        <Field label="Canaux prévenus d’un firmware obsolète">
          <div className="stack">
            {(channels.data ?? []).map((c) => (
              <Check
                key={c.id}
                label={c.name}
                checked={s.firmware_channel_ids.includes(c.id)}
                onChange={(x) => manage && setV({ ...s, firmware_channel_ids: x ? [...s.firmware_channel_ids, c.id] : s.firmware_channel_ids.filter((y: string) => y !== c.id) })}
              />
            ))}
            {(channels.data ?? []).length === 0 && <span className="muted small">Aucun canal d’alerte configuré.</span>}
          </div>
        </Field>
        {manage && (
          <div>
            <Button variant="primary" busy={busy} disabled={!v} onClick={() => run(() => api.put('/api/updatepolicy/settings', s), 'Réglages enregistrés').then(() => { setV(null); r.reload() })}>
              Enregistrer
            </Button>
          </div>
        )}
      </div>
    </Panel>
  )
}

type Tab = 'overview' | 'rings' | 'waves' | 'apps' | 'firmware' | 'settings'

export default function UpdatePolicyPage() {
  const [sp, setSp] = useSearchParams()
  const tab = (sp.get('tab') as Tab) || 'overview'
  return (
    <div className="page">
      <PageHeader title="Politique de mise à jour" subtitle="Déploiement progressif par anneaux, applications tierces et firmwares, avec traçabilité par changement." />
      <Tabs
        value={tab}
        onChange={(t) => setSp({ tab: t }, { replace: true })}
        tabs={[
          { id: 'overview', label: 'Vue d’ensemble' },
          { id: 'rings', label: 'Anneaux' },
          { id: 'waves', label: 'Vagues' },
          { id: 'apps', label: 'Applications tierces' },
          { id: 'firmware', label: 'Firmwares' },
          { id: 'settings', label: 'Réglages' },
        ]}
      />
      {tab === 'overview' && <Overview />}
      {tab === 'rings' && <Rings />}
      {tab === 'waves' && <Waves />}
      {tab === 'apps' && <Apps />}
      {tab === 'firmware' && <Firmware />}
      {tab === 'settings' && <Settings />}
    </div>
  )
}
