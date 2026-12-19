import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { CatalogForm, formError, formPayload } from '@/components/fields'
import { Button, ErrorBox, Loading, Panel, Select, useAction } from '@/components/ui'

export function CatalogList() {
  const r = useApi<any[]>('/api/portal/catalog')
  const groups = new Map<string, any[]>()
  for (const it of r.data ?? []) groups.set(it.category || 'Autres', [...(groups.get(it.category || 'Autres') ?? []), it])
  return (
    <div className="stack">
      <h1 className="portal-h1">Catalogue de services</h1>
      <p className="muted">Choisissez ce dont vous avez besoin. Certaines demandes passent par l’accord d’un responsable.</p>
      <ErrorBox error={r.error} />
      {r.loading && <Loading />}
      {!r.loading && (r.data ?? []).length === 0 && <p className="muted">Aucun service n’est proposé pour l’instant. Utilisez « Signaler un problème » pour écrire au support.</p>}
      {[...groups.entries()].map(([cat, items]) => (
        <section key={cat} className="stack">
          <h2 className="portal-h2">{cat}</h2>
          <div className="portal-grid">
            {items.map((it) => (
              <Link key={it.id} to={`/catalog/${it.id}`} className="portal-card">
                <strong>{it.name}</strong>
                <span className="muted small">{it.description}</span>
                {it.requires_approval && <span className="small">Soumis à approbation</span>}
              </Link>
            ))}
          </div>
        </section>
      ))}
    </div>
  )
}

export function CatalogOrder() {
  const { id } = useParams()
  const nav = useNavigate()
  const r = useApi<any>(`/api/portal/catalog/${id}`)
  const cis = useApi<any[]>('/api/portal/cis')
  const [data, setData] = useState<Record<string, any>>({})
  const { run, busy } = useAction()
  if (r.loading) return <Loading />
  if (r.error || !r.data) return <ErrorBox error={r.error} />
  const it = r.data
  const mine = (cis.data ?? []).filter((c) => c.primary && c.agent)
  const problem = formError(it.form ?? [], data)
  return (
    <div className="stack portal-narrow">
      <Link className="link small" to="/catalog">
        ← Catalogue
      </Link>
      <h1 className="portal-h1">{it.name}</h1>
      {it.description && <p>{it.description}</p>}
      <Panel>
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault()
            run(() => api.post(`/api/portal/catalog/${it.id}/order`, { form_data: formPayload(it.form ?? [], data) }), 'Votre demande est enregistrée').then((t: any) => t && nav(`/tickets/${t.id}`))
          }}
        >
          <CatalogForm
            form={it.form ?? []}
            data={data}
            onChange={setData}
            extra={{
              my_machine: (v, set) => (
                <Select
                  value={v ?? ''}
                  onChange={(e) => set(e.target.value)}
                  options={[{ value: '', label: mine.length ? '—' : 'Aucun poste enregistré à votre nom' }, ...mine.map((c) => ({ value: c.id, label: `${c.name}${c.model ? ` (${c.model})` : ''}` }))]}
                />
              ),
            }}
          />
          {it.requires_approval && <p className="muted small">Cette demande sera transmise à un responsable pour accord. Vous serez prévenu par e-mail.</p>}
          <div className="row">
            <Button variant="primary" type="submit" busy={busy} disabled={!!problem} title={problem || undefined}>
              Envoyer la demande
            </Button>
            <Link className="link" to="/catalog">
              Annuler
            </Link>
          </div>
        </form>
      </Panel>
    </div>
  )
}
