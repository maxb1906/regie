import { useEffect, useRef, useState } from 'react'
import type { Machine } from '@/app/registry'
import { api, qs, upload } from '@/lib/api'
import { useAuth } from '@/app/auth'
import { bytes, dateTime } from '@/lib/format'
import { Icon } from '@/components/Icon'
import { DataTable } from '@/components/DataTable'
import { Button, Confirm, ErrorBox, Field, IconButton, Input, Loading, Modal, Notice, Panel, useAction, useToast } from '@/components/ui'

interface Entry {
  name: string
  path: string
  is_dir: boolean
  size: number
  mode: string
  mod_time: number
}

function sepOf(path: string, os: string) {
  return os === 'windows' || /^[A-Za-z]:\\/.test(path) ? '\\' : '/'
}
function join(dir: string, name: string, os: string) {
  const s = sepOf(dir, os)
  return dir.endsWith(s) ? dir + name : dir + s + name
}
function parent(path: string, os: string) {
  const s = sepOf(path, os)
  const trimmed = path.endsWith(s) && path.length > 1 ? path.slice(0, -1) : path
  const i = trimmed.lastIndexOf(s)
  if (i < 0) return ''
  if (s === '\\' && i === 2) return trimmed.slice(0, 3) // C:\
  if (i === 0) return '/'
  return trimmed.slice(0, i)
}
function crumbs(path: string, os: string) {
  const s = sepOf(path, os)
  const out: { label: string; path: string }[] = []
  if (!path) return out
  if (s === '/') {
    out.push({ label: '/', path: '/' })
    let acc = ''
    for (const part of path.split('/').filter(Boolean)) {
      acc += '/' + part
      out.push({ label: part, path: acc })
    }
  } else {
    const parts = path.split('\\').filter(Boolean)
    let acc = ''
    parts.forEach((p, i) => {
      acc = i === 0 ? p + '\\' : join(acc, p, os)
      out.push({ label: p, path: acc })
    })
  }
  return out
}

export default function Files({ machine }: { machine: Machine }) {
  const { can } = useAuth()
  const toast = useToast()
  const write = can('files.write')
  const [path, setPath] = useState('')
  const [entries, setEntries] = useState<Entry[] | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const [loading, setLoading] = useState(false)
  const [go, setGo] = useState('')
  const [mkdir, setMkdir] = useState(false)
  const [rename, setRename] = useState<Entry | null>(null)
  const [del, setDel] = useState<Entry | null>(null)
  const [progress, setProgress] = useState<{ name: string; pct: number } | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const { run, busy } = useAction()
  const base = `/api/machines/${machine.id}/files`

  const load = async (p: string) => {
    setLoading(true)
    setError(null)
    try {
      const r = await api.get(`${base}${qs({ path: p })}`)
      const list: Entry[] = Array.isArray(r) ? r : (r.entries ?? [])
      list.sort((a, b) => (a.is_dir === b.is_dir ? a.name.localeCompare(b.name, 'fr', { sensitivity: 'base' }) : a.is_dir ? -1 : 1))
      setEntries(list)
      setPath(p)
      setGo(p)
    } catch (e) {
      setError(e as Error)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (machine.online) load('')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [machine.id])

  if (!machine.online) return <Notice tone="warn">La machine est hors ligne : l’explorateur de fichiers nécessite une connexion active de l’agent.</Notice>

  const doUpload = async (files: FileList | null) => {
    if (!files?.length || !path) return
    for (const f of Array.from(files)) {
      setProgress({ name: f.name, pct: 0 })
      try {
        await upload(`${base}/upload${qs({ path: join(path, f.name, machine.os) })}`, f, (pct) => setProgress({ name: f.name, pct }))
        toast(`${f.name} envoyé`)
      } catch (e) {
        toast(`${f.name} : ${(e as Error).message}`, 'bad')
      }
    }
    setProgress(null)
    load(path)
  }

  return (
    <Panel flush>
      <div className="panel-body stack">
        <form
          className="toolbar"
          onSubmit={(e) => {
            e.preventDefault()
            load(go.trim())
          }}
        >
          <IconButton icon="up" label="Dossier parent" disabled={!path} onClick={() => load(parent(path, machine.os))} />
          <IconButton icon="refresh" label="Actualiser" onClick={() => load(path)} />
          <Input value={go} onChange={(e) => setGo(e.target.value)} className="input mono" placeholder={machine.os === 'windows' ? 'C:\\Users' : '/var/log'} aria-label="Chemin" style={{ flex: 1, minWidth: 200 }} />
          {write && path && (
            <>
              <Button icon="folder" type="button" onClick={() => setMkdir(true)}>
                Nouveau dossier
              </Button>
              <Button icon="upload" type="button" onClick={() => fileInput.current?.click()}>
                Envoyer des fichiers
              </Button>
              <input ref={fileInput} type="file" multiple hidden onChange={(e) => doUpload(e.target.files)} />
            </>
          )}
        </form>
        <nav className="crumbs" aria-label="Emplacement">
          <button onClick={() => load('')}>Volumes</button>
          {crumbs(path, machine.os).map((c) => (
            <span key={c.path} className="row" style={{ gap: 2 }}>
              <Icon name="chevron" size={12} />
              <button onClick={() => load(c.path)}>{c.label}</button>
            </span>
          ))}
        </nav>
        {progress && (
          <div>
            <div className="small">
              Envoi de {progress.name} : {progress.pct} %
            </div>
            <div className="progress">
              <span style={{ width: `${progress.pct}%` }} />
            </div>
          </div>
        )}
        <ErrorBox error={error} />
      </div>
      {loading && !entries ? (
        <Loading />
      ) : (
        <DataTable
          dense
          rows={entries ?? []}
          rowKey={(e) => e.path}
          onRowClick={(e) => e.is_dir && load(e.path)}
          empty="Dossier vide."
          columns={[
            {
              key: 'name',
              label: 'Nom',
              sortable: true,
              render: (e) => (
                <span className="row" style={{ gap: 8, flexWrap: 'nowrap' }}>
                  <Icon name={e.is_dir ? 'folder' : 'file'} size={16} />
                  <span className={e.is_dir ? 'cell-main' : ''}>{e.name}</span>
                </span>
              ),
            },
            { key: 'size', label: 'Taille', sortable: true, align: 'right', render: (e) => (e.is_dir ? '' : bytes(e.size)) },
            { key: 'mod_time', label: 'Modifié', sortable: true, render: (e) => <span className="muted">{dateTime(e.mod_time)}</span> },
            {
              key: 'actions',
              label: '',
              align: 'right',
              render: (e) =>
                path && (
                  <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }} onClick={(ev) => ev.stopPropagation()}>
                    {!e.is_dir && (
                      <a className="icon-btn" href={`${base}/download${qs({ path: e.path })}`} title="Télécharger" aria-label="Télécharger">
                        <Icon name="download" size={17} />
                      </a>
                    )}
                    {write && <IconButton icon="edit" label="Renommer" onClick={() => setRename(e)} />}
                    {write && <IconButton icon="trash" label="Supprimer" onClick={() => setDel(e)} />}
                  </span>
                ),
            },
          ]}
        />
      )}
      {mkdir && (
        <NameModal
          title="Nouveau dossier"
          label="Nom du dossier"
          initial=""
          busy={busy}
          onClose={() => setMkdir(false)}
          onSubmit={(name) =>
            run(async () => {
              await api.post(`${base}/mkdir`, { path: join(path, name, machine.os) })
              setMkdir(false)
              load(path)
            }, 'Dossier créé')
          }
        />
      )}
      {rename && (
        <NameModal
          title={`Renommer ${rename.name}`}
          label="Nouveau nom"
          initial={rename.name}
          busy={busy}
          onClose={() => setRename(null)}
          onSubmit={(name) =>
            run(async () => {
              await api.post(`${base}/rename`, { path: rename.path, new_path: join(path, name, machine.os) })
              setRename(null)
              load(path)
            }, 'Élément renommé')
          }
        />
      )}
      {del && (
        <Confirm
          title={`Supprimer ${del.is_dir ? 'le dossier' : 'le fichier'}`}
          confirmLabel="Supprimer"
          danger
          typed={del.is_dir ? del.name : undefined}
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.post(`${base}/delete`, { path: del.path, recursive: del.is_dir })
            load(path)
          }}
        >
          <span className="mono">{del.path}</span> sera supprimé définitivement de la machine{del.is_dir ? ', avec tout son contenu' : ''}. Il n’y a pas de corbeille.
        </Confirm>
      )}
    </Panel>
  )
}

function NameModal({ title, label, initial, busy, onClose, onSubmit }: { title: string; label: string; initial: string; busy: boolean; onClose: () => void; onSubmit: (v: string) => void }) {
  const [v, setV] = useState(initial)
  const valid = v.trim() && !/[\\/]/.test(v)
  return (
    <Modal
      title={title}
      size="sm"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={!valid} onClick={() => onSubmit(v.trim())}>
            Valider
          </Button>
        </>
      }
    >
      <Field label={label} error={v && !valid ? 'Le nom ne doit pas contenir de / ou de \\' : undefined}>
        <Input value={v} onChange={(e) => setV(e.target.value)} autoFocus />
      </Field>
    </Modal>
  )
}
