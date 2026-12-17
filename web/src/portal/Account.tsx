import { useState } from 'react'
import { api } from '@/lib/api'
import { Button, ErrorBox, Field, Input, Notice, Panel, useAction } from '@/components/ui'
import type { PortalMe } from './PortalApp'

function Password() {
  const [v, setV] = useState({ current: '', new: '', confirm: '' })
  const [err, setErr] = useState<Error | null>(null)
  const { run, busy } = useAction()
  return (
    <Panel title="Mot de passe">
      <form
        className="stack"
        onSubmit={(e) => {
          e.preventDefault()
          if (v.new !== v.confirm) return setErr(new Error('Les deux mots de passe diffèrent'))
          setErr(null)
          run(() => api.post('/api/portal/password', { current: v.current, new: v.new }), 'Mot de passe modifié').then((r) => r && setV({ current: '', new: '', confirm: '' }))
        }}
      >
        <Field label="Mot de passe actuel">
          <Input type="password" autoComplete="current-password" value={v.current} onChange={(e) => setV({ ...v, current: e.target.value })} />
        </Field>
        <Field label="Nouveau mot de passe" hint="12 caractères minimum, trois types de caractères">
          <Input type="password" autoComplete="new-password" value={v.new} onChange={(e) => setV({ ...v, new: e.target.value })} />
        </Field>
        <Field label="Confirmation">
          <Input type="password" autoComplete="new-password" value={v.confirm} onChange={(e) => setV({ ...v, confirm: e.target.value })} />
        </Field>
        <ErrorBox error={err} />
        <div>
          <Button variant="primary" type="submit" busy={busy} disabled={!v.current || v.new.length < 12}>
            Modifier
          </Button>
        </div>
      </form>
    </Panel>
  )
}

function TOTP({ me, onChange }: { me: PortalMe; onChange: () => void }) {
  const [setup, setSetup] = useState<{ secret: string; qr: string } | null>(null)
  const [code, setCode] = useState('')
  const [pw, setPw] = useState('')
  const { run, busy } = useAction()
  if (me.contact.totp_enabled)
    return (
      <Panel title="Double authentification">
        <div className="stack">
          <p>Activée : un code de votre application vous est demandé à chaque connexion.</p>
          {!me.mfa_setup_required && (
            <form
              className="row"
              onSubmit={(e) => {
                e.preventDefault()
                run(() => api.post('/api/portal/totp/disable', { password: pw }), 'Double authentification désactivée').then((r) => r && onChange())
              }}
            >
              <Input type="password" placeholder="Mot de passe pour confirmer" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="current-password" style={{ maxWidth: 260 }} />
              <Button type="submit" variant="danger" busy={busy} disabled={!pw}>
                Désactiver
              </Button>
            </form>
          )}
        </div>
      </Panel>
    )
  return (
    <Panel title="Double authentification">
      {!setup ? (
        <div className="stack">
          <p>Protégez votre compte avec une application d’authentification (Microsoft Authenticator, Google Authenticator, Aegis…).</p>
          <div>
            <Button variant="primary" busy={busy} onClick={() => run(() => api.post('/api/portal/totp/setup')).then((r: any) => r && setSetup(r))}>
              Activer
            </Button>
          </div>
        </div>
      ) : (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault()
            run(() => api.post('/api/portal/totp/enable', { code }), 'Double authentification activée').then((r) => r && onChange())
          }}
        >
          <p>Scannez ce code avec votre application, puis saisissez le code à 6 chiffres affiché.</p>
          <img src={setup.qr} alt="QR code d’activation" width={200} height={200} className="qr" />
          <p className="muted small">
            Saisie manuelle : <span className="mono">{setup.secret}</span>
          </p>
          <Field label="Code">
            <Input inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, '').slice(0, 6))} style={{ maxWidth: 160 }} />
          </Field>
          <div>
            <Button type="submit" variant="primary" busy={busy} disabled={code.length !== 6}>
              Confirmer
            </Button>
          </div>
        </form>
      )}
    </Panel>
  )
}

export function Account({ me, forced, onChange }: { me: PortalMe; forced?: boolean; onChange: () => void }) {
  return (
    <div className="stack portal-narrow">
      <h1 className="portal-h1">Mon compte</h1>
      {forced && <Notice tone="warn">Votre organisation exige la double authentification. Activez-la pour accéder au portail.</Notice>}
      <p className="muted">
        {me.contact.name} · {me.contact.email}
      </p>
      <TOTP me={me} onChange={onChange} />
      <Password />
    </div>
  )
}
