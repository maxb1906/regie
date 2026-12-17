import { Link, useLocation } from 'react-router-dom'
import { useApi, useStored } from '@/lib/hooks'

// Bandeau des administrateurs : nouvelle version publiée, ou mise à jour en cours.
export default function UpgradeBanner() {
  const loc = useLocation()
  const r = useApi<any>('/api/upgrade', { interval: 10 * 60 * 1000 })
  const [dismissed, setDismissed] = useStored<string>('regie.upgrade.dismissed', '')
  const d = r.data
  if (!d || loc.pathname.startsWith('/upgrade')) return null
  const running = d.pending || d.downloading || d.status?.state === 'running' || d.status?.state === 'queued'
  if (running)
    return (
      <div className="alert alert-info upgrade-banner">
        <span>Mise à jour de Régie vers la version {d.status?.version ?? d.latest?.version} en cours.</span>
        <Link className="link" to="/upgrade">
          Suivre
        </Link>
      </div>
    )
  if (!d.update_available || dismissed === d.latest.version) return null
  return (
    <div className="alert alert-info upgrade-banner">
      <span>
        Régie {d.latest.version} est disponible (version installée : {d.current}).
      </span>
      <span className="row">
        <Link className="link" to="/upgrade">
          Voir la nouvelle version
        </Link>
        <button className="link" onClick={() => setDismissed(d.latest.version)}>
          Masquer
        </button>
      </span>
    </div>
  )
}
