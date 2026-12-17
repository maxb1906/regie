import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { Button, Check, ErrorBox, Field, Input, Loading, Notice, PageHeader, Panel, Select, useAction } from '@/components/ui'

const claudeModels = ['claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5']

export default function SettingsPage() {
  const r = useApi<any>('/api/assistant/settings')
  const [f, setF] = useState<any>(null)
  const [key, setKey] = useState('')
  const [clearKey, setClearKey] = useState(false)
  const [test, setTest] = useState<any>(null)
  const save = useAction()
  const probe = useAction()
  useEffect(() => {
    if (r.data && !f) setF({ enabled: r.data.enabled, provider: r.data.provider || 'ollama', url: r.data.url, model: r.data.model })
  }, [r.data, f])
  if (r.error) return <ErrorBox error={r.error} />
  if (!r.data || !f) return <Loading />
  const provs: any[] = r.data.providers
  const prov = provs.find((p) => p.id === f.provider) ?? provs[0]
  const keyed = f.provider === r.data.provider && r.data.has_key
  const needsKey = f.provider === 'anthropic' || f.provider === 'openai'

  const doSave = () =>
    save.run(async () => {
      await api.put('/api/assistant/settings', { ...f, key, clear_key: clearKey })
      setKey('')
      setClearKey(false)
      setTest(null)
      r.reload()
    }, 'Réglage enregistré')
  const doTest = () =>
    probe.run(async () => {
      setTest(await api.post('/api/assistant/test', {}))
    })

  return (
    <>
      <PageHeader title="Assistant IA" subtitle="Résumé et catégorie de ticket, brouillon de réponse, génération de script" />
      <Panel title="Fournisseur">
        <div className="form">
          <Check label="Activer l’assistant" checked={f.enabled} onChange={(enabled) => setF({ ...f, enabled })} hint="Désactivé, aucun panneau n’apparaît et rien n’est envoyé." />
          <Field label="Fournisseur">
            <Select value={f.provider} onChange={(e) => setF({ ...f, provider: e.target.value })} options={provs.map((p) => ({ value: p.id, label: p.label }))} />
          </Field>
          <Field label="Adresse" hint={f.provider === 'anthropic' ? 'Laisser vide pour l’API d’Anthropic.' : f.provider === 'openai_compat' ? 'Adresse de base, ex. http://serveur:1234/v1' : undefined}>
            <Input value={f.url} onChange={(e) => setF({ ...f, url: e.target.value })} placeholder={prov.default_url || 'https://…'} />
          </Field>
          <Field label="Modèle" hint={prov.default_model ? `Par défaut : ${prov.default_model}` : undefined}>
            <Input value={f.model} list={f.provider === 'anthropic' ? 'assistant-claude-models' : undefined} onChange={(e) => setF({ ...f, model: e.target.value })} placeholder={prov.default_model} />
            <datalist id="assistant-claude-models">
              {claudeModels.map((m) => (
                <option key={m} value={m} />
              ))}
            </datalist>
          </Field>
          {f.provider !== 'ollama' && (
            <Field label="Clé d’API" hint={needsKey ? 'Chiffrée en base, jamais réaffichée.' : 'Facultative pour un serveur compatible OpenAI.'}>
              <Input type="password" autoComplete="new-password" value={key} onChange={(e) => setKey(e.target.value)} placeholder={keyed ? '•••••••• (enregistrée, laisser vide pour la garder)' : ''} />
            </Field>
          )}
          {keyed && f.provider !== 'ollama' && <Check label="Effacer la clé enregistrée" checked={clearKey} onChange={setClearKey} />}
        </div>
        <Notice tone={f.provider === 'ollama' ? 'info' : 'warn'}>
          {f.provider === 'ollama'
            ? 'Avec Ollama, les données restent sur le serveur indiqué.'
            : 'Les données partent chez le fournisseur choisi : description et fil du ticket (notes internes comprises) pour le résumé, la catégorie et le brouillon ; description et script actuel pour la génération de script. Chaque appel est inscrit au journal d’audit, sans son contenu.'}
        </Notice>
        <div className="row" style={{ marginTop: 12 }}>
          <Button variant="primary" busy={save.busy} onClick={doSave}>
            Enregistrer
          </Button>
          <Button icon="play" busy={probe.busy} disabled={!r.data.enabled} onClick={doTest}>
            Tester
          </Button>
          {!r.data.enabled && <span className="muted small">Enregistrez l’assistant activé pour le tester.</span>}
        </div>
        {test && (
          <div style={{ marginTop: 12 }}>
            {test.ok ? (
              <Notice tone="ok">
                Réponse reçue en {(test.ms / 1000).toFixed(1)} s : « {test.reply} »
              </Notice>
            ) : (
              <Notice tone="bad">Échec : {test.error}</Notice>
            )}
          </div>
        )}
      </Panel>
    </>
  )
}
