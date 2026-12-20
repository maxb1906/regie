// Câblage en deux clics (1.7) : validation d'un couple de ports. Logique pure,
// sans React, testée avec node --test (wiring.test.ts).
//
// Règles :
// - réseau (RJ45, SFP) avec réseau ; sortie d'alimentation avec entrée ;
// - deux appareils différents, tous deux placés ;
// - un port libre : un câble visible le prend déjà. Une prise d'alimentation ne
//   porte qu'un câble, à chaque bout (index uniques du serveur) ;
// - jamais un port inventé pour un lien sans port connu (clé « auto… », libellé « ? »).
import type { CableEnd, StudioCable, StudioDevice, StudioPort, StudioScene } from '../types.ts'

export interface WiringIndex {
  devices: Map<string, StudioDevice>
  /** « ci port » → câble visible branché sur ce port. */
  used: Map<string, StudioCable>
  /** Câbles réseau masqués, par couple de bouts (dans les deux sens). */
  hidden: Map<string, StudioCable>
}

const endKey = (e: CableEnd) => `${e.ci} ${e.port}`
const pairKey = (a: CableEnd, b: CableEnd) => `${endKey(a)} | ${endKey(b)}`

export function wiringIndex(s: StudioScene): WiringIndex {
  const devices = new Map(s.devices.map((d) => [d.id, d]))
  const used = new Map<string, StudioCable>()
  const hidden = new Map<string, StudioCable>()
  for (const c of s.cables) {
    if (c.hidden) {
      hidden.set(pairKey(c.a, c.b), c)
      hidden.set(pairKey(c.b, c.a), c)
      continue
    }
    for (const e of [c.a, c.b]) if (!used.has(endKey(e))) used.set(endKey(e), c)
  }
  return { devices, used, hidden }
}

/** Faux pour un port ajouté par le serveur à un lien sans port connu. */
export function isWirable(p: StudioPort): boolean {
  return !p.key.startsWith('auto') && p.label !== '?'
}

/** Câble visible branché sur ce port, s'il y en a un. */
export function cableAt(ix: WiringIndex, e: CableEnd): StudioCable | null {
  return ix.used.get(endKey(e)) ?? null
}

const isNetwork = (p: StudioPort) => p.media === 'rj45' || p.media === 'sfp'

export type StartCheck = { ok: true; port: StudioPort; device: StudioDevice } | { ok: false; reason: string }

/** Le port peut-il commencer un câble ? */
export function canStart(ix: WiringIndex, e: CableEnd): StartCheck {
  const device = ix.devices.get(e.ci)
  const port = device?.face.ports.find((p) => p.key === e.port)
  if (!device || !port) return { ok: false, reason: 'Port introuvable.' }
  if (!isWirable(port)) return { ok: false, reason: 'Ce port n’a pas été relevé : il ne peut pas recevoir de câble.' }
  if (!device.placement) return { ok: false, reason: `Placez d’abord ${device.label} dans une baie ou sur le plan de travail.` }
  if (cableAt(ix, e)) return { ok: false, reason: `Le port ${port.label} de ${device.label} est déjà câblé.` }
  return { ok: true, port, device }
}

export type PairCheck =
  /** a et b dans l'ordre à envoyer (alimentation : a = source). reshow : câble masqué à réafficher plutôt que recréer. */
  | { ok: true; layer: 'network' | 'power'; a: CableEnd; b: CableEnd; reshow: StudioCable | null }
  | { ok: false; reason: string }

/** Les deux ports peuvent-ils être reliés ? from : premier port cliqué. */
export function checkPair(ix: WiringIndex, from: CableEnd, to: CableEnd): PairCheck {
  if (from.ci === to.ci) return { ok: false, reason: 'Choisissez un port d’un autre appareil.' }
  const one = canStart(ix, from)
  if (!one.ok) return one
  const two = canStart(ix, to)
  if (!two.ok) return two
  const p = one.port, q = two.port
  if (isNetwork(p) && isNetwork(q)) {
    const reshow = ix.hidden.get(pairKey(from, to)) ?? null
    return { ok: true, layer: 'network', a: from, b: to, reshow }
  }
  if (p.media === 'power_out' && q.media === 'power_in') return { ok: true, layer: 'power', a: from, b: to, reshow: null }
  if (p.media === 'power_in' && q.media === 'power_out') return { ok: true, layer: 'power', a: to, b: from, reshow: null }
  if (isNetwork(p) !== isNetwork(q)) return { ok: false, reason: 'Un port réseau ne se relie qu’à un port réseau.' }
  return p.media === 'power_in'
    ? { ok: false, reason: 'Reliez une entrée d’alimentation à une sortie (onduleur, multiprise).' }
    : { ok: false, reason: 'Reliez une sortie d’alimentation à l’entrée d’un appareil.' }
}

/** Ports de l'appareil qui pourraient terminer le câble commencé en from. */
export function candidates(ix: WiringIndex, from: CableEnd, d: StudioDevice): string[] {
  if (d.id === from.ci || !d.placement) return []
  return d.face.ports.filter((p) => checkPair(ix, from, { ci: d.id, port: p.key }).ok).map((p) => p.key)
}
