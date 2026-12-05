import { beforeEach, describe, expect, it } from 'vitest'
import type { Topology } from '../api/types'
import { useEditor } from './editor'

const topo: Topology = {
  id: 'lab-1',
  name: 'x',
  version: 2,
  nodes: [
    { id: 'r1', name: 'r1', kind: 'router', x: 0, y: 0, interfaces: [{ name: 'eth0' }] },
    { id: 'r2', name: 'r2', kind: 'router', x: 100, y: 0, interfaces: [{ name: 'eth0' }] },
  ],
  links: [{ id: 'l1', a: { nodeId: 'r1', interface: 'eth0' }, b: { nodeId: 'r2', interface: 'eth0' } }],
}
const imp = { delayMs: 10, jitterMs: 0, lossPct: 0, rateMbit: 0 }

beforeEach(() => {
  useEditor.getState().reset()
  useEditor.getState().load(topo)
})

describe('editor store: aşama 3', () => {
  it('annotation ekler, günceller, siler; dirty olur ve topolojiye girer', () => {
    const s = useEditor.getState()
    const id = s.addAnnotation({ kind: 'text', x: 1, y: 2, w: 3, h: 4, text: 'a' })
    expect(useEditor.getState().dirty).toBe(true)
    const id2 = useEditor.getState().addAnnotation({ kind: 'rect', x: 0, y: 0, w: 1, h: 1 })
    expect(id2).not.toBe(id)
    useEditor.getState().updateAnnotation(id, { text: 'b', x: 9 })
    expect(useEditor.getState().toTopology()?.annotations?.find((a) => a.id === id)).toMatchObject({ text: 'b', x: 9 })
    useEditor.getState().removeAnnotation(id)
    expect(useEditor.getState().annotations.map((a) => a.id)).toEqual([id2])
  })

  it('çalışırken de not düzenlenir ama day0 düzenlenmez', () => {
    useEditor.getState().setLabStatus('running')
    useEditor.getState().addAnnotation({ kind: 'text', x: 0, y: 0, w: 1, h: 1 })
    expect(useEditor.getState().annotations).toHaveLength(1)
    useEditor.getState().setNodeDay0('r1', 'x')
    expect(useEditor.getState().nodes[0]?.data.day0).toBeUndefined()
  })

  it('setNodeDay0 ayarlar ve boşken siler', () => {
    useEditor.getState().setNodeDay0('r1', 'hostname r1')
    expect(useEditor.getState().toTopology()?.nodes[0]?.day0).toBe('hostname r1')
    useEditor.getState().setNodeDay0('r1', '')
    expect(useEditor.getState().toTopology()?.nodes[0]).not.toHaveProperty('day0')
  })

  it('setLinkImpair ayarlar ve kaldırır', () => {
    useEditor.getState().setLinkImpair('l1', imp)
    expect(useEditor.getState().toTopology()?.links[0]?.impair).toEqual(imp)
    useEditor.getState().setLinkImpair('l1', undefined)
    expect(useEditor.getState().toTopology()?.links[0]).not.toHaveProperty('impair')
  })

  it('bumpVersion yalnızca ilerletir ve dirty yapmaz', () => {
    useEditor.getState().bumpVersion(5)
    expect(useEditor.getState().meta?.version).toBe(5)
    expect(useEditor.getState().dirty).toBe(false)
    useEditor.getState().bumpVersion(3)
    expect(useEditor.getState().meta?.version).toBe(5)
  })
})

describe('editor store: kuyruk (queued)', () => {
  it('applyLabState queuePos doldurur', () => {
    useEditor.getState().applyLabState({
      id: 'x', status: 'booting', nodes: { a: { kind: 'vm', status: 'queued', queuePos: 2 }, b: { kind: 'vm', status: 'booting' } }, links: {}, warnings: [],
    })
    expect(useEditor.getState().runtime.queuePos).toEqual({ a: 2 })
  })

  it('setNodeStatus queued dışında kaydı siler', () => {
    useEditor.getState().setNodeStatus('a', 'queued', 3)
    expect(useEditor.getState().runtime.queuePos.a).toBe(3)
    useEditor.getState().setNodeStatus('a', 'booting')
    expect(useEditor.getState().runtime.queuePos).not.toHaveProperty('a')
  })
})
