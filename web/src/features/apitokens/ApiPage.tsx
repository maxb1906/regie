import { useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, Confirm, CopyText, ErrorBox, Field, IconButton, Input, Loading, Modal, Notice, PageHeader, Panel, SearchBox, Select, Tabs, useAction } from '@/components/ui'

// ---------- Documentation ----------

const methodTone: Record<string, 'ok' | 'info' | 'warn' | 'bad' | 'muted'> = { get: 'info', post: 'ok', put: 'warn', patch: 'warn', delete: 'bad' }

function Docs() {
  const r = useApi<any>('/api/openapi.json')
  const [q, setQ] = useState('')
  const [open, setOpen] = useState<string | null>(null)
  const [onlyDetailed, setOnlyDetailed] = useState(true)
  const groups = useMemo(() => {
    const out: Record<string, { method: string; path: string; op: any }[]> = {}
    for (const [path, ops] of Object.entries<any>(r.data?.paths ?? {})) {
      for (const [method, op] of Object.entries<any>(ops)) {
        if (onlyDetailed && !op['x-regie-permission']) continue
        const text = `${method} ${path} ${op.summary ?? ''}`.toLowerCase()
        if (q && !text.includes(q.toLowerCase())) continue
        const tag = op.tags?.[0] ?? 'autres'
        ;(out[tag] ??= []).push({ method, path, op })
      }
    }
    return Object.entries(out).sort(([a], [b]) => a.localeCompare(b))
  }, [r.data, q, onlyDetailed])
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data) return <Loading />
  const base = r.data.servers?.[0]?.url || window.location.origin
  return (
    <div className="stack">
      <Panel title="Utiliser l’API">
        <p>
          Créez un jeton dans l’onglet <strong>Jetons</strong>, puis passez-le dans l’en-tête <code>Authorization</code>. Le jeton n’a que les portées choisies, dans la limite de vos
          droits et de votre périmètre de groupes. Les actions faites avec un jeton sont tracées dans l’audit avec son nom.
        </p>
        <pre className="mono small">{`curl -H "Authorization: Bearer rg_…" ${base}/api/machines?per_page=50`}</pre>
        <p className="muted">
          Description complète au format OpenAPI 3.1 : <code>{base}/api/openapi.json</code> (importable dans Postman, Insomnia, Swagger UI…).
        </p>
      </Panel>
      <Panel
        flush
        title={`${groups.reduce((n, [, l]) => n + l.length, 0)} route(s)`}
        actions={
          <div className="row">
            <Check label="Routes principales seulement" checked={onlyDetailed} onChange={setOnlyDetailed} />
            <SearchBox value={q} onChange={setQ} placeholder="Filtrer (chemin, méthode, description)" />
          </div>
        }
      >
        {groups.map(([tag, list]) => (
          <div key={tag} className="api-group">
            <h3 className="api-tag">{tag}</h3>
            {list.map(({ method, path, op }) => {
              const k = method + path
              return (
                <div key={k} className="api-route">
                  <button type="button" className="api-route-head" onClick={() => setOpen(open === k ? null : k)} aria-expanded={open === k}>
                    <Badge tone={methodTone[method] ?? 'muted'}>{method.toUpperCase()}</Badge> <code>{path}</code> <span className="muted">{op.summary}</span>
                  </button>
                  {open === k && (
                    <div className="api-route-body">
                      {op['x-regie-permission'] && (
                        <p>
                          Droit requis : <code>{op['x-regie-permission']}</code>
                        </p>
                      )}
                      {!!op.parameters?.length && (
                        <ul className="list-plain">
                          {op.parameters.map((p: any) => (
                            <li key={p.in + p.name}>
                              <code>{p.name}</code> <span className="muted">({p.in === 'path' ? 'chemin' : 'paramètre'})</span> {p.description}
                            </li>
                          ))}
                        </ul>
                      )}
                      {op.requestBody?.content?.['application/json']?.schema?.properties && (
                        <>
                          <p>Corps JSON :</p>
                          <ul className="list-plain">
                            {Object.entries<any>(op.requestBody.content['application/json'].schema.properties).map(([name, s]) => (
                              <li key={name}>
                                <code>{name}</code> <span className="muted">{s.type}</span>
                                {op.requestBody.content['application/json'].schema.required?.includes(name) ? ' — obligatoire' : ''}
                              </li>
                            ))}
                          </ul>
                        </>
                      )}
                      {op.requestBody?.content?.['application/json']?.example && <pre className="mono small">{op.requestBody.content['application/json'].example}</pre>}
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        ))}
      </Panel>
    </div>
  )
}

// ---------- Jetons ----------

const readScopes = (all: string[]) => all.filter((s) => s.endsWith('.read'))

function NewToken({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const scopes = useApi<string[]>('/api/tokens/scopes')
  const [name, setName] = useState('')
  const [sel, setSel] = useState<string[]>([])
  const [days, setDays] = useState('90')
  const [created, setCreated] = useState<{ token: string; expires_at: string } | null>(null)
  const { run, busy } = useAction()
  const all = scopes.data ?? []
  if (created) {
    return (
      <Modal title="Jeton créé" onClose={onDone} footer={<Button variant="primary" onClick={onDone}>J’ai copié le jeton</Button>}>
        <div className="form">
          <Notice tone="warn">Copiez ce jeton maintenant et rangez-le dans votre gestionnaire de mots de passe : il ne sera plus jamais affiché.</Notice>
          <CopyText text={created.token} />
          <p className="muted">Valable jusqu’au {dateTime(created.expires_at)}.</p>
        </div>
      </Modal>
    )
  }
  return (
    <Modal
      title="Nouveau jeton d’API"
      onClose={onClose}
      size="lg"
      footer={
        <>
          <Button onClick={onClose}>Annuler</Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!name.trim() || !sel.length}
            onClick={() => run(() => api.post<any>('/api/tokens', { name, scopes: sel, expires_days: Number(days) }).then(setCreated))}
          >
            Créer le jeton
          </Button>
        </>
      }
    >
      <div className="form">
        <Field label="Nom" hint="À quoi sert ce jeton (ex. « Export vers la GMAO », « Script d’inventaire »).">
          <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} />
        </Field>
        <Field label="Validité">
          <Select
            value={days}
            onChange={(e) => setDays(e.target.value)}
            options={[
              { value: '30', label: '30 jours' },
              { value: '90', label: '90 jours' },
              { value: '180', label: '6 mois' },
              { value: '365', label: '1 an (maximum)' },
            ]}
          />
        </Field>
        <Field label="Portées" hint="Le jeton ne pourra faire que ceci, et jamais plus que vos propres droits.">
          <div className="stack">
            <div className="row">
              <Button variant="ghost" onClick={() => setSel(readScopes(all))}>
                Lecture seule
              </Button>
              <Button variant="ghost" onClick={() => setSel(all)}>
                Tout cocher
              </Button>
              <Button variant="ghost" onClick={() => setSel([])}>
                Tout décocher
              </Button>
            </div>
            <div className="scope-grid">
              {all.map((s) => (
                <Check key={s} label={s} checked={sel.includes(s)} onChange={(on) => setSel(on ? [...sel, s] : sel.filter((x) => x !== s))} />
              ))}
            </div>
          </div>
        </Field>
      </div>
    </Modal>
  )
}

function Tokens() {
  const { can } = useAuth()
  const [all, setAll] = useState(false)
  const r = useApi<any[]>(`/api/tokens${all ? '?all=1' : ''}`)
  const [add, setAdd] = useState(false)
  const [revoke, setRevoke] = useState<any | null>(null)
  const { run } = useAction()
  return (
    <>
      <Panel
        flush
        actions={
          <div className="row">
            {can('users.admin') && <Check label="Jetons de tous les utilisateurs" checked={all} onChange={setAll} />}
            <Button variant="primary" icon="plus" onClick={() => setAdd(true)}>
              Nouveau jeton
            </Button>
          </div>
        }
      >
        <ErrorBox error={r.error} />
        <DataTable
          rows={r.data ?? []}
          rowKey={(t) => t.id}
          empty="Aucun jeton. Un jeton permet à un script ou à un autre outil d’utiliser l’API en votre nom."
          columns={[
            {
              key: 'name',
              label: 'Jeton',
              render: (t) => (
                <div>
                  <div className="cell-main">{t.name}</div>
                  <div className="cell-sub mono">
                    {t.hint}
                    {all ? ` · ${t.owner}` : ''}
                  </div>
                </div>
              ),
            },
            {
              key: 'state',
              label: 'État',
              render: (t) => (t.revoked_at ? <Badge tone="muted">Révoqué</Badge> : t.active ? <Badge tone="ok">Actif</Badge> : <Badge tone="warn">Expiré</Badge>),
            },
            { key: 'scopes', label: 'Portées', render: (t) => <span className="small">{t.scopes.join(', ')}</span> },
            { key: 'expires_at', label: 'Expire', render: (t) => dateTime(t.expires_at) },
            { key: 'last_used_at', label: 'Dernière utilisation', render: (t) => (t.last_used_at ? `${ago(t.last_used_at)}${t.last_ip ? ` (${t.last_ip})` : ''}` : 'Jamais') },
            {
              key: 'actions',
              label: '',
              render: (t) => t.active && <IconButton icon="trash" label="Révoquer" onClick={() => setRevoke(t)} />,
            },
          ]}
        />
      </Panel>
      {add && (
        <NewToken
          onClose={() => setAdd(false)}
          onDone={() => {
            setAdd(false)
            r.reload()
          }}
        />
      )}
      {revoke && (
        <Confirm
          title={`Révoquer le jeton ${revoke.name} ?`}
          confirmLabel="Révoquer"
          danger
          onClose={() => setRevoke(null)}
          onConfirm={() => run(() => api.del(`/api/tokens/${revoke.id}`).then(() => (setRevoke(null), r.reload())), 'Jeton révoqué')}
        >
          Les outils qui l’utilisent perdent l’accès immédiatement.
        </Confirm>
      )}
    </>
  )
}

// ---------- Webhooks ----------

const eventLabel: Record<string, string> = {
  'ticket.created': 'Ticket créé',
  'ticket.updated': 'Ticket modifié',
  'ticket.status_changed': 'Statut de ticket changé',
  'ticket.commented': 'Message ajouté à un ticket',
  'ci.created': 'CI créé',
  'ci.updated': 'CI modifié',
  'ci.deleted': 'CI supprimé',
}

function HookEditor({ hook, events, onClose, onDone }: { hook: any | null; events: string[]; onClose: () => void; onDone: () => void }) {
  const [f, setF] = useState(() => ({ name: hook?.name ?? '', url: hook?.url ?? 'https://', events: (hook?.events ?? []) as string[], enabled: hook?.enabled ?? true, rotate_secret: false }))
  const [secret, setSecret] = useState<string | null>(null)
  const { run, busy } = useAction()
  if (secret) {
    return (
      <Modal title="Secret de signature" onClose={onDone} footer={<Button variant="primary" onClick={onDone}>J’ai copié le secret</Button>}>
        <div className="form">
          <Notice tone="warn">Copiez ce secret dans l’outil qui reçoit les webhooks : il ne sera plus affiché.</Notice>
          <CopyText text={secret} />
          <p className="muted">
            Chaque envoi porte l’en-tête <code>X-Regie-Signature: sha256=…</code>, HMAC-SHA256 du corps avec ce secret. Vérifiez-la avant de traiter l’événement.
          </p>
        </div>
      </Modal>
    )
  }
  return (
    <Modal
      title={hook ? `Webhook ${hook.name}` : 'Nouveau webhook'}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Annuler</Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!f.name.trim() || !f.events.length}
            onClick={() =>
              run(async () => {
                const res = hook ? await api.put<any>(`/api/webhooks/${hook.id}`, f) : await api.post<any>('/api/webhooks', f)
                if (res?.secret) setSecret(res.secret)
                else onDone()
              }, 'Webhook enregistré')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="form">
        <Field label="Nom">
          <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
        </Field>
        <Field label="Adresse" hint="Reçoit un POST JSON. Les redirections ne sont pas suivies.">
          <Input value={f.url} onChange={(e) => setF({ ...f, url: e.target.value })} />
        </Field>
        <Field label="Événements">
          <div className="stack">
            {events.map((e) => (
              <Check key={e} label={`${eventLabel[e] ?? e} (${e})`} checked={f.events.includes(e)} onChange={(on) => setF({ ...f, events: on ? [...f.events, e] : f.events.filter((x) => x !== e) })} />
            ))}
          </div>
        </Field>
        <Check label="Actif" checked={f.enabled} onChange={(v) => setF({ ...f, enabled: v })} />
        {hook && <Check label="Générer un nouveau secret de signature" checked={f.rotate_secret} onChange={(v) => setF({ ...f, rotate_secret: v })} />}
      </div>
    </Modal>
  )
}

function Deliveries({ hook, onClose }: { hook: any; onClose: () => void }) {
  const r = useApi<any[]>(`/api/webhooks/${hook.id}/deliveries`, { interval: 10000 })
  return (
    <Modal title={`Livraisons — ${hook.name}`} onClose={onClose} size="lg">
      <DataTable
        rows={r.data ?? []}
        rowKey={(d) => d.id}
        empty="Aucune livraison."
        columns={[
          { key: 'created_at', label: 'Date', render: (d) => dateTime(d.created_at) },
          { key: 'event', label: 'Événement', render: (d) => <code>{d.event}</code> },
          {
            key: 'result',
            label: 'Résultat',
            render: (d) =>
              d.ok ? <Badge tone="ok">HTTP {d.status}</Badge> : d.finished_at ? <Badge tone="bad">{d.error || `HTTP ${d.status}`}</Badge> : <Badge tone="warn">Nouvel essai prévu</Badge>,
          },
          { key: 'attempts', label: 'Essais', render: (d) => d.attempts },
          { key: 'duration_ms', label: 'Durée', render: (d) => `${d.duration_ms} ms` },
        ]}
      />
    </Modal>
  )
}

function Webhooks() {
  const r = useApi<any>('/api/webhooks')
  const [edit, setEdit] = useState<any | null | undefined>(undefined)
  const [log, setLog] = useState<any | null>(null)
  const [del, setDel] = useState<any | null>(null)
  const { run } = useAction()
  return (
    <>
      <Panel
        flush
        actions={
          <Button variant="primary" icon="plus" onClick={() => setEdit(null)}>
            Nouveau webhook
          </Button>
        }
      >
        <ErrorBox error={r.error} />
        <DataTable
          rows={(r.data?.webhooks ?? []) as any[]}
          rowKey={(h) => h.id}
          empty="Aucun webhook. Un webhook prévient un autre outil (GMAO, messagerie, automate) quand un ticket ou un CI change."
          columns={[
            {
              key: 'name',
              label: 'Webhook',
              render: (h) => (
                <div>
                  <div className="cell-main">
                    {h.name} {!h.enabled && <Badge tone="muted">Désactivé</Badge>}
                  </div>
                  <div className="cell-sub mono">{h.url}</div>
                </div>
              ),
            },
            { key: 'events', label: 'Événements', render: (h) => <span className="small">{h.events.join(', ')}</span> },
            {
              key: 'last',
              label: 'Dernier envoi',
              render: (h) =>
                h.last_at ? (
                  <span>
                    {h.last_ok ? <Badge tone="ok">OK</Badge> : <Badge tone="bad">Échec</Badge>} {ago(h.last_at)}
                    {h.failures_24h > 0 && <span className="muted"> · {h.failures_24h} échec(s) en 24 h</span>}
                  </span>
                ) : (
                  'Jamais'
                ),
            },
            {
              key: 'actions',
              label: '',
              render: (h) => (
                <span className="row" style={{ flexWrap: 'nowrap' }}>
                  <Button
                    variant="ghost"
                    onClick={() =>
                      run(() =>
                        api.post<any>(`/api/webhooks/${h.id}/test`).then((x) => {
                          r.reload()
                          if (!x.ok) throw new Error(`Échec du test : ${x.error || `HTTP ${x.status}`}`)
                        }),
                        'Test réussi',
                      )
                    }
                  >
                    Tester
                  </Button>
                  <Button variant="ghost" onClick={() => setLog(h)}>
                    Livraisons
                  </Button>
                  <IconButton icon="edit" label="Modifier" onClick={() => setEdit(h)} />
                  <IconButton icon="trash" label="Supprimer" onClick={() => setDel(h)} />
                </span>
              ),
            },
          ]}
        />
      </Panel>
      {edit !== undefined && (
        <HookEditor
          hook={edit}
          events={r.data?.events ?? []}
          onClose={() => setEdit(undefined)}
          onDone={() => {
            setEdit(undefined)
            r.reload()
          }}
        />
      )}
      {log && <Deliveries hook={log} onClose={() => setLog(null)} />}
      {del && (
        <Confirm
          title={`Supprimer le webhook ${del.name} ?`}
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={() => run(() => api.del(`/api/webhooks/${del.id}`).then(() => (setDel(null), r.reload())), 'Webhook supprimé')}
        >
          Son journal de livraisons est supprimé aussi.
        </Confirm>
      )}
    </>
  )
}

type TabId = 'docs' | 'tokens' | 'webhooks'

export default function ApiPage() {
  const { can } = useAuth()
  const [params, setParams] = useSearchParams()
  const tabs: { id: TabId; label: string }[] = [
    { id: 'docs', label: 'Documentation' },
    { id: 'tokens', label: 'Jetons' },
  ]
  if (can('settings.admin')) tabs.push({ id: 'webhooks', label: 'Webhooks' })
  const tab = (tabs.find((t) => t.id === params.get('tab'))?.id ?? 'docs') as TabId
  return (
    <div className="page">
      <PageHeader title="API" subtitle="Intégrer Régie à d’autres outils : API REST avec jetons personnels, et webhooks signés." />
      <Tabs tabs={tabs} value={tab} onChange={(v) => setParams({ tab: v }, { replace: true })} />
      {tab === 'docs' && <Docs />}
      {tab === 'tokens' && <Tokens />}
      {tab === 'webhooks' && <Webhooks />}
    </div>
  )
}
