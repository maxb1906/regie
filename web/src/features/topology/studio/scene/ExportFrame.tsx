// Export PNG du studio (1.7) : la scène entière est redessinée hors de l'écran, à
// une taille fixe, sans sélection ni repère d'interaction, puis convertie par
// html-to-image. Couleurs du thème affiché (clair ou sombre).
import { useEffect, useRef } from 'react'
import { toPng } from 'html-to-image'
import type { SceneGeometry } from '../geometry'
import type { Layer, Side, StudioScene } from '../types'
import { Layers } from './Layers'

/** Plus grand côté de l'image (px). */
const MAX_PX = 4000
/** Résolution visée : 1 px par mm, réduite si la scène est très grande. */
const PX_PER_MM = 1

const noop = () => undefined

// html-to-image copie un <svg> tel quel, sans les styles des feuilles CSS de ses
// enfants (classes studio-*). On les recopie donc en style en ligne sur la copie hors écran.
const SVG_PROPS = [
  'display', 'visibility', 'opacity', 'fill', 'fill-opacity', 'fill-rule',
  'stroke', 'stroke-width', 'stroke-opacity', 'stroke-dasharray', 'stroke-dashoffset',
  'stroke-linecap', 'stroke-linejoin', 'paint-order', 'vector-effect',
  'font-family', 'font-size', 'font-weight', 'font-style', 'letter-spacing',
  'text-anchor', 'dominant-baseline', 'filter', 'mix-blend-mode',
]

function inlineSvgStyles(root: Element) {
  for (const el of root.querySelectorAll('svg *')) {
    const cs = getComputedStyle(el)
    const style = (el as SVGElement).style
    for (const p of SVG_PROPS) style.setProperty(p, cs.getPropertyValue(p))
  }
}

export function exportSize(g: Pick<SceneGeometry, 'width' | 'height'>): { w: number; h: number; k: number } {
  const k = Math.min(PX_PER_MM, MAX_PX / g.width, MAX_PX / g.height)
  return { w: Math.round(g.width * k), h: Math.round(g.height * k), k }
}

export function ExportFrame({ scene, geometry, side, layer, lost, fileName, onDone }: {
  scene: StudioScene
  geometry: SceneGeometry
  side: Side
  layer: Layer
  lost: ReadonlySet<string>
  fileName: string
  onDone: (error?: Error) => void
}) {
  const ref = useRef<HTMLDivElement>(null)
  const done = useRef(onDone)
  done.current = onDone
  const { w, h } = exportSize(geometry)

  useEffect(() => {
    let live = true
    // Un court délai (et pas requestAnimationFrame, suspendu dans un onglet caché) :
    // le cadre est rendu et les polices chargées avant la copie.
    const frame = window.setTimeout(async () => {
      await document.fonts.ready
      try {
        const el = ref.current
        if (!el) throw new Error('Export impossible')
        inlineSvgStyles(el)
        // Polices non embarquées : la politique de sécurité (font-src) refuse les polices en data:,
        // et l’image ne se décoderait jamais. Le texte prend la police système équivalente.
        const bg = getComputedStyle(el).getPropertyValue('--bg').trim() || '#ffffff'
        // Garde-fou : html-to-image peut ne jamais répondre si le navigateur refuse de décoder l’image.
        const url = await Promise.race([
          toPng(el, { backgroundColor: bg, width: w, height: h, pixelRatio: 1, cacheBust: false, skipFonts: true }),
          new Promise<never>((_, reject) => window.setTimeout(() => reject(new Error('L’export PNG n’a pas abouti.')), 30000)),
        ])
        if (!live) return
        const a = document.createElement('a')
        a.href = url
        a.download = fileName
        document.body.appendChild(a)
        a.click()
        a.remove()
        done.current()
      } catch (e) {
        if (live) done.current(e as Error)
      }
    }, 60)
    return () => {
      live = false
      window.clearTimeout(frame)
    }
  }, [w, h, fileName])

  return (
    <div className="studio-export-host" aria-hidden="true">
      <div ref={ref} className="studio-export" style={{ width: w, height: h }}>
        <svg xmlns="http://www.w3.org/2000/svg" width={w} height={h} viewBox={`0 0 ${geometry.width} ${geometry.height}`}>
          <Layers
            scene={scene}
            geometry={geometry}
            side={side}
            layer={layer}
            device={null}
            cable={null}
            lost={lost}
            wireFrom={null}
            dragging={null}
            onSelectCable={noop}
            exporting
          />
        </svg>
      </div>
    </div>
  )
}
