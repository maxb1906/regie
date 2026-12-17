import { useState } from 'react'
import { api } from '@/lib/api'
import { useAuth } from '@/app/auth'
import { Button, Check, Field, Modal, Notice, Textarea, useAction } from '@/components/ui'
import { Destination, useAssistant } from './common'

/** Bouton « Générer avec l'IA » de l'éditeur de scripts : le résultat remplace le contenu en brouillon, jamais exécuté. */
export function ScriptAssist({ language, current, onScript }: { language: string; current: string; onScript: (s: string) => void }) {
  const status = useAssistant()
  const { can } = useAuth()
  const [open, setOpen] = useState(false)
  const [description, setDescription] = useState('')
  const [modify, setModify] = useState(false)
  const { run, busy } = useAction()
  if (!status?.enabled || !can('scripts.write')) return null
  const generate = () =>
    run(async () => {
      const r = await api.post<any>('/api/assistant/script', { language, description, current: modify ? current : '' })
      onScript(r.script)
      setOpen(false)
    }, 'Script généré : relisez-le avant de l’enregistrer')
  return (
    <>
      <Button
        icon="sparkle"
        variant="ghost"
        onClick={() => {
          setModify(!!current.trim())
          setOpen(true)
        }}
      >
        Générer avec l’IA
      </Button>
      {open && (
        <Modal
          title="Générer un script"
          onClose={() => setOpen(false)}
          footer={
            <>
              <Button onClick={() => setOpen(false)}>Annuler</Button>
              <Button variant="primary" icon="sparkle" busy={busy} disabled={!description.trim()} onClick={generate}>
                Générer
              </Button>
            </>
          }
        >
          <div className="stack">
            <Destination status={status} />
            <Field label={`Ce que doit faire le script (${language})`}>
              <Textarea rows={5} value={description} maxLength={4000} autoFocus onChange={(e) => setDescription(e.target.value)} placeholder="Ex. : vider le cache de Teams pour tous les profils et redémarrer l’application" />
            </Field>
            {current.trim() && <Check label="Modifier le script actuel (il est envoyé avec la demande)" checked={modify} onChange={setModify} />}
            <Notice tone="warn">Le script proposé remplace le contenu de l’éditeur. Il n’est jamais exécuté automatiquement : relisez-le et testez-le sur une machine avant de l’utiliser.</Notice>
          </div>
        </Modal>
      )}
    </>
  )
}
