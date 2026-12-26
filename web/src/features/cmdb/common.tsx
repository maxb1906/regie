import { useEffect, useRef, useState } from 'react'
import { api, qs } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { Button, Check, Field, Input, Modal, Notice, Select, Textarea, useAction } from '@/components/ui'
import { kindGroups, kindValue, parseKind, typeOptions, type KindClass } from './kind'
import { relationEnds, suggestedDir, type Dir } from './trail'
import { CIPicker, ciStatus, ContactPicker, criticality, relationLabels } from '@/components/itsm'

export interface ClassField {
  key: string
  label: string
  type: string
  options?: string[]
  required?: boolean
  builtin?: boolean
}

export interface CIClass {
  id: string
  label: string
  family: string
  builtin: boolean
  fields: ClassField[]
  count: number
}

export const familyLabel: Record<string, string> = {
  materiel: 'Matériel',
  emplacement: 'Emplacement',
  logiciel: 'Logiciel',
  service: 'Service',
  contrat: 'Contrat',
  tiers: 'Tiers',
}

export function useClasses() {
  return useApi<CIClass[]>('/api/cmdb/classes')
}

function AttrInput({ f, value, onChange }: { f: ClassField; value: any; onChange: (v: any) => void }) {
  switch (f.type) {
    case 'bool':
      return <Check label={f.label} checked={value === true || value === 'oui' || value === 'true'} onChange={onChange} />
    case 'number':
      return <Input type="number" value={value ?? ''} onChange={(e) => onChange(e.target.value === '' ? null : Number(e.target.value))} />
    case 'date':
      return <Input type="date" value={value ?? ''} onChange={(e) => onChange(e.target.value)} />
    case 'textarea':
      return <Textarea value={value ?? ''} onChange={(e) => onChange(e.target.value)} />
    case 'select':
      return <Select value={value ?? ''} onChange={(e) => onChange(e.target.value)} options={[{ value: '', label: '—' }, ...(f.options ?? []).map((o) => ({ value: o, label: o }))]} />
    default:
      return <Input value={value ?? ''} onChange={(e) => onChange(e.target.value)} />
  }
}

/** Le champ unique « Classe » : classe et type choisis ensemble. */
export function KindSelect({ classes, classId, type, onChange, ...rest }: { classes: CIClass[]; classId: string; type?: string; onChange: (classId: string, type: string) => void; disabled?: boolean }) {
  return (
    <select className="input select" {...rest} value={kindValue(classId, type)} onChange={(e) => { const k = parseKind(e.target.value); onChange(k.classId, k.type) }}>
      {kindGroups(classes, (c) => `${c.label} (sans précision)`).map((g) => (
        <optgroup key={g.label} label={g.label}>
          {g.options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </optgroup>
      ))}
    </select>
  )
}

/** Le même champ en filtre : une classe entière, ou un type. Valeur vide : tout. */
export function KindFilter({ classes, value, onChange, extra }: { classes: KindClass[]; value: string; onChange: (v: string) => void; extra?: { value: string; label: string } }) {
  return (
    <select className="input select" aria-label="Classe" style={{ width: 'auto' }} value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="">Toutes classes</option>
      {extra && <option value={extra.value}>{extra.label}</option>}
      {kindGroups(classes, (c) => `${c.label} (tous)`).map((g) => (
        <optgroup key={g.label} label={g.label}>
          {g.options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </optgroup>
      ))}
    </select>
  )
}

/** Attributs gardés en passant à une autre classe : champs communs, valeurs de liste encore proposées. */
export function carryAttrs(attrs: Record<string, any>, to?: { fields: ClassField[] }) {
  const kept: Record<string, any> = {}
  for (const f of to?.fields ?? []) {
    const v = attrs[f.key]
    if (v != null && v !== '' && (f.type !== 'select' || f.options?.includes(v))) kept[f.key] = v
  }
  return kept
}

/** Ajout d'un équipement découvert : classe préremplie avec ce que Régie a reconnu. */
export function AddDevice({ device, onClose, onSaved }: { device: any; onClose: () => void; onSaved: () => void }) {
  const classes = useClasses()
  const [classId, setClassId] = useState<string>(device.class_id || 'peripheral')
  const [type, setType] = useState<string>(device.class_id ? device.class_type : '')
  const { run, busy } = useAction()
  const hardware = (classes.data ?? []).filter((c) => c.family === 'materiel')
  return (
    <Modal
      title={`Ajouter ${device.hostname || device.netbios || device.ip} à la CMDB`}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!classes.data}
            onClick={() =>
              run(async () => {
                await api.post('/api/cmdb/device-cis', { device_id: device.id, class_id: classId, device_type: type })
                onSaved()
                onClose()
              }, 'Équipement ajouté à la CMDB')
            }
          >
            Ajouter
          </Button>
        </>
      }
    >
      <div className="stack">
        {!device.class_id && <p className="muted">Cet équipement n’a pas été reconnu : choisissez sa classe.</p>}
        <Field label="Classe">
          <KindSelect classes={hardware} classId={classId} type={type} onChange={(c, t) => { setClassId(c); setType(t) }} />
        </Field>
      </div>
    </Modal>
  )
}

/** Création ou modification d'un CI. */
export function CIForm({ ci, onClose, onSaved, defaultClass, defaultType }: { ci?: any; onClose: () => void; onSaved: (id: string) => void; defaultClass?: string; defaultType?: string }) {
  const classes = useClasses()
  const sites = useApi<any[]>('/api/sites')
  const [v, setV] = useState<any>(() =>
    ci
      ? { ...ci, attrs: { ...(ci.attrs ?? {}) } }
      : { class_id: defaultClass ?? 'workstation', name: '', status: 'in_service', criticality: 'medium', attrs: defaultType ? { device_type: defaultType } : {}, site_id: null, owner_contact_id: null },
  )
  const [owner, setOwner] = useState<{ id: string; name: string } | null>(ci?.owner_contact_id ? { id: ci.owner_contact_id, name: ci.owner_name } : null)
  const { run, busy } = useAction()
  const cls = classes.data?.find((c) => c.id === v.class_id)
  const set = (k: string, val: any) => setV((x: any) => ({ ...x, [k]: val }))
  const setAttr = (k: string, val: any) => setV((x: any) => ({ ...x, attrs: { ...x.attrs, [k]: val } }))
  const auto = (k: string) => ci?.sources?.[k]?.startsWith('auto')
  const nameFromAgent = ci?.sources?.name === 'auto:inventaire'

  // Changement de classe : ce que la nouvelle classe ne reprend pas sera effacé.
  const original = classes.data?.find((c) => c.id === ci?.class_id)
  const moved = !!ci && v.class_id !== ci.class_id
  const lost = moved && cls ? (original?.fields ?? []).filter((f) => f.key !== 'device_type' && ci.attrs?.[f.key] != null && ci.attrs[f.key] !== '' && ci.attrs[f.key] !== false && !(f.key in carryAttrs(ci.attrs, cls))) : []
  const setKind = (id: string, type: string) => {
    const to = classes.data?.find((c) => c.id === id)
    setV((x: any) => {
      // Revenir à la classe d'origine rend ses valeurs.
      const attrs = id === x.class_id ? { ...x.attrs } : id === ci?.class_id ? { ...(ci.attrs ?? {}) } : carryAttrs(x.attrs, to)
      if (typeOptions(to).length > 0) attrs.device_type = type
      return { ...x, class_id: id, attrs }
    })
  }
  // Avec un agent, la classe suit le système : seul le type reste au choix.
  const choices = (classes.data ?? []).filter((c) => !ci?.machine_id || c.id === ci.class_id)

  const save = () =>
    run(async () => {
      const body: any = {
        name: v.name,
        status: v.status,
        criticality: v.criticality,
        site_id: v.site_id ?? '',
        owner_contact_id: owner?.id ?? '',
        manufacturer: v.manufacturer ?? '',
        model: v.model ?? '',
        serial: v.serial ?? '',
        asset_tag: v.asset_tag ?? '',
        ip: v.ip ?? '',
        description: v.description ?? '',
        attrs: v.attrs,
      }
      if (v.rack_u != null && v.rack_u !== '') body.rack_u = Number(v.rack_u)
      if (v.rack_height != null && v.rack_height !== '') body.rack_height = Number(v.rack_height)
      if (ci) {
        if (moved) body.class_id = v.class_id
        await api.put(`/api/cmdb/cis/${ci.id}`, body)
        onSaved(ci.id)
      } else {
        const r = await api.post('/api/cmdb/cis', { ...body, class_id: v.class_id })
        onSaved(r.id)
      }
      onClose()
    }, ci ? 'CI enregistré' : 'CI créé')

  return (
    <Modal
      title={ci ? `Modifier ${ci.name}` : 'Nouveau CI'}
      size="lg"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={!v.name?.trim()} onClick={save}>
            Enregistrer
          </Button>
        </>
      }
    >
      {lost.length > 0 && (
        <div style={{ marginBottom: 16 }}>
          <Notice tone="warn">
            La classe « {cls?.label} » n’a pas ces valeurs, qui seront effacées à l’enregistrement : {lost.map((f) => `${f.label} (${f.type === 'bool' ? 'oui' : ci.attrs[f.key]})`).join(', ')}.
          </Notice>
        </div>
      )}
      <div className="form-grid">
        <Field label="Classe" hint={ci?.machine_id ? 'Limitée au système lu par l’agent' : undefined}>
          <KindSelect classes={choices} classId={v.class_id} type={v.attrs?.device_type} onChange={setKind} />
        </Field>
        <Field label="Nom" hint={nameFromAgent ? 'Nom de l’ordinateur, lu par l’agent' : auto('name') ? 'Proposé par la découverte réseau : modifiable' : undefined}>
          <Input value={v.name} onChange={(e) => set('name', e.target.value)} disabled={nameFromAgent} autoFocus={!nameFromAgent} />
        </Field>
        <Field label="Statut">
          <Select value={v.status} onChange={(e) => set('status', e.target.value)} options={Object.entries(ciStatus).map(([value, [, label]]) => ({ value, label }))} />
        </Field>
        <Field label="Criticité">
          <Select value={v.criticality} onChange={(e) => set('criticality', e.target.value)} options={Object.entries(criticality).map(([value, [, label]]) => ({ value, label }))} />
        </Field>
        <Field label="Site">
          <Select value={v.site_id ?? ''} onChange={(e) => set('site_id', e.target.value || null)} options={[{ value: '', label: '—' }, ...(sites.data ?? []).map((s) => ({ value: s.id, label: s.name }))]} />
        </Field>
        <Field label="Propriétaire">
          <ContactPicker value={owner} onChange={setOwner} />
        </Field>
        <Field label="Fabricant">
          <Input value={v.manufacturer ?? ''} onChange={(e) => set('manufacturer', e.target.value)} />
        </Field>
        <Field label="Modèle">
          <Input value={v.model ?? ''} onChange={(e) => set('model', e.target.value)} />
        </Field>
        <Field label="Numéro de série">
          <Input value={v.serial ?? ''} onChange={(e) => set('serial', e.target.value)} />
        </Field>
        <Field label="Étiquette d’inventaire">
          <Input value={v.asset_tag ?? ''} onChange={(e) => set('asset_tag', e.target.value)} />
        </Field>
        <Field label="Adresse IP">
          <Input value={v.ip ?? ''} onChange={(e) => set('ip', e.target.value)} />
        </Field>
        {cls?.family === 'materiel' && (
          <>
            <Field label="Position dans la baie (U)" hint="Unité la plus basse occupée">
              <Input type="number" min={1} value={v.rack_u ?? ''} onChange={(e) => set('rack_u', e.target.value)} />
            </Field>
            <Field label="Hauteur (U)">
              <Input type="number" min={1} value={v.rack_height ?? ''} onChange={(e) => set('rack_height', e.target.value)} />
            </Field>
          </>
        )}
        {(cls?.fields ?? []).filter((f) => !(f.key === 'device_type' && typeOptions(cls).length > 0)).map((f) =>
          f.type === 'bool' ? (
            <div key={f.key} className="field">
              <AttrInput f={f} value={v.attrs[f.key]} onChange={(x) => setAttr(f.key, x)} />
            </div>
          ) : (
            <Field key={f.key} label={f.label + (f.required ? ' *' : '')} hint={auto(f.key) ? 'Alimenté automatiquement' : undefined}>
              <AttrInput f={f} value={v.attrs[f.key]} onChange={(x) => setAttr(f.key, x)} />
            </Field>
          ),
        )}
        <Field label="Description" wide>
          <Textarea value={v.description ?? ''} onChange={(e) => set('description', e.target.value)} />
        </Field>
      </div>
    </Modal>
  )
}

/** Ajout d'une relation depuis un CI. */
export function RelationForm({ ciId, ciName, onClose, onSaved }: { ciId: string; ciName: string; onClose: () => void; onSaved: () => void }) {
  const [type, setType] = useState('depends_on')
  const [dir, setDir] = useState<Dir>('out')
  // Sens choisi par l'utilisateur : une suggestion, même tardive, ne le change plus.
  const chosen = useRef(false)
  const [hint, setHint] = useState('')
  const [other, setOther] = useState<{ id: string; name: string } | null>(null)
  const [ports, setPorts] = useState({ local: '', remote: '' })
  const [note, setNote] = useState('')
  const { run, busy } = useAction()
  const options = Object.entries(relationLabels).flatMap(([t, [fwd, back]]) => [{ value: `${t}|out`, label: fwd }, { value: `${t}|in`, label: back }])
  const network = type === 'connected_to'
  const otherId = other?.id

  useEffect(() => {
    setHint('')
    if (!network || chosen.current) return
    setDir('out')
    if (!otherId) return
    let live = true
    const apply = (d: Dir | null, text: string) => {
      if (!live || chosen.current) return
      if (d) setDir(d)
      setHint(text)
    }
    api
      .get<{ upstream: string }>(`/api/cmdb/relations/direction${qs({ a: ciId, b: otherId })}`)
      .then((r) => {
        const d = suggestedDir(r?.upstream)
        apply(d, d ? 'Sens proposé d’après le type des appareils.' : 'Sens impossible à déduire : vérifiez la phrase.')
      })
      .catch(() => apply(null, 'Aucune suggestion disponible : vérifiez la phrase.'))
    return () => {
      live = false
    }
  }, [network, ciId, otherId])

  const chooseDir = (d: Dir) => {
    chosen.current = true
    setDir(d)
    setHint('')
  }
  return (
    <Modal
      title="Nouvelle relation"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!other || busy}
            onClick={() =>
              run(async () => {
                const ends = relationEnds(ciId, other!.id, dir, network ? ports : { local: '', remote: '' })
                await api.post('/api/cmdb/relations', { type, ...ends, note })
                onSaved()
                onClose()
              }, 'Relation ajoutée')
            }
          >
            Ajouter
          </Button>
        </>
      }
    >
      <div className="stack">
        <Field label="Ce CI…">
          <Select
            value={`${type}|${dir}`}
            onChange={(e) => {
              const [t, d] = e.target.value.split('|') as [string, Dir]
              // Arriver sur « branché sur », le sens par défaut, laisse la suggestion jouer.
              if (t === 'connected_to' && (network || d === 'in')) chooseDir(d)
              else {
                chosen.current = false
                setDir(d)
              }
              setType(t)
            }}
            options={options}
          />
        </Field>
        <Field label="Autre CI">
          <CIPicker
            value={other}
            onChange={(o) => {
              setOther(o)
              // Le port distant appartenait au CI retiré.
              if (!o) setPorts((p) => ({ ...p, remote: '' }))
            }}
            exclude={[ciId]}
          />
        </Field>
        {network && other && (
          <div>
            <div className="row">
              <span role="status">
                <strong>{dir === 'out' ? ciName : other.name}</strong> {relationLabels.connected_to[0]} <strong>{dir === 'out' ? other.name : ciName}</strong>
              </span>
              <Button type="button" icon="change" onClick={() => chooseDir(dir === 'out' ? 'in' : 'out')}>
                Inverser
              </Button>
            </div>
            {hint && <p className="muted small">{hint}</p>}
          </div>
        )}
        {network && (
          <div className="grid-2">
            <Field label="Port local" hint={ciName}>
              <Input value={ports.local} onChange={(e) => setPorts({ ...ports, local: e.target.value })} placeholder="Gi1/0/1" />
            </Field>
            <Field label="Port distant" hint={other?.name}>
              <Input value={ports.remote} onChange={(e) => setPorts({ ...ports, remote: e.target.value })} />
            </Field>
          </div>
        )}
        <Field label="Note">
          <Input value={note} onChange={(e) => setNote(e.target.value)} />
        </Field>
      </div>
    </Modal>
  )
}

/** Envoi d'un fichier CSV brut à une route d'import. */
export function ImportCSV({ url, title, help, onClose, onDone }: { url: string; title: string; help: string; onClose: () => void; onDone: () => void }) {
  const [file, setFile] = useState<File | null>(null)
  const [result, setResult] = useState<any>(null)
  const { run, busy } = useAction()
  return (
    <Modal
      title={title}
      onClose={onClose}
      footer={
        result ? (
          <Button variant="primary" onClick={onClose}>
            Fermer
          </Button>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>
              Annuler
            </Button>
            <Button
              variant="primary"
              busy={busy}
              disabled={!file}
              onClick={() =>
                run(async () => {
                  const { request } = await import('@/lib/api')
                  const r = await request('POST', url, file!)
                  setResult(r)
                  onDone()
                })
              }
            >
              Importer
            </Button>
          </>
        )
      }
    >
      <div className="stack">
        <p className="muted">{help}</p>
        <input type="file" accept=".csv,text/csv" onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
        {result && (
          <div className="stack">
            <p>
              {result.created} créé(s), {result.updated} mis à jour.
            </p>
            {(result.errors ?? []).length > 0 && (
              <ul className="list-plain small">
                {result.errors.map((e: string, i: number) => (
                  <li key={i} style={{ color: 'var(--alarme)' }}>
                    {e}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>
    </Modal>
  )
}
