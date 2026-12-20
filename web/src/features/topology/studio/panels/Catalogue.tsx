// Catalogue du studio (1.7) : les CI de la CMDB qui n'ont pas encore de place.
import { useMemo, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Icon, type IconName } from '@/components/Icon'
import { Button, Dot, Empty, SearchBox } from '@/components/ui'
import type { StudioDevice } from '../types'
import { catalogue, families, familyOf, formLabels, type Family } from './model'
import './panels.css'

const familyIcon: Record<Family, IconName> = { network: 'topology', systems: 'server', power: 'power', other: 'chip' }
/** Lignes affichées d'un coup : un parc peut compter des centaines de postes à placer. */
const PAGE = 100
/** Déplacement (px) à partir duquel un appui est un glisser, pas un clic. */
const DRAG = 5

/**
 * Le glisser démarre au pointeur (souris, stylet) par `onDragStart`. Le clavier,
 * le toucher et le simple clic passent par `onPick` : au doigt, glisser fait
 * défiler la liste.
 */
export function Catalogue({ devices, editable, onDragStart, onPick }: {
  devices: StudioDevice[]
  editable: boolean
  onDragStart: (ci: string, e: React.PointerEvent) => void
  onPick: (ci: string) => void
}) {
  const [query, setQuery] = useState('')
  const [family, setFamily] = useState<Family | 'all'>('all')
  const [limit, setLimit] = useState(PAGE)
  const { waiting, counts, items } = useMemo(() => catalogue(devices, query, family), [devices, query, family])
  const reset = () => {
    setQuery('')
    setFamily('all')
  }

  return (
    <section className="studio-panel studio-cat" aria-label="Appareils à placer">
      <header className="studio-panel-head">
        <h2>À placer</h2>
        <span className="studio-count">{waiting.toLocaleString('fr-FR')}</span>
      </header>
      {waiting === 0 ? (
        <div className="studio-panel-body">
          <Empty
            title="Rien à placer"
            action={
              <Link className="link" to="/cmdb">
                Ouvrir la CMDB
              </Link>
            }
          >
            Les postes, serveurs, équipements réseau et périphériques de la CMDB apparaissent ici tant qu’ils n’ont pas de place.
          </Empty>
        </div>
      ) : (
        <>
          <div className="studio-cat-filters">
            <SearchBox value={query} onChange={setQuery} placeholder="Nom, IP, modèle…" />
            <div className="studio-chips" role="group" aria-label="Famille">
              {[{ id: 'all' as const, label: 'Tous' }, ...families].map((f) => (
                <button
                  type="button"
                  key={f.id}
                  className="studio-chip"
                  aria-pressed={family === f.id}
                  onClick={() => setFamily(f.id)}
                >
                  {f.label} <span className="studio-chip-n">{counts[f.id]}</span>
                </button>
              ))}
            </div>
            <p className="studio-hint">
              {editable ? 'Glissez un appareil vers une baie ou le plan de travail.' : 'Consultation seule : ouvrez la fiche d’un appareil.'}
            </p>
          </div>
          <div className="studio-panel-body studio-cat-body">
            {items.length === 0 ? (
              <Empty title="Aucun résultat" action={<Button type="button" onClick={reset}>Effacer les filtres</Button>}>
                Aucun appareil à placer ne correspond.
              </Empty>
            ) : (
              <ul className="studio-list">
                {items.slice(0, limit).map((d) => (
                  <li key={d.id}>
                    <Entry d={d} editable={editable} onDragStart={onDragStart} onPick={onPick} />
                  </li>
                ))}
              </ul>
            )}
            {items.length > limit && (
              <Button type="button" variant="ghost" onClick={() => setLimit(limit + PAGE)}>
                Afficher plus ({(items.length - limit).toLocaleString('fr-FR')} restants)
              </Button>
            )}
          </div>
        </>
      )}
    </section>
  )
}

function Entry({ d, editable, onDragStart, onPick }: {
  d: StudioDevice
  editable: boolean
  onDragStart: (ci: string, e: React.PointerEvent) => void
  onPick: (ci: string) => void
}) {
  const press = useRef<{ x: number; y: number } | null>(null)
  const body = (
    <>
      <span className={`studio-cat-icon studio-cat-${familyOf(d)}`} aria-hidden>
        <Icon name={familyIcon[familyOf(d)]} size={16} />
      </span>
      <span className="studio-cat-text">
        <span className="studio-cat-name">{d.label}</span>
        <span className="studio-cat-sub">{[formLabels[d.face.form] ?? d.class_label, d.ip].filter(Boolean).join(' · ')}</span>
      </span>
      {d.online !== null && (
        <span title={d.online ? 'En ligne' : 'Hors ligne'}>
          <Dot tone={d.online ? 'ok' : 'muted'} />
        </span>
      )}
    </>
  )
  if (!editable) {
    return (
      <Link className="studio-cat-item" to={`/cmdb/ci/${d.id}`} title={`Ouvrir la fiche de ${d.label}`}>
        {body}
      </Link>
    )
  }
  return (
    <button
      type="button"
      className="studio-cat-item studio-cat-drag"
      title={d.label}
      onPointerDown={(e) => {
        press.current = { x: e.clientX, y: e.clientY }
        if (e.button === 0 && e.pointerType !== 'touch') onDragStart(d.id, e)
      }}
      onClick={(e) => {
        // Une capture du pointeur ramène ici le clic qui termine un glisser.
        const from = press.current
        press.current = null
        if (e.detail > 0 && from && Math.hypot(e.clientX - from.x, e.clientY - from.y) > DRAG) return
        onPick(d.id)
      }}
    >
      {body}
    </button>
  )
}
