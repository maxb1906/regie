// Vue « Correctifs » et « Exceptions » des CVE (1.5) : les CVE regroupées par
// ce qui les ferme, avec déploiement, et les vulnérabilités acceptées jusqu'à
// une échéance.
import { useState } from 'react'
import { api, qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, ErrorBox, Field, IconButton, Input, Modal, Panel, SearchBox, Select, Textarea, useAction } from '@/components/ui'
import { CveLink, SeverityBadge } from './cves'

const kindLabel: Record<string, string> = { pkg: 'Paquet Linux', kb: 'KB Windows', winget: 'Logiciel (winget)' }

function plusMonths(n: number) {
  const d = new Date()
  d.setMonth(d.getMonth() + n)
  return d.toISOString().slice(0, 10)
}

/** Bouton « Accepter le risque » : exception à échéance sur une CVE ou un correctif. */
export function ExceptionButton({ kind, value, onDone }: { kind: 'cve' | 'fix'; value: string; onDone?: () => void }) {
  const { can, user } = useAuth()
  const [open, setOpen] = useState(false)
  if (!can('patch.approve')) return null
  return (
    <>
      <Button variant="ghost" icon="lock" onClick={() => setOpen(true)}>
        Accepter le risque…
      </Button>
      {open && (
        <ExceptionEditor
          kind={kind}
          value={value}
          unrestricted={!!(user?.all_groups || user?.permissions.includes('*'))}
          onClose={() => setOpen(false)}
          onDone={() => {
            setOpen(false)
            onDone?.()
          }}
        />
      )}
    </>
  )
}

function ExceptionEditor({ kind, value, unrestricted, onClose, onDone }: { kind: 'cve' | 'fix'; value: string; unrestricted: boolean; onClose: () => void; onDone: () => void }) {
  const groups = useApi<any[]>('/api/groups')
  const [v, setV] = useState({ group_id: '', reason: '', expires: plusMonths(3) })
  const { run, busy } = useAction()
  const max = plusMonths(12)
  const save = () =>
    run(
      () => api.post('/api/vulns/exceptions', { kind, value, group_id: v.group_id, reason: v.reason, expires_at: new Date(`${v.expires}T23:59:00`).toISOString() }),
      'Exception enregistrée',
    ).then((x) => x && onDone())
  return (
    <Modal
      title={`Accepter le risque : ${value}`}
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} disabled={!v.reason.trim() || !v.expires || (!unrestricted && !v.group_id)} onClick={save}>
          Enregistrer l’exception
        </Button>
      }
    >
      <div className="stack">
        <p className="muted small">
          {kind === 'cve' ? 'Cette CVE' : 'Les CVE fermées par ce correctif'} disparaîtront des listes jusqu’à l’échéance, puis réapparaîtront d’elles-mêmes.
        </p>
        <Field label="Machines">
          <Select
            value={v.group_id}
            onChange={(e) => setV({ ...v, group_id: e.target.value })}
            options={[{ value: '', label: unrestricted ? 'Tout le parc' : 'Choisir un groupe' }, ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]}
          />
        </Field>
        <Field label="Motif" hint="Ex. : serveur isolé du réseau, correctif incompatible avec le logiciel métier">
          <Textarea rows={3} value={v.reason} onChange={(e) => setV({ ...v, reason: e.target.value })} />
        </Field>
        <Field label="Échéance" hint="Un an au plus">
          <Input type="date" min={new Date().toISOString().slice(0, 10)} max={max} value={v.expires} onChange={(e) => setV({ ...v, expires: e.target.value })} />
        </Field>
      </div>
    </Modal>
  )
}

function DeployModal({ fixes, group, onClose }: { fixes: any[]; group: string; onClose: () => void }) {
  const [reboot, setReboot] = useState('if_required')
  const { run, busy } = useAction()
  const [done, setDone] = useState<any>(null)
  const deploy = () =>
    run(() => api.post('/api/vulns/fixes/deploy', { fixes: fixes.map((f) => f.id), group_id: group, reboot }), 'Déploiement lancé').then((x: any) => x && setDone(x))
  const cves = fixes.reduce((n, f) => n + f.cves, 0)
  return (
    <Modal
      title="Déployer les correctifs"
      onClose={onClose}
      footer={
        done ? (
          <Button onClick={onClose}>Fermer</Button>
        ) : (
          <Button variant="primary" icon="play" busy={busy} onClick={deploy}>
            Déployer
          </Button>
        )
      }
    >
      {done ? (
        <p>
          {done.job_ids.length} job(s) d’installation lancé(s) sur {done.machines} machine(s). Le suivi est dans <a className="link" href="/jobs">Jobs</a>.
        </p>
      ) : (
        <div className="stack">
          <p>
            {fixes.length} correctif(s), {cves} CVE au total : {fixes.map((f) => f.label).join(', ')}.
          </p>
          <p className="muted small">Seules les machines de votre périmètre qui proposent ces mises à jour (dernière recherche) sont visées.</p>
          <Field label="Redémarrage">
            <Select
              value={reboot}
              onChange={(e) => setReboot(e.target.value)}
              options={[
                { value: 'never', label: 'Jamais' },
                { value: 'if_required', label: 'Si nécessaire' },
                { value: 'always', label: 'Toujours' },
              ]}
            />
          </Field>
        </div>
      )}
    </Modal>
  )
}

/** Onglet « Correctifs » : « ce correctif ferme 14 CVE ». */
export function FleetFixes() {
  const { can } = useAuth()
  const groups = useApi<any[]>('/api/groups')
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [group, setGroup] = useState('')
  const r = useApi<any[]>(`/api/vulns/fixes${qs({ q: dq, group_id: group })}`)
  const [sel, setSel] = useState<Record<string, boolean>>({})
  const [deploy, setDeploy] = useState<any[] | null>(null)
  const [except, setExcept] = useState<any>(null)
  const rows = r.data ?? []
  const chosen = rows.filter((f) => sel[f.id])
  const approve = can('patch.approve')
  return (
    <Panel flush>
      <div className="panel-body toolbar">
        <SearchBox value={q} onChange={setQ} placeholder="Correctif, CVE ou produit" />
        <Select aria-label="Groupe" style={{ width: 'auto' }} value={group} onChange={(e) => setGroup(e.target.value)} options={[{ value: '', label: 'Tout le parc' }, ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]} />
        <div className="spacer" />
        {approve && (
          <Button variant="primary" icon="play" disabled={!chosen.length} onClick={() => setDeploy(chosen)}>
            Déployer {chosen.length > 0 && `(${chosen.length})`}
          </Button>
        )}
      </div>
      <ErrorBox error={r.error} onRetry={r.reload} />
      <DataTable
        dense
        rows={rows}
        rowKey={(f) => f.id}
        empty={r.loading ? 'Chargement…' : 'Aucun correctif en attente dans ce périmètre.'}
        columns={[
          ...(approve
            ? [
                {
                  key: 'sel',
                  label: '',
                  render: (f: any) => <input type="checkbox" aria-label={`Choisir ${f.label}`} checked={!!sel[f.id]} onChange={(e) => setSel({ ...sel, [f.id]: e.target.checked })} />,
                },
              ]
            : []),
          {
            key: 'label',
            label: 'Correctif',
            sortable: true,
            render: (f: any) => (
              <span>
                <span className="cell-main">{f.label}</span>
                <span className="small muted">
                  {' '}
                  · {kindLabel[f.kind] ?? f.kind}
                  {f.probable && ' (probable)'}
                </span>
              </span>
            ),
          },
          {
            key: 'cves',
            label: 'Ferme',
            sortable: true,
            align: 'right',
            render: (f: any) => (
              <span title={f.top_cves.join(', ')}>
                <strong>{f.cves}</strong> CVE
              </span>
            ),
          },
          { key: 'kev', label: 'Exploitées', sortable: true, align: 'right', render: (f: any) => (f.kev ? <Badge tone="bad">{f.kev}</Badge> : <span className="muted">0</span>) },
          { key: 'severity', label: 'Gravité max.', sortable: true, value: (f: any) => f.max_score ?? -1, render: (f: any) => <SeverityBadge severity={f.severity} score={f.max_score} /> },
          { key: 'machines', label: 'Machines', sortable: true, align: 'right' },
          { key: 'top', label: 'Exemples', render: (f: any) => <span className="small">{f.top_cves.slice(0, 3).map((c: string) => <CveLink key={c} id={c} />).reduce((a: any[], c: any) => (a.length ? [...a, ', ', c] : [c]), [])}</span> },
          ...(approve ? [{ key: 'x', label: '', render: (f: any) => <IconButton icon="lock" label="Accepter le risque" onClick={() => setExcept(f)} /> }] : []),
        ]}
      />
      {deploy && (
        <DeployModal
          fixes={deploy}
          group={group}
          onClose={() => {
            setDeploy(null)
            setSel({})
          }}
        />
      )}
      {except && <ExceptionEditorFor fix={except} onClose={() => setExcept(null)} onDone={r.reload} />}
    </Panel>
  )
}

function ExceptionEditorFor({ fix, onClose, onDone }: { fix: any; onClose: () => void; onDone: () => void }) {
  const { user } = useAuth()
  return (
    <ExceptionEditor
      kind="fix"
      value={fix.id}
      unrestricted={!!(user?.all_groups || user?.permissions.includes('*'))}
      onClose={onClose}
      onDone={() => {
        onClose()
        onDone()
      }}
    />
  )
}

/** Onglet « Exceptions ». */
export function Exceptions() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/vulns/exceptions')
  const { run } = useAction()
  return (
    <Panel flush>
      <div className="panel-body muted small">Une exception masque une CVE (ou les CVE d’un correctif) jusqu’à son échéance, puis la vulnérabilité réapparaît.</div>
      <ErrorBox error={r.error} onRetry={r.reload} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(x) => x.id}
        empty={r.loading ? 'Chargement…' : 'Aucune exception.'}
        columns={[
          { key: 'value', label: 'Objet', sortable: true, render: (x) => (x.kind === 'cve' ? <CveLink id={x.value} /> : <span className="mono">{x.value}</span>) },
          { key: 'group_name', label: 'Machines', render: (x) => x.group_name ?? 'Tout le parc' },
          { key: 'reason', label: 'Motif', render: (x) => <span className="clamp-2">{x.reason}</span> },
          { key: 'expires_at', label: 'Échéance', sortable: true, render: (x) => (x.active ? dateTime(x.expires_at) : <Badge tone="warn">échue le {dateTime(x.expires_at)}</Badge>) },
          { key: 'created_by', label: 'Par', render: (x) => <span className="small muted">{x.created_by}</span> },
          ...(can('patch.approve')
            ? [{ key: 'del', label: '', render: (x: any) => <IconButton icon="trash" label="Supprimer" onClick={() => confirm('Supprimer cette exception ?') && run(() => api.del(`/api/vulns/exceptions/${x.id}`), 'Exception supprimée').then(r.reload)} /> }]
            : []),
        ]}
      />
    </Panel>
  )
}
