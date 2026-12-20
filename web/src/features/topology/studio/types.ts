// Types du studio de topologie (1.7). Miroir JSON exact de
// server/internal/features/studio/types.go : modifier les deux ensemble.

export type Side = 'front' | 'rear'
export type Layer = 'both' | 'network' | 'power'
export type FaceForm = 'switch' | 'router' | 'firewall' | 'ap' | 'server' | 'tower' | 'mini'
  | 'nas' | 'ups' | 'pdu' | 'patch' | 'printer' | 'generic'
export type PortMedia = 'rj45' | 'sfp' | 'power_in' | 'power_out'

export interface StudioPort {
  key: string                 // identifiant stable, égal au a_port / b_port des liens
  label: string
  side: Side
  media: PortMedia
  up: boolean | null          // null : inconnu
  speed_mbps: number          // 0 : inconnu
  vlan: number | null
  uplink: boolean
}
export interface FaceSpec {
  form: FaceForm
  ports: StudioPort[]
  bays: number                // baies de disques, 0 si sans objet
  source: 'snmp' | 'manual' | 'deduced'
}
export type Placement =
  | { zone: 'rack'; rack_id: string; u: number; height: number }   // u : U du bas
  | { zone: 'bench'; x: number }                                   // mm, bord gauche de l'appareil depuis celui du plan
export interface StudioDevice {
  id: string; label: string; class_id: string; class_label: string
  device_type: string; manufacturer: string; model: string; ip: string
  status: string; criticality: string
  machine_id: string | null; online: boolean | null
  alerts: number; incidents: number; patches: number
  placement: Placement | null // null : à placer (catalogue)
  face: FaceSpec
  power_w: number | null; capacity_w: number | null; battery_wh: number | null
}
export interface StudioRack { id: string; label: string; units: number; site_id: string | null }
export interface CableEnd { ci: string; port: string }
export interface StudioCable {
  id: string
  layer: 'network' | 'power'
  a: CableEnd; b: CableEnd    // alimentation : a = source, b = appareil
  media: 'copper' | 'fiber' | 'power'
  kind: string                // lldp | cdp | fdb | manual | power
  manual: boolean; hidden: boolean; conflict: string; note: string
}
export interface StudioScene {
  racks: StudioRack[]; devices: StudioDevice[]; cables: StudioCable[]
}
export interface SimulationInput { devices: string[]; cables: string[]; mains: boolean }
export interface SimulationLoss {
  id: string; label: string; class_label: string; criticality: string
  reason: 'cut' | 'power' | 'network' | 'dependency'
  via: string                 // libellé du CI ou du câble en cause
}
export interface SimulationUPS {
  id: string; label: string; load_w: number; capacity_w: number | null
  runtime_min: number | null  // null : batterie ou charge non renseignée
  overload: boolean
}
export interface SimulationResult {
  lost: SimulationLoss[]; services: SimulationLoss[]; ups: SimulationUPS[]; warnings: string[]
}
