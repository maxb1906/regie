import { useCallback, useState } from 'react'
import { defaultLayers, type Layer } from './graph'

type View = 'physical' | 'logical' | 'services'

const storageKey = (view: View) => `regie.topologie.calques.${view}`

/** Types de liens affichés, mémorisés par vue sur ce navigateur. */
export function useLayers(view: View) {
  const [layers, setLayers] = useState<Record<Layer, boolean>>(() => {
    const def = defaultLayers(view)
    try {
      const saved = JSON.parse(localStorage.getItem(storageKey(view)) ?? '{}') ?? {}
      for (const k of Object.keys(def) as Layer[]) if (typeof saved[k] === 'boolean') def[k] = saved[k]
    } catch {
      /* stockage indisponible ou illisible : valeurs par défaut */
    }
    return def
  })
  const setLayer = useCallback(
    (l: Layer, on: boolean) =>
      setLayers((cur) => {
        const next = { ...cur, [l]: on }
        try {
          localStorage.setItem(storageKey(view), JSON.stringify(next))
        } catch {
          /* le choix vaut pour cette visite */
        }
        return next
      }),
    [view],
  )
  return { layers, setLayer }
}

const items: { id: Layer; label: string; hint: string }[] = [
  { id: 'network', label: 'Réseau', hint: 'Le point marque le côté amont : l’appareil qui fournit le réseau.' },
  { id: 'hosting', label: 'Hébergement', hint: 'Un cadre entoure les VM et conteneurs d’un hôte. Masquer ne retire que les traits « héberge », jamais les cadres.' },
  { id: 'dependency', label: 'Dépendance', hint: '« Dépend de » et « installé sur » : la flèche va vers ce qui est requis.' },
]

function Swatch({ layer }: { layer: Layer }) {
  return (
    <svg className={`topo-edge topo-edge-${layer}`} width="30" height="14" viewBox="0 0 30 14" aria-hidden>
      {layer === 'hosting' ? (
        <rect className="topo-legend-frame" x="2" y="1.5" width="26" height="11" rx="3" />
      ) : (
        <path className="topo-edge-line" d={layer === 'network' ? 'M 5 7 L 29 7' : 'M 1 7 L 21 7'} />
      )}
      {layer === 'network' && <circle className="topo-edge-dot" cx="5" cy="7" r="4" />}
      {layer === 'dependency' && <path className="topo-edge-arrow" d="M 29 7 L 20 2.5 L 20 11.5 Z" />}
    </svg>
  )
}

export function Legend({ layers, onToggle, verify, onVerify }: { layers: Record<Layer, boolean>; onToggle: (l: Layer, on: boolean) => void; verify: number; onVerify: () => void }) {
  return (
    <div className="topo-legend" role="group" aria-label="Légende : types de liens affichés">
      {items.map((i) => (
        <button key={i.id} type="button" className="topo-legend-item" aria-pressed={layers[i.id]} title={i.hint} onClick={() => onToggle(i.id, !layers[i.id])}>
          <Swatch layer={i.id} />
          {i.label}
        </button>
      ))}
      <span className="muted small">Point : côté amont</span>
      {verify > 0 && (
        <button type="button" className="topo-legend-verify" title="Afficher le lien suivant à vérifier" onClick={onVerify}>
          <span className="topo-legend-ask" aria-hidden>
            ?
          </span>
          {verify === 1 ? '1 lien au sens à vérifier' : `${verify} liens au sens à vérifier`}
        </button>
      )}
    </div>
  )
}
