import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '@/lib/api'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Button, ErrorBox, JobStatus, Loading } from './ui'

interface Target {
  id: string
  machine_id: string
  hostname: string
  online: boolean
  status: string
  exit_code: number | null
  output: string
  error: string
  data?: unknown
  sent_at: string | null
  finished_at: string | null
}

/** Suivi en direct d'un job (SSE) : cibles, sortie, statut. */
export function JobOutput({ jobId, compact }: { jobId: string; compact?: boolean }) {
  const { can } = useAuth()
  const [job, setJob] = useState<any>(null)
  const [targets, setTargets] = useState<Target[]>([])
  const [error, setError] = useState<Error | null>(null)
  const [open, setOpen] = useState<string | null>(null)
  const timer = useRef<number>(0)

  const load = async () => {
    try {
      const r = await api.get(`/api/jobs/${jobId}`)
      setJob(r.job)
      setTargets(r.targets ?? [])
      if (r.targets?.length === 1) setOpen((o) => o ?? r.targets[0].id)
    } catch (e) {
      setError(e as Error)
    }
  }

  useEffect(() => {
    load()
    const es = new EventSource(`/api/jobs/${jobId}/events`)
    es.onmessage = (m) => {
      const ev = JSON.parse(m.data)
      setTargets((ts) =>
        ts.map((t) => {
          if (t.id !== ev.target_id) return t
          if (ev.type === 'progress') return { ...t, status: 'running', output: t.output + (ev.output ?? '') }
          if (ev.type === 'status') return { ...t, status: ev.status }
          return { ...t, status: ev.status ?? t.status, exit_code: ev.exit_code ?? t.exit_code, error: ev.error ?? t.error }
        }),
      )
      if (ev.type === 'result' || (ev.type === 'status' && !ev.target_id)) {
        window.clearTimeout(timer.current)
        timer.current = window.setTimeout(load, 400) // résultat complet (sortie finale, données)
      }
    }
    return () => {
      es.close()
      window.clearTimeout(timer.current)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [jobId])

  if (error) return <ErrorBox error={error} />
  if (!job) return <Loading />
  const done = !['pending', 'running', 'sent'].includes(job.status)

  return (
    <div className="job-output">
      <div className="job-head">
        <div>
          <strong>{job.description}</strong>
          <div className="muted small">
            {dateTime(job.created_at)} · par {job.created_by} · {job.succeeded}/{job.total} réussi(s)
            {job.failed ? `, ${job.failed} en échec` : ''}
            {job.pending ? `, ${job.pending} en attente` : ''}
          </div>
        </div>
        <div className="row">
          <JobStatus status={job.status} />
          {!done && can('jobs.run') && (
            <Button variant="ghost" icon="stop" onClick={() => api.post(`/api/jobs/${jobId}/cancel`).then(load)}>
              Annuler
            </Button>
          )}
          {compact && (
            <Link className="link small" to={`/jobs/${jobId}`}>
              Ouvrir le job
            </Link>
          )}
        </div>
      </div>
      <div className="job-targets">
        {targets.map((t) => (
          <div key={t.id} className={`job-target ${open === t.id ? 'open' : ''}`}>
            <button className="job-target-head" onClick={() => setOpen(open === t.id ? null : t.id)} aria-expanded={open === t.id}>
              <span className={`dot dot-${t.online ? 'ok' : 'muted'}`} />
              <span className="job-host">{t.hostname}</span>
              <JobStatus status={t.status} />
              {t.exit_code != null && <span className="muted small">code {t.exit_code}</span>}
              {t.status === 'pending' && !t.online && <span className="muted small">attend la reconnexion de la machine</span>}
            </button>
            {open === t.id && (
              <div className="job-target-body">
                {t.error && <div className="alert alert-bad">{t.error}</div>}
                <pre className="console">{t.output || (done ? '(aucune sortie)' : '…')}</pre>
                {t.data != null && !compact && (
                  <details>
                    <summary>Données renvoyées</summary>
                    <pre className="console small">{JSON.stringify(t.data, null, 2)}</pre>
                  </details>
                )}
              </div>
            )}
          </div>
        ))}
      </div>
    </div>
  )
}
