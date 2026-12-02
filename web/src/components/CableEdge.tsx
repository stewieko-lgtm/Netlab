import { memo } from 'react'
import { useShallow } from 'zustand/react/shallow'
import { BaseEdge, EdgeLabelRenderer, useInternalNode, type EdgeProps } from '@xyflow/react'
import type { CableEdge as CableEdgeT } from '../model/flow'
import { useEditor } from '../store/editor'
import { NODE_CENTER } from './DeviceNode'

/** Kablonun düğüm merkezinden itibaren kesildiği yarıçap (ikon kenarı). */
const TRIM = 36
/** Arayüz etiketinin düğüm merkezine uzaklığı. */
const LABEL_DIST = 56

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
  const dx = b.x - a.x
  const dy = b.y - a.y
  const len = Math.hypot(dx, dy) || 1
  const ux = dx / len
  const uy = dy / len
  const nx = -uy
  const ny = ux

  const idx = siblings.indexOf(id)
  const count = siblings.length
  // Tek kablo: hafif (yaklaşık 4%) eğim; çoklu: kardeşler arasında dağılır.
  const bend = count > 1 ? (idx - (count - 1) / 2) * 46 : Math.min(len * 0.04, 14)
  // Eğri ortasını yönün tersine çevirmemek için (a<->b sırası farklı olabilir) işareti sabitle.
  const sign = source < target ? 1 : -1
  const cx = (a.x + b.x) / 2 + nx * bend * sign
  const cy = (a.y + b.y) / 2 + ny * bend * sign

  // Uç noktalar: merkezden kontrol noktasına doğru TRIM kadar içeride.
  const dirA = unit(cx - a.x, cy - a.y)
  const dirB = unit(cx - b.x, cy - b.y)
  const p0 = { x: a.x + dirA.x * TRIM, y: a.y + dirA.y * TRIM }
  const p1 = { x: b.x + dirB.x * TRIM, y: b.y + dirB.y * TRIM }
  const path = `M ${p0.x} ${p0.y} Q ${cx} ${cy} ${p1.x} ${p1.y}`

  const la = { x: a.x + dirA.x * LABEL_DIST, y: a.y + dirA.y * LABEL_DIST }
  const lb = { x: b.x + dirB.x * LABEL_DIST, y: b.y + dirB.y * LABEL_DIST }
  const tooClose = len < LABEL_DIST * 2 + 20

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

function unit(x: number, y: number): { x: number; y: number } {
  const l = Math.hypot(x, y) || 1
  return { x: x / l, y: y / l }
}

export const CableEdgeComponent = memo(CableEdgeView)
