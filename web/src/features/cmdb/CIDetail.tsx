import { Suspense, useState } from 'react'
import { allCIPanels } from '@/app/registry'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, qs } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { CITrail } from './CITrail'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Confirm, Empty, ErrorBox, IconButton, KV, Loading, Modal, PageHeader, Panel, Tabs, useAction } from '@/components/ui'
import { CILink, CIStatus, ContactPicker, Crit, Priority, TicketStatus, TicketType } from '@/components/itsm'
import { CIForm, RelationForm } from './common'

function fmtAttr(v: any, type: string) {
  if (v == null || v === '') return '—'
  if (type === 'bool') return v === true || v === 'oui' || v === 'true' ? 'Oui' : 'Non'
  if (type === 'date' && typeof v === 'string') return new Date(v).toLocaleDateString('fr-FR')
  return String(v)
}

function Relations({ ci, write, onChange }: { ci: any; write: boolean; onChange: () => void }) {
  const r = useApi<any[]>(`/api/cmdb/cis/${ci.id}/relations`)
  const [adding, setAdding] = useState(false)
  const { run, busy } = useAction()
  const changed = () => {
    r.reload()
    onChange()
  }
  const setDirection = (x: any, invert: boolean) => run(() => api.put(`/api/cmdb/relations/${x.id}`, { invert }), invert ? 'Sens inversé' : 'Sens confirmé').then(changed)
  return (
    <Panel
      flush
      title="Relations"
      actions={
        write && (
          <Button icon="plus" onClick={() => setAdding(true)}>
            Ajouter
          </Button>
        )
      }
    >
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(x) => x.id + x.direction}
        empty="Aucune relation."
        columns={[
          {
            key: 'label',
            label: 'Relation',
            render: (x) => (
              <span className="row">
                <span className="muted">Ce CI {x.label}</span>
                {x.type === 'connected_to' && x.verify && <Badge tone="warn">sens à vérifier</Badge>}
              </span>
            ),
          },
          { key: 'other', label: 'CI', render: (x) => <CILink id={x.other.id} name={x.other.name} ref={x.other.ref} /> },
          { key: 'class', label: 'Classe', render: (x) => x.other.class_label },
          { key: 'ports', label: 'Ports', render: (x) => (x.local_port || x.remote_port ? <span className="mono small">{x.local_port || '?'} ↔ {x.remote_port || '?'}</span> : '') },
          { key: 'by', label: 'Source', render: (x) => <span className="muted small">{x.created_by || 'manuel'}</span> },
          {
            key: 'del',
            label: '',
            align: 'right',
            render: (x) =>
              write && (
                <span className="row" style={{ justifyContent: 'flex-end' }}>
                  {x.type === 'connected_to' && (
                    <>
                      {x.verify && (
                        <Button variant="ghost" icon="check" disabled={busy} onClick={() => setDirection(x, false)}>
                          Le sens est bon
                        </Button>
                      )}
                      <Button variant="ghost" icon="change" disabled={busy} onClick={() => setDirection(x, true)}>
                        Inverser le sens
                      </Button>
                    </>
                  )}
                  <IconButton
                    icon="trash"
                    label="Supprimer la relation"
                    disabled={busy}
                    onClick={() => run(() => api.del(`/api/cmdb/relations/${x.id}`), 'Relation supprimée').then(changed)}
                  />
                </span>
              ),
          },
        ]}
      />
      {adding && <RelationForm ciId={ci.id} ciName={ci.name} onClose={() => setAdding(false)} onSaved={changed} />}
    </Panel>
  )
}

function Impact({ ci }: { ci: any }) {
  const r = useApi<any>(`/api/cmdb/cis/${ci.id}/impact`)
  if (r.loading) return <Loading />
  const imp = r.data
  if (!imp) return <ErrorBox error={r.error} />
  return (
    <div className="stack">
      <Panel title="Services métier touchés">
        {imp.services.length === 0 ? (
          <p className="muted">Aucun service métier ne dépend de ce CI.</p>
        ) : (
          <div className="chips">
            {imp.services.map((s: any) => (
              <Link key={s.id} to={`/cmdb/ci/${s.id}`} className="chip">
                {s.name} <Crit c={s.criticality} />
              </Link>
            ))}
          </div>
        )}
      </Panel>
      <Panel flush title={`CI impactés en cas de panne (${imp.impacted.length})`} actions={imp.max_criticality && <span>Criticité max. <Crit c={imp.max_criticality} /></span>}>
        <DataTable
          dense
          rows={imp.impacted}
          rowKey={(x: any) => x.id}
          empty="Aucun autre CI n’est impacté."
          columns={[
            { key: 'name', label: 'CI', render: (x: any) => <CILink id={x.id} name={x.name} ref={x.ref} /> },
            { key: 'class_label', label: 'Classe' },
            { key: 'criticality', label: 'Criticité', render: (x: any) => <Crit c={x.criticality} /> },
            { key: 'depth', label: 'Niveau', align: 'right' },
            { key: 'path', label: 'Chemin', render: (x: any) => <span className="muted small">{(x.path ?? []).join(' › ')}</span> },
          ]}
        />
      </Panel>
    </div>
  )
}

function History({ ci }: { ci: any }) {
  const r = useApi<any[]>(`/api/cmdb/cis/${ci.id}/history`)
  return (
    <Panel flush>
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(h) => String(h.id)}
        empty={r.loading ? 'Chargement…' : 'Aucun historique.'}
        columns={[
          { key: 'ts', label: 'Date', render: (h) => <span className="small">{dateTime(h.ts)}</span> },
          { key: 'username', label: 'Par', render: (h) => h.username || <span className="muted">{h.source}</span> },
          { key: 'action', label: 'Action' },
          { key: 'field', label: 'Champ', render: (h) => <span className="mono small">{h.field}</span> },
          { key: 'old', label: 'Avant', render: (h) => <span className="muted small">{h.old}</span> },
          { key: 'new', label: 'Après', render: (h) => <span className="small">{h.new}</span> },
        ]}
      />
    </Panel>
  )
}

function Tickets({ ci }: { ci: any }) {
  const r = useApi<any>(`/api/tickets${qs({ ci_id: ci.id, status: 'all', per_page: 50 })}`)
  const nav = useNavigate()
  return (
    <Panel flush>
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data?.items ?? []}
        rowKey={(t: any) => t.id}
        onRowClick={(t: any) => nav(`/tickets/${t.id}`)}
        empty="Aucun ticket ne concerne ce CI."
        columns={[
          { key: 'ref', label: 'Réf.', render: (t: any) => <span className="mono small">{t.ref}</span> },
          { key: 'type', label: 'Type', render: (t: any) => <TicketType t={t} /> },
          { key: 'title', label: 'Titre', render: (t: any) => <span className="cell-main">{t.title}</span> },
          { key: 'priority', label: 'Priorité', render: (t: any) => <Priority p={t.priority} t={t} /> },
          { key: 'status', label: 'Statut', render: (t: any) => <TicketStatus s={t.status} t={t} /> },
          { key: 'created_at', label: 'Créé', render: (t: any) => <span className="small">{dateTime(t.created_at)}</span> },
        ]}
      />
    </Panel>
  )
}

export function CIView({ id, embedded }: { id: string; embedded?: boolean }) {
  const { can } = useAuth()
  const nav = useNavigate()
  const r = useApi<any>(`/api/cmdb/cis/${id}`)
  const [tab, setTab] = useState<'details' | 'relations' | 'impact' | 'tickets' | 'history'>('details')
  const [edit, setEdit] = useState(false)
  const [del, setDel] = useState(false)
  const [qr, setQr] = useState(false)
  const [addContact, setAddContact] = useState(false)
  // Le fil d'Ariane ne se recharge pas seul : il est remonté quand une relation change.
  const [trail, setTrail] = useState(0)
  const { run } = useAction()
  if (r.loading && !r.data) return <Loading />
  if (r.error) return <ErrorBox error={r.error} onRetry={r.reload} />
  const { ci, class: cls, contacts, owner_suggestion } = r.data
  const write = can('cmdb.write')

  return (
    <div className={embedded ? 'stack' : 'page'}>
      {!embedded ? (
        <PageHeader
          title={
            <>
              {ci.name} <span className="muted small mono">{ci.ref}</span>
            </>
          }
          subtitle={
            <>
              <Link className="link" to={`/cmdb${qs({ class: ci.class_id, type: ci.attrs?.device_type === 'autre' ? '' : ci.attrs?.device_type })}`}>
                {ci.class_label}
              </Link>{' '}
              · <CIStatus s={ci.status} /> <Crit c={ci.criticality} /> {ci.to_check && <Badge tone="warn">à vérifier</Badge>}
            </>
          }
          actions={
            <>
              <Button icon="link" onClick={() => setQr(true)}>
                Étiquette QR
              </Button>
              {ci.machine_id && (
                <Button icon="machines" onClick={() => nav(`/machines/${ci.machine_id}`)}>
                  Machine
                </Button>
              )}
              {can('tickets.write') && (
                <Button icon="ticket" onClick={() => nav(`/tickets?new=incident&ci=${ci.id}`)}>
                  Ouvrir un incident
                </Button>
              )}
              {write && (
                <Button variant="primary" icon="edit" onClick={() => setEdit(true)}>
                  Modifier
                </Button>
              )}
            </>
          }
        />
      ) : (
        <div className="row">
          <Link className="link" to={`/cmdb/ci/${ci.id}`}>
            {ci.ref} · {ci.class_label}
          </Link>
          <CIStatus s={ci.status} /> <Crit c={ci.criticality} />
          <span className="spacer" />
          {write && (
            <Button icon="edit" onClick={() => setEdit(true)}>
              Modifier
            </Button>
          )}
        </div>
      )}
      {owner_suggestion && write && !ci.owner_contact_id && (
        <div className="alert alert-info">
          <span>
            Utilisateur habituel : <strong>{owner_suggestion.name}</strong>. En faire le propriétaire ?
          </span>
          <Button
            variant="ghost"
            onClick={() => run(() => api.post(`/api/cmdb/cis/${ci.id}/confirm-owner`, { contact_id: owner_suggestion.id }), 'Propriétaire confirmé').then(r.reload)}
          >
            Confirmer
          </Button>
        </div>
      )}
      <CITrail key={trail} ci={ci} />
      {allCIPanels.filter((p) => !p.perm || can(p.perm)).map((p) => (
        <Suspense key={p.id} fallback={null}>
          <p.component ci={ci} />
        </Suspense>
      ))}
      <Tabs
        value={tab}
        onChange={setTab}
        tabs={[
          { id: 'details', label: 'Détails' },
          { id: 'relations', label: 'Relations' },
          { id: 'impact', label: 'Analyse d’impact' },
          { id: 'tickets', label: `Tickets${ci.open_tickets ? ` (${ci.open_tickets})` : ''}` },
          { id: 'history', label: 'Historique' },
        ]}
      />
      {tab === 'details' && (
        <div className="grid-sheet">
          <Panel title="Identification">
            <KV
              items={[
                ['Propriétaire', ci.owner_contact_id ? <Link className="link" to={`/cmdb/contacts/${ci.owner_contact_id}`}>{ci.owner_name}</Link> : ci.suggested_user ? <span className="muted">{ci.suggested_user} (non confirmé)</span> : '—'],
                ['Site', ci.site_name],
                ['Fabricant', ci.manufacturer],
                ['Modèle', ci.model],
                ['Numéro de série', ci.serial && <span className="mono">{ci.serial}</span>],
                ['Étiquette', ci.asset_tag],
                ['Adresse IP', ci.ip && <span className="mono">{ci.ip}</span>],
                ['Adresses MAC', ci.macs?.length ? <span className="mono small">{ci.macs.map((m: string) => <div key={m}>{m}</div>)}</span> : null],
                ['Baie', ci.rack_u ? `U${ci.rack_u}${ci.rack_height ? ` (${ci.rack_height} U)` : ''}` : null],
                ['Dernière mise à jour auto.', ci.last_auto_at ? dateTime(ci.last_auto_at) : null],
              ]}
            />
            {ci.description && <p style={{ whiteSpace: 'pre-wrap', marginTop: 12 }}>{ci.description}</p>}
          </Panel>
          <div className="stack">
            <Panel title={`Champs ${cls?.label?.toLowerCase() ?? ''}`}>
              {(cls?.fields ?? []).length === 0 ? (
                <p className="muted">Cette classe n’a pas de champ propre.</p>
              ) : (
                <KV
                  items={(cls.fields as any[]).filter((f) => !(f.key === 'device_type' && f.options)).map((f) => [
                    <>
                      {f.label}
                      {ci.sources?.[f.key]?.startsWith('auto') && <span className="muted small"> · auto</span>}
                    </>,
                    fmtAttr(ci.attrs?.[f.key], f.type),
                  ])}
                />
              )}
            </Panel>
            <Panel
              title="Contacts"
              actions={
                write && (
                  <Button icon="plus" onClick={() => setAddContact(true)}>
                    Ajouter
                  </Button>
                )
              }
            >
              {contacts.length === 0 ? (
                <p className="muted">Aucun contact rattaché.</p>
              ) : (
                <ul className="list-plain">
                  {contacts.map((c: any) => (
                    <li key={c.id} className="row">
                      <Link className="link" to={`/cmdb/contacts/${c.id}`}>
                        {c.name}
                      </Link>
                      <span className="muted small">{c.email}</span>
                      {write && (
                        <IconButton
                          icon="close"
                          label="Retirer"
                          onClick={() => run(() => api.del(`/api/cmdb/cis/${ci.id}/contacts/${c.id}`)).then(r.reload)}
                        />
                      )}
                    </li>
                  ))}
                </ul>
              )}
            </Panel>
            {write && !embedded && (
              <div className="row">
                <Button icon="copy" onClick={() => run(() => api.post(`/api/cmdb/cis/${ci.id}/duplicate`), 'Copie créée').then((x: any) => x && nav(`/cmdb/ci/${x.id}`))}>
                  Dupliquer
                </Button>
                {can('settings.admin') && (
                  <Button variant="danger" icon="trash" onClick={() => setDel(true)}>
                    Supprimer
                  </Button>
                )}
              </div>
            )}
          </div>
        </div>
      )}
      {tab === 'relations' && <Relations ci={ci} write={write} onChange={() => { r.reload(); setTrail((n) => n + 1) }} />}
      {tab === 'impact' && <Impact ci={ci} />}
      {tab === 'tickets' && <Tickets ci={ci} />}
      {tab === 'history' && <History ci={ci} />}
      {edit && <CIForm ci={ci} onClose={() => setEdit(false)} onSaved={() => r.reload()} />}
      {del && (
        <Confirm title="Supprimer le CI" danger confirmLabel="Supprimer" typed={ci.name} onClose={() => setDel(false)} onConfirm={() => api.del(`/api/cmdb/cis/${ci.id}`).then(() => nav('/cmdb'))}>
          Le CI, ses relations et son historique seront supprimés. Pour garder la trace, préférez le statut « Retiré ».
        </Confirm>
      )}
      {qr && (
        <Modal title="Étiquette QR" size="sm" onClose={() => setQr(false)} footer={<Button onClick={() => window.print()}>Imprimer</Button>}>
          <div className="stack" style={{ alignItems: 'center', textAlign: 'center' }}>
            <img className="qr" src={`/api/cmdb/cis/${ci.id}/qr.png`} alt={`QR code de ${ci.ref}`} width={220} height={220} />
            <strong>{ci.name}</strong>
            <span className="mono">{ci.ref}</span>
          </div>
        </Modal>
      )}
      {addContact && <AddContact ciId={ci.id} onClose={() => setAddContact(false)} onDone={r.reload} />}
    </div>
  )
}

function AddContact({ ciId, onClose, onDone }: { ciId: string; onClose: () => void; onDone: () => void }) {
  const [c, setC] = useState<{ id: string; name: string } | null>(null)
  const { run, busy } = useAction()
  return (
    <Modal
      title="Rattacher un contact"
      size="sm"
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} disabled={!c} onClick={() => run(() => api.post(`/api/cmdb/cis/${ciId}/contacts`, { contact_id: c!.id })).then(() => { onDone(); onClose() })}>
          Rattacher
        </Button>
      }
    >
      <ContactPicker value={c} onChange={setC} />
    </Modal>
  )
}

export default function CIDetail() {
  const { id } = useParams()
  if (!id) return <Empty title="CI introuvable" />
  return <CIView key={id} id={id} />
}
