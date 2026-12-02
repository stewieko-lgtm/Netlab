import { memo } from 'react'
import { useShallow } from 'zustand/react/shallow'
import { BaseEdge, EdgeLabelRenderer, useInternalNode, type EdgeProps } from '@xyflow/react'
import type { CableEdge as CableEdgeT } from '../model/flow'
import { useEditor } from '../store/editor'
import { cableGeometry } from '../model/cable'
import { NODE_CENTER } from './DeviceNode'

function centerOf(n: { internals: { positionAbsolute: { x: number; y: number } } }): { x: number; y: number } {
  return { x: n.internals.positionAbsolute.x + NODE_CENTER.x, y: n.internals.positionAbsolute.y + NODE_CENTER.y }
}

function CableEdgeView({ id, source, target, data, selected }: EdgeProps<CableEdgeT>) {
  const sn = useInternalNode(source)
  const tn = useInternalNode(target)
  // Aynı çifti bağlayan birden fazla kablo birbirinin üstüne binmesin diye hafif eğilir.
  const siblings = useEditor(
    useShallow((s) =>
      s.edges.filter((e) => (e.source === source && e.target === target) || (e.source === target && e.target === source)).map((e) => e.id),
    ),
  )
  const live = useEditor((s) => s.runtime.status === 'running')
  if (!sn || !tn) return null

  const a = centerOf(sn)
  const b = centerOf(tn)
  const idx = siblings.indexOf(id)
  const { path, la, lb, tooClose } = cableGeometry(a, b, idx, siblings.length, source < target ? 1 : -1)

  return (
    <>
      <BaseEdge id={id} path={path} className={`cable${live ? ' is-live' : ''}${selected ? ' is-selected' : ''}`} interactionWidth={22} />
      {!tooClose && (
        <EdgeLabelRenderer>
          <span className={`cable-label${selected ? ' is-selected' : ''}`} style={{ transform: `translate(-50%, -50%) translate(${la.x}px, ${la.y}px)` }}>
            {data?.aIf}
          </span>
          <span className={`cable-label${selected ? ' is-selected' : ''}`} style={{ transform: `translate(-50%, -50%) translate(${lb.x}px, ${lb.y}px)` }}>
            {data?.bIf}
          </span>
        </EdgeLabelRenderer>
      )}
    </>
  )
}

export const CableEdgeComponent = memo(CableEdgeView)
