// Bandeau du studio (1.7) : l'état des appareils placés, en une ligne.
import { useMemo, type ReactNode } from 'react'
import { plural } from '@/lib/format'
import type { StudioScene } from '../types'
import { liveTotals } from './model'
import './panels.css'

export function LiveBar({ scene }: { scene: StudioScene }) {
  const t = useMemo(() => liveTotals(scene), [scene])
  const unknown = t.placed - t.tracked
  return (
    <dl className="studio-live" aria-label="État des appareils placés">
      <Item
        label="En ligne"
        value={t.tracked ? <Ratio n={t.online} of={t.tracked} /> : '—'}
        tone={t.tracked > 0 && t.online < t.tracked ? 'warn' : t.tracked ? 'ok' : undefined}
        note={unknown > 0 && plural(unknown, 'sans suivi', 'sans suivi')}
        title="Appareils placés dont l’état est connu. Sans agent ni relevé, un appareil est « sans suivi »."
      />
      <Item label="Alertes" value={t.alerts.toLocaleString('fr-FR')} tone={t.alerts ? 'bad' : undefined} title="Alertes actives des appareils placés" />
      <Item label="Incidents" value={t.incidents.toLocaleString('fr-FR')} tone={t.incidents ? 'warn' : undefined} title="Incidents ouverts des appareils placés" />
      <Item label="Ports utilisés" value={<Ratio n={t.ports.used} of={t.ports.total} />} title="Ports réseau câblés ou relevés actifs, sur le total des façades" />
      <Item
        label="Watts déclarés"
        value={t.watts > 0 ? `${t.watts.toLocaleString('fr-FR')} W` : '—'}
        note={t.noWatts > 0 && plural(t.noWatts, 'sans valeur', 'sans valeur')}
        title="Somme des consommations saisies à la main, pas une mesure"
      />
    </dl>
  )
}

function Ratio({ n, of }: { n: number; of: number }) {
  return (
    <>
      {n.toLocaleString('fr-FR')}
      <span className="studio-live-of"> / {of.toLocaleString('fr-FR')}</span>
    </>
  )
}

function Item({ label, value, note, tone, title }: { label: string; value: ReactNode; note?: ReactNode; tone?: 'ok' | 'warn' | 'bad'; title: string }) {
  return (
    <div className={`studio-live-item ${tone ? `studio-live-${tone}` : ''}`} title={title}>
      <dt>{label}</dt>
      <dd>
        <span className="studio-live-value">{value}</span>
        {note && <span className="studio-live-note">{note}</span>}
      </dd>
    </div>
  )
}
