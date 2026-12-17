import { Button, Check, Field, IconButton, Input, Select, Textarea } from '@/components/ui'

export interface ConfigItem {
  id?: string
  provider: string
  params: Record<string, any>
}

type FieldDef =
  | { key: string; label: string; type: 'text' | 'password' | 'textarea' | 'list'; hint?: string; placeholder?: string }
  | { key: string; label: string; type: 'bool'; hint?: string }
  | { key: string; label: string; type: 'select'; options: { value: string; label: string }[]; hint?: string }

const ensure: FieldDef = {
  key: 'ensure',
  label: 'État voulu',
  type: 'select',
  options: [
    { value: 'present', label: 'Présent' },
    { value: 'absent', label: 'Absent' },
  ],
}

export const providers: Record<string, { label: string; os: string[]; summary: (p: any) => string; fields: FieldDef[]; defaults: Record<string, any> }> = {
  registry: {
    label: 'Clé de registre',
    os: ['windows'],
    summary: (p) => `${p.path}\\${p.name} = ${p.ensure === 'absent' ? '(absente)' : p.value}`,
    defaults: { path: 'HKLM\\SOFTWARE\\', name: '', type: 'DWord', value: '', ensure: 'present' },
    fields: [
      { key: 'path', label: 'Chemin', type: 'text', placeholder: 'HKLM\\SOFTWARE\\Policies\\…' },
      { key: 'name', label: 'Valeur', type: 'text' },
      {
        key: 'type',
        label: 'Type',
        type: 'select',
        options: ['String', 'ExpandString', 'DWord', 'QWord', 'MultiString'].map((v) => ({ value: v, label: v })),
      },
      { key: 'value', label: 'Donnée', type: 'text', hint: 'MultiString : valeurs séparées par des retours à la ligne' },
      ensure,
    ],
  },
  service: {
    label: 'Service',
    os: ['windows', 'linux', 'darwin'],
    summary: (p) => `${p.name} : ${[p.state && (p.state === 'running' ? 'démarré' : 'arrêté'), p.startup && `démarrage ${p.startup}`].filter(Boolean).join(', ')}`,
    defaults: { name: '', state: 'running', startup: 'auto' },
    fields: [
      { key: 'name', label: 'Nom du service', type: 'text' },
      {
        key: 'state',
        label: 'État',
        type: 'select',
        options: [
          { value: '', label: 'Ne pas modifier' },
          { value: 'running', label: 'Démarré' },
          { value: 'stopped', label: 'Arrêté' },
        ],
      },
      {
        key: 'startup',
        label: 'Démarrage',
        type: 'select',
        options: [
          { value: '', label: 'Ne pas modifier' },
          { value: 'auto', label: 'Automatique' },
          { value: 'manual', label: 'Manuel' },
          { value: 'disabled', label: 'Désactivé' },
        ],
      },
    ],
  },
  printer: {
    label: 'Imprimante réseau',
    os: ['windows', 'linux', 'darwin'],
    summary: (p) => `${p.name} (${p.address})`,
    defaults: { name: '', driver: '', address: '', default: false, ensure: 'present' },
    fields: [
      { key: 'name', label: 'Nom', type: 'text' },
      { key: 'address', label: 'Adresse IP ou URI', type: 'text', placeholder: '192.168.1.50' },
      { key: 'driver', label: 'Pilote', type: 'text', hint: 'Windows : nom exact du pilote installé. Linux/macOS : vide = IPP Everywhere.' },
      { key: 'default', label: 'Imprimante par défaut', type: 'bool' },
      ensure,
    ],
  },
  local_user: {
    label: 'Compte local',
    os: ['windows', 'linux', 'darwin'],
    summary: (p) => `${p.name}${p.ensure === 'absent' ? ' (supprimé)' : p.disabled ? ' (désactivé)' : ''}`,
    defaults: { name: '', full_name: '', password: '', disabled: false, ensure: 'present' },
    fields: [
      { key: 'name', label: 'Identifiant', type: 'text' },
      { key: 'full_name', label: 'Nom complet', type: 'text' },
      { key: 'password', label: 'Mot de passe initial', type: 'password', hint: 'Utilisé seulement à la création ; transmis chiffré.' },
      { key: 'disabled', label: 'Compte désactivé', type: 'bool' },
      ensure,
    ],
  },
  local_group: {
    label: 'Groupe local',
    os: ['windows', 'linux', 'darwin'],
    summary: (p) => `${p.group} : ${(p.members ?? []).join(', ')}`,
    defaults: { group: '', members: [], mode: 'include' },
    fields: [
      { key: 'group', label: 'Groupe', type: 'text', placeholder: 'Administrateurs / sudo' },
      { key: 'members', label: 'Membres', type: 'list', hint: 'Un compte par ligne' },
      {
        key: 'mode',
        label: 'Mode',
        type: 'select',
        options: [
          { value: 'include', label: 'Ajouter ces membres' },
          { value: 'exact', label: 'Liste exacte (retire les autres)' },
        ],
      },
    ],
  },
  file: {
    label: 'Fichier',
    os: ['windows', 'linux', 'darwin'],
    summary: (p) => `${p.path}${p.ensure === 'absent' ? ' (absent)' : ''}`,
    defaults: { path: '', content: '', ensure: 'present', mode: '' },
    fields: [
      { key: 'path', label: 'Chemin complet', type: 'text' },
      { key: 'content', label: 'Contenu', type: 'textarea' },
      { key: 'mode', label: 'Droits (Unix)', type: 'text', placeholder: '0644' },
      ensure,
    ],
  },
  scheduled_task: {
    label: 'Tâche planifiée',
    os: ['windows', 'linux', 'darwin'],
    summary: (p) => `${p.name} (${p.schedule})`,
    defaults: { name: '', command: '', schedule: 'daily 03:00', user: '', ensure: 'present' },
    fields: [
      { key: 'name', label: 'Nom', type: 'text' },
      { key: 'command', label: 'Commande', type: 'text' },
      { key: 'schedule', label: 'Fréquence', type: 'text', hint: '« daily HH:MM », « hourly », « onstart » ou « cron:<expression> » (Linux/macOS)' },
      { key: 'user', label: 'Compte d’exécution', type: 'text', hint: 'Vide = SYSTEM / root' },
      ensure,
    ],
  },
  firewall: {
    label: 'Règle de pare-feu',
    os: ['windows', 'linux'],
    summary: (p) => `${p.action === 'block' ? 'Bloquer' : 'Autoriser'} ${p.protocol?.toUpperCase()} ${p.port}`,
    defaults: { name: '', port: '', protocol: 'tcp', action: 'allow', ensure: 'present' },
    fields: [
      { key: 'name', label: 'Nom', type: 'text' },
      { key: 'port', label: 'Port ou plage', type: 'text', placeholder: '443 ou 8000-8100' },
      {
        key: 'protocol',
        label: 'Protocole',
        type: 'select',
        options: [
          { value: 'tcp', label: 'TCP' },
          { value: 'udp', label: 'UDP' },
        ],
      },
      {
        key: 'action',
        label: 'Action',
        type: 'select',
        options: [
          { value: 'allow', label: 'Autoriser (entrant)' },
          { value: 'block', label: 'Bloquer (entrant)' },
        ],
      },
      ensure,
    ],
  },
}

export function summarize(it: ConfigItem) {
  const p = providers[it.provider]
  if (!p) return it.provider
  try {
    return p.summary(it.params)
  } catch {
    return p.label
  }
}

function ItemFields({ item, onChange }: { item: ConfigItem; onChange: (it: ConfigItem) => void }) {
  const def = providers[item.provider]
  if (!def) return null
  const set = (k: string, v: any) => onChange({ ...item, params: { ...item.params, [k]: v } })
  return (
    <div className="form-grid">
      {def.fields.map((f) => {
        const v = item.params[f.key]
        switch (f.type) {
          case 'bool':
            return <Check key={f.key} label={f.label} hint={f.hint} checked={!!v} onChange={(b) => set(f.key, b)} />
          case 'select':
            return (
              <Field key={f.key} label={f.label} hint={f.hint}>
                <Select value={v ?? ''} onChange={(e) => set(f.key, e.target.value)} options={f.options} />
              </Field>
            )
          case 'textarea':
            return (
              <Field key={f.key} label={f.label} hint={f.hint} wide>
                <Textarea className="input textarea mono" value={v ?? ''} onChange={(e) => set(f.key, e.target.value)} />
              </Field>
            )
          case 'list':
            return (
              <Field key={f.key} label={f.label} hint={f.hint}>
                <Textarea value={(v ?? []).join('\n')} onChange={(e) => set(f.key, e.target.value.split('\n').map((s) => s.trim()).filter(Boolean))} />
              </Field>
            )
          default:
            return (
              <Field key={f.key} label={f.label} hint={f.hint}>
                <Input type={f.type === 'password' ? 'password' : 'text'} value={v ?? ''} onChange={(e) => set(f.key, e.target.value)} placeholder={f.placeholder} autoComplete="off" />
              </Field>
            )
        }
      })}
    </div>
  )
}

/** Liste éditable d'éléments de configuration. */
export function ItemsEditor({ items, onChange, os }: { items: ConfigItem[]; onChange: (items: ConfigItem[]) => void; os?: string }) {
  const available = Object.entries(providers).filter(([, p]) => !os || p.os.includes(os))
  return (
    <div className="stack">
      {items.map((it, i) => (
        <div key={i} className="panel">
          <div className="panel-head">
            <h2 style={{ fontSize: '1.05rem' }}>
              {providers[it.provider]?.label ?? it.provider} <span className="muted small" style={{ fontFamily: 'var(--font-ui)' }}>{summarize(it)}</span>
            </h2>
            <IconButton icon="trash" label="Retirer" onClick={() => onChange(items.filter((_, j) => j !== i))} />
          </div>
          <div className="panel-body">
            <ItemFields item={it} onChange={(n) => onChange(items.map((x, j) => (j === i ? n : x)))} />
          </div>
        </div>
      ))}
      <div className="row">
        {available.map(([k, p]) => (
          <Button key={k} icon="plus" onClick={() => onChange([...items, { provider: k, params: { ...p.defaults } }])}>
            {p.label}
          </Button>
        ))}
      </div>
    </div>
  )
}
