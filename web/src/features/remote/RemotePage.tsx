import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, CopyText, ErrorBox, Field, Input, Notice, PageHeader, Panel, Select, Tabs, useAction } from '@/components/ui'

function ClientConfig() {
  const r = useApi<any>('/api/remote/client-config')
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data) return null
  const c = r.data
  return (
    <Panel title="Configurer votre client RustDesk">
      {!c.enabled ? (
        <Notice tone="warn">La prise en main n’est pas encore activée.</Notice>
      ) : (
        <div className="stack">
          <p>Dans RustDesk, ouvrez Paramètres › Réseau › Serveur ID/Relais et saisissez :</p>
          <Field label="Serveur d’ID">
            <CopyText text={c.id_server} />
          </Field>
          <Field label="Serveur relais">
            <CopyText text={c.relay_server || c.id_server} />
          </Field>
          <Field label="Clé">
            <CopyText text={c.key} />
          </Field>
          <p className="muted small">Ensuite, utilisez le bouton « Prendre la main » de la fiche d’une machine : RustDesk s’ouvre avec un mot de passe à usage unique.</p>
        </div>
      )}
    </Panel>
  )
}

function Sessions() {
  const r = useApi<any[]>('/api/remote/sessions')
  return (
    <Panel flush title="Historique des sessions">
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(s) => s.id}
        empty="Aucune session."
        columns={[
          { key: 'started_at', label: 'Date', sortable: true, render: (s) => dateTime(s.started_at) },
          {
            key: 'hostname',
            label: 'Machine',
            sortable: true,
            render: (s) => (
              <Link className="link" to={`/machines/${s.machine_id}?tab=remote`}>
                {s.hostname}
              </Link>
            ),
          },
          { key: 'username', label: 'Opérateur', sortable: true },
          { key: 'reason', label: 'Motif' },
          { key: 'consent', label: 'Accord', render: (s) => (s.consent ? <Badge tone="info">Demandé</Badge> : '') },
        ]}
      />
    </Panel>
  )
}

function Settings() {
  const r = useApi<any>('/api/settings/remote')
  const apps = useApi<any[]>('/api/catalog/apps')
  const [f, setF] = useState<any>(null)
  const { run, busy } = useAction()
  const v = f ?? r.data
  if (r.error) return <ErrorBox error={r.error} />
  if (!v) return null
  const appOpts = [{ value: '', label: 'Aucune (RustDesk déjà installé)' }, ...(apps.data ?? []).map((a: any) => ({ value: a.id, label: a.name }))]
  const setApp = (os: string, id: string) => setF({ ...v, installer_app: { ...v.installer_app, [os]: id } })
  return (
    <Panel title="Serveur RustDesk">
      <form
        className="form-grid"
        onSubmit={(e) => {
          e.preventDefault()
          run(async () => {
            await api.put('/api/settings/remote', v)
            setF(null)
            r.reload()
          }, 'Réglages enregistrés')
        }}
      >
        <div className="full">
          <Check label="Activer la prise en main" checked={v.enabled} onChange={(b) => setF({ ...v, enabled: b })} />
        </div>
        <Field label="Serveur d’ID (hbbs)" hint="Nom ou IP, port 21116 par défaut">
          <Input value={v.id_server} onChange={(e) => setF({ ...v, id_server: e.target.value })} />
        </Field>
        <Field label="Serveur relais (hbbr)">
          <Input value={v.relay_server} onChange={(e) => setF({ ...v, relay_server: e.target.value })} />
        </Field>
        <Field label="Clé publique" hint="Contenu de id_ed25519.pub du serveur RustDesk" wide>
          <Input className="input mono" value={v.key} onChange={(e) => setF({ ...v, key: e.target.value })} />
        </Field>
        <Field label="Installeur Windows" hint="Application du catalogue utilisée si RustDesk est absent">
          <Select value={v.installer_app?.windows ?? ''} onChange={(e) => setApp('windows', e.target.value)} options={appOpts} />
        </Field>
        <Field label="Installeur Linux">
          <Select value={v.installer_app?.linux ?? ''} onChange={(e) => setApp('linux', e.target.value)} options={appOpts} />
        </Field>
        <Field label="Installeur macOS">
          <Select value={v.installer_app?.darwin ?? ''} onChange={(e) => setApp('darwin', e.target.value)} options={appOpts} />
        </Field>
        <div className="row">
          <Button variant="primary" type="submit" busy={busy}>
            Enregistrer
          </Button>
        </div>
      </form>
    </Panel>
  )
}

type TabId = 'client' | 'sessions' | 'settings'

export default function RemotePage() {
  const { can } = useAuth()
  const [params, setParams] = useSearchParams()
  const tabs: { id: TabId; label: string }[] = [{ id: 'client', label: 'Configuration du client' }]
  if (can('audit.read')) tabs.push({ id: 'sessions', label: 'Historique' })
  if (can('settings.admin')) tabs.push({ id: 'settings', label: 'Réglages' })
  const tab = (tabs.find((t) => t.id === params.get('tab'))?.id ?? 'client') as TabId
  return (
    <div className="page">
      <PageHeader title="Prise en main" subtitle="Contrôle à distance via votre propre serveur RustDesk. Chaque session exige un motif et est journalisée." />
      <Tabs tabs={tabs} value={tab} onChange={(v) => setParams({ tab: v }, { replace: true })} />
      {tab === 'client' && <ClientConfig />}
      {tab === 'sessions' && <Sessions />}
      {tab === 'settings' && <Settings />}
    </div>
  )
}
