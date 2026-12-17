import { Link } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { Badge, Loading, Panel } from '@/components/ui'

/** Widget « CVE exploitées » : catalogue KEV de la CISA, les plus urgentes d'abord. */
export function KevCves() {
  const r = useApi<{ items: any[] }>('/api/vulns?kev=true', { interval: 300000 })
  const items = r.data?.items ?? []
  return (
    <Panel title="CVE activement exploitées (KEV)" actions={<Link className="link small" to="/patches?tab=cves">Toutes les CVE</Link>}>
      {!r.data ? (
        <Loading />
      ) : items.length ? (
        <ul className="list-plain">
          {items.slice(0, 6).map((v) => (
            <li key={v.cve}>
              <span>
                <strong className="mono small">{v.cve}</strong> <span className="muted small">{v.packages?.[0]}</span>
              </span>
              <span className="row small" style={{ gap: 6 }}>
                {v.fixable && <Badge tone="ok">correctif</Badge>}
                <span>{v.machines} machine(s)</span>
              </span>
            </li>
          ))}
          {items.length > 6 && <li className="muted small">… et {items.length - 6} autre(s)</li>}
        </ul>
      ) : (
        <p className="muted">Aucune CVE du catalogue KEV sur le parc.</p>
      )}
    </Panel>
  )
}
