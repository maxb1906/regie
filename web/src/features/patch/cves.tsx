// Partie « CVE » des mises à jour (1.4.1) : vulnérabilités connues des paquets
// Linux, d'après la base OSV interrogée par le serveur.
import { useState } from 'react'
import { Link } from 'react-router-dom'
import type { Machine } from '@/app/registry'
import { api, qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, Empty, ErrorBox, Loading, Modal, Notice, Panel, SearchBox, Select, useAction, type Tone } from '@/components/ui'

const levels: Record<string, [string, Tone, number]> = {
  critical: ['Critique', 'bad', 4],
  high: ['Élevée', 'bad', 3],
  medium: ['Moyenne', 'warn', 2],
  low: ['Faible', 'muted', 1],
  '': ['Inconnue', 'muted', 0],
}

export function SeverityBadge({ severity, score }: { severity: string; score?: number | null }) {
  const [label, tone] = levels[severity] ?? levels['']
  return (
    <Badge tone={tone}>
      {label}
      {score != null && ` ${score.toLocaleString('fr-FR', { minimumFractionDigits: 1, maximumFractionDigits: 1 })}`}
    </Badge>
  )
}

/** Lien vers la fiche publique (cve.org pour une CVE, osv.dev sinon). */
export function CveLink({ id }: { id: string }) {
  const href = id.startsWith('CVE-') ? `https://www.cve.org/CVERecord?id=${encodeURIComponent(id)}` : `https://osv.dev/vulnerability/${encodeURIComponent(id)}`
  return (
    <a className="link mono nowrap" href={href} target="_blank" rel="noopener noreferrer" onClick={(e) => e.stopPropagation()}>
      {id}
    </a>
  )
}

const sevValue = (x: any) => (x.score != null ? x.score : (levels[x.severity]?.[2] ?? 0) - 10)

function Summary({ text }: { text: string }) {
  return text ? (
    <span className="clamp-2" title={text}>
      {text}
    </span>
  ) : (
    <span className="muted">—</span>
  )
}

/** État de l'analyse OSV et boutons associés. */
function OsvStatus({ onChange }: { onChange?: () => void }) {
  const { can } = useAuth()
  const s = useApi<any>('/api/vulns/status', { interval: 15000 })
  const { run, busy } = useAction()
  if (!s.data) return null
  const d = s.data
  const enabled = d.settings?.enabled
  const st = d.status ?? {}
  return (
    <div className="panel-body toolbar" style={{ borderBottom: '1px solid var(--line)' }}>
      {enabled ? (
        <span className="muted small">
          {d.running ? 'Analyse en cours…' : st.last_run ? `Dernière analyse ${ago(st.last_run)}` : 'Première analyse dans quelques minutes'}
          {' · '}
          {d.packages.toLocaleString('fr-FR')} paquet(s) suivi(s)
          {d.pending > 0 && `, ${d.pending.toLocaleString('fr-FR')} pas encore vérifié(s)`}
        </span>
      ) : (
        <span className="muted small">Analyse désactivée : aucune requête n’est envoyée à OSV.</span>
      )}
      {st.last_error && enabled && <Badge tone="warn">Dernière erreur : {st.last_error}</Badge>}
      <div className="spacer" />
      {enabled && can('patch.approve') && (
        <Button
          icon="refresh"
          busy={busy || d.running}
          onClick={() =>
            run(async () => {
              await api.post('/api/vulns/scan')
              window.setTimeout(() => {
                s.reload()
                onChange?.()
              }, 3000)
            }, 'Analyse lancée')
          }
        >
          Analyser maintenant
        </Button>
      )}
      {can('settings.admin') && (
        <Button
          variant="ghost"
          busy={busy}
          onClick={() =>
            run(async () => {
              await api.put('/api/vulns/settings', { enabled: !enabled })
              s.reload()
            }, enabled ? 'Analyse des CVE désactivée' : 'Analyse des CVE activée')
          }
        >
          {enabled ? 'Désactiver l’analyse' : 'Activer l’analyse'}
        </Button>
      )}
    </div>
  )
}

function CveMachines({ cve, onClose }: { cve: any; onClose: () => void }) {
  const r = useApi<any[]>(`/api/vulns/${encodeURIComponent(cve.cve)}/machines`)
  return (
    <Modal title={cve.cve} onClose={onClose} size="lg">
      {cve.summary && <p className="muted">{cve.summary}</p>}
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(m) => m.id + m.package}
        empty={r.loading ? 'Chargement…' : 'Aucune machine.'}
        columns={[
          {
            key: 'hostname',
            label: 'Machine',
            sortable: true,
            render: (m) => (
              <Link className="link" to={`/machines/${m.id}?tab=patches`}>
                {m.hostname}
              </Link>
            ),
          },
          { key: 'group_name', label: 'Groupe', sortable: true, render: (m) => m.group_name ?? <span className="muted">—</span> },
          { key: 'package', label: 'Paquet', sortable: true, render: (m) => <span className="mono">{m.package} {m.version}</span> },
          { key: 'fixed', label: 'Corrigée en', render: (m) => (m.fixed ? <span className="mono nowrap">{m.fixed}</span> : <span className="muted">pas encore de correctif</span>) },
        ]}
      />
    </Modal>
  )
}

/** Onglet « CVE » de la page des mises à jour : tout le parc. */
export function FleetCves() {
  const groups = useApi<any[]>('/api/groups')
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [group, setGroup] = useState('')
  const [severity, setSeverity] = useState('')
  const [fixable, setFixable] = useState(true)
  const [of, setOf] = useState<any>(null)
  const r = useApi<any>(`/api/vulns${qs({ q: dq, group_id: group, severity, fixable: fixable ? 'true' : '' })}`)
  const items: any[] = r.data?.items ?? []
  const count = (s: string) => items.filter((x) => x.severity === s).length
  return (
    <Panel flush>
      <OsvStatus onChange={r.reload} />
      <div className="panel-body toolbar">
        <SearchBox value={q} onChange={setQ} placeholder="CVE, paquet ou description" />
        <Select aria-label="Groupe" style={{ width: 'auto' }} value={group} onChange={(e) => setGroup(e.target.value)} options={[{ value: '', label: 'Tout le parc' }, ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]} />
        <Select
          aria-label="Gravité"
          style={{ width: 'auto' }}
          value={severity}
          onChange={(e) => setSeverity(e.target.value)}
          options={[
            { value: '', label: 'Toutes gravités' },
            { value: 'critical', label: 'Critique' },
            { value: 'high', label: 'Élevée' },
            { value: 'medium', label: 'Moyenne' },
            { value: 'low', label: 'Faible' },
            { value: 'none', label: 'Inconnue' },
          ]}
        />
        <Check label="Avec correctif disponible" checked={fixable} onChange={setFixable} />
        <div className="spacer" />
        {r.data && (
          <span className="row small">
            <strong>{items.length.toLocaleString('fr-FR')}{r.data.truncated ? '+' : ''} CVE</strong>
            {count('critical') > 0 && <SeverityBadge severity="critical" />}
            {count('critical') > 0 && count('critical')}
            {count('high') > 0 && <SeverityBadge severity="high" />}
            {count('high') > 0 && count('high')}
          </span>
        )}
      </div>
      <ErrorBox error={r.error} onRetry={r.reload} />
      <DataTable
        dense
        rows={items}
        rowKey={(x) => x.cve}
        onRowClick={setOf}
        empty={r.loading ? 'Chargement…' : fixable ? 'Aucune CVE corrigeable dans ce périmètre.' : 'Aucune CVE connue dans ce périmètre.'}
        columns={[
          { key: 'cve', label: 'CVE', sortable: true, render: (x) => <CveLink id={x.cve} /> },
          { key: 'severity', label: 'Gravité', sortable: true, value: sevValue, render: (x) => <SeverityBadge severity={x.severity} score={x.score} /> },
          { key: 'summary', label: 'Description', render: (x) => <Summary text={x.summary} /> },
          { key: 'packages', label: 'Paquets', value: (x) => x.packages.join(', '), sortable: true, render: (x) => <span className="mono small">{x.packages.join(', ')}</span> },
          { key: 'machines', label: 'Machines', sortable: true, align: 'right' },
          { key: 'fixable', label: 'Correctif', render: (x) => (x.fixable ? <Badge tone="ok">Disponible</Badge> : <Badge>Pas encore</Badge>) },
        ]}
      />
      {of && <CveMachines cve={of} onClose={() => setOf(null)} />}
    </Panel>
  )
}

/** Partie « CVE » de l'onglet Mises à jour d'une machine. */
export function MachineCves({ machine }: { machine: Machine }) {
  const r = useApi<any>(`/api/machines/${machine.id}/vulns`)
  const [fixable, setFixable] = useState(true)
  if (r.error) return <ErrorBox error={r.error} onRetry={r.reload} />
  if (!r.data) return <Loading />
  const d = r.data
  const all: any[] = d.items ?? []
  const rows = fixable ? all.filter((x) => x.fixed) : all
  const withFix = all.filter((x) => x.fixed).length
  return (
    <Panel
      flush
      title={d.supported ? `CVE : ${withFix} corrigeable(s) sur ${all.length}` : 'CVE'}
      actions={
        d.supported && (
          <>
            <span className="muted small">{d.checked_at ? `Vérifié le ${dateTime(d.checked_at)} (${d.ecosystem}, base OSV)` : 'Pas encore vérifié'}</span>
            <Check label="Avec correctif seulement" checked={fixable} onChange={setFixable} />
          </>
        )
      }
    >
      {!d.enabled && <Notice>L’analyse des CVE est désactivée (page Mises à jour système, onglet CVE).</Notice>}
      {!d.supported ? (
        <Empty title="Pas d’analyse des CVE pour cette machine">{d.reason}</Empty>
      ) : d.pending === d.packages ? (
        <Empty title="Analyse en attente">Les {d.packages} paquets de cette machine seront vérifiés lors du prochain passage (toutes les 10 minutes).</Empty>
      ) : rows.length === 0 ? (
        <Empty title={all.length ? 'Aucune CVE corrigeable' : 'Aucune CVE connue'}>
          {all.length ? `${all.length} CVE sans correctif publié pour l’instant.` : 'Aucun paquet installé n’est touché par une vulnérabilité connue d’OSV.'}
        </Empty>
      ) : (
        <DataTable
          dense
          rows={rows}
          rowKey={(x) => x.cve + x.package}
          columns={[
            { key: 'cve', label: 'CVE', sortable: true, render: (x) => <CveLink id={x.cve} /> },
            { key: 'severity', label: 'Gravité', sortable: true, value: sevValue, render: (x) => <SeverityBadge severity={x.severity} score={x.score} /> },
            { key: 'package', label: 'Paquet', sortable: true, render: (x) => <span className="mono">{x.package} {x.version}</span> },
            { key: 'fixed', label: 'Corrigée en', render: (x) => (x.fixed ? <span className="mono nowrap">{x.fixed}</span> : <span className="muted">pas encore de correctif</span>) },
            { key: 'summary', label: 'Description', render: (x) => <Summary text={x.summary} /> },
          ]}
        />
      )}
    </Panel>
  )
}
