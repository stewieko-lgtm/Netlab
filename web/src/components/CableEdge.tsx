import { memo } from 'react'
import { useShallow } from 'zustand/react/shallow'
import { BaseEdge, EdgeLabelRenderer, useInternalNode, type EdgeProps } from '@xyflow/react'
import type { CableEdge as CableEdgeT } from '../model/flow'
import { nodeIfaceLabel, useEditor } from '../store/editor'
import { cableGeometry } from '../model/cable'
import { impairLabel, isImpaired } from '../model/impair'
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
  const aName = useEditor((s) => nodeIfaceLabel(s, source, data?.aIf ?? ''))
  const bName = useEditor((s) => nodeIfaceLabel(s, target, data?.bIf ?? ''))
  const live = useEditor((s) => s.runtime.status === 'running')
  if (!sn || !tn) return null
  const impaired = isImpaired(data?.impair)
  const impLabel = impairLabel(data?.impair)

  const a = centerOf(sn)
  const b = centerOf(tn)
  const idx = siblings.indexOf(id)
  const { path, la, lb, tooClose } = cableGeometry(a, b, idx, siblings.length, source < target ? 1 : -1)

  return (
    <>
      <BaseEdge id={id} path={path} className={`cable${live ? ' is-live' : ''}${selected ? ' is-selected' : ''}${impaired ? ' is-impaired' : ''}`} interactionWidth={22} />
      {impaired && (
        <EdgeLabelRenderer>
          <span
            className="cable-label cable-impair"
            title="Bağlantı bozma"
            style={{ transform: `translate(-50%, -50%) translate(${(la.x + lb.x) / 2}px, ${(la.y + lb.y) / 2}px)` }}
          >
            {impLabel}
          </span>
        </EdgeLabelRenderer>
      )}
      {!tooClose && (
        <EdgeLabelRenderer>
          <span className={`cable-label${selected ? ' is-selected' : ''}`} style={{ transform: `translate(-50%, -50%) translate(${la.x}px, ${la.y}px)` }}>
            {aName}
          </span>
          <span className={`cable-label${selected ? ' is-selected' : ''}`} style={{ transform: `translate(-50%, -50%) translate(${lb.x}px, ${lb.y}px)` }}>
            {bName}
          </span>
        </EdgeLabelRenderer>
      )}
    </>
  )
}

export const CableEdgeComponent = memo(CableEdgeView)
