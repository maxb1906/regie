// Champs dynamiques (1.6) : champs personnalisés d'un ticket et formulaires du
// catalogue, à la console comme au portail.
import type { ReactNode } from 'react'
import { visibleForm, type CustomField, type FormField, type layoutFields } from '@/lib/forms'
export * from '@/lib/forms'
import { Check, Field, Input, Select, Textarea } from './ui'

/** Saisie d'une valeur selon son type. extra fournit les sélecteurs propres à l'écran (compte, contact, CI, poste…). */
export function ValueInput({ f, value, onChange, extra, disabled }: {
  f: Pick<CustomField & FormField, 'key' | 'label' | 'type' | 'options' | 'placeholder' | 'min' | 'max' | 'max_length'>
  value: any
  onChange: (v: any) => void
  extra?: Record<string, (value: any, onChange: (v: any) => void) => ReactNode>
  disabled?: boolean
}) {
  const custom = extra?.[f.type]
  if (custom) return <>{custom(value, onChange)}</>
  const options = (f.options ?? []).map((o) => ({ value: o, label: o }))
  switch (f.type) {
    case 'textarea':
      return <Textarea rows={4} disabled={disabled} value={value ?? ''} placeholder={f.placeholder} maxLength={f.max_length || undefined} onChange={(e) => onChange(e.target.value)} />
    case 'select':
      return <Select disabled={disabled} value={value ?? ''} onChange={(e) => onChange(e.target.value)} options={[{ value: '', label: f.placeholder || '—' }, ...options]} />
    case 'multiselect': {
      const cur: string[] = Array.isArray(value) ? value : []
      return (
        <span className="checks">
          {options.map((o) => (
            <Check key={o.value} label={o.label} checked={cur.includes(o.value)} onChange={(x) => !disabled && onChange(x ? [...cur, o.value] : cur.filter((y) => y !== o.value))} />
          ))}
        </span>
      )
    }
    case 'bool':
      return <Check label="Oui" checked={value === true} onChange={(x) => !disabled && onChange(x)} />
    case 'number':
      return <Input type="number" step="any" disabled={disabled} min={f.min} max={f.max} placeholder={f.placeholder} value={value ?? ''} onChange={(e) => onChange(e.target.value === '' ? null : Number(e.target.value))} />
    case 'date':
      return <Input type="date" disabled={disabled} value={value ?? ''} onChange={(e) => onChange(e.target.value)} />
  }
  return <Input disabled={disabled} value={value ?? ''} placeholder={f.placeholder} maxLength={f.max_length || undefined} onChange={(e) => onChange(e.target.value)} />
}

// ---------- Champs personnalisés ----------

export function CustomFields({ groups, values, onChange, extra, disabled }: {
  groups: ReturnType<typeof layoutFields>
  values: Record<string, any>
  onChange: (key: string, v: any) => void
  extra?: Record<string, (value: any, onChange: (v: any) => void, f: CustomField) => ReactNode>
  disabled?: boolean
}) {
  return (
    <>
      {groups.map((g) => (
        <div key={g.key} className="field-group">
          {g.label && <h3 className="field-group-title">{g.label}</h3>}
          <div className="field-grid" style={{ ['--cols' as any]: g.columns }}>
            {g.fields.map((f) => (
              <FieldBox key={f.key} type={f.type} label={f.label + (f.required ? ' *' : '')} hint={f.help} wide={f.type === 'textarea'}>
                <ValueInput
                  f={f}
                  disabled={disabled}
                  value={values[f.key] !== undefined ? values[f.key] : f.default}
                  onChange={(v) => onChange(f.key, v)}
                  extra={extra && Object.fromEntries(Object.entries(extra).map(([k, fn]) => [k, (v: any, set: (v: any) => void) => fn(v, set, f)]))}
                />
              </FieldBox>
            ))}
          </div>
        </div>
      ))}
    </>
  )
}

/** Un groupe de cases ne peut pas être dans un <label> : un clic sur le libellé cocherait la première. */
export function FieldBox({ type, label, hint, wide, children }: { type: string; label: ReactNode; hint?: ReactNode; wide?: boolean; children: ReactNode }) {
  if (type !== 'multiselect' && type !== 'bool' && type !== 'ci' && type !== 'contact') return <Field label={label} hint={hint} wide={wide}>{children}</Field>
  return (
    <div className={`field ${wide ? 'field-wide' : ''}`} role="group">
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </div>
  )
}

// ---------- Formulaires du catalogue ----------

export function CatalogForm({ form, data, onChange, extra }: {
  form: FormField[]
  data: Record<string, any>
  onChange: (data: Record<string, any>) => void
  extra?: Record<string, (value: any, onChange: (v: any) => void) => ReactNode>
}) {
  return (
    <>
      {visibleForm(form, data).map((f) =>
        f.type === 'section' ? (
          <div key={f.key} className="field-group-title-wrap">
            <h3 className="field-group-title">{f.label}</h3>
            {f.help && <p className="muted small">{f.help}</p>}
          </div>
        ) : (
          <FieldBox key={f.key} type={f.type} label={f.label + (f.required ? ' *' : '')} hint={f.help}>
            <ValueInput f={f} value={data[f.key] !== undefined ? data[f.key] : f.default} onChange={(v) => onChange({ ...data, [f.key]: v })} extra={extra} />
          </FieldBox>
        ),
      )}
    </>
  )
}
