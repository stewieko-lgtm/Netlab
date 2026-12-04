import type { Node, NodeChange } from '@xyflow/react'
import type { Annotation } from '../api/types'

export const ANN_PREFIX = 'ann:'
/** Notlar cihazların (z=0) altında kalsın; seçilince React Flow +1000 ekler, o da negatif kalır. */
export const ANN_Z_BASE = -2000

export interface AnnotationNodeData extends Record<string, unknown> {
  annotation: Annotation
}
export type AnnotationFlowNode = Node<AnnotationNodeData, 'annotation'>

export const annNodeId = (id: string): string => ANN_PREFIX + id
export const isAnnNodeId = (id: string): boolean => id.startsWith(ANN_PREFIX)
export const annIdOf = (nodeId: string): string => nodeId.slice(ANN_PREFIX.length)

export const ANN_DEFAULT_COLOR = '#4c9aff'
export const ANN_COLORS = ['#4c9aff', '#3ddc97', '#f5b942', '#ff9f43', '#ff6b6b', '#b794f6', '#93a2b5']

export function annotationToNode(a: Annotation, selected: boolean): AnnotationFlowNode {
  return {
    id: annNodeId(a.id),
    type: 'annotation',
    position: { x: a.x, y: a.y },
    width: a.w,
    height: a.h,
    zIndex: ANN_Z_BASE + (a.z ?? 0),
    selected,
    connectable: false,
    data: { annotation: a },
  }
}

export function annotationsToNodes(list: Annotation[], selectedId: string | null): AnnotationFlowNode[] {
  return list.map((a) => annotationToNode(a, a.id === selectedId))
}

export interface SplitChanges {
  device: NodeChange[]
  /** Not düğümlerine ait değişiklikler (id önekli). */
  ann: NodeChange[]
}

export function splitChanges(changes: NodeChange[]): SplitChanges {
  const device: NodeChange[] = []
  const ann: NodeChange[] = []
  for (const c of changes) {
    const id = 'id' in c ? c.id : ''
    ;(isAnnNodeId(id) ? ann : device).push(c)
  }
  return { device, ann }
}

export const MIN_ANN_SIZE = { w: 40, h: 24 }

/** Not düğümü değişikliklerini store işlemlerine çevirir. */
export function annChangeToPatch(c: NodeChange): { id: string; patch: Partial<Annotation> } | { id: string; remove: true } | { id: string; select: boolean } | null {
  if (!('id' in c) || !isAnnNodeId(c.id)) return null
  const id = annIdOf(c.id)
  switch (c.type) {
    case 'position':
      return c.position ? { id, patch: { x: Math.round(c.position.x), y: Math.round(c.position.y) } } : null
    case 'dimensions':
      return c.setAttributes && c.dimensions
        ? { id, patch: { w: Math.max(MIN_ANN_SIZE.w, Math.round(c.dimensions.width)), h: Math.max(MIN_ANN_SIZE.h, Math.round(c.dimensions.height)) } }
        : null
    case 'remove':
      return { id, remove: true }
    case 'select':
      return { id, select: c.selected }
    default:
      return null
  }
}
