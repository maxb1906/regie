// Scène fictive du studio (1.7), pour les tests et pour dessiner sans serveur :
// une baie 12U, un plan de travail, 6 câbles réseau, 5 câbles d'alimentation et
// 2 CI à placer. Le mini PC n'a volontairement aucune source d'alimentation
// déclarée, et le serveur en a deux.
import type { PortMedia, Side, StudioCable, StudioDevice, StudioPort, StudioScene } from './types.ts'

const port = (key: string, side: Side, media: PortMedia, more: Partial<StudioPort> = {}): StudioPort => ({
  key, label: key, side, media, up: null, speed_mbps: 0, vlan: null, uplink: false, ...more,
})
/** n ports numérotés à partir de 1 : « <prefix>1 », « <prefix>2 »… */
const series = (n: number, prefix: string, side: Side, media: PortMedia, more: (i: number) => Partial<StudioPort> = () => ({})) =>
  Array.from({ length: n }, (_, i) => port(`${prefix}${i + 1}`, side, media, more(i + 1)))

const device = (d: Pick<StudioDevice, 'id' | 'label' | 'class_id' | 'class_label' | 'placement' | 'face'> & Partial<StudioDevice>): StudioDevice => ({
  device_type: '', manufacturer: '', model: '', ip: '', status: 'in_service', criticality: 'medium',
  machine_id: null, online: null, alerts: 0, incidents: 0, patches: 0,
  power_w: null, capacity_w: null, battery_wh: null, ...d,
})
const network = { class_id: 'network', class_label: 'Équipement réseau' }
const peripheral = { class_id: 'peripheral', class_label: 'Périphérique' }

const devices: StudioDevice[] = [
  // Baie, de haut en bas.
  device({
    ...network, id: 'patch', label: 'Panneau de brassage', device_type: 'autre',
    placement: { zone: 'rack', rack_id: 'rack', u: 12, height: 1 },
    face: { form: 'patch', bays: 0, source: 'manual', ports: series(12, '', 'front', 'rj45') },
  }),
  device({
    ...network, id: 'switch', label: 'SW-BAIE-01', device_type: 'switch', ip: '192.0.2.2', criticality: 'high',
    placement: { zone: 'rack', rack_id: 'rack', u: 11, height: 1 }, power_w: 18,
    face: {
      form: 'switch', bays: 0, source: 'snmp',
      ports: [
        ...series(8, 'gi', 'front', 'rj45', (i) => ({ label: String(i), up: i <= 5, speed_mbps: i <= 5 ? 1000 : 0, vlan: i === 5 ? 20 : 10, uplink: i === 1 })),
        port('sfp1', 'front', 'sfp', { label: 'SFP 1', up: true, speed_mbps: 10000, vlan: 10 }),
        port('alim1', 'rear', 'power_in'),
      ],
    },
  }),
  device({
    class_id: 'server', class_label: 'Serveur', id: 'nas', label: 'NAS-01', device_type: 'NAS', ip: '192.0.2.10', criticality: 'high', alerts: 1,
    placement: { zone: 'rack', rack_id: 'rack', u: 4, height: 2 }, power_w: 45,
    face: {
      form: 'nas', bays: 8, source: 'deduced',
      ports: [...series(2, 'lan', 'rear', 'rj45', (i) => ({ up: i === 1, speed_mbps: i === 1 ? 1000 : 0 })), port('alim1', 'rear', 'power_in')],
    },
  }),
  device({
    id: 'server', label: 'SRV-01', class_id: 'server', class_label: 'Serveur', ip: '192.0.2.20', criticality: 'critical',
    machine_id: 'machine-server', online: true, incidents: 1, patches: 3,
    placement: { zone: 'rack', rack_id: 'rack', u: 1, height: 2 }, power_w: 180,
    face: {
      form: 'server', bays: 8, source: 'deduced',
      ports: [
        ...series(2, 'eth', 'rear', 'rj45', (i) => ({ up: i === 1, speed_mbps: i === 1 ? 1000 : 0 })),
        port('sfp1', 'rear', 'sfp', { up: true, speed_mbps: 10000 }),
        ...series(2, 'alim', 'rear', 'power_in'),
      ],
    },
  }),

  // Plan de travail, de gauche à droite.
  device({
    ...network, id: 'box', label: 'Box opérateur', device_type: 'box opérateur', ip: '192.0.2.1', criticality: 'critical',
    placement: { zone: 'bench', x: 40 }, power_w: 12,
    face: {
      form: 'router', bays: 0, source: 'deduced',
      ports: [...series(4, 'lan', 'rear', 'rj45'), port('wan', 'rear', 'sfp', { uplink: true }), port('alim1', 'rear', 'power_in')],
    },
  }),
  device({
    id: 'mini', label: 'PC-ATELIER', class_id: 'workstation', class_label: 'Poste de travail', ip: '192.0.2.30',
    machine_id: 'machine-mini', online: false,
    placement: { zone: 'bench', x: 340 },
    face: { form: 'mini', bays: 0, source: 'deduced', ports: [port('eth1', 'rear', 'rj45', { up: false }), port('alim1', 'rear', 'power_in')] },
  }),
  device({
    ...peripheral, id: 'ups', label: 'Onduleur', device_type: 'onduleur', criticality: 'high',
    placement: { zone: 'bench', x: 540 }, capacity_w: 900, battery_wh: 420,
    face: { form: 'ups', bays: 0, source: 'manual', ports: [port('alim1', 'rear', 'power_in'), ...series(6, 'prise', 'rear', 'power_out')] },
  }),
  device({
    ...peripheral, id: 'pdu', label: 'Multiprise', device_type: 'autre',
    placement: { zone: 'bench', x: 760 }, capacity_w: 3500,
    face: { form: 'pdu', bays: 0, source: 'manual', ports: [...series(6, 'prise', 'front', 'power_out'), port('alim1', 'rear', 'power_in')] },
  }),

  // À placer.
  device({
    ...network, id: 'ap', label: 'Borne Wi-Fi étage', device_type: 'borne Wi-Fi', ip: '192.0.2.40', placement: null, power_w: 9,
    face: { form: 'ap', bays: 0, source: 'deduced', ports: [port('eth1', 'rear', 'rj45')] },
  }),
  device({
    ...peripheral, id: 'printer', label: 'Imprimante accueil', device_type: 'imprimante', ip: '192.0.2.50', criticality: 'low', placement: null,
    face: { form: 'printer', bays: 0, source: 'deduced', ports: [port('eth1', 'rear', 'rj45'), port('alim1', 'rear', 'power_in')] },
  }),
]

const cable = (id: string, a: [string, string], b: [string, string], more: Partial<StudioCable>): StudioCable => ({
  id, layer: 'network', a: { ci: a[0], port: a[1] }, b: { ci: b[0], port: b[1] },
  media: 'copper', kind: 'manual', manual: false, hidden: false, conflict: '', note: '', ...more,
})
const power = (id: string, a: [string, string], b: [string, string]) =>
  cable(id, a, b, { layer: 'power', media: 'power', kind: 'power', manual: true })

const cables: StudioCable[] = [
  cable('net1', ['box', 'lan1'], ['switch', 'gi1'], { manual: true, note: 'Arrivée Internet' }),
  cable('net2', ['switch', 'gi2'], ['nas', 'lan1'], { kind: 'fdb' }),
  cable('net3', ['switch', 'gi3'], ['server', 'eth1'], { kind: 'lldp' }),
  cable('net4', ['switch', 'gi4'], ['patch', '1'], { manual: true }),
  cable('net5', ['switch', 'gi5'], ['mini', 'eth1'], { kind: 'fdb', conflict: 'Le relevé place cet appareil sur un autre port' }),
  cable('net6', ['switch', 'sfp1'], ['server', 'sfp1'], { kind: 'lldp', media: 'fiber' }),
  power('pow1', ['ups', 'prise1'], ['switch', 'alim1']),
  power('pow2', ['ups', 'prise2'], ['nas', 'alim1']),
  power('pow3', ['ups', 'prise3'], ['server', 'alim1']),
  power('pow4', ['pdu', 'prise1'], ['server', 'alim2']),
  power('pow5', ['pdu', 'prise2'], ['box', 'alim1']),
]

export const demoScene: StudioScene = {
  racks: [{ id: 'rack', label: 'Baie principale', units: 12, site_id: null }],
  devices,
  cables,
}
