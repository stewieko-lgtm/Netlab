import { memo, useEffect, useRef, useState } from 'react'
import { NodeResizer, type NodeProps } from '@xyflow/react'
import { MIN_ANN_SIZE, type AnnotationFlowNode } from '../../model/annotations'
import { ANN_DEFAULT_COLOR } from '../../model/annotations'
import { useEditor } from '../../store/editor'

const DEFAULT_FONT = { text: 16, rect: 14, ellipse: 14 } as const

function AnnotationNodeImpl({ data, selected }: NodeProps<AnnotationFlowNode>) {
  const a = data.annotation
  const updateAnnotation = useEditor((s) => s.updateAnnotation)
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const ref = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    if (editing) {
      ref.current?.focus()
      ref.current?.select()
    }
  }, [editing])

  const start = () => {
    setDraft(a.text ?? '')
    setEditing(true)
  }
  const commit = () => {
    setEditing(false)
    if (draft !== (a.text ?? '')) updateAnnotation(a.id, { text: draft })
  }

  const color = a.color ?? ANN_DEFAULT_COLOR
  const opacity = a.opacity ?? 1
  const fontSize = a.fontSize && a.fontSize > 0 ? a.fontSize : DEFAULT_FONT[a.kind]
  const shape = a.kind !== 'text'

  return (
    <div
      className={`ann ann-${a.kind}${selected ? ' is-selected' : ''}`}
      style={{ fontSize, ...(a.kind === 'text' ? { color: a.color, opacity } : {}) }}
      onDoubleClick={(e) => {
        e.stopPropagation()
        start()
      }}
      data-testid={`annotation-${a.id}`}
    >
      <NodeResizer isVisible={selected} minWidth={MIN_ANN_SIZE.w} minHeight={MIN_ANN_SIZE.h} lineClassName="ann-resize-line" handleClassName="ann-resize-handle" />
      {shape && <div className="ann-fill" style={{ background: color, opacity, borderColor: color }} />}
      {editing ? (
        <textarea
          ref={ref}
          className="ann-edit nodrag nowheel nopan"
          value={draft}
          aria-label="Not metni"
          onChange={(e) => setDraft(e.target.value)}
          onBlur={commit}
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              e.preventDefault()
              commit()
            }
          }}
        />
      ) : (
        <div className="ann-text">{a.text || (selected ? <span className="ann-placeholder">Çift tıklayıp yazın</span> : '')}</div>
      )}
    </div>
  )
}

export const AnnotationNodeComponent = memo(AnnotationNodeImpl)
