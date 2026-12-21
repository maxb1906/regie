// Barre d'outils du studio (1.7) : face, calques, Annuler / Rétablir, export PNG,
// « Et si ça tombe ? ». Le zoom et « Ajuster » sont en bas à droite de la scène.
import type { ReactNode } from 'react'
import { Redo2, Undo2 } from 'lucide-react'
import { Button } from '@/components/ui'
import type { Layer, Side } from '../types'

function Segmented<T extends string>({ label, value, options, onChange }: {
  label: string; value: T; options: { id: T; label: string; title?: string }[]; onChange: (v: T) => void
}) {
  return (
    <div className="studio-seg" role="group" aria-label={label}>
      {options.map((o) => (
        <button key={o.id} type="button" aria-pressed={value === o.id} title={o.title} onClick={() => onChange(o.id)}>
          {o.label}
        </button>
      ))}
    </div>
  )
}

const mod = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl'

export function Toolbar({
  side, onSide, layer, onLayer, history, onUndo, onRedo, onExport, exporting, simOpen, onSim, extra,
}: {
  side: Side
  onSide: (s: Side) => void
  layer: Layer
  onLayer: (l: Layer) => void
  /** Absent : pas d'Annuler / Rétablir (lecture seule). */
  history?: { canUndo: boolean; canRedo: boolean; undoLabel: string; redoLabel: string; busy: boolean }
  onUndo: () => void
  onRedo: () => void
  onExport: () => void
  exporting: boolean
  simOpen: boolean
  onSim: () => void
  /** Boutons propres aux petits écrans (catalogue…). */
  extra?: ReactNode
}) {
  return (
    <div className="studio-toolbar" role="toolbar" aria-label="Outils du studio">
      <Segmented
        label="Face"
        value={side}
        onChange={onSide}
        options={[
          { id: 'front', label: 'Avant' },
          { id: 'rear', label: 'Arrière' },
        ]}
      />
      <Segmented
        label="Calques"
        value={layer}
        onChange={onLayer}
        options={[
          { id: 'both', label: 'Les deux', title: 'Réseau et alimentation' },
          { id: 'network', label: 'Réseau' },
          { id: 'power', label: 'Alimentation' },
        ]}
      />
      {history && (
        <div className="studio-tool-group" role="group" aria-label="Historique">
          <button
            type="button"
            className="icon-btn"
            onClick={onUndo}
            disabled={!history.canUndo}
            aria-label="Annuler"
            title={history.canUndo ? `Annuler : ${history.undoLabel} (${mod}+Z)` : `Annuler (${mod}+Z)`}
          >
            <Undo2 size={17} strokeWidth={1.75} aria-hidden="true" />
          </button>
          <button
            type="button"
            className="icon-btn"
            onClick={onRedo}
            disabled={!history.canRedo}
            aria-label="Rétablir"
            title={history.canRedo ? `Rétablir : ${history.redoLabel} (${mod}+Maj+Z)` : `Rétablir (${mod}+Maj+Z)`}
          >
            <Redo2 size={17} strokeWidth={1.75} aria-hidden="true" />
          </button>
          {history.busy && <span className="spinner studio-saving" role="status" aria-label="Enregistrement…" />}
        </div>
      )}
      <div className="studio-toolbar-end">
        {extra}
        <Button type="button" icon="download" busy={exporting} onClick={onExport} title="Exporter la scène en image PNG">
          PNG
        </Button>
        <Button type="button" icon="power" variant={simOpen ? 'primary' : 'default'} aria-pressed={simOpen} onClick={onSim}>
          Et si ça tombe ?
        </Button>
      </div>
    </div>
  )
}
