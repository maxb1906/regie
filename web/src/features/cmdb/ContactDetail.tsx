import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, qs } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Confirm, CopyText, ErrorBox, KV, Loading, Modal, Notice, PageHeader, Panel, useAction } from '@/components/ui'
import { CILink, CIStatus, downloadFile, Priority, TicketStatus, TicketType } from '@/components/itsm'
import { ContactForm } from './ContactsPage'

function PortalAccount({ contact }: { contact: any }) {
  const { can } = useAuth()
  const r = useApi<any>(`/api/contacts/${contact.id}/portal`)
  const [link, setLink] = useState<{ link: string; email: string } | null>(null)
  const { run, busy } = useAction()
  const s = r.data
  const write = can('cmdb.write')
  return (
    <Panel title="Accès au portail">
      {!s ? (
        <Loading />
      ) : (
        <div className="stack">
          <KV
            items={[
              ['État', s.enabled ? s.activated ? <Badge tone="ok">Actif</Badge> : <Badge tone="info">Invitation envoyée</Badge> : <Badge>Désactivé</Badge>],
              ['Double authentification', s.totp_enabled ? 'Activée' : 'Non'],
              ['Dernière connexion', s.last_login ? dateTime(s.last_login) : '—'],
              ['Lien valable jusqu’au', s.pending_link_until ? dateTime(s.pending_link_until) : '—'],
              ['Verrouillé jusqu’au', s.locked_until ? dateTime(s.locked_until) : '—'],
            ]}
          />
          {write && !contact.anonymized && (
            <div className="row">
              <Button
                variant={s.enabled ? 'default' : 'primary'}
                icon="portal"
                busy={busy}
                disabled={!contact.email || !contact.active}
                onClick={() =>
                  run(async () => {
                    const x = await api.post(`/api/contacts/${contact.id}/portal/invite`)
                    setLink(x)
                    r.reload()
                  })
                }
              >
                {s.enabled ? 'Renvoyer une invitation' : 'Inviter sur le portail'}
              </Button>
              {s.totp_enabled && (
                <Button busy={busy} onClick={() => run(() => api.post(`/api/contacts/${contact.id}/portal/reset-mfa`), 'Double authentification réinitialisée').then(r.reload)}>
                  Réinitialiser la double authentification
                </Button>
              )}
              {s.enabled && (
                <Button variant="danger" busy={busy} onClick={() => run(() => api.post(`/api/contacts/${contact.id}/portal/disable`), 'Accès désactivé').then(r.reload)}>
                  Désactiver l’accès
                </Button>
              )}
            </div>
          )}
          {!contact.email && <p className="muted small">Un e-mail est nécessaire pour inviter ce contact.</p>}
        </div>
      )}
      {link && (
        <Modal title="Invitation créée" onClose={() => setLink(null)} footer={<Button variant="primary" onClick={() => setLink(null)}>Fermer</Button>}>
          <div className="stack">
            <p>Un e-mail a été envoyé à {link.email} si la messagerie est configurée. Vous pouvez aussi transmettre ce lien, valable 7 jours :</p>
            <CopyText text={link.link} />
          </div>
        </Modal>
      )}
    </Panel>
  )
}

export default function ContactDetail() {
  const { id } = useParams()
  const { can } = useAuth()
  const nav = useNavigate()
  const r = useApi<any>(`/api/cmdb/contacts/${id}`)
  const tickets = useApi<any>(`/api/tickets${qs({ requester_id: id, status: 'all', per_page: 30 })}`)
  const [edit, setEdit] = useState(false)
  const [anon, setAnon] = useState(false)
  const [del, setDel] = useState(false)
  const { run } = useAction()
  if (r.loading && !r.data) return <Loading />
  if (r.error) return <ErrorBox error={r.error} />
  const { contact: c, cis } = r.data
  const admin = can('settings.admin')
  return (
    <div className="page">
      <PageHeader
        title={c.name}
        subtitle={[c.job_title, c.department, c.site_name].filter(Boolean).join(' · ') || 'Contact'}
        actions={
          <>
            {can('tickets.write') && !c.anonymized && (
              <Button icon="ticket" onClick={() => nav(`/tickets?new=incident&requester=${c.id}`)}>
                Ouvrir un ticket
              </Button>
            )}
            {admin && (
              <Button icon="download" onClick={() => run(() => downloadFile(`/api/cmdb/contacts/${c.id}/gdpr-export`, `contact-${c.id}.json`))}>
                Export RGPD
              </Button>
            )}
            {can('cmdb.write') && !c.anonymized && (
              <Button variant="primary" icon="edit" onClick={() => setEdit(true)}>
                Modifier
              </Button>
            )}
          </>
        }
      />
      {c.anonymized && <Notice tone="warn">Ce contact a été anonymisé. Ses tickets restent dans l’historique sans données personnelles.</Notice>}
      <div className="grid-2">
        <Panel title="Coordonnées">
          <KV
            items={[
              ['E-mail', c.email && <a className="link" href={`mailto:${c.email}`}>{c.email}</a>],
              ['Téléphone', c.phone],
              ['Identifiant', c.username && <span className="mono">{c.username}</span>],
              ['Statut', c.active ? 'Actif' : 'Inactif'],
              ['Dernière connexion portail', c.last_login ? ago(c.last_login) : '—'],
            ]}
          />
          {c.notes && <p style={{ whiteSpace: 'pre-wrap', marginTop: 12 }}>{c.notes}</p>}
          {admin && !c.anonymized && (
            <div className="row" style={{ marginTop: 16 }}>
              <Button variant="danger" onClick={() => setAnon(true)}>
                Anonymiser
              </Button>
              <Button variant="ghost" onClick={() => setDel(true)}>
                Supprimer
              </Button>
            </div>
          )}
        </Panel>
        {!c.anonymized && <PortalAccount contact={c} />}
      </div>
      <Panel flush title={`Équipements (${cis.length})`}>
        <DataTable
          dense
          rows={cis}
          rowKey={(x: any) => x.id}
          empty="Aucun équipement rattaché."
          columns={[
            { key: 'name', label: 'CI', render: (x: any) => <CILink id={x.id} name={x.name} ref={x.ref} /> },
            { key: 'class_label', label: 'Classe' },
            { key: 'status', label: 'Statut', render: (x: any) => <CIStatus s={x.status} /> },
            { key: 'role', label: 'Rôle', render: (x: any) => (x.owner_contact_id === c.id ? 'Propriétaire' : 'Contact') },
          ]}
        />
      </Panel>
      <Panel flush title="Tickets">
        <DataTable
          dense
          rows={tickets.data?.items ?? []}
          rowKey={(t: any) => t.id}
          onRowClick={(t: any) => nav(`/tickets/${t.id}`)}
          empty="Aucun ticket."
          columns={[
            { key: 'ref', label: 'Réf.', render: (t: any) => <span className="mono small">{t.ref}</span> },
            { key: 'type', label: 'Type', render: (t: any) => <TicketType t={t} /> },
            { key: 'title', label: 'Titre' },
            { key: 'priority', label: 'Priorité', render: (t: any) => <Priority p={t.priority} t={t} /> },
            { key: 'status', label: 'Statut', render: (t: any) => <TicketStatus s={t.status} t={t} /> },
            { key: 'created_at', label: 'Créé', render: (t: any) => <span className="small">{dateTime(t.created_at)}</span> },
          ]}
        />
      </Panel>
      {edit && <ContactForm contact={{ ...c, site_id: c.site_id ?? '' }} onClose={() => setEdit(false)} onSaved={() => r.reload()} />}
      {anon && (
        <Confirm title="Anonymiser le contact" danger confirmLabel="Anonymiser" typed={c.name} onClose={() => setAnon(false)} onConfirm={() => api.post(`/api/cmdb/contacts/${c.id}/anonymize`).then(r.reload)}>
          Nom, e-mail, téléphone et identifiant sont effacés définitivement. L’accès au portail est supprimé. Les tickets sont conservés sans données personnelles.
        </Confirm>
      )}
      {del && (
        <Confirm title="Supprimer le contact" danger confirmLabel="Supprimer" onClose={() => setDel(false)} onConfirm={() => api.del(`/api/cmdb/contacts/${c.id}`).then(() => nav('/cmdb/contacts'))}>
          Le contact est supprimé. Impossible s’il est demandeur de tickets : anonymisez-le plutôt.
        </Confirm>
      )}
      <p className="muted small">
        <Link className="link" to="/cmdb/contacts">
          ← Tous les contacts
        </Link>
      </p>
    </div>
  )
}
