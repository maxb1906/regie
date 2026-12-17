// Mécanisme d'extension du front : chaque fonctionnalité vit dans
// src/features/<nom>/index.tsx et exporte par défaut defineFeature({...}).
// Aucune liste centrale à éditer : import.meta.glob découvre les dossiers.
import type { ComponentType, LazyExoticComponent } from 'react'
import type { IconName } from '@/components/Icon'

export type Section = 'parc' | 'support' | 'actions' | 'surveillance' | 'administration'

export const sections: { id: Section; label: string }[] = [
  { id: 'parc', label: 'Parc' },
  { id: 'support', label: 'Support' },
  { id: 'actions', label: 'Actions' },
  { id: 'surveillance', label: 'Surveillance' },
  { id: 'administration', label: 'Administration' },
]

type Page = ComponentType<any> | LazyExoticComponent<ComponentType<any>>

export interface FeatureRoute {
  /** Chemin relatif à la racine, ex. "scripts" ou "scripts/:id". */
  path: string
  component: Page
  perm?: string
}

export interface NavItem {
  path: string
  label: string
  section: Section
  icon: IconName
  perm?: string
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

export interface FeatureDef {
  id: string
  routes?: FeatureRoute[]
  nav?: NavItem[]
  machineTabs?: MachineTab[]
  banners?: Banner[]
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
}

const modules = import.meta.glob<{ default: FeatureDef }>('../features/*/index.tsx', { eager: true })

export const features: FeatureDef[] = Object.values(modules)
  .map((m) => m.default)
  .filter(Boolean)

export const allRoutes = features.flatMap((f) => f.routes ?? [])
export const allNav = features.flatMap((f) => f.nav ?? []).sort((a, b) => (a.order ?? 50) - (b.order ?? 50))
export const allMachineTabs = features.flatMap((f) => f.machineTabs ?? []).sort((a, b) => a.order - b.order)
export const allBanners = features.flatMap((f) => f.banners ?? [])
