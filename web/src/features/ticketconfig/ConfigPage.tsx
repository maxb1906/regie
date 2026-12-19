// Espace « Configuration du ticketing » : sommaire à gauche, un écran par domaine.
import { useState } from 'react'
import { Link, NavLink, useParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { Badge, Button, Confirm, Empty, ErrorBox, Loading, PageHeader, Panel } from '@/components/ui'
import { ConfigProvider, useConfig, useUnsaved } from './state'
import { docName, HistoryDialog, PublishDialog } from './DocBar'
import { CategoriesEditor, ListsEditor, MessagesEditor, PrioritiesEditor, QueuesEditor, RoutingEditor, RulesEditor, TypesEditor } from './Domains'
import { SlaEditor } from './Sla'
import { FieldsEditor } from './Fields'
import { WorkflowEditor, WorkflowList } from './Workflows'
import { Simulator } from './Simulator'
import { Transport } from './Transport'
import './ticketconfig.css'

const sections: { title: string; items: [string, string, () => React.ReactNode][] }[] = [
  {
    title: 'Cycle de vie',
    items: [
      ['types', 'Types', () => <TypesEditor />],
      ['workflow', 'Workflows', () => <WorkflowList />],
      ['rules', 'Règles', () => <RulesEditor />],
    ],
  },
  {
    title: 'Délais et répartition',
    items: [
      ['priorities', 'Priorités', () => <PrioritiesEditor />],
      ['sla', 'SLA', () => <SlaEditor />],
      ['queues', 'Files', () => <QueuesEditor />],
      ['routing', 'Routage', () => <RoutingEditor />],
    ],
  },
  {
    title: 'Saisie et messages',
    items: [
      ['categories', 'Catégories', () => <CategoriesEditor />],
      ['fields', 'Champs et formulaires', () => <FieldsEditor />],
      ['lists', 'Listes et délais', () => <ListsEditor />],
      ['messages', 'Messages', () => <MessagesEditor />],
    ],
  },
  {
    title: 'Outils',
    items: [
      ['simulate', 'Simulateur', () => <Simulator />],
      ['transport', 'Importer, exporter', () => <Transport />],
    ],
  },
]

export default function ConfigPage() {
  return (
    <div className="page">
      <PageHeader title="Configuration du ticketing" subtitle="Types, workflows, délais, files, formulaires et règles. Les changements importants passent par un brouillon, puis une publication." />
      <ConfigProvider fallback={(e) => (e ? <ErrorBox error={e} /> : <Loading />)}>
        <Space />
      </ConfigProvider>
    </div>
  )
}

function Space() {
  const { section = '', key = '' } = useParams()
  const { docs } = useConfig()
  const unsaved = useUnsaved()
  const mark = (id: string) => {
    if ([...unsaved].some((k) => k.startsWith(`${id}/`))) return <span className="mark mark-warn" title="Modifications non enregistrées" />
    return docs.some((d) => d.domain === id && d.draft_rev > 0) ? <span className="mark mark-info" title="Brouillon à publier" /> : null
  }
  const cur = sections.flatMap((s) => s.items).find(([id]) => id === section)
  return (
    <div className="config">
      <nav className="config-nav" aria-label="Configuration du ticketing">
        <NavLink end to="/tickets/config">
          Vue d’ensemble
        </NavLink>
        {sections.map((s) => (
          <div key={s.title}>
            <span className="config-nav-title">{s.title}</span>
            {s.items.map(([id, label]) => (
              <NavLink key={id} to={`/tickets/config/${id}`}>
                {label}
                {mark(id)}
              </NavLink>
            ))}
          </div>
        ))}
      </nav>
      <div className="config-main">
        {section === 'workflow' && key ? <WorkflowEditor key={key} k={key} /> : cur ? <div key={section}>{cur[2]()}</div> : section ? <Empty title="Cet écran n’existe pas" /> : <Overview />}
      </div>
    </div>
  )
}

function Overview() {
  const { docs, canPublish } = useConfig()
  const unsaved = useUnsaved()
  const [publish, setPublish] = useState(false)
  const [history, setHistory] = useState<(typeof docs)[number] | null>(null)
  const [reset, setReset] = useState(false)
  const drafts = docs.filter((d) => d.draft_rev > 0)
  const to = (d: { domain: string; key: string }) => `/tickets/config/${d.domain}${d.domain === 'workflow' && d.key ? `/${d.key}` : ''}`
  const latest = [...docs].filter((d) => d.published_at).sort((a, b) => String(b.published_at).localeCompare(String(a.published_at))).slice(0, 8)
  const editable = docs.filter((d) => d.can_edit && (d.domain !== 'workflow' || ['incident', 'demande', 'changement_normal', 'changement_standard', 'changement_urgent'].includes(d.key)))
  return (
    <div className="stack">
      {unsaved.size > 0 && (
        <Panel title="À enregistrer">
          <ul className="list-plain">
            {[...unsaved].map((k) => {
              const [domain, key] = k.split('/')
              const d = docs.find((x) => x.domain === domain && (x.key || '_') === key)
              return (
                <li key={k}>
                  <Link className="link" to={to({ domain, key: key === '_' ? '' : key })}>
                    {docName(d ?? { domain, key })}
                  </Link>{' '}
                  <Badge tone="warn">modifications non enregistrées</Badge>
                </li>
              )
            })}
          </ul>
        </Panel>
      )}
      <Panel
        title="Brouillons"
        actions={
          drafts.length > 0 &&
          canPublish && (
            <Button variant="primary" onClick={() => setPublish(true)}>
              Publier…
            </Button>
          )
        }
      >
        {drafts.length ? (
          <ul className="list-plain">
            {drafts.map((d) => (
              <li key={`${d.domain}/${d.key}`}>
                <Link className="link" to={to(d)}>
                  {docName(d)}
                </Link>{' '}
                <span className="muted small">
                  modifié par {d.draft_by || '—'} {ago(d.draft_at)}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="muted">Aucun brouillon : la configuration en service est à jour.</p>
        )}
        {drafts.length > 0 && !canPublish && <p className="muted small">La publication revient à une personne ayant le droit « Publier la configuration ».</p>}
      </Panel>
      <Panel title="Dernières publications">
        <ul className="list-plain">
          {latest.map((d) => (
            <li key={`${d.domain}/${d.key}`}>
              <div className="row">
                <Link className="link" to={to(d)}>
                  {docName(d)}
                </Link>
                <span className="muted small">
                  version {d.version}, {d.published_by || 'Régie'}, {ago(d.published_at)}
                </span>
                <button type="button" className="link-btn small" onClick={() => setHistory(d)}>
                  Historique
                </button>
              </div>
              {d.comment && <div className="muted small">{d.comment}</div>}
            </li>
          ))}
        </ul>
      </Panel>
      {editable.length > 0 && (
        <Panel title="Préréglage « ITIL Régie »">
          <p className="muted">Revenir à la configuration d’origine de Régie. Vos ajouts déjà portés par des tickets sont conservés, archivés.</p>
          <Button icon="refresh" onClick={() => setReset(true)}>
            Tout remettre au préréglage…
          </Button>
        </Panel>
      )}
      {publish && <PublishDialog onClose={() => setPublish(false)} />}
      {history && <HistoryDialog domain={history.domain} docKey={history.key} immediate={history.immediate} canEdit={history.can_edit} onClose={() => setHistory(null)} />}
      {reset && (
        <Confirm
          title="Tout remettre au préréglage"
          confirmLabel="Préparer les brouillons"
          onClose={() => setReset(false)}
          onConfirm={async () => {
            for (const d of editable) await api.post(`/api/ticket-config/docs/${d.domain}/${d.key || '_'}/reset`)
          }}
        >
          {editable.length} brouillons seront préparés{drafts.length ? ', à la place de ceux en cours' : ''}. Rien ne change pour les tickets avant leur publication.
        </Confirm>
      )}
    </div>
  )
}
