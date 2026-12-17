import { useState, type ReactNode } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { LineChart } from '@/components/LineChart'
import { Button, ErrorBox, Loading, PageHeader, Panel, Select, useAction } from '@/components/ui'
import { kindLabel, MaintenanceModal, ProbeStatus, scopeLabel, useCanWrite, valueOf } from './common'
import { ProbeEditor } from './ProbesPage'

const valueLabel: Record<string, [string, string]> = {
  ping: ['Latence', 'ms'],
  tcp: ['Temps de connexion', 'ms'],
  http: ['Temps de réponse', 'ms'],
  tls: ['Jours avant expiration', 'j'],
  snmp_if: ['Débit (% de la vitesse)', '%'],
}

function Row({ k, children }: { k: string; children: ReactNode }) {
  return (
    <div className="kv-row">
      <dt>{k}</dt>
      <dd>{children}</dd>
    </div>
  )
}

export default function ProbeDetail() {
  const { id } = useParams()
  const write = useCanWrite()
  const [hours, setHours] = useState('24')
  const r = useApi<any>(`/api/probes/${id}`, { interval: 15000 })
  const res = useApi<any>(`/api/probes/${id}/results?hours=${hours}`, { interval: 30000 })
  const [edit, setEdit] = useState(false)
  const [maint, setMaint] = useState(false)
  const { run, busy } = useAction()
  if (r.error) return <div className="page"><ErrorBox error={r.error} /></div>
  if (!r.data) return <Loading />
  const p = r.data.probe
  const parents: any[] = r.data.parents ?? []
  const pts: any[] = res.data?.points ?? []
  const [vl, unit] = valueLabel[p.kind] ?? ['Valeur', '']
  const values = pts.map((x) => x.value)
  const max = p.kind === 'snmp_if' ? 100 : Math.max(1, ...values.filter((v) => v != null).map((v) => v * 1.2))
  const failures = pts.filter((x) => !x.ok).slice(-20).reverse()
  return (
    <div className="page">
      <PageHeader
        title={<>{p.name} <ProbeStatus p={p} /></>}
        subtitle={`${kindLabel[p.kind]} · ${p.target}${p.port ? `:${p.port}` : ''} · toutes les ${p.interval_seconds >= 60 ? `${p.interval_seconds / 60} min` : `${p.interval_seconds} s`}`}
        actions={
          write && (
            <div className="row">
              <Button icon="refresh" busy={busy} onClick={() => run(() => api.post(`/api/probes/${p.id}/check`).then(() => (r.reload(), res.reload())), 'Vérification faite')}>
                Vérifier maintenant
              </Button>
              <Button onClick={() => setMaint(true)}>Maintenance…</Button>
              <Button icon="edit" onClick={() => setEdit(true)}>
                Modifier
              </Button>
            </div>
          )
        }
      />
      <div className="grid-2">
        <Panel title="Dernier résultat">
          <dl className="kv">
            <Row k="Résultat">{p.last_message || '—'}</Row>
            <Row k={vl}>{valueOf(p.kind, p.last_value)}</Row>
            <Row k="Vérifiée">{p.last_check ? dateTime(p.last_check) : 'Jamais'}</Row>
            <Row k="Échecs consécutifs">
              {p.failures} (alerte à {p.failures_to_alert})
            </Row>
            <Row k="Disponibilité">{res.data?.availability != null ? `${res.data.availability.toFixed(2)} % sur ${res.data.checks} vérification(s)` : '—'}</Row>
            {p.machine_id && (
              <Row k="Machine">
                <Link className="link" to={`/machines/${p.machine_id}`}>
                  {p.machine_name}
                </Link>
              </Row>
            )}
            {p.group_name && <Row k="Groupe">{p.group_name}</Row>}
          </dl>
        </Panel>
        <Panel title="Dépend de">
          {parents.length ? (
            <ul className="list-plain">
              {parents.map((x) => (
                <li key={x.kind + x.id}>
                  <span className="muted">{scopeLabel[x.kind]} </span>
                  <Link className="link" to={x.kind === 'machine' ? `/machines/${x.id}` : `/probes/${x.id}`}>
                    {x.name}
                  </Link>{' '}
                  {x.down ? '— en panne' : '— en service'}
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted">Aucune dépendance. Ajoutez-en dans l’onglet Dépendances de la page Sondes.</p>
          )}
        </Panel>
      </div>
      <Panel
        title={vl}
        actions={
          <Select
            aria-label="Période"
            style={{ width: 'auto' }}
            value={hours}
            onChange={(e) => setHours(e.target.value)}
            options={[
              { value: '6', label: '6 heures' },
              { value: '24', label: '24 heures' },
              { value: '168', label: '7 jours' },
              { value: '720', label: '30 jours' },
            ]}
          />
        }
      >
        {pts.length ? (
          <LineChart
            times={pts.map((x) => x.at)}
            max={max}
            unit={unit}
            series={[
              { label: vl, color: 'var(--scene)', values },
              { label: 'Échec', color: 'var(--bad)', values: pts.map((x) => (x.ok ? null : x.value ?? 0)) },
            ]}
          />
        ) : (
          <p className="muted">Pas encore de mesure sur la période.</p>
        )}
      </Panel>
      {!!failures.length && (
        <Panel title="Derniers échecs">
          <ul className="list-plain">
            {failures.map((x) => (
              <li key={x.at}>
                <span className="muted">{dateTime(x.at)}</span> — {x.message || 'échec'}
              </li>
            ))}
          </ul>
        </Panel>
      )}
      {edit && (
        <ProbeEditor
          probe={p}
          onClose={() => setEdit(false)}
          onSaved={() => {
            setEdit(false)
            r.reload()
          }}
        />
      )}
      {maint && <MaintenanceModal scope={{ kind: 'probe', id: p.id, name: p.name }} onClose={() => setMaint(false)} onDone={() => (setMaint(false), r.reload())} />}
    </div>
  )
}
