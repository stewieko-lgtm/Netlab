import { Panel } from '@xyflow/react'
import type { AnnotationKind } from '../../api/types'

const ITEMS: { kind: AnnotationKind; label: string; title: string }[] = [
  { kind: 'text', label: 'Not', title: 'Tuvale metin notu ekle' },
  { kind: 'rect', label: 'Dikdörtgen', title: 'Tuvale dikdörtgen alan ekle' },
  { kind: 'ellipse', label: 'Elips', title: 'Tuvale elips alan ekle' },
]

export function AnnotationToolbar({ onAdd }: { onAdd: (kind: AnnotationKind) => void }) {
  return (
    <Panel position="top-left" className="ann-toolbar">
      <div role="toolbar" aria-label="Not ve şekil araçları" className="ann-toolbar-in">
        {ITEMS.map((i) => (
          <button key={i.kind} type="button" className="btn" title={i.title} onClick={() => onAdd(i.kind)} data-testid={`add-${i.kind}`}>
            {i.label}
          </button>
        ))}
      </div>
    </Panel>
  )
}
