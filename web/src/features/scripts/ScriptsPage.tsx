import { useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, Confirm, Empty, ErrorBox, Field, IconButton, Input, Modal, PageHeader, Panel, SearchBox, Select, Textarea, useAction } from '@/components/ui'
import { RunScriptModal, contextOptions, languageOptions, type Param } from './RunScriptModal'
import { ScriptAssist } from '@/features/assistant/ScriptAssist'

interface Script {
  id?: string
  name: string
  description: string
  language: string
  content: string
  params: Param[]
  context: string
  timeout_seconds: number
  os_filter: string[]
  created_by?: string
  updated_at?: string
}

const blank: Script = { name: '', description: '', language: 'powershell', content: '', params: [], context: 'system', timeout_seconds: 300, os_filter: [] }

function ParamEditor({ params, onChange }: { params: Param[]; onChange: (p: Param[]) => void }) {
  const set = (i: number, patch: Partial<Param>) => onChange(params.map((p, j) => (i === j ? { ...p, ...patch } : p)))
  return (
    <div className="stack">
      <p className="muted small">
        Les paramètres sont transmis au script en variables d’environnement <code>REGIE_PARAM_&lt;NOM&gt;</code> (ex. <code>$env:REGIE_PARAM_CHEMIN</code> en PowerShell, <code>$REGIE_PARAM_CHEMIN</code> en shell), jamais insérés dans le code.
      </p>
      {params.map((p, i) => (
        <div key={i} className="form-grid" style={{ alignItems: 'end', borderBottom: '1px dashed var(--line)', paddingBottom: 12 }}>
          <Field label="Nom technique">
            <Input value={p.name} onChange={(e) => set(i, { name: e.target.value })} placeholder="Chemin" />
          </Field>
          <Field label="Libellé">
            <Input value={p.label} onChange={(e) => set(i, { label: e.target.value })} />
          </Field>
          <Field label="Type">
            <Select
              value={p.type}
              onChange={(e) => set(i, { type: e.target.value as Param['type'] })}
              options={[
                { value: 'string', label: 'Texte' },
                { value: 'int', label: 'Nombre' },
                { value: 'bool', label: 'Oui / non' },
                { value: 'choice', label: 'Liste de choix' },
                { value: 'password', label: 'Secret' },
              ]}
            />
          </Field>
          <Field label="Valeur par défaut">
            <Input value={p.default} onChange={(e) => set(i, { default: e.target.value })} type={p.type === 'password' ? 'password' : 'text'} />
          </Field>
          {p.type === 'choice' && (
            <Field label="Choix (séparés par des virgules)">
              <Input value={(p.options ?? []).join(', ')} onChange={(e) => set(i, { options: e.target.value.split(',').map((x) => x.trim()).filter(Boolean) })} />
            </Field>
          )}
          <div className="row">
            <Check label="Obligatoire" checked={p.required} onChange={(v) => set(i, { required: v })} />
            <IconButton icon="trash" label="Retirer le paramètre" onClick={() => onChange(params.filter((_, j) => j !== i))} />
          </div>
        </div>
      ))}
      <div>
        <Button icon="plus" onClick={() => onChange([...params, { name: '', label: '', type: 'string', required: false, default: '' }])}>
          Ajouter un paramètre
        </Button>
      </div>
    </div>
  )
}

function ScriptEditor({ script, onClose, onSaved }: { script: Script; onClose: () => void; onSaved: () => void }) {
  const [s, setS] = useState<Script>(script)
  const { run, busy } = useAction()
  const toggleOS = (os: string, on: boolean) => setS({ ...s, os_filter: on ? [...s.os_filter, os] : s.os_filter.filter((x) => x !== os) })
  return (
    <Modal
      title={s.id ? `Modifier « ${script.name} »` : 'Nouveau script'}
      onClose={onClose}
      size="xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!s.name.trim() || !s.content.trim()}
            onClick={() =>
              run(async () => {
                if (s.id) await api.put(`/api/scripts/${s.id}`, s)
                else await api.post('/api/scripts', s)
                onSaved()
                onClose()
              }, 'Script enregistré')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="stack">
        <div className="form-grid">
          <Field label="Nom">
            <Input value={s.name} onChange={(e) => setS({ ...s, name: e.target.value })} autoFocus />
          </Field>
          <Field label="Langage">
            <Select value={s.language} onChange={(e) => setS({ ...s, language: e.target.value })} options={languageOptions} />
          </Field>
          <Field label="Exécuter en tant que">
            <Select value={s.context} onChange={(e) => setS({ ...s, context: e.target.value })} options={contextOptions} />
          </Field>
          <Field label="Délai maximal (secondes)">
            <Input type="number" min={5} max={86400} value={s.timeout_seconds} onChange={(e) => setS({ ...s, timeout_seconds: Number(e.target.value) })} />
          </Field>
          <Field label="Description" wide>
            <Input value={s.description} onChange={(e) => setS({ ...s, description: e.target.value })} />
          </Field>
          <div className="full row">
            <span className="field-label">Systèmes compatibles :</span>
            {[
              ['windows', 'Windows'],
              ['linux', 'Linux'],
              ['darwin', 'macOS'],
            ].map(([v, l]) => (
              <Check key={v} label={l} checked={s.os_filter.includes(v)} onChange={(on) => toggleOS(v, on)} />
            ))}
            <span className="muted small">(aucun coché : tous)</span>
          </div>
        </div>
        <div className="row" style={{ justifyContent: 'flex-end', marginBottom: -6 }}>
          <ScriptAssist language={s.language} current={s.content} onScript={(content) => setS({ ...s, content })} />
        </div>
        <Field label="Contenu">
          <Textarea className="input textarea code" value={s.content} onChange={(e) => setS({ ...s, content: e.target.value })} spellCheck={false} />
        </Field>
        <details open={s.params.length > 0}>
          <summary className="field-label" style={{ cursor: 'pointer' }}>
            Paramètres ({s.params.length})
          </summary>
          <div style={{ marginTop: 10 }}>
            <ParamEditor params={s.params} onChange={(params) => setS({ ...s, params })} />
          </div>
        </details>
      </div>
    </Modal>
  )
}

export default function ScriptsPage() {
  const { can } = useAuth()
  const list = useApi<Script[]>('/api/scripts')
  const [q, setQ] = useState('')
  const [edit, setEdit] = useState<Script | null>(null)
  const [runId, setRunId] = useState<string | null | undefined>(undefined)
  const [del, setDel] = useState<Script | null>(null)
  const rows = (list.data ?? []).filter((s) => `${s.name} ${s.description}`.toLowerCase().includes(q.toLowerCase()))

  return (
    <div className="page">
      <PageHeader
        title="Scripts"
        subtitle="Bibliothèque de scripts réutilisables, exécutables sur une machine, un groupe ou tout le parc."
        actions={
          <>
            {can('scripts.run') && (
              <Button icon="play" onClick={() => setRunId(null)}>
                Exécuter une commande
              </Button>
            )}
            {can('scripts.write') && (
              <Button variant="primary" icon="plus" onClick={() => setEdit({ ...blank })}>
                Nouveau script
              </Button>
            )}
          </>
        }
      />
      <ErrorBox error={list.error} />
      <Panel flush>
        <div className="panel-body toolbar">
          <SearchBox value={q} onChange={setQ} placeholder="Filtrer les scripts" />
        </div>
        {list.data && list.data.length === 0 ? (
          <Empty title="La bibliothèque est vide" action={can('scripts.write') ? <Button variant="primary" onClick={() => setEdit({ ...blank })}>Créer un premier script</Button> : undefined}>
            Enregistrez ici les scripts que vous lancez souvent : nettoyage, diagnostic, configuration.
          </Empty>
        ) : (
          <DataTable
            rows={rows}
            rowKey={(s) => s.id!}
            columns={[
              {
                key: 'name',
                label: 'Script',
                sortable: true,
                render: (s) => (
                  <div>
                    <div className="cell-main">{s.name}</div>
                    {s.description && <div className="cell-sub">{s.description}</div>}
                  </div>
                ),
              },
              { key: 'language', label: 'Langage', sortable: true, render: (s) => <Badge>{s.language}</Badge> },
              { key: 'context', label: 'Contexte', render: (s) => (s.context === 'user' ? 'Utilisateur' : 'Système') },
              { key: 'os', label: 'Systèmes', render: (s) => (s.os_filter?.length ? s.os_filter.join(', ') : <span className="muted">tous</span>) },
              { key: 'updated_at', label: 'Modifié', sortable: true, render: (s) => <span className="muted">{dateTime(s.updated_at)}</span> },
              {
                key: 'actions',
                label: '',
                align: 'right',
                render: (s) => (
                  <span className="row" style={{ justifyContent: 'flex-end' }}>
                    {can('scripts.run') && <IconButton icon="play" label="Exécuter" onClick={() => setRunId(s.id!)} />}
                    {can('scripts.write') && <IconButton icon="edit" label="Modifier" onClick={() => setEdit(s)} />}
                    {can('scripts.write') && <IconButton icon="trash" label="Supprimer" onClick={() => setDel(s)} />}
                  </span>
                ),
              },
            ]}
          />
        )}
      </Panel>
      {edit && <ScriptEditor script={edit} onClose={() => setEdit(null)} onSaved={list.reload} />}
      {runId !== undefined && <RunScriptModal scriptId={runId ?? undefined} onClose={() => setRunId(undefined)} />}
      {del && (
        <Confirm
          title="Supprimer le script"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/scripts/${del.id}`)
            list.reload()
          }}
        >
          Le script « {del.name} » et ses planifications seront supprimés. L’historique des exécutions est conservé.
        </Confirm>
      )}
    </div>
  )
}
