import { describe, expect, it } from 'vitest'
import type { Topology } from '../api/types'
import { fromFlow, toFlow } from './convert'

const topo: Topology = {
  id: 'lab-1',
  name: 'x',
  version: 2,
  nodes: [
    { id: 'r1', name: 'r1', kind: 'router', x: 0, y: 0, interfaces: [{ name: 'eth0' }], day0: 'hostname r1\n' },
    { id: 'r2', name: 'r2', kind: 'router', x: 100, y: 0, interfaces: [{ name: 'eth0' }] },
  ],
  links: [
    {
      id: 'l1',
      a: { nodeId: 'r1', interface: 'eth0' },
      b: { nodeId: 'r2', interface: 'eth0' },
      impair: { delayMs: 50, jitterMs: 5, lossPct: 1.5, rateMbit: 10 },
    },
  ],
  annotations: [
    { id: 'a1', kind: 'text', x: 1, y: 2, w: 3, h: 4, text: 'merhaba', color: '#ff0000', opacity: 0.5, fontSize: 14, z: 2 },
    { id: 'a2', kind: 'rect', x: 5, y: 6, w: 7, h: 8 },
  ],
}

describe('convert: day0/impair/annotations', () => {
  it('gidiş-dönüşte korur', () => {
    const f = toFlow(topo)
    const meta = { id: topo.id, name: topo.name, version: topo.version }
    expect(fromFlow(meta, f.nodes, f.edges, f.annotations)).toEqual(topo)
  })

  it('alanlar yoksa çıktıda da yoktur', () => {
    const plain: Topology = { id: 'p', name: 'p', version: 1, nodes: [topo.nodes[1]!], links: [] }
    const f = toFlow(plain)
    const out = fromFlow({ id: 'p', name: 'p', version: 1 }, f.nodes, f.edges, f.annotations)
    expect('annotations' in out).toBe(false)
    expect('day0' in out.nodes[0]!).toBe(false)
  })
})
