import { useState } from 'react'
import { api } from '@/lib/api'
import { Button, CopyText, ErrorBox, Field, Input, Notice, PageHeader, Panel, useToast } from '@/components/ui'
import { useAuth } from './auth'

/** Mon compte : mot de passe et double authentification (TOTP). */
export function Account({ forced }: { forced?: boolean }) {
  const { state, refresh, user } = useAuth()
  const toast = useToast()
  const totp = state.status === 'ready' && state.totpEnabled
  const [setup, setSetup] = useState<{ secret: string; qr_png: string } | null>(null)
  const [code, setCode] = useState('')
  const [codes, setCodes] = useState<string[] | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const [pw, setPw] = useState({ current: '', new: '', confirm: '' })
  const [pwError, setPwError] = useState<Error | null>(null)

  return (
    <div className="page narrow">
      <PageHeader title="Mon compte" subtitle={`${user?.display_name || user?.username} · rôle ${user?.role}`} />
      {forced && <Notice tone="warn">La double authentification est obligatoire. Configurez-la pour accéder à la console.</Notice>}

      <Panel title="Double authentification">
        {codes ? (
          <div className="stack">
            <Notice tone="warn">Conservez ces codes de secours dans votre gestionnaire de mots de passe. Chacun n’est utilisable qu’une fois ; ils ne seront plus affichés.</Notice>
            <CopyText text={codes.join('\n')} multiline />
            <Button
              variant="primary"
              onClick={() => {
                setCodes(null)
                refresh()
              }}
            >
              J’ai enregistré mes codes
            </Button>
          </div>
        ) : totp ? (
          <div className="stack">
            <p>La double authentification est active sur votre compte.</p>
            <div className="row">
              <Button
                onClick={async () => {
                  const r = await api.post('/api/auth/recovery-codes')
                  setCodes(r.recovery_codes)
                }}
              >
                Générer de nouveaux codes de secours
              </Button>
            </div>
          </div>
        ) : setup ? (
          <form
            className="stack"
            onSubmit={async (e) => {
              e.preventDefault()
              setError(null)
              try {
                const r = await api.post('/api/auth/totp/enable', { code: code.trim() })
                setCodes(r.recovery_codes)
                setSetup(null)
              } catch (err) {
                setError(err as Error)
              }
            }}
          >
            <p>Scannez ce code avec votre application (Aegis, Google Authenticator, Bitwarden…), puis saisissez le code affiché.</p>
            <img src={setup.qr_png} alt="QR code de configuration" width={200} height={200} className="qr" />
            <Field label="Clé (saisie manuelle)">
              <CopyText text={setup.secret} />
            </Field>
            <Field label="Code à 6 chiffres">
              <Input value={code} onChange={(e) => setCode(e.target.value)} inputMode="numeric" autoComplete="one-time-code" required />
            </Field>
            <ErrorBox error={error} />
            <div className="row">
              <Button variant="primary" type="submit">
                Activer
              </Button>
            </div>
          </form>
        ) : (
          <div className="stack">
            <p>Protégez votre compte avec un code à usage unique en plus du mot de passe.</p>
            <div className="row">
              <Button variant="primary" onClick={async () => setSetup(await api.post('/api/auth/totp/setup'))}>
                Configurer la double authentification
              </Button>
            </div>
          </div>
        )}
      </Panel>

      {!forced && (
        <Panel title="Mot de passe">
          <form
            className="form-grid"
            onSubmit={async (e) => {
              e.preventDefault()
              setPwError(null)
              if (pw.new !== pw.confirm) {
                setPwError(new Error('Les deux mots de passe ne correspondent pas'))
                return
              }
              try {
                await api.post('/api/auth/password', { current: pw.current, new: pw.new })
                setPw({ current: '', new: '', confirm: '' })
                toast('Mot de passe modifié')
              } catch (err) {
                setPwError(err as Error)
              }
            }}
          >
            <Field label="Mot de passe actuel">
              <Input type="password" value={pw.current} onChange={(e) => setPw({ ...pw, current: e.target.value })} autoComplete="current-password" required />
            </Field>
            <Field label="Nouveau mot de passe" hint="12 caractères minimum">
              <Input type="password" value={pw.new} onChange={(e) => setPw({ ...pw, new: e.target.value })} autoComplete="new-password" required minLength={12} />
            </Field>
            <Field label="Confirmation">
              <Input type="password" value={pw.confirm} onChange={(e) => setPw({ ...pw, confirm: e.target.value })} autoComplete="new-password" required />
            </Field>
            <ErrorBox error={pwError} />
            <div className="row">
              <Button variant="primary" type="submit">
                Changer le mot de passe
              </Button>
            </div>
          </form>
        </Panel>
      )}
    </div>
  )
}
