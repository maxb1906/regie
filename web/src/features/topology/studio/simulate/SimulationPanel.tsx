// « Et si ça tombe ? » (1.7) : choisir ce que l'on coupe, lire ce qui s'arrête.
// Le calcul est fait par le serveur (POST /api/topology/studio/simulate), qui
// n'enregistre rien.
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { plural } from '@/lib/format'
import { useDebounced } from '@/lib/hooks'
import { Badge, Button, Check, ErrorBox, IconButton, Loading, Meter, Notice, SearchBox } from '@/components/ui'
import { Crit } from '@/components/itsm'
import type { SimulationInput, SimulationLoss, SimulationResult, SimulationUPS, StudioScene } from '../types'
import { collateral, emptyInput, groupLosses, isCut, isEmpty, prune, runtimeText, searchTargets, sortLosses, targetOf, toggle, type Target } from './group'
import '../panels/panels.css'
import './simulate.css'

export function SimulationPanel({ scene, selected, onResult, onClose }: {
  scene: StudioScene
  selected: string | null
  onResult: (r: SimulationResult | null) => void
  onClose: () => void
}) {
  // Ouvert avec un élément sélectionné : c'est lui que l'on veut couper.
  const [input, setInput] = useState<SimulationInput>(() => {
    const t = targetOf(scene, selected)
    return t ? toggle(emptyInput, t) : emptyInput
  })
  const [query, setQuery] = useState('')
  const [result, setResult] = useState<SimulationResult | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const [loading, setLoading] = useState(false)

  const current = prune(scene, input)
  const asked = useDebounced(JSON.stringify(current), 250)
  const seq = useRef(0)
  const notify = useRef(onResult)
  useEffect(() => {
    notify.current = onResult
  })

  const show = useCallback((r: SimulationResult | null) => {
    setResult(r)
    notify.current(r)
  }, [])

  const simulate = useCallback(async () => {
    const body: SimulationInput = JSON.parse(asked)
    const n = ++seq.current
    setError(null)
    if (isEmpty(body)) {
      setLoading(false)
      show(null)
      return
    }
    setLoading(true)
    try {
      const r = await api.post<SimulationResult>('/api/topology/studio/simulate', body)
      if (n === seq.current) show(r)
    } catch (e) {
      if (n === seq.current) {
        setError(e as Error)
        show(null)
      }
    } finally {
      if (n === seq.current) setLoading(false)
    }
  }, [asked, show])

  // Ne dépend que de ce que l'on coupe, jamais de la scène : une scène rechargée
  // ne relance pas le calcul (bouton « Recalculer »).
  useEffect(() => {
    simulate()
  }, [simulate])

  // Retiré sans passer par « Fermer », le panneau ne laisse pas d'appareils marqués perdus.
  useEffect(
    () => () => {
      seq.current++
      notify.current(null)
    },
    [],
  )

  const close = () => {
    seq.current++
    onResult(null)
    onClose()
  }

  const cut = [...current.devices, ...current.cables].map((id) => targetOf(scene, id)).filter((t): t is Target => t !== null)
  const suggestion = targetOf(scene, selected)
  const found = searchTargets(scene, current, query)

  return (
    <aside className="studio-panel studio-sim" aria-label="Et si ça tombe ?">
      <header className="studio-panel-head">
        <div className="studio-panel-title">
          <h2>Et si ça tombe ?</h2>
        </div>
        <IconButton type="button" icon="close" label="Fermer la simulation" onClick={close} />
      </header>
      <p className="studio-sim-banner">Estimation, rien n’est coupé pour de vrai.</p>

      <div className="studio-panel-body">
        <section className="studio-sim-input">
          <h3 className="studio-title">Ce que l’on coupe</h3>
          <Check
            label="Couper le secteur"
            hint="Derrière un onduleur avec batterie, les appareils tiennent."
            checked={input.mains}
            onChange={(mains) => setInput({ ...current, mains })}
          />
          {cut.length > 0 && (
            <ul className="studio-sim-cuts">
              {cut.map((t) => (
                <li key={t.kind + t.id}>
                  <span className="studio-sim-cut" title={`${t.label} (${t.detail})`}>
                    {t.label}
                  </span>
                  <IconButton type="button" icon="close" label={`Ne plus couper ${t.label}`} onClick={() => setInput(toggle(current, t))} />
                </li>
              ))}
            </ul>
          )}
          {suggestion && !isCut(current, suggestion) && (
            <Button type="button" icon="plus" className="studio-sim-add" onClick={() => setInput(toggle(current, suggestion))}>
              Couper {suggestion.label}
            </Button>
          )}
          <SearchBox value={query} onChange={setQuery} placeholder="Ajouter un appareil ou un câble…" />
          {query.trim() && (
            <ul className="studio-list studio-sim-found">
              {found.map((t) => (
                <li key={t.kind + t.id}>
                  <button
                    type="button"
                    className="studio-link"
                    onClick={() => {
                      setInput(toggle(current, t))
                      setQuery('')
                    }}
                  >
                    <span className="studio-link-to">{t.label}</span>
                    <span className="studio-hint">{t.detail}</span>
                  </button>
                </li>
              ))}
              {found.length === 0 && <li className="studio-hint">Aucun appareil ni câble à ajouter.</li>}
            </ul>
          )}
          {!isEmpty(input) && (
            <div className="row">
              <Button type="button" variant="ghost" onClick={() => setInput(emptyInput)}>
                Tout rétablir
              </Button>
              <Button type="button" variant="ghost" icon="refresh" disabled={loading} onClick={simulate}>
                Recalculer
              </Button>
            </div>
          )}
        </section>

        <section aria-live="polite" aria-busy={loading}>
          {error ? (
            <ErrorBox error={error} onRetry={simulate} />
          ) : result ? (
            <div className={loading ? 'studio-sim-stale' : undefined}>
              <Result r={result} />
            </div>
          ) : loading ? (
            <Loading label="Calcul…" />
          ) : (
            <p className="studio-hint">Choisissez un appareil, un câble ou le secteur : les conséquences s’affichent ici et dans la scène.</p>
          )}
        </section>
      </div>
    </aside>
  )
}

function Result({ r }: { r: SimulationResult }) {
  const groups = useMemo(() => groupLosses(r), [r])
  const others = collateral(groups)
  const calm = others === 0 && r.services.length === 0
  return (
    <div className="studio-sim-result">
      <p className={`studio-sim-verdict ${calm ? 'studio-sim-calm' : ''}`}>
        {calm
          ? 'Rien d’autre ne tombe.'
          : [
              r.services.length > 0 && plural(r.services.length, 'service touché', 'services touchés'),
              others > 0 && plural(others, 'autre appareil touché', 'autres appareils touchés'),
            ].filter(Boolean).join(', ')}
      </p>

      {r.services.length > 0 && <Losses title="Services touchés" items={sortLosses(r.services)} tone="bad" />}
      {r.ups.length > 0 && (
        <div>
          <h3 className="studio-title">Onduleurs</h3>
          <ul className="studio-plain-list">
            {r.ups.map((u) => (
              <li key={u.id}>
                <UPS u={u} />
              </li>
            ))}
          </ul>
        </div>
      )}
      {groups.map((g) => (
        <Losses key={g.id} title={g.label} hint={g.hint} items={g.items} tone={g.id === 'cut' ? 'muted' : g.id === 'network' ? 'warn' : 'bad'} />
      ))}
      {r.warnings.length > 0 && (
        <Notice tone="warn">
          <div>
            <strong>À savoir</strong>
            <ul className="studio-plain">
              {r.warnings.map((w, i) => (
                <li key={i}>{w}</li>
              ))}
            </ul>
          </div>
        </Notice>
      )}
    </div>
  )
}

function Losses({ title, hint, items, tone }: { title: string; hint?: string; items: SimulationLoss[]; tone: 'bad' | 'warn' | 'muted' }) {
  return (
    <div>
      <h3 className="studio-title">
        {title} <Badge tone={tone}>{items.length}</Badge>
      </h3>
      {hint && <p className="studio-hint">{hint}</p>}
      <ul className="studio-plain-list">
        {items.map((l) => (
          <li key={l.id} className="studio-loss">
            <span className="studio-loss-name">{l.label}</span>
            {(l.criticality === 'critical' || l.criticality === 'high') && <Crit c={l.criticality} />}
            <span className="studio-hint studio-loss-why">
              {[l.class_label, l.reason !== 'cut' && l.via && l.via !== l.label && `à cause de ${l.via}`].filter(Boolean).join(' · ')}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function UPS({ u }: { u: SimulationUPS }) {
  return (
    <div className="studio-ups">
      <div className="studio-ups-head">
        <span className="studio-loss-name">{u.label}</span>
        {u.overload && <Badge tone="bad">Surcharge</Badge>}
      </div>
      {u.capacity_w ? <Meter value={(u.load_w / u.capacity_w) * 100} /> : null}
      <p className="studio-hint">
        Charge estimée : {u.load_w.toLocaleString('fr-FR')} W
        {u.capacity_w !== null && ` sur ${u.capacity_w.toLocaleString('fr-FR')} W`}
      </p>
      <p>
        {u.runtime_min !== null ? (
          <>
            Autonomie : <strong>{runtimeText(u.runtime_min)}</strong>
          </>
        ) : (
          <span className="studio-hint">Autonomie inconnue : renseignez la batterie de l’onduleur et la consommation des appareils.</span>
        )}
      </p>
    </div>
  )
}
