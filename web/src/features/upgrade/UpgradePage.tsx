import { useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { Badge, Button, Check, Confirm, ErrorBox, Field, Input, KV, Loading, Notice, PageHeader, Panel, useAction } from '@/components/ui'

const steps = ['Téléchargement', 'Vérification', 'Extraction', 'Installation', 'Terminé']

function Progress({ d, onDone }: { d: any; onDone: () => void }) {
  const s = d.status
  const target = s?.version ?? d.latest?.version
  const finished = target && d.current === target
  const failed = s?.state === 'failed'
  const doneOnce = useRef(false)
  useEffect(() => {
    if (finished && !doneOnce.current) {
      doneOnce.current = true
      onDone()
    }
  }, [finished, onDone])
  if (finished)
    return (
      <Notice tone="ok">
        Régie {target} est en service. <button className="link" onClick={() => window.location.reload()}>Recharger la console</button> pour utiliser la nouvelle interface.
      </Notice>
    )
  if (failed)
    return (
      <div className="stack">
        <Notice tone="bad">
          Mise à jour vers {s.version} échouée à l’étape « {s.step} » : {s.message}
        </Notice>
        {s.log && <pre className="log-box">{s.log}</pre>}
      </div>
    )
  const current = d.downloading ? 'Téléchargement' : s?.step === 'En attente' ? 'Vérification' : (s?.step ?? 'Téléchargement')
  const idx = Math.max(0, steps.indexOf(current))
  return (
    <div className="stack">
      <ol className="upgrade-steps">
        {steps.map((st, i) => (
          <li key={st} className={i < idx ? 'done' : i === idx ? 'current' : ''}>
            {st}
          </li>
        ))}
      </ol>
      <p className="muted">
        {d.downloading ? d.progress : s?.message}
        {current === 'Installation' && ' La console sera indisponible une à deux minutes pendant le redémarrage : cette page se rafraîchit seule.'}
      </p>
    </div>
  )
}

function Source({ d, onSaved }: { d: any; onSaved: () => void }) {
  const [v, setV] = useState({ ...d.settings, token: '' })
  const { run, busy } = useAction()
  return (
    <Panel title="Source des versions">
      <form
        className="stack"
        onSubmit={(e) => {
          e.preventDefault()
          run(() => api.put('/api/upgrade/settings', { repo: v.repo, auto_check: v.auto_check, include_prereleases: v.include_prereleases, ...(v.token ? { token: v.token } : {}) }), 'Réglages enregistrés').then((r) => {
            if (r) {
              setV({ ...v, token: '' })
              onSaved()
            }
          })
        }}
      >
        <div className="form-grid">
          <Field label="Dépôt GitHub" hint="propriétaire/nom">
            <Input value={v.repo} onChange={(e) => setV({ ...v, repo: e.target.value })} />
          </Field>
          <Field
            label={
              <>
                Jeton d’accès {d.token_set ? <Badge tone="ok">enregistré</Badge> : <Badge tone="info">facultatif</Badge>}
              </>
            }
            hint="Inutile pour le dépôt public de Régie. Seulement pour un dépôt privé (fork) : jeton à granularité fine, « Contents : read-only » sur ce seul dépôt. Stocké chiffré, jamais réaffiché."
          >
            <Input type="password" autoComplete="off" placeholder={d.token_set ? 'Laisser vide pour conserver' : 'github_pat_…'} value={v.token} onChange={(e) => setV({ ...v, token: e.target.value })} />
          </Field>
        </div>
        <Check label="Vérifier automatiquement toutes les 6 heures" checked={v.auto_check} onChange={(x) => setV({ ...v, auto_check: x })} />
        <Check label="Proposer aussi les préversions (rc, bêta)" checked={v.include_prereleases} onChange={(x) => setV({ ...v, include_prereleases: x })} />
        <div className="row">
          <Button type="submit" variant="primary" busy={busy}>
            Enregistrer
          </Button>
          {d.token_set && (
            <Button
              variant="ghost"
              busy={busy}
              onClick={() => run(() => api.put('/api/upgrade/settings', { repo: v.repo, auto_check: v.auto_check, include_prereleases: v.include_prereleases, clear_token: true }), 'Jeton supprimé').then((r) => r && onSaved())}
            >
              Supprimer le jeton
            </Button>
          )}
          <a className="link small" href="https://github.com/settings/personal-access-tokens/new" target="_blank" rel="noreferrer">
            Créer un jeton sur GitHub
          </a>
        </div>
      </form>
    </Panel>
  )
}

export default function UpgradePage() {
  const [following, setFollowing] = useState(false)
  const r = useApi<any>('/api/upgrade', { interval: following ? 3000 : 0 })
  const [confirm, setConfirm] = useState(false)
  const { run, busy } = useAction()
  const d = r.data
  const active = d && (d.downloading || d.pending || ['queued', 'running'].includes(d.status?.state))
  useEffect(() => {
    if (active) setFollowing(true)
  }, [active])
  if (!d && r.loading) return <Loading />
  if (!d)
    return (
      <div className="page">
        <PageHeader title="Mise à jour de Régie" />
        {following ? <Notice tone="info">Redémarrage du serveur en cours…</Notice> : <ErrorBox error={r.error} onRetry={r.reload} />}
      </div>
    )
  const latest = d.latest
  const showProgress = following || active || (d.status && d.status.version === latest?.version && d.status.state === 'failed')
  return (
    <div className="page">
      <PageHeader
        title="Mise à jour de Régie"
        subtitle="Nouvelles versions publiées sur le dépôt, installées depuis la console après vérification de la signature de l’éditeur."
        actions={
          <Button icon="refresh" busy={busy} onClick={() => run(() => api.post('/api/upgrade/check'), 'Vérification terminée').then(r.reload)}>
            Vérifier maintenant
          </Button>
        }
      />
      <div className="grid-2">
        <Panel title="Version">
          <KV
            items={[
              ['Installée', <span className="mono">{d.current}</span>],
              ['Dernière publiée', latest ? <span className="mono">{latest.version}{latest.prerelease ? ' (préversion)' : ''}</span> : '—'],
              ['Publiée le', latest ? dateTime(latest.published_at) : '—'],
              ['Dernière vérification', d.last_check ? ago(d.last_check) : 'jamais'],
            ]}
          />
          {d.error && <Notice tone="bad">{d.error}</Notice>}
          {!d.error && latest && !d.update_available && !showProgress && <Notice tone="ok">Régie est à jour.</Notice>}
        </Panel>
        <Panel title={d.update_available ? `Régie ${latest.version} est disponible` : 'Notes de version'}>
          {latest ? (
            <div className="stack">
              <pre className="release-notes">{latest.notes || 'Pas de notes pour cette version.'}</pre>
              <a className="link small" href={latest.url} target="_blank" rel="noreferrer">
                Voir la version sur GitHub
              </a>
            </div>
          ) : (
            <p className="muted">Aucune version publiée trouvée.</p>
          )}
        </Panel>
      </div>

      {showProgress && (
        <Panel title="Avancement">
          <Progress d={d} onDone={() => setFollowing(false)} />
        </Panel>
      )}

      {d.update_available && !active && (
        <Panel title="Installer">
          <div className="stack">
            {!latest.signed || !latest.has_archive ? (
              <Notice tone="warn">Cette version n’a pas d’archive signée pour ce serveur ({d.arch}) : installation depuis la console impossible.</Notice>
            ) : !d.can_apply ? (
              <Notice tone="warn">{d.cannot_reason}</Notice>
            ) : (
              <>
                <p>
                  La mise à jour sauvegarde la base, remplace le serveur et les agents publiés, applique les migrations puis redémarre le service (une à deux minutes d’interruption de la console ;
                  les postes ne sont pas affectés et se mettent à jour d’eux-mêmes ensuite). En cas d’échec, la version {d.current} est remise en service.
                </p>
                <div>
                  <Button variant="primary" icon="download" onClick={() => setConfirm(true)}>
                    Mettre à jour vers {latest.version}
                  </Button>
                </div>
              </>
            )}
          </div>
        </Panel>
      )}

      <Source d={d} onSaved={r.reload} />

      {confirm && (
        <Confirm
          title={`Mettre à jour vers ${latest.version}`}
          confirmLabel="Lancer la mise à jour"
          typed={latest.version}
          onClose={() => setConfirm(false)}
          onConfirm={async () => {
            await api.post('/api/upgrade/apply', { version: latest.version })
            setFollowing(true)
            r.reload()
          }}
        >
          <p>La console sera indisponible pendant le redémarrage. Saisissez le numéro de version pour confirmer.</p>
        </Confirm>
      )}
    </div>
  )
}
