import { describe, expect, it } from 'vitest'
import { layout } from './layout'

const available = [
  { id: 'plot', size: 4 as const, byDefault: true },
  { id: 'disks', size: 1 as const, byDefault: true },
  { id: 'tickets.mine', size: 2 as const },
]

describe('layout', () => {
  it('reprend les widgets par défaut sans préférence', () => {
    expect(layout(null, available)).toEqual([
      { id: 'plot', size: 4 },
      { id: 'disks', size: 1 },
    ])
  })
  it('garde l’ordre choisi et écarte les widgets inconnus, doublons et tailles invalides', () => {
    const pref = [
      { id: 'tickets.mine', size: 4 },
      { id: 'cmdb.gone', size: 1 },
      { id: 'tickets.mine', size: 1 },
      { id: 'disks', size: 3 },
    ] as any
    expect(layout(pref, available)).toEqual([
      { id: 'tickets.mine', size: 4 },
      { id: 'disks', size: 1 },
    ])
  })
  it('une disposition vide reste vide', () => {
    expect(layout([], available)).toEqual([])
  })
})
