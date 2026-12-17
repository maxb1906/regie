import { useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { date, dateTime } from '@/lib/format'
import { Badge, Button, Check, ErrorBox, Field, Input, KV, PageHeader, Panel, Textarea, useAction } from '@/components/ui'

function General() {
  const r = useApi<any>('/api/settings/general')
  const [f, setF] = useState<any>(null)
  const { run, busy } = useAction()
  const v = f ?? r.data
  if (!v) return <ErrorBox error={r.error} />
  return (
    <Panel title="Organisation">
      <form
        className="form-grid"
        onSubmit={(e) => {
          e.preventDefault()
          run(async () => {
            await api.put('/api/settings/general', v)
            setF(null)
            r.reload()
          }, 'Réglages enregistrés')
        }}
      >
        <Field label="Nom affiché" hint="Sur l’écran de connexion">
          <Input value={v.org_name} onChange={(e) => setF({ ...v, org_name: e.target.value })} />
        </Field>
        <Field label="Fuseau horaire" hint="Informatif ; les planifications suivent l’heure du serveur">
          <Input value={v.timezone} onChange={(e) => setF({ ...v, timezone: e.target.value })} placeholder="Europe/Paris" />
        </Field>
        <Field label="Message de l’écran de connexion" hint="Ex. avertissement d’usage réservé" wide>
          <Textarea value={v.banner} onChange={(e) => setF({ ...v, banner: e.target.value })} />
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

function Security() {
  const r = useApi<any>('/api/settings/security')
  const { run, busy } = useAction()
  if (!r.data) return <ErrorBox error={r.error} />
  return (
    <Panel title="Sécurité des comptes">
      <div className="stack">
        <Check
          label="Double authentification obligatoire pour les comptes locaux"
          hint="Les utilisateurs sans application d’authentification devront la configurer à leur prochaine connexion."
          checked={r.data.require_mfa}
          onChange={(v) => run(async () => { await api.put('/api/settings/security', { require_mfa: v }); r.reload() }, 'Réglage enregistré')}
        />
        {busy && <span className="muted small">Enregistrement…</span>}
      </div>
    </Panel>
  )
}

function System() {
  const r = useApi<any>('/api/system', { interval: 30000 })
  if (!r.data) return <ErrorBox error={r.error} />
  const s = r.data
  const daysLeft = s.ca_not_after ? Math.floor((new Date(s.ca_not_after).getTime() - Date.now()) / 86400000) : null
  return (
    <div className="grid-2">
      <Panel title="Serveur">
        <KV
          items={[
            ['Adresse de la console', <span className="mono">{s.public_url}</span>],
            ['Adresse des agents', <span className="mono">{s.agent_url}</span>],
            ['Agents connectés', s.agents_online],
            ['Système', `${s.os} / ${s.arch}`],
            ['Go', s.go_version],
            ['Heure du serveur', dateTime(s.time)],
            ['Autorité de certification', s.ca_not_after ? <span>valide jusqu’au {date(s.ca_not_after)} {daysLeft != null && daysLeft < 365 && <Badge tone="warn">{daysLeft} jours</Badge>}</span> : '—'],
            ['Mode développement', s.dev ? <Badge tone="warn">Actif</Badge> : 'Non'],
          ]}
        />
      </Panel>
      <Panel title="Base de données">
        <KV
          items={[
            ['PostgreSQL', s.postgres_version],
            ['Taille', s.db_size],
            ...Object.entries(s.counts ?? {}).map(([k, v]) => [k, String(v)] as [string, string]),
          ]}
        />
        <details style={{ marginTop: 12 }}>
          <summary className="small">Migrations appliquées ({s.migrations?.length ?? 0})</summary>
          <ul className="small mono">
            {(s.migrations ?? []).map((m: string) => (
              <li key={m}>{m}</li>
            ))}
          </ul>
        </details>
      </Panel>
    </div>
  )
}

export default function SettingsPage() {
  return (
    <div className="page">
      <PageHeader title="Réglages" subtitle="Les réglages propres à chaque fonction (alertes, prise en main, LAPS, annuaire) sont dans leur page." />
      <div className="grid-2">
        <General />
        <Security />
      </div>
      <System />
    </div>
  )
}
