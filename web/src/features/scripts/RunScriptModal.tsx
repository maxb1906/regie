import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { useAuth } from '@/app/auth'
import { JobOutput } from '@/components/JobOutput'
import { TargetPicker, describeTargets, targetsEmpty, type Targets } from '@/components/TargetPicker'
import { Button, Check, ErrorBox, Field, Input, Modal, Select, Tabs, Textarea } from '@/components/ui'

export interface Param {
  name: string
  label: string
  type: 'string' | 'int' | 'bool' | 'choice' | 'password'
  required: boolean
  default: string
  options?: string[]
}

export const languageOptions = [
  { value: 'powershell', label: 'PowerShell' },
  { value: 'cmd', label: 'Invite de commandes (cmd)' },
  { value: 'bash', label: 'Bash' },
  { value: 'sh', label: 'sh' },
  { value: 'zsh', label: 'zsh' },
]

export const contextOptions = [
  { value: 'system', label: 'Système (SYSTEM / root)' },
  { value: 'user', label: 'Utilisateur connecté' },
]

export function ParamInputs({ params, values, onChange }: { params: Param[]; values: Record<string, string>; onChange: (v: Record<string, string>) => void }) {
  if (!params.length) return null
  return (
    <div className="form-grid">
      {params.map((p) => {
        const v = values[p.name] ?? p.default ?? ''
        const set = (x: string) => onChange({ ...values, [p.name]: x })
        const label = `${p.label || p.name}${p.required ? ' *' : ''}`
        if (p.type === 'bool') return <Check key={p.name} label={label} checked={v === 'true'} onChange={(b) => set(b ? 'true' : 'false')} />
        if (p.type === 'choice')
          return (
            <Field key={p.name} label={label}>
              <Select value={v} onChange={(e) => set(e.target.value)} options={[{ value: '', label: '—' }, ...(p.options ?? []).map((o) => ({ value: o, label: o }))]} />
            </Field>
          )
        return (
          <Field key={p.name} label={label} hint={p.type === 'password' ? 'Transmis chiffré, jamais affiché dans les journaux.' : undefined}>
            <Input type={p.type === 'password' ? 'password' : p.type === 'int' ? 'number' : 'text'} value={v} onChange={(e) => set(e.target.value)} autoComplete="off" />
          </Field>
        )
      })}
    </div>
  )
}

/** Lance une commande ponctuelle ou un script de la bibliothèque, puis suit le job. */
export function RunScriptModal({ targets: initial, scriptId, onClose }: { targets?: Targets; scriptId?: string; onClose: () => void }) {
  const { can } = useAuth()
  const canAdhoc = can('scripts.write')
  const [mode, setMode] = useState<'adhoc' | 'library'>(scriptId || !canAdhoc ? 'library' : 'adhoc')
  const [targets, setTargets] = useState<Targets>(initial ?? {})
  const [lang, setLang] = useState('powershell')
  const [content, setContent] = useState('')
  const [context, setContext] = useState('system')
  const [timeout, setTimeoutS] = useState(300)
  const [sid, setSid] = useState(scriptId ?? '')
  const [params, setParams] = useState<Record<string, string>>({})
  const [jobId, setJobId] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Error | null>(null)
  const scripts = useApi<any[]>(mode === 'library' ? '/api/scripts' : null)
  const script = scripts.data?.find((s) => s.id === sid)
  useEffect(() => setParams({}), [sid])

  const presetTargets = !!initial && !targetsEmpty(initial)
  const ready = !targetsEmpty(targets) && (mode === 'adhoc' ? content.trim() : sid)

  const launch = async () => {
    setBusy(true)
    setError(null)
    try {
      const r =
        mode === 'adhoc'
          ? await api.post('/api/scripts/adhoc', { language: lang, content, context, timeout_seconds: timeout, targets })
          : await api.post(`/api/scripts/${sid}/run`, { targets, params, context: script?.context })
      setJobId(r.job_id)
    } catch (e) {
      setError(e as Error)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      title={jobId ? 'Suivi de l’exécution' : 'Exécuter un script'}
      onClose={onClose}
      size="lg"
      footer={
        jobId ? (
          <>
            <Button variant="ghost" onClick={() => setJobId(null)}>
              Relancer autre chose
            </Button>
            <Button variant="primary" onClick={onClose}>
              Fermer
            </Button>
          </>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>
              Annuler
            </Button>
            <Button variant="primary" icon="play" busy={busy} disabled={!ready} onClick={launch}>
              Exécuter
            </Button>
          </>
        )
      }
    >
      {jobId ? (
        <JobOutput jobId={jobId} compact />
      ) : (
        <div className="stack">
          {canAdhoc && (
            <Tabs
              tabs={[
                { id: 'adhoc', label: 'Commande ponctuelle' },
                { id: 'library', label: 'Script de la bibliothèque' },
              ]}
              value={mode}
              onChange={setMode}
            />
          )}
          {mode === 'adhoc' ? (
            <>
              <div className="form-grid">
                <Field label="Langage">
                  <Select value={lang} onChange={(e) => setLang(e.target.value)} options={languageOptions} />
                </Field>
                <Field label="Exécuter en tant que">
                  <Select value={context} onChange={(e) => setContext(e.target.value)} options={contextOptions} />
                </Field>
                <Field label="Délai maximal (secondes)">
                  <Input type="number" min={5} max={86400} value={timeout} onChange={(e) => setTimeoutS(Number(e.target.value))} />
                </Field>
              </div>
              <Field label="Commandes">
                <Textarea className="input textarea code" value={content} onChange={(e) => setContent(e.target.value)} spellCheck={false} placeholder={lang === 'powershell' ? 'Get-Service | Where-Object Status -eq Stopped' : 'uptime && df -h'} />
              </Field>
            </>
          ) : (
            <>
              <Field label="Script">
                <Select
                  value={sid}
                  onChange={(e) => setSid(e.target.value)}
                  options={[{ value: '', label: 'Choisir un script…' }, ...(scripts.data ?? []).map((s) => ({ value: s.id, label: `${s.name} (${s.language})` }))]}
                />
              </Field>
              {script?.description && <p className="muted">{script.description}</p>}
              {script && <ParamInputs params={script.params ?? []} values={params} onChange={setParams} />}
            </>
          )}
          {presetTargets ? (
            <p>
              Cibles : <strong>{describeTargets(targets)}</strong>
            </p>
          ) : (
            <Field label="Cibles">
              <TargetPicker value={targets} onChange={setTargets} />
            </Field>
          )}
          <ErrorBox error={error} />
        </div>
      )}
    </Modal>
  )
}
