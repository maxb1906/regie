import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { api, type Paged } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { Badge, Button, ErrorBox, Field, Input, Notice, PageHeader, Panel, Select, useAction } from '@/components/ui'

/** Résultat d'un contrôle : OK / échec, durée, détail. */
function Result({ r }: { r: any }) {
  if (!r) return null
  return (
    <div className="row" style={{ gap: 8, alignItems: 'baseline', flexWrap: 'wrap' }}>
      {r.ok ? <Badge tone="ok">réussi</Badge> : <Badge tone="bad">échec</Badge>}
      {r.ms !== undefined && <span className="muted small">{r.ms} ms</span>}
      {r.detail && <span>{r.detail}</span>}
      {r.error && <span className="mono small">{r.error}</span>}
    </div>
  )
}

function Check({ title, children, hint }: { title: string; children: ReactNode; hint?: ReactNode }) {
  return (
    <Panel title={title}>
      <div className="stack">
        {hint && <p className="muted small">{hint}</p>}
        {children}
      </div>
    </Panel>
  )
}

export default function DiagPage() {
  const s = useApi<any>('/api/diag')
  const creds = useApi<any[]>('/api/credentials')
  const wins = useApi<Paged<any>>('/api/machines?os=windows&per_page=500&sort=hostname')
  const [to, setTo] = useState('')
  const [smtp, setSmtp] = useState<any>(null)
  const [ldap, setLdap] = useState<any>(null)
  const [ldapUser, setLdapUser] = useState({ username: '', password: '' })
  const [rd, setRd] = useState<any>(null)
  const [snmp, setSnmp] = useState({ ip: '', credential_id: '', community: '' })
  const [snmpRes, setSnmpRes] = useState<any>(null)
  const [machine, setMachine] = useState('')
  const [winJob, setWinJob] = useState<any>(null)
  const a = useAction()
  const d = s.data

  return (
    <div className="page">
      <PageHeader title="Diagnostic" subtitle="Contrôles de terrain : e-mails, annuaire, prise en main, SNMP et postes Windows. Chaque test s’exécute à la demande." />
      <ErrorBox error={s.error} />
      <div className="grid-3">
        <Check title="E-mail (SMTP)" hint={d?.smtp?.host ? `Serveur ${d.smtp.host}:${d.smtp.port || 587}, expéditeur ${d.smtp.from || '—'}` : <>Aucun serveur SMTP : <Link to="/alerts?tab=smtp">configurer</Link>.</>}>
          <Field label="Destinataire du message de test">
            <Input type="email" value={to} onChange={(e) => setTo(e.target.value)} placeholder="vous@exemple.be" />
          </Field>
          <div className="row">
            <Button busy={a.busy} disabled={!to} onClick={() => a.run(async () => setSmtp(await api.post('/api/diag/smtp', { to })))}>
              Envoyer un e-mail de test
            </Button>
          </div>
          <Result r={smtp && { ...smtp, detail: smtp.ok ? 'Message remis au serveur SMTP : vérifiez la boîte de réception.' : '' }} />
        </Check>

        <Check title="Annuaire (LDAP / Active Directory)" hint={d?.ldap?.url ? `${d.ldap.url}${d.ldap.enabled ? '' : ' (désactivé)'}` : <>Annuaire non configuré : <Link to="/users">Utilisateurs</Link>.</>}>
          <Field label="Compte à vérifier (facultatif)" hint="Avec son mot de passe : groupes trouvés et rôle Régie qui en découlerait, sans ouvrir de session. Rien n’est enregistré.">
            <div className="row" style={{ gap: 6 }}>
              <Input placeholder="identifiant" autoComplete="off" value={ldapUser.username} onChange={(e) => setLdapUser({ ...ldapUser, username: e.target.value })} />
              <Input type="password" placeholder="mot de passe" autoComplete="new-password" value={ldapUser.password} onChange={(e) => setLdapUser({ ...ldapUser, password: e.target.value })} />
            </div>
          </Field>
          <div className="row">
            <Button
              busy={a.busy}
              disabled={!d?.ldap?.url || (!!ldapUser.username && !ldapUser.password)}
              onClick={() =>
                a.run(async () => {
                  setLdap(await api.post('/api/settings/ldap/test', ldapUser.username ? ldapUser : {}))
                  setLdapUser({ ...ldapUser, password: '' })
                })
              }
            >
              {ldapUser.username ? 'Vérifier le compte' : 'Tester la connexion'}
            </Button>
          </div>
          <Result r={ldap && { ...ldap, detail: ldap.ok ? (ldap.dn ? `${ldap.display_name || ldap.dn} → rôle ${ldap.role}${ldap.all_groups ? ' (tous les groupes)' : ''}` : 'Connexion et liaison du compte de service réussies.') : '' }} />
          {ldap?.member_of?.length > 0 && (
            <details>
              <summary className="small">{ldap.member_of.length} groupe(s) dans l’annuaire</summary>
              <ul className="small mono">
                {ldap.member_of.map((g: string) => (
                  <li key={g}>{g}</li>
                ))}
              </ul>
            </details>
          )}
        </Check>

        <Check title="Prise en main (RustDesk)" hint={d?.rustdesk?.id_server ? `Serveur ID ${d.rustdesk.id_server}, relais ${d.rustdesk.relay_server || 'identique'}` : <>Serveur RustDesk non configuré : <Link to="/remote">Prise en main</Link>.</>}>
          <div className="row">
            <Button busy={a.busy} disabled={!d?.rustdesk?.id_server} onClick={() => a.run(async () => setRd(await api.post('/api/diag/rustdesk', {})))}>
              Tester les ports depuis le serveur Régie
            </Button>
          </div>
          {rd && (
            <>
              <ul className="list-plain">
                {rd.ports.map((p: any) => (
                  <li key={p.port}>
                    <span>
                      <span className="mono">{p.host}:{p.port}</span> <span className="muted small">{p.role}</span>
                    </span>
                    <Result r={p} />
                  </li>
                ))}
              </ul>
              {!rd.key && <Notice tone="warn">Clé publique du serveur RustDesk absente : les postes ne pourront pas s’y connecter.</Notice>}
              <p className="muted small">{rd.note}</p>
            </>
          )}
        </Check>

        <Check title="SNMP" hint="Lit sysDescr et sysName d’un équipement (UDP 161).">
          <Field label="Adresse IP">
            <Input value={snmp.ip} onChange={(e) => setSnmp({ ...snmp, ip: e.target.value })} placeholder="192.168.1.1" />
          </Field>
          <Field label="Identifiant">
            <Select
              value={snmp.credential_id}
              onChange={(e) => setSnmp({ ...snmp, credential_id: e.target.value })}
              options={[{ value: '', label: 'Communauté v2c saisie ci-dessous' }, ...(creds.data ?? []).filter((c) => c.kind === 'snmp').map((c) => ({ value: c.id, label: c.name }))]}
            />
          </Field>
          {!snmp.credential_id && (
            <Field label="Communauté" hint="« public » si vide. Non enregistrée.">
              <Input type="password" autoComplete="off" value={snmp.community} onChange={(e) => setSnmp({ ...snmp, community: e.target.value })} />
            </Field>
          )}
          <div className="row">
            <Button busy={a.busy} disabled={!snmp.ip} onClick={() => a.run(async () => setSnmpRes(await api.post('/api/diag/snmp', snmp)))}>
              Interroger
            </Button>
          </div>
          <Result r={snmpRes && { ...snmpRes, detail: snmpRes.ok ? `${snmpRes.sys_name || '(sans nom)'} — ${snmpRes.sys_descr} — ${snmpRes.interfaces} interface(s)` : '' }} />
        </Check>

        <Check title="Poste Windows" hint="winget pour le compte SYSTEM, session utilisateur, RustDesk et BitLocker, par un script en lecture seule.">
          <Field label="Machine">
            <Select
              value={machine}
              onChange={(e) => setMachine(e.target.value)}
              options={[{ value: '', label: 'Choisir…' }, ...(wins.data?.items ?? []).map((m) => ({ value: m.id, label: `${m.hostname}${m.online ? '' : ' (hors ligne)'}` }))]}
            />
          </Field>
          <div className="row">
            <Button busy={a.busy} disabled={!machine} onClick={() => a.run(async () => setWinJob(await api.post<any>('/api/diag/windows', { machine_id: machine })))}>
              Lancer le contrôle
            </Button>
          </div>
          {winJob && (
            <Notice tone="ok">
              Contrôle envoyé. <Link to={`/jobs/${winJob.job_id}`}>Voir le résultat dans le job</Link>. Mises à jour winget déjà remontées : {winJob.winget_system} pour la machine, {winJob.winget_user} pour le profil de l’utilisateur.
            </Notice>
          )}
        </Check>
      </div>
      <p className="muted small">La liste complète des vérifications de terrain de la 1.5 figure dans docs/validation-terrain.md.</p>
    </div>
  )
}
