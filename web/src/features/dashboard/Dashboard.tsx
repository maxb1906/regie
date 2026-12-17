import { Suspense, useMemo, useState } from 'react'
import { useApi, usePref } from '@/lib/hooks'
import { allWidgets } from '@/app/registry'
import { Button, ErrorBox, IconButton, Loading, PageHeader, Panel, Select } from '@/components/ui'
import { useAuth } from '@/app/auth'
import { DashboardData } from './widgets'
import { layout, type Slot } from './layout'

const sizes = [
  { value: '1', label: '¼' },
  { value: '2', label: '½' },
  { value: '4', label: 'Pleine largeur' },
]

export default function Dashboard() {
  const { can } = useAuth()
  const d = useApi<any>('/api/dashboard', { interval: 30000 })
  const machines = useApi<any[]>('/api/machines/plot', { interval: 30000 })
  const alerts = useApi<any[]>(can('alerts.read') ? '/api/alerts?state=open' : null, { interval: 30000 })
  const [pref, savePref] = usePref<Slot[]>('dashboard.widgets')
  const [edit, setEdit] = useState(false)
  const available = useMemo(() => allWidgets.filter((w) => !w.perm || can(w.perm)), [can])
  const slots = layout(pref, available)
  const byId = new Map(available.map((w) => [w.id, w]))
  const unused = available.filter((w) => !slots.some((s) => s.id === w.id))

  const save = (next: Slot[]) => savePref(next).catch(() => undefined)
  const move = (i: number, delta: number) => {
    const next = [...slots]
    const [s] = next.splice(i, 1)
    next.splice(Math.max(0, Math.min(next.length, i + delta)), 0, s)
    save(next)
  }

  if (d.error) return <ErrorBox error={d.error} onRetry={d.reload} />
  if (!d.data || pref === undefined) return <Loading />

  return (
    <div className="page">
      <PageHeader
        title="Tableau de bord"
        subtitle="État du parc, actualisé toutes les 30 secondes."
        actions={
          edit ? (
            <>
              <Button variant="ghost" onClick={() => savePref(null).catch(() => undefined)}>
                Rétablir par défaut
              </Button>
              <Button variant="primary" onClick={() => setEdit(false)}>
                Terminé
              </Button>
            </>
          ) : (
            <Button icon="settings" onClick={() => setEdit(true)}>
              Personnaliser
            </Button>
          )
        }
      />
      <DashboardData.Provider value={{ s: d.data, machines: machines.data ?? [], alerts: alerts.data ?? [] }}>
        <div className={`widgets${edit ? ' editing' : ''}`}>
          {slots.map((s, i) => {
            const w = byId.get(s.id)!
            const C = w.component
            return (
              <div key={s.id} className={`widget w-${s.size}`}>
                {edit && (
                  <div className="widget-bar">
                    <strong>{w.label}</strong>
                    <span className="row" style={{ gap: 4 }}>
                      <Select aria-label={`Largeur de ${w.label}`} value={String(s.size)} options={sizes} onChange={(e) => save(slots.map((x) => (x.id === s.id ? { ...x, size: Number(e.target.value) as Slot['size'] } : x)))} />
                      <IconButton icon="up" label={`Monter ${w.label}`} disabled={i === 0} onClick={() => move(i, -1)} />
                      <IconButton icon="down" label={`Descendre ${w.label}`} disabled={i === slots.length - 1} onClick={() => move(i, 1)} />
                      <IconButton icon="close" label={`Retirer ${w.label}`} onClick={() => save(slots.filter((x) => x.id !== s.id))} />
                    </span>
                  </div>
                )}
                <Suspense fallback={<Loading />}>
                  <C />
                </Suspense>
              </div>
            )
          })}
          {slots.length === 0 && !edit && (
            <Panel>
              <p className="muted">Aucun widget. Cliquez sur « Personnaliser » pour en ajouter.</p>
            </Panel>
          )}
        </div>
      </DashboardData.Provider>
      {edit && (
        <Panel title="Ajouter un widget">
          {unused.length ? (
            <ul className="list-plain">
              {unused.map((w) => (
                <li key={w.id}>
                  <span>
                    <strong>{w.label}</strong>
                    <div className="muted small">{w.description}</div>
                  </span>
                  <Button icon="plus" onClick={() => save([...slots, { id: w.id, size: w.size }])}>
                    Ajouter
                  </Button>
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted">Tous les widgets disponibles sont affichés.</p>
          )}
        </Panel>
      )}
    </div>
  )
}
