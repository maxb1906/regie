// Mécanisme d'extension du front : chaque fonctionnalité vit dans
// src/features/<nom>/index.tsx et exporte par défaut defineFeature({...}).
// Aucune liste centrale à éditer : import.meta.glob découvre les dossiers.
import type { ComponentType, LazyExoticComponent } from 'react'
import type { IconName } from '@/components/Icon'

/** Onglet de premier niveau de la console ; chaque entrée de menu en déclare un. */
export type Module = 'dashboard' | 'parc' | 'ticketing' | 'cmdb' | 'automatisation' | 'surveillance' | 'administration'

export const modules: { id: Module; label: string; icon: IconName }[] = [
  { id: 'dashboard', label: 'Tableau de bord', icon: 'dashboard' },
  { id: 'parc', label: 'Parc', icon: 'machines' },
  { id: 'ticketing', label: 'Ticketing', icon: 'ticket' },
  { id: 'cmdb', label: 'CMDB', icon: 'cmdb' },
  { id: 'automatisation', label: 'Automatisation', icon: 'scripts' },
  { id: 'surveillance', label: 'Surveillance', icon: 'alerts' },
  { id: 'administration', label: 'Administration', icon: 'settings' },
]

type Page = ComponentType<any> | LazyExoticComponent<ComponentType<any>>

export interface FeatureRoute {
  /** Chemin relatif à la racine, ex. "scripts" ou "scripts/:id". */
  path: string
  component: Page
  perm?: string | string[]
}

export interface NavItem {
  path: string
  label: string
  module: Module
  icon: IconName
  perm?: string | string[]
  order?: number
}

/** Onglet ajouté à la fiche machine par une fonctionnalité. */
export interface MachineTab {
  id: string
  label: string
  order: number
  perm?: string
  /** Afficher seulement pour certains OS. */
  os?: string[]
  component: ComponentType<{ machine: Machine }> | LazyExoticComponent<ComponentType<{ machine: Machine }>>
}

/** Bandeau affiché en haut de toutes les pages (ex. nouvelle version disponible). */
export interface Banner {
  id: string
  perm?: string
  component: ComponentType | LazyExoticComponent<ComponentType>
}

/** Panneau ajouté à la colonne latérale de la fiche ticket (1.5). */
export interface TicketPanel {
  id: string
  order: number
  perm?: string
  component: ComponentType<{ ticket: any; reload: () => void }> | LazyExoticComponent<ComponentType<{ ticket: any; reload: () => void }>>
}

/** Widget du tableau de bord (1.5) ; chaque utilisateur choisit les siens. */
export interface Widget {
  id: string
  label: string
  description: string
  perm?: string
  /** Largeur par défaut, en colonnes sur 4. */
  size: 1 | 2 | 4
  /** Proposé dans la disposition par défaut. */
  byDefault?: boolean
  order: number
  component: ComponentType | LazyExoticComponent<ComponentType>
}

/** Encart ajouté en haut de la fiche CI (1.5). */
export interface CIPanel {
  id: string
  perm?: string
  component: ComponentType<{ ci: any }> | LazyExoticComponent<ComponentType<{ ci: any }>>
}

export interface FeatureDef {
  id: string
  routes?: FeatureRoute[]
  nav?: NavItem[]
  machineTabs?: MachineTab[]
  banners?: Banner[]
  ticketPanels?: TicketPanel[]
  ciPanels?: CIPanel[]
  widgets?: Widget[]
}

export function defineFeature(f: FeatureDef): FeatureDef {
  return f
}

export interface Machine {
  id: string
  hostname: string
  group_id: string | null
  group_name: string | null
  site_name: string | null
  os: string
  os_name: string
  os_version: string
  arch: string
  agent_version: string
  ip: string
  logged_user: string
  online: boolean
  last_seen: string | null
  cpu_pct: number | null
  mem_pct: number | null
  revoked: boolean
  notes: string
  enrolled_at: string
  model: string | null
  serial: string | null
  // Colonnes facultatives (1.4.1)
  manufacturer?: string | null
  cpu_model?: string | null
  memory_bytes?: number | null
  is_virtual?: boolean | null
  domain?: string | null
  boot_time?: number | null
  disk_max_pct?: number | null
}

const featureModules = import.meta.glob<{ default: FeatureDef }>('../features/*/index.tsx', { eager: true })

export const features: FeatureDef[] = Object.values(featureModules)
  .map((m) => m.default)
  .filter(Boolean)

export const allRoutes = features.flatMap((f) => f.routes ?? [])
export const allNav = features.flatMap((f) => f.nav ?? []).sort((a, b) => (a.order ?? 50) - (b.order ?? 50))
export const allMachineTabs = features.flatMap((f) => f.machineTabs ?? []).sort((a, b) => a.order - b.order)
export const allBanners = features.flatMap((f) => f.banners ?? [])
export const allTicketPanels = features.flatMap((f) => f.ticketPanels ?? []).sort((a, b) => a.order - b.order)
export const allCIPanels = features.flatMap((f) => f.ciPanels ?? [])
export const allWidgets = features.flatMap((f) => f.widgets ?? []).sort((a, b) => a.order - b.order)
