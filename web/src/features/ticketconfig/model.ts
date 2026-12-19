// Modèle de la configuration du ticketing : miroir de
// server/internal/features/ticketconfig/model.go.
import type { Cond } from '@/lib/cond'
import type { CustomField, FieldSection } from '@/lib/forms'

export interface Item { key: string; label: string; archived?: boolean; replaced_by?: string }

export interface Variant { key: string; label: string; description?: string; color?: string; workflow: string; template_only?: boolean }
export interface TicketTypeDef extends Item {
  plural?: string
  description?: string
  prefix: string
  format: string
  yearly_reset?: boolean
  icon?: string
  color?: string
  workflow?: string
  variants?: Variant[]
  default_variant?: string
  active: boolean
  portal?: boolean
  portal_form?: boolean
  planned?: boolean
  calendar?: string
}
export interface TypesDoc { types: TicketTypeDef[]; integrations: Record<string, string> }

export interface Approver { kind: string; value?: string }
export interface ApprovalStep { label: string; approvers: Approver[]; rule: string; quorum?: number; veto?: boolean; timeout_hours?: number; on_timeout?: string }
export interface Approval { steps: ApprovalStep[]; approved_to?: string; rejected_to?: string }

export interface Action {
  kind: string
  field?: string
  value?: any
  template?: string
  to?: string[]
  title?: string
  body?: string
  type?: string
  variant?: string
  queue?: string
  ref?: string
  approval?: Approval
}

export interface Status {
  key: string
  label: string
  public?: string
  category: string
  purpose?: string
  color?: string
  initial?: boolean
  final?: boolean
  pause?: string[]
  kanban?: string
  approval?: Approval
}
export interface TransitionRoles { roles?: string[]; assignee?: boolean; queue_members?: boolean; approvers?: boolean; requester?: boolean }
export interface Transition {
  key: string
  label: string
  from: string[]
  to: string
  menu?: boolean
  auto_only?: boolean
  roles?: TransitionRoles
  conditions?: Cond
  unmet_message?: string
  hide_unmet?: boolean
  required?: string[]
  actions?: Action[]
  approval?: Approval
  auto?: { event: string; hours?: number }[]
}
export interface Workflow { label: string; description?: string; statuses: Status[]; transitions: Transition[]; layout?: Record<string, { x: number; y: number }> }

export interface Level { value: number; label: string; help?: string; public?: string; archived?: boolean }
export interface PriorityDef extends Item { short: string; color?: string; icon?: string }
export interface PrioritiesDoc {
  impacts: Level[]
  urgencies: Level[]
  default_impact: number
  default_urgency: number
  levels: PriorityDef[]
  matrix: Record<string, string>
  by_type?: Record<string, Record<string, string>>
  fallback: string
}

export interface CalendarDef extends Item { timezone: string; hours: Record<string, [string, string][]>; belgian_holidays: boolean; worked_holidays?: string[]; extra_holidays?: string[] }
export interface Counter extends Item { start: string[]; stop: string[]; reopen: string; builtin?: string }
export interface Target { counter: string; priority: string; minutes: number; calendar?: string }
export interface Threshold { pct: number; counters?: string[]; actions: Action[] }
export interface Policy extends Item { types?: string[]; queues?: string[]; default?: boolean; calendar?: string; targets: Target[]; thresholds?: Threshold[] }
export interface SLADoc { warn_pct: number; default_calendar: string; calendars: CalendarDef[]; counters: Counter[]; policies: Policy[] }

export interface Queue extends Item { description?: string; email?: string; from_email?: string; members?: { kind: string; value: string }[]; lead?: string; types?: string[]; calendar?: string; policy?: string }
export interface QueuesDoc { queues: Queue[]; default: string; check_membership?: boolean }
export interface RoutingRule { key: string; label: string; enabled: boolean; when?: Cond; queue: string; priority?: string; tags?: string[] }
export interface RoutingDoc { rules: RoutingRule[]; on_category_change?: boolean }

export interface Category extends Item { parent?: string; public?: string; portal?: boolean; types?: string[]; queue?: string; priority?: string; articles?: string[] }
export interface CategoriesDoc { categories: Category[] }
export interface FieldsDoc { fields: CustomField[]; sections: FieldSection[] }

export interface Tag extends Item { color?: string }
export interface ListsDoc {
  closure_codes: Item[]
  tags: Tag[]
  sources: Item[]
  hold_reasons: Item[]
  reject_reasons: Item[]
  delays: { auto_close_days: number; remind_days: number; give_up_days: number; reopen_days: number }
  kanban: { mode: string; workflow?: string }
  change: { window_start: string; window_minutes: number }
}
export interface MailTemplate extends Item { subject: string; body: string; off?: boolean }
export interface Canned extends Item { body: string; internal?: boolean; types?: string[] }
export interface MessagesDoc { templates: MailTemplate[]; canned: Canned[] }

export interface Trigger { event: string; field?: string; kind?: string; by?: string; since?: string; hours?: number; counter?: string; pct?: number }
export interface Rule { key: string; label: string; enabled: boolean; types?: string[]; trigger: Trigger; when?: Cond; actions: Action[]; stop?: boolean }
export interface RulesDoc { rules: Rule[]; hourly_cap: number }

/** Tous les documents, brouillons compris (GET /api/ticket-config/model). */
export interface Model {
  priorities: PrioritiesDoc
  lists: ListsDoc
  messages: MessagesDoc
  queues: QueuesDoc
  categories: CategoriesDoc
  sla: SLADoc
  fields: FieldsDoc
  workflow: Record<string, Workflow>
  types: TypesDoc
  routing: RoutingDoc
  rules: RulesDoc
}

export interface Issue { level: 'error' | 'warning'; domain: string; key?: string; item?: string; message: string }
export interface Change { kind: 'added' | 'removed' | 'changed' | 'archived'; path: string; from?: string; to?: string }
export interface Count { total: number; open: number }
export interface DocInfo {
  domain: string
  key: string
  label: string
  immediate: boolean
  can_edit: boolean
  version: number
  published_at?: string
  published_by: string
  comment: string
  draft_rev: number
  draft_by: string
  draft_at?: string
}

// ---------- Vocabulaire ----------

export const categoryLabel: Record<string, string> = { new: 'Nouveau', open: 'Ouvert', waiting: 'En attente', resolved: 'Résolu', closed: 'Clos' }
export const categoryHelp: Record<string, string> = {
  new: 'Pas encore pris en charge',
  open: 'Quelqu’un y travaille',
  waiting: 'Bloqué par quelqu’un d’autre',
  resolved: 'Solution donnée, à confirmer',
  closed: 'Terminé',
}
export const categoryTone: Record<string, string> = { new: 'info', open: 'warn', waiting: 'muted', resolved: 'ok', closed: 'muted' }
export const purposeLabel: Record<string, string> = {
  '': 'Aucun',
  approval: 'En approbation',
  approved: 'Approuvé (changement)',
  implementation: 'Mise en œuvre (changement)',
  review: 'Revue (changement)',
  rejected: 'Refusé',
  cancelled: 'Annulé',
}
export const actionLabel: Record<string, string> = {
  set_field: 'Modifier un champ',
  transition: 'Changer le statut',
  assign: 'Assigner',
  unassign: 'Désassigner',
  queue: 'Changer de file',
  priority: 'Changer la priorité',
  comment: 'Ajouter un commentaire public',
  note: 'Ajouter une note interne',
  notify: 'Envoyer un e-mail',
  add_tag: 'Ajouter une étiquette',
  remove_tag: 'Retirer une étiquette',
  child_ticket: 'Créer un ticket enfant',
  task: 'Créer une tâche',
  linked_change: 'Créer un changement lié',
  link_kb: 'Lier un article',
  run_script: 'Lancer un script sur les CI liés',
  deploy_app: 'Déployer une application sur les CI liés',
  apply_config: 'Appliquer la configuration aux CI liés',
  webhook: 'Appeler un webhook',
  request_approval: 'Demander une approbation',
  ai_summary: 'Générer un résumé IA',
}
export const eventLabel: Record<string, string> = {
  created: 'un ticket est créé',
  updated: 'un ticket est modifié',
  field_changed: 'un champ précis change',
  status_changed: 'le statut change',
  commented: 'un commentaire est ajouté',
  delay: 'un délai s’écoule',
  sla: 'un seuil SLA est atteint',
  approval_approved: 'une approbation est obtenue',
  approval_rejected: 'une approbation est refusée',
  child_closed: 'un ticket enfant est clos',
  tasks_done: 'toutes les tâches sont terminées',
}
export const autoLabel: Record<string, string> = {
  requester_reply: 'Réponse du demandeur',
  children_closed: 'Tickets enfants tous clos',
  tasks_done: 'Tâches toutes terminées',
  approval_approved: 'Approbation obtenue',
  approval_rejected: 'Approbation refusée',
  delay: 'Délai écoulé dans le statut',
}
export const sinceLabel: Record<string, string> = {
  update: 'la dernière modification',
  status: 'l’entrée dans le statut',
  requester_reply: 'la dernière réponse du demandeur',
  agent_reply: 'la dernière réponse d’un technicien',
  created: 'la création',
}
export const approverLabel: Record<string, string> = {
  user: 'Compte',
  role: 'Rôle',
  permission: 'Comptes ayant une permission',
  ldap_group: 'Groupe LDAP',
  queue: 'Membres d’une file',
  ci_owner: 'Propriétaire du CI touché',
  catalog: 'Approbateurs de l’élément du catalogue',
}
export const recipientLabel: Record<string, string> = {
  requester: 'Demandeur',
  assignee: 'Assigné',
  queue: 'File',
  assignee_or_queue: 'Assigné, sinon la file',
  lead: 'Responsable de la file',
  approvers: 'Approbateurs',
}
export const fieldTypeLabel: Record<string, string> = {
  text: 'Texte',
  textarea: 'Texte long',
  number: 'Nombre',
  date: 'Date',
  select: 'Liste',
  multiselect: 'Liste à choix multiples',
  bool: 'Case à cocher',
  user: 'Compte',
  contact: 'Contact',
  ci: 'CI',
  file: 'Pièce jointe',
  my_machine: 'Poste du demandeur',
  section: 'Titre de section',
}
export const integrationLabel: Record<string, [string, string]> = {
  alert: ['Alertes de supervision', 'ouvrent un ticket de ce type'],
  failure: ['Échecs de mise à jour', 'ouvrent un ticket de ce type'],
  wave: ['Vagues de mises à jour', 'demandent un ticket de ce type'],
  fix: ['Changements correctifs', 'créés depuis un ticket'],
  catalog: ['Catalogue de demandes', 'chaque commande crée un ticket de ce type'],
  portal: ['« Signaler un problème » au portail', 'type proposé d’office'],
}
export const tokenLabel: Record<string, string> = { created: 'Création du ticket', first_reply: 'Première réponse publique', assigned: 'Assignation', action: 'Première action d’un technicien' }
export const reopenLabel: Record<string, string> = { resume: 'reprend là où il s’était arrêté', reset: 'repart de zéro', keep: 'reste arrêté' }
export const refLabel: Record<string, string> = { user: 'Compte', role: 'Rôle', script: 'Script', app: 'Application', policy: 'Politique de configuration', webhook: 'Webhook', article: 'Article', class: 'Classe de CI' }

// ---------- Clés ----------

const folded: Record<string, string> = { œ: 'oe', æ: 'ae' }

/** Clé technique tirée d'un libellé, unique parmi used (même règle que Slug côté serveur). */
export function slug(label: string, used: Iterable<string> = []): string {
  let base = label
    .trim()
    .toLowerCase()
    .replace(/[œæ]/g, (c) => folded[c])
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 40)
    .replace(/_+$/, '')
  if (!base || /^[0-9]/.test(base)) base = `c_${base}`.replace(/_+$/, '')
  const taken = new Set(used)
  let k = base
  for (let i = 2; taken.has(k); i++) k = `${base}_${i}`
  return k
}

/** Déplace un élément d'une liste, sans la modifier. */
export function move<T>(list: T[], from: number, to: number): T[] {
  if (from === to || from < 0 || to < 0 || from >= list.length || to >= list.length) return list
  const out = [...list]
  out.splice(to, 0, out.splice(from, 1)[0])
  return out
}

/** Durée en minutes, lisible : 90 → « 1 h 30 ». Les jours d'un calendrier ouvré n'ont pas 24 h : on reste en heures. */
export function minutesLabel(m: number): string {
  if (!m) return '—'
  const h = Math.floor(m / 60)
  const r = m % 60
  return h ? `${h} h${r ? ` ${String(r).padStart(2, '0')}` : ''}` : `${r} min`
}

/** « 4h », « 1h30 », « 90 », « 45 min » → minutes ; null si illisible, 0 si vide. */
export function parseMinutes(s: string): number | null {
  const t = s.trim().toLowerCase().replace(/\s+/g, '').replace(',', '.')
  if (!t || t === '—') return 0
  const m = /^(?:(\d+(?:\.\d+)?)h)?(?:(\d+)(?:min|m)?)?$/.exec(t)
  if (!m || (m[1] === undefined && m[2] === undefined)) return null
  return Math.round(Number(m[1] ?? 0) * 60 + Number(m[2] ?? 0))
}

/** Journées entières d'un fichier iCal (DTEND exclu) ; les réunions à heure fixe sont ignorées. */
export function icsDates(text: string): string[] {
  const out = new Set<string>()
  const day = (s: string) => Date.UTC(Number(s.slice(0, 4)), Number(s.slice(4, 6)) - 1, Number(s.slice(6, 8)))
  for (const ev of text.replace(/\r?\n[ \t]/g, '').split('BEGIN:VEVENT').slice(1)) {
    const from = /^DTSTART[^:\r\n]*:(\d{8})\s*$/m.exec(ev)?.[1]
    if (!from) continue
    const to = /^DTEND[^:\r\n]*:(\d{8})\s*$/m.exec(ev)?.[1]
    const end = to ? day(to) : day(from) + 864e5
    for (let d = day(from), n = 0; d < end && n < 370; d += 864e5, n++) out.add(new Date(d).toISOString().slice(0, 10))
  }
  return [...out].sort()
}
