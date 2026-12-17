import { Link } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { Badge, ErrorBox, Loading } from '@/components/ui'

export function Equipment() {
  const r = useApi<any[]>('/api/portal/cis')
  return (
    <div className="stack">
      <h1 className="portal-h1">Mon matériel</h1>
      <p className="muted">Équipements enregistrés à votre nom. Une erreur ? Signalez-la au support.</p>
      <ErrorBox error={r.error} />
      {r.loading && <Loading />}
      {!r.loading && (r.data ?? []).length === 0 && <p className="muted">Aucun équipement n’est enregistré à votre nom.</p>}
      <div className="portal-grid">
        {(r.data ?? []).map((c) => (
          <div key={c.id} className="portal-card">
            <span className="portal-card-head">
              <span className="mono small muted">{c.ref}</span>
              {c.primary ? <Badge tone="info">attribué</Badge> : <Badge>contact</Badge>}
            </span>
            <strong>{c.name}</strong>
            <span className="small">{c.class_label}{c.model ? ` · ${[c.manufacturer, c.model].filter(Boolean).join(' ')}` : ''}</span>
            {c.serial && <span className="muted small">N° de série {c.serial}</span>}
            {c.last_seen && <span className="muted small">Vu par le support {ago(c.last_seen)}</span>}
            <Link className="link small" to={`/tickets/new`}>
              Signaler un problème
            </Link>
          </div>
        ))}
      </div>
    </div>
  )
}
