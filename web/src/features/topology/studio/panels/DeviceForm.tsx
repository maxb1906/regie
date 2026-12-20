// Façade et énergie d'un appareil (1.7) : lecture, ou saisie enregistrée par
// PUT /api/topology/studio/items/{ci}.
import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { Button, Field, Input, KV, Notice, Select, useAction } from '@/components/ui'
import type { FaceForm, PortMedia, StudioDevice, StudioScene } from '../types'
import {
  BAYS_MAX, countsForForm, faceChanged, faceToSave, formLabels, orphanedCables, parseCount, PORT_MAX, sourceLabels, endText,
} from './model'

const WATTS_MAX = 100_000
const WH_MAX = 1_000_000
const formOptions = (Object.entries(formLabels) as [FaceForm, string][]).map(([value, label]) => ({ value, label }))
const withBays: FaceForm[] = ['server', 'nas', 'tower']
const withOutlets: FaceForm[] = ['ups', 'pdu']

const portFields: { media: PortMedia; label: string }[] = [
  { media: 'rj45', label: 'Ports RJ45' },
  { media: 'sfp', label: 'Ports SFP' },
  { media: 'power_in', label: 'Alimentations' },
  { media: 'power_out', label: 'Prises' },
]

type PowerKey = 'power_w' | 'capacity_w' | 'battery_wh'
const powerFields: { key: PowerKey; label: string; unit: string; max: number; hint?: string }[] = [
  { key: 'power_w', label: 'Consommation', unit: 'W', max: WATTS_MAX, hint: 'Vide : non renseignée' },
  { key: 'capacity_w', label: 'Puissance max.', unit: 'W', max: WATTS_MAX, hint: 'Ce que l’appareil peut fournir' },
  { key: 'battery_wh', label: 'Batterie', unit: 'Wh', max: WH_MAX, hint: 'Sert à estimer l’autonomie' },
]
/** Champs utiles à cette forme, plus ceux qui ont déjà une valeur. */
const powerShown = (d: StudioDevice, form: FaceForm) =>
  powerFields.filter(({ key }) => key === 'power_w' || d[key] !== null || form === 'ups' || (key === 'capacity_w' && form === 'pdu'))

export function DeviceFacts({ device }: { device: StudioDevice }) {
  return (
    <KV
      items={[
        ['Façade', `${formLabels[device.face.form] ?? device.face.form} (${sourceLabels[device.face.source].toLowerCase()})`],
        ...powerShown(device, device.face.form).map(({ key, label, unit }): [string, string | null] => {
          const v = device[key]
          return [label, v === null ? 'Non renseignée' : `${v.toLocaleString('fr-FR')} ${unit}`]
        }),
      ]}
    />
  )
}

/** Seuls les champs touchés sont dans le brouillon : le reste suit l'appareil, même s'il est rechargé. */
interface Draft {
  form?: FaceForm
  auto?: boolean
  ports: Partial<Record<PortMedia, string>>
  bays?: string
  power: Partial<Record<PowerKey, string>>
}
const untouched: Draft = { ports: {}, power: {} }

/** À monter avec `key={device.id}` : le brouillon appartient à un seul appareil. */
export function DeviceForm({ scene, device, onSaved }: { scene: StudioScene; device: StudioDevice; onSaved: () => void }) {
  const [draft, setDraft] = useState<Draft>(untouched)
  const [saved, setSaved] = useState(false)
  const { run, busy } = useAction()

  // Après un enregistrement, le brouillon reste affiché jusqu'à l'arrivée de la
  // scène rechargée : les anciennes valeurs ne réapparaissent pas un instant.
  useEffect(() => {
    if (saved) {
      setDraft(untouched)
      setSaved(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [device])

  const change = (d: Partial<Draft>) => {
    setDraft({ ...draft, ...d })
    setSaved(false)
  }

  const face = device.face
  const form = draft.form ?? face.form
  const base = countsForForm(face, form)
  const errors: Record<string, string> = {}
  const read = (id: string, text: string, max: number) => {
    const n = parseCount(text, max)
    if (n === undefined) errors[id] = `Nombre entier, de 0 à ${max.toLocaleString('fr-FR')}`
    return n ?? null
  }

  const counts: Partial<Record<PortMedia, number>> = {}
  for (const { media } of portFields) {
    const text = draft.ports[media]
    if (text !== undefined) counts[media] = read(media, text, PORT_MAX[media]) ?? 0
  }
  const bays = draft.bays === undefined ? undefined : read('bays', draft.bays, BAYS_MAX) ?? 0
  const power = { power_w: device.power_w, capacity_w: device.capacity_w, battery_wh: device.battery_wh }
  for (const { key, max } of powerFields) {
    const text = draft.power[key]
    if (text !== undefined) power[key] = read(key, text, max)
  }

  const next = faceToSave(face, { form: draft.form, counts, bays, auto: draft.auto })
  const invalid = Object.keys(errors).length > 0
  const dirty = invalid || faceChanged(face, next) || powerFields.some(({ key }) => power[key] !== device[key])
  const orphans = invalid ? [] : orphanedCables(scene, device, next)
  const manual = !draft.auto && next !== null

  const save = () =>
    run(async () => {
      await api.put(`/api/topology/studio/items/${encodeURIComponent(device.id)}`, { face: next, ...power })
      setSaved(true)
      onSaved()
    }, 'Appareil enregistré')

  return (
    <form
      className="studio-form"
      noValidate
      onSubmit={(e) => {
        e.preventDefault()
        if (dirty && !invalid && !busy && !saved) save()
      }}
    >
      <div className="studio-form-grid">
        {powerShown(device, form).map(({ key, label, unit, hint }) => (
          <Field key={key} label={`${label} (${unit})`} hint={hint} error={errors[key]}>
            <Input
              inputMode="numeric"
              autoComplete="off"
              aria-invalid={!!errors[key]}
              value={draft.power[key] ?? device[key] ?? ''}
              onChange={(e) => change({ power: { ...draft.power, [key]: e.target.value } })}
            />
          </Field>
        ))}
      </div>

      <h3 className="studio-title">Façade</h3>
      {draft.auto ? (
        <Notice>
          <span>
            La façade automatique sera reprise à l’enregistrement.{' '}
            <button type="button" className="link-btn" onClick={() => change({ auto: false })}>
              Garder la mienne
            </button>
          </span>
        </Notice>
      ) : (
        <>
          <div className="studio-form-grid">
            <Field label="Forme" wide>
              <Select value={form} options={formOptions} onChange={(e) => change({ form: e.target.value as FaceForm })} />
            </Field>
            {portFields
              .filter(({ media }) => media !== 'power_out' || withOutlets.includes(form) || base.power_out > 0)
              .map(({ media, label }) => (
                <Field key={media} label={label} error={errors[media]}>
                  <Input
                    inputMode="numeric"
                    autoComplete="off"
                    aria-invalid={!!errors[media]}
                    value={draft.ports[media] ?? base[media]}
                    onChange={(e) => change({ ports: { ...draft.ports, [media]: e.target.value } })}
                  />
                </Field>
              ))}
            {(withBays.includes(form) || face.bays > 0) && (
              <Field label="Baies de disques" error={errors.bays}>
                <Input
                  inputMode="numeric"
                  autoComplete="off"
                  aria-invalid={!!errors.bays}
                  value={draft.bays ?? face.bays}
                  onChange={(e) => change({ bays: e.target.value })}
                />
              </Field>
            )}
          </div>
          <p className="studio-hint">
            {!manual
              ? `${sourceLabels[face.source]}. Changer la forme ou un nombre de ports la remplace par la vôtre.`
              : face.source === 'manual'
                ? 'Choisie à la main.'
                : `Votre façade remplacera celle ${face.source === 'snmp' ? 'relevée en SNMP' : 'déduite de la fiche'}.`}{' '}
            {manual && (
              <button
                type="button"
                className="link-btn"
                onClick={() => change({ form: undefined, ports: {}, bays: undefined, auto: face.source === 'manual' })}
              >
                Revenir à la façade automatique
              </button>
            )}
          </p>
        </>
      )}

      {orphans.length > 0 && (
        <Notice tone="warn">
          <div>
            <strong>{orphans.length > 1 ? `${orphans.length} ports câblés disparaîtraient.` : 'Un port câblé disparaîtrait.'}</strong>
            <ul className="studio-plain">
              {orphans.slice(0, 6).map((o) => (
                <li key={o.cable.id + o.portKey}>
                  {o.portLabel} → {endText(o.other)}
                </li>
              ))}
              {orphans.length > 6 && <li>et {orphans.length - 6} autres</li>}
            </ul>
            Retirez d’abord ces câbles, ou gardez plus de ports.
          </div>
        </Notice>
      )}

      <div className="studio-form-actions">
        <Button type="submit" variant="primary" busy={busy} disabled={busy || !dirty || invalid || saved}>
          Enregistrer
        </Button>
        {dirty && !saved && (
          <Button type="button" variant="ghost" disabled={busy} onClick={() => setDraft(untouched)}>
            Annuler
          </Button>
        )}
      </div>
    </form>
  )
}
