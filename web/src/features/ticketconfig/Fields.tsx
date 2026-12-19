// Champs personnalisés et mise en page du formulaire, avec aperçu console et portail.
import { useState } from 'react'
import { Badge, Check, Field, IconButton, Input, Notice, Panel, Select, Tabs } from '@/components/ui'
import { CustomFields, layoutFields, ValueInput, type CustomField, type FieldSection } from '@/components/fields'
import { useConfig } from './state'
import { fieldTypeLabel, type FieldsDoc } from './model'
import { categoryOpts, Group, ItemList, Multi, names, none, opts, Sortable } from './parts'
import { CondEditor } from './logic'
import { DocPage } from './Domains'

const keys = (l?: { key: string }[]) => new Set((l ?? []).map((x) => x.key))

export function FieldsEditor() {
  const { model, refs, usage } = useConfig()
  const [tab, setTab] = useState<'fields' | 'sections' | 'preview'>('fields')
  return (
    <DocPage<FieldsDoc> domain="fields" title="Champs et formulaires" hint="Informations propres à votre organisation, en plus des champs standard.">
      {(doc, set, { d, sel, select, ro }) => {
        const pub = d.server!.published as FieldsDoc | null
        const live = doc.fields.filter((f) => !f.archived)
        const placed = new Set(doc.sections.flatMap((s) => s.fields))
        const loose = live.filter((f) => !placed.has(f.key))
        return (
          <Panel>
            <Tabs
              tabs={[{ id: 'fields', label: 'Champs' }, { id: 'sections', label: 'Mise en page' }, { id: 'preview', label: 'Aperçu' }]}
              value={tab}
              onChange={(x) => {
                setTab(x)
                select('')
              }}
            />
            {tab === 'fields' && (
              <ItemList<CustomField>
                items={doc.fields}
                onChange={(fields) => {
                  // Un champ supprimé ou renommé quitte aussi sa section.
                  const known = new Set(fields.map((f) => f.key))
                  set({ fields, sections: doc.sections.map((s) => (s.fields.every((k) => known.has(k)) ? s : { ...s, fields: s.fields.filter((k) => known.has(k)) })) }, { merge: 'fields' })
                }}
                what="un champ"
                newLabel="Nouveau champ"
                disabled={ro}
                saved={keys(pub?.fields)}
                selected={sel}
                onSelect={select}
                usage={usage.field}
                create={(label, key) => ({ key, label, type: 'text' })}
                badge={(f) => <span className="muted small">{fieldTypeLabel[f.type]}</span>}
                editor={(f, patch, isNew) => (
                  <>
                    <div className="form-grid">
                      <Field label="Type" hint={isNew ? undefined : 'Changer le type n’efface pas les valeurs déjà saisies'}>
                        <Select value={f.type} onChange={(e) => patch({ type: e.target.value, default: undefined, options: ['select', 'multiselect'].includes(e.target.value) ? (f.options ?? []) : undefined })} options={Object.entries(fieldTypeLabel).filter(([k]) => k !== 'my_machine' && k !== 'section').map(([value, label]) => ({ value, label }))} />
                      </Field>
                      <Field label="Aide">
                        <Input value={f.help ?? ''} onChange={(e) => patch({ help: e.target.value || undefined })} />
                      </Field>
                    </div>
                    {(f.type === 'select' || f.type === 'multiselect') && (
                      <Group label="Choix proposés">
                        <Multi value={f.options} options={[]} free="Un choix, puis Entrée" onChange={(options) => patch({ options: options ?? [] })} />
                      </Group>
                    )}
                    {f.type === 'ci' && (
                      <Field label="Classe de CI">
                        <Select value={f.ci_class ?? ''} onChange={(e) => patch({ ci_class: e.target.value || undefined })} options={[none('Toutes'), ...names(refs.class)]} />
                      </Field>
                    )}
                    <Check label="Obligatoire" hint="À la création. Pour l’exiger à une étape précise, utilisez la transition du workflow" checked={!!f.required} onChange={(x) => patch({ required: x || undefined })} />
                    {!['user', 'contact', 'ci', 'file'].includes(f.type) && (
                      <Group label="Valeur par défaut">
                        <ValueInput f={f} value={f.default} onChange={(v) => patch({ default: v === '' || v === null || v === false || (Array.isArray(v) && !v.length) ? undefined : v })} />
                      </Group>
                    )}
                    <div className="form-grid">
                      <Group label="Types de tickets">
                        <Multi value={f.types} options={opts(model.types.types)} empty="Tous" onChange={(types) => patch({ types })} />
                      </Group>
                      <Group label="Catégories" hint="Leurs sous-catégories comprises">
                        <Multi value={f.categories} options={categoryOpts(model, f.categories)} empty="Toutes" onChange={(categories) => patch({ categories })} />
                      </Group>
                    </div>
                    <Field label="Au portail" hint="Un champ montré au portail est lisible par le demandeur">
                      <Select value={f.portal ?? ''} onChange={(e) => patch({ portal: e.target.value || undefined })} options={[{ value: '', label: 'Invisible' }, { value: 'read', label: 'Lecture seule' }, { value: 'edit', label: 'Rempli par le demandeur' }]} />
                    </Field>
                    {f.portal === 'edit' && ['user', 'contact', 'file'].includes(f.type) && <Notice tone="warn">Le portail ne sait pas saisir ce type de champ : il y restera en lecture seule.</Notice>}
                    <Group label="Afficher seulement si">
                      <CondEditor value={f.show_if} onChange={(show_if) => patch({ show_if })} empty="Toujours affiché." />
                    </Group>
                  </>
                )}
              />
            )}
            {tab === 'sections' && (
              <>
                <ItemList<FieldSection>
                  items={doc.sections}
                  plain
                  onChange={(sections) => set({ ...doc, sections }, { merge: 'sections' })}
                  what="une section"
                  newLabel="Nouvelle section"
                  disabled={ro}
                  saved={keys(pub?.sections)}
                  selected={sel}
                  onSelect={select}
                  create={(label, key) => ({ key, label, columns: 2, fields: [] })}
                  badge={(s) => <Badge>{s.fields.length}</Badge>}
                  editor={(s, patch) => (
                    <>
                      <Group label="Champs, dans l’ordre" hint="Glissez pour réordonner">
                        <Ordered value={s.fields} options={live.filter((f) => s.fields.includes(f.key) || !placed.has(f.key)).map((f) => ({ value: f.key, label: f.label }))} onChange={(fields) => patch({ fields })} />
                      </Group>
                      <div className="form-grid">
                        <Field label="Colonnes">
                          <Select value={String(s.columns || 2)} onChange={(e) => patch({ columns: Number(e.target.value) })} options={['1', '2', '3'].map((x) => ({ value: x, label: x }))} />
                        </Field>
                        <Group label="Types de tickets">
                          <Multi value={s.types} options={opts(model.types.types)} empty="Tous" onChange={(types) => patch({ types })} />
                        </Group>
                      </div>
                      <Group label="Afficher seulement si">
                        <CondEditor value={s.show_if} onChange={(show_if) => patch({ show_if })} empty="Toujours affichée." />
                      </Group>
                    </>
                  )}
                />
                {loose.length > 0 && doc.sections.length > 0 && <p className="muted small">Hors section, affichés à la fin : {loose.map((f) => f.label).join(', ')}.</p>}
              </>
            )}
            {tab === 'preview' && <Preview doc={doc} />}
          </Panel>
        )
      }}
    </DocPage>
  )
}

/** Choix ordonné : l'ordre des champs d'une section compte. */
function Ordered({ value, options, onChange }: { value: string[]; options: { value: string; label: string }[]; onChange: (l: string[]) => void }) {
  const label = (k: string) => options.find((o) => o.value === k)?.label ?? k
  return (
    <>
      <SortableKeys value={value} label={label} onChange={onChange} />
      <Multi value={[]} options={options.filter((o) => !value.includes(o.value))} placeholder="Ajouter un champ…" onChange={(l) => l?.[0] && onChange([...value, l[0]])} />
    </>
  )
}

function SortableKeys({ value, label, onChange }: { value: string[]; label: (k: string) => string; onChange: (l: string[]) => void }) {
  return (
    <Sortable
      items={value}
      rowKey={(k) => k}
      onChange={onChange}
      render={(k) => (
        <div className="row nowrap" style={{ justifyContent: 'space-between' }}>
          <span>{label(k)}</span>
          <IconButton icon="close" label={`Retirer ${label(k)}`} onClick={() => onChange(value.filter((x) => x !== k))} />
        </div>
      )}
    />
  )
}

function Preview({ doc }: { doc: FieldsDoc }) {
  const { model } = useConfig()
  const types = model.types.types.filter((t) => t.active && !t.archived)
  const [type, setType] = useState(types[0]?.key ?? '')
  const [category, setCategory] = useState('')
  const [portal, setPortal] = useState(false)
  const [data, setData] = useState<Record<string, any>>({})
  const path: string[] = []
  for (let k: string | undefined = category; k && !path.includes(k); k = model.categories.categories.find((c) => c.key === k)?.parent) path.push(k)
  const facts: Record<string, any> = { type, category: path, ...Object.fromEntries(doc.fields.map((f) => [`cf.${f.key}`, data[f.key] ?? f.default])) }
  const cfg = { fields: doc.fields.filter((f) => !portal || f.portal === 'edit'), sections: doc.sections, categories: model.categories.categories }
  const groups = layoutFields(cfg, type, path, facts)
  const placeholder = (label: string) => () => <Input disabled placeholder={label} />
  return (
    <div className="stack">
      <div className="form-grid">
        <Field label="Type">
          <Select value={type} onChange={(e) => setType(e.target.value)} options={opts(types)} />
        </Field>
        <Field label="Catégorie">
          <Select value={category} onChange={(e) => setCategory(e.target.value)} options={[none('Aucune'), ...categoryOpts(model)]} />
        </Field>
      </div>
      <Check label="Vu par le demandeur, au portail" checked={portal} onChange={setPortal} />
      <div className="preview-card">
        {groups.length ? (
          <CustomFields groups={groups} values={data} onChange={(k, v) => setData({ ...data, [k]: v })} extra={{ user: placeholder('Un compte'), contact: placeholder('Un contact'), ci: placeholder('Un CI'), file: placeholder('Une pièce jointe du ticket') }} />
        ) : (
          <p className="muted">Aucun champ pour ce type et cette catégorie.</p>
        )}
      </div>
    </div>
  )
}
