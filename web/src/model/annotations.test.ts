import { beforeEach, describe, expect, it } from 'vitest'
import type { NodeChange } from '@xyflow/react'
import type { Annotation, Topology } from '../api/types'
import { useEditor } from '../store/editor'
import { ANN_Z_BASE, annChangeToPatch, annotationsToNodes, splitChanges } from './annotations'

const a: Annotation = { id: 'n1', kind: 'rect', x: 10, y: 20, w: 100, h: 50, z: 3 }

describe('annotation -> React Flow eşlemesi', () => {
  it('önekli id, negatif zIndex, bağlanamaz, seçim', () => {
    const [n, m] = annotationsToNodes([a, { ...a, id: 'n2', z: undefined }], 'n2')
    expect(n).toMatchObject({ id: 'ann:n1', type: 'annotation', position: { x: 10, y: 20 }, width: 100, height: 50, zIndex: ANN_Z_BASE + 3, selected: false, connectable: false })
    expect(m).toMatchObject({ zIndex: ANN_Z_BASE, selected: true })
    expect(ANN_Z_BASE + 3).toBeLessThan(0)
  })

  it('değişiklikleri cihaz ve not diye ayırır', () => {
    const ch = [
      { type: 'position', id: 'r1', position: { x: 1, y: 1 } },
      { type: 'position', id: 'ann:n1', position: { x: 5.4, y: 6.6 } },
    ] as NodeChange[]
    const { device, ann } = splitChanges(ch)
    expect(device).toHaveLength(1)
    expect(ann).toHaveLength(1)
    expect(annChangeToPatch(ann[0]!)).toEqual({ id: 'n1', patch: { x: 5, y: 7 } })
  })

  it('boyutlandırma, silme, seçim değişikliklerini çevirir', () => {
    expect(annChangeToPatch({ type: 'dimensions', id: 'ann:n1', dimensions: { width: 150.4, height: 10 }, setAttributes: true, resizing: true })).toEqual({ id: 'n1', patch: { w: 150, h: 24 } })
    expect(annChangeToPatch({ type: 'dimensions', id: 'ann:n1', dimensions: { width: 150, height: 90 } })).toBeNull()
    expect(annChangeToPatch({ type: 'remove', id: 'ann:n1' })).toEqual({ id: 'n1', remove: true })
    expect(annChangeToPatch({ type: 'select', id: 'ann:n1', selected: true })).toEqual({ id: 'n1', select: true })
    expect(annChangeToPatch({ type: 'remove', id: 'r1' })).toBeNull()
  })
})

describe('annotation store (çalışan lab dahil)', () => {
  const topo: Topology = { id: 'lab-1', name: 'x', version: 1, nodes: [], links: [], annotations: [a] }
  beforeEach(() => {
    useEditor.getState().reset()
    useEditor.getState().load(topo)
  })

  it('lab çalışırken ekler, günceller, seçer ve siler', () => {
    useEditor.getState().setLabStatus('running')
    const id = useEditor.getState().addAnnotation({ kind: 'text', x: 0, y: 0, w: 10, h: 10 })
    useEditor.getState().selectAnnotation(id)
    expect(useEditor.getState().selectedAnnotation).toBe(id)
    useEditor.getState().updateAnnotation(id, { w: 77 })
    expect(useEditor.getState().annotations.find((x) => x.id === id)?.w).toBe(77)
    useEditor.getState().removeAnnotation(id)
    expect(useEditor.getState().selectedAnnotation).toBeNull()
    expect(useEditor.getState().annotations).toHaveLength(1)
    expect(useEditor.getState().dirty).toBe(true)
  })

  it('seçim değişikliği dirty yapmaz', () => {
    useEditor.getState().selectAnnotation('n1')
    expect(useEditor.getState().dirty).toBe(false)
  })
})
