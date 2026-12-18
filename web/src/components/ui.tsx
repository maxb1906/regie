import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
  type ButtonHTMLAttributes,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from 'react'
import { Link } from 'react-router-dom'
import { Icon, type IconName } from './Icon'

// ---------- Boutons ----------

type Variant = 'primary' | 'default' | 'danger' | 'ghost'

export function Button({
  variant = 'default',
  icon,
  busy,
  children,
  className = '',
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: Variant; icon?: IconName; busy?: boolean }) {
  return (
    <button className={`btn btn-${variant} ${className}`} disabled={busy || rest.disabled} {...rest}>
      {busy ? <span className="spinner" aria-hidden /> : icon ? <Icon name={icon} size={16} /> : null}
      {children && <span>{children}</span>}
    </button>
  )
}

export function IconButton({ icon, label, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { icon: IconName; label: string }) {
  return (
    <button className="icon-btn" aria-label={label} title={label} {...rest}>
      <Icon name={icon} size={17} />
    </button>
  )
}

// ---------- Statuts ----------

export type Tone = 'ok' | 'warn' | 'bad' | 'info' | 'muted'

export function Badge({ tone = 'muted', children }: { tone?: Tone; children: ReactNode }) {
  return <span className={`badge badge-${tone}`}>{children}</span>
}

export function Dot({ tone, label }: { tone: Tone; label?: string }) {
  return (
    <span className="dot-wrap">
      <span className={`dot dot-${tone}`} aria-hidden />
      {label && <span>{label}</span>}
    </span>
  )
}

export function OnlineDot({ online }: { online: boolean }) {
  return <Dot tone={online ? 'ok' : 'muted'} label={online ? 'En ligne' : 'Hors ligne'} />
}

const jobTones: Record<string, [Tone, string]> = {
  pending: ['muted', 'En attente'],
  sent: ['info', 'Envoyé'],
  running: ['info', 'En cours'],
  success: ['ok', 'Réussi'],
  failed: ['bad', 'Échec'],
  timeout: ['bad', 'Délai dépassé'],
  cancelled: ['muted', 'Annulé'],
  expired: ['muted', 'Expiré'],
  partial: ['warn', 'Partiel'],
}

export function JobStatus({ status }: { status: string }) {
  const [tone, label] = jobTones[status] ?? ['muted', status]
  return <Badge tone={tone}>{label}</Badge>
}

export function Meter({ value, warn = 80, bad = 90, higherIsBetter }: { value?: number | null; warn?: number; bad?: number; higherIsBetter?: boolean }) {
  if (value == null) return <span className="muted">—</span>
  const tone = higherIsBetter ? (value < 50 ? 'bad' : value < 90 ? 'warn' : 'ok') : value >= bad ? 'bad' : value >= warn ? 'warn' : 'ok'
  return (
    <span className="meter" title={`${Math.round(value)} %`}>
      <span className="meter-track">
        <span className={`meter-bar meter-${tone}`} style={{ width: `${Math.min(100, Math.max(2, value))}%` }} />
      </span>
      <span className="meter-val">{Math.round(value)} %</span>
    </span>
  )
}

// ---------- Mise en page ----------

export function PageHeader({ title, subtitle, actions }: { title: ReactNode; subtitle?: ReactNode; actions?: ReactNode }) {
  return (
    <header className="page-header">
      <div>
        <h1>{title}</h1>
        {subtitle && <p className="page-sub">{subtitle}</p>}
      </div>
      {actions && <div className="page-actions">{actions}</div>}
    </header>
  )
}

export function Panel({ title, actions, children, className = '', flush }: { title?: ReactNode; actions?: ReactNode; children: ReactNode; className?: string; flush?: boolean }) {
  return (
    <section className={`panel ${flush ? 'panel-flush' : ''} ${className}`}>
      {(title || actions) && (
        <div className="panel-head">
          {title && <h2>{title}</h2>}
          {actions && <div className="panel-actions">{actions}</div>}
        </div>
      )}
      <div className="panel-body">{children}</div>
    </section>
  )
}

export function Empty({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="empty">
      <p className="empty-title">{title}</p>
      {children && <p className="muted">{children}</p>}
      {action}
    </div>
  )
}

export function ErrorBox({ error, onRetry }: { error: Error | null | undefined; onRetry?: () => void }) {
  if (!error) return null
  return (
    <div className="alert alert-bad" role="alert">
      <span>{error.message}</span>
      {onRetry && (
        <Button variant="ghost" onClick={onRetry}>
          Réessayer
        </Button>
      )}
    </div>
  )
}

export function Notice({ tone = 'info', children }: { tone?: Tone; children: ReactNode }) {
  return <div className={`alert alert-${tone}`}>{children}</div>
}

export function Loading({ label = 'Chargement…' }: { label?: string }) {
  return (
    <div className="loading">
      <span className="spinner" /> {label}
    </div>
  )
}

export function Tabs<T extends string>({ tabs, value, onChange }: { tabs: { id: T; label: ReactNode }[]; value: T; onChange: (v: T) => void }) {
  return (
    <div className="tabs" role="tablist">
      {tabs.map((t) => (
        <button key={t.id} role="tab" aria-selected={t.id === value} className={t.id === value ? 'tab active' : 'tab'} onClick={() => onChange(t.id)}>
          {t.label}
        </button>
      ))}
    </div>
  )
}

export function KV({ items }: { items: [ReactNode, ReactNode][] }) {
  return (
    <dl className="kv">
      {items.map(([k, v], i) => (
        <div key={i} className="kv-row">
          <dt>{k}</dt>
          <dd>{v ?? '—'}</dd>
        </div>
      ))}
    </dl>
  )
}

export function CopyText({ text, multiline }: { text: string; multiline?: boolean }) {
  const toast = useToast()
  return (
    <div className={`copy ${multiline ? 'copy-multi' : ''}`}>
      <code>{text}</code>
      <IconButton
        icon="copy"
        label="Copier"
        onClick={() => {
          navigator.clipboard.writeText(text).then(() => toast('Copié dans le presse-papiers'))
        }}
      />
    </div>
  )
}

// ---------- Formulaires ----------

export function Field({ label, hint, error, children, wide }: { label: ReactNode; hint?: ReactNode; error?: string; children: ReactNode; wide?: boolean }) {
  return (
    <label className={`field ${wide ? 'field-wide' : ''}`}>
      <span className="field-label">{label}</span>
      {children}
      {hint && !error && <span className="field-hint">{hint}</span>}
      {error && <span className="field-error">{error}</span>}
    </label>
  )
}

export function Input(props: InputHTMLAttributes<HTMLInputElement>) {
  return <input className="input" {...props} />
}

export function Textarea(props: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea className="input textarea" {...props} />
}

export function Select({ options, ...rest }: SelectHTMLAttributes<HTMLSelectElement> & { options: { value: string; label: string }[] }) {
  return (
    <select className="input select" {...rest}>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  )
}

export function Check({ label, checked, onChange, hint }: { label: ReactNode; checked: boolean; onChange: (v: boolean) => void; hint?: ReactNode }) {
  const id = useId()
  return (
    <div className="check">
      <input id={id} type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <label htmlFor={id}>
        {label}
        {hint && <span className="field-hint">{hint}</span>}
      </label>
    </div>
  )
}

export function SearchBox({ value, onChange, placeholder = 'Rechercher…' }: { value: string; onChange: (v: string) => void; placeholder?: string }) {
  return (
    <div className="search">
      <Icon name="search" size={16} />
      <input type="search" value={value} placeholder={placeholder} onChange={(e) => onChange(e.target.value)} aria-label={placeholder} />
    </div>
  )
}

// ---------- Fenêtres ----------

export function Modal({
  title,
  onClose,
  children,
  footer,
  size = 'md',
}: {
  title: ReactNode
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
  size?: 'sm' | 'md' | 'lg' | 'xl'
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = ref.current
    if (d && !d.open) d.showModal()
    return () => d?.close()
  }, [])
  return (
    <dialog
      ref={ref}
      className={`modal modal-${size}`}
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
    >
      <div className="modal-head">
        <h2>{title}</h2>
        <IconButton icon="close" label="Fermer" onClick={onClose} />
      </div>
      <div className="modal-body">{children}</div>
      {footer && <div className="modal-foot">{footer}</div>}
    </dialog>
  )
}

/** Confirmation d'action sensible : saisie du mot attendu si `typed` est fourni. */
export function Confirm({
  title,
  children,
  confirmLabel,
  danger,
  typed,
  onConfirm,
  onClose,
}: {
  title: string
  children: ReactNode
  confirmLabel: string
  danger?: boolean
  typed?: string
  onConfirm: () => Promise<unknown> | void
  onClose: () => void
}) {
  const [value, setValue] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Error | null>(null)
  const ok = !typed || value.trim() === typed
  return (
    <Modal
      title={title}
      onClose={onClose}
      size="sm"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant={danger ? 'danger' : 'primary'}
            disabled={!ok}
            busy={busy}
            onClick={async () => {
              setBusy(true)
              setError(null)
              try {
                await onConfirm()
                onClose()
              } catch (e) {
                setError(e as Error)
              } finally {
                setBusy(false)
              }
            }}
          >
            {confirmLabel}
          </Button>
        </>
      }
    >
      <div className="stack">
        <div>{children}</div>
        {typed && (
          <Field label={`Saisissez « ${typed} » pour confirmer`}>
            <Input value={value} onChange={(e) => setValue(e.target.value)} autoFocus />
          </Field>
        )}
        <ErrorBox error={error} />
      </div>
    </Modal>
  )
}

// ---------- Notifications ----------

type Toast = { id: number; text: string; tone: Tone }
const ToastCtx = createContext<(text: string, tone?: Tone) => void>(() => {})

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([])
  const push = useCallback((text: string, tone: Tone = 'ok') => {
    const id = Date.now() + Math.random()
    setToasts((t) => [...t, { id, text, tone }])
    window.setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), tone === 'bad' ? 8000 : 4000)
  }, [])
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div className="toasts" role="status" aria-live="polite">
        {toasts.map((t) => (
          <div key={t.id} className={`toast toast-${t.tone}`}>
            {t.text}
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  )
}

export function useToast() {
  return useContext(ToastCtx)
}

/** Exécute une action asynchrone avec notification d'erreur. */
export function useAction() {
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const run = useCallback(
    async <T,>(fn: () => Promise<T>, success?: string): Promise<T | undefined> => {
      setBusy(true)
      try {
        const r = await fn()
        if (success) toast(success)
        return r
      } catch (e) {
        toast((e as Error).message, 'bad')
        return undefined
      } finally {
        setBusy(false)
      }
    },
    [toast],
  )
  return { busy, run }
}

// ---------- Tiroir latéral (1.5.1) ----------

/**
 * Panneau qui glisse depuis la droite pour consulter un élément sans quitter la
 * liste : la liste reste utilisable (cliquer une autre ligne remplace le
 * contenu). Échap ferme le tiroir.
 */
export function Drawer({ title, subtitle, href, onClose, children, footer }: {
  title: ReactNode
  subtitle?: ReactNode
  /** Adresse de la fiche complète. */
  href?: string
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
}) {
  const ref = useRef<HTMLElement>(null)
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !document.querySelector('dialog[open]')) onClose()
    }
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [onClose])
  useEffect(() => {
    ref.current?.focus()
  }, [])
  return (
    <aside className="drawer" role="complementary" aria-label="Aperçu" ref={ref} tabIndex={-1}>
      <div className="drawer-head">
        <div className="drawer-title">
          <h2>{title}</h2>
          {subtitle && <div className="drawer-sub">{subtitle}</div>}
        </div>
        {href && (
          <Link className="icon-btn" to={href} title="Ouvrir la fiche complète" aria-label="Ouvrir la fiche complète">
            <Icon name="open" size={17} />
          </Link>
        )}
        <IconButton icon="close" label="Fermer l’aperçu" onClick={onClose} />
      </div>
      <div className="drawer-body">{children}</div>
      {footer && <div className="drawer-foot">{footer}</div>}
    </aside>
  )
}

/** Valeur copiable d'un clic (IP, MAC, numéro de série…), en police à chasse fixe. */
export function Copyable({ text, children }: { text: string; children?: ReactNode }) {
  const toast = useToast()
  if (!text) return null
  return (
    <span className="copyable">
      <span className="mono">{children ?? text}</span>
      <button
        type="button"
        className="copy-btn"
        aria-label={`Copier ${text}`}
        title="Copier"
        onClick={(e) => {
          e.stopPropagation()
          navigator.clipboard.writeText(text).then(() => toast(`${text} copié`))
        }}
      >
        <Icon name="copy" size={13} />
      </button>
    </span>
  )
}

/** Filtres actifs en pilules, chacune retirable d'un clic. */
export function FilterPills({ items, onClear }: { items: { key: string; label: ReactNode; onRemove: () => void }[]; onClear?: () => void }) {
  if (!items.length) return null
  return (
    <div className="pills" aria-label="Filtres actifs">
      {items.map((i) => (
        <span key={i.key} className="pill">
          {i.label}
          <button type="button" aria-label="Retirer le filtre" onClick={i.onRemove}>
            <Icon name="close" size={12} />
          </button>
        </span>
      ))}
      {onClear && items.length > 1 && (
        <button type="button" className="link-btn small" onClick={onClear}>
          Tout effacer
        </button>
      )}
    </div>
  )
}
