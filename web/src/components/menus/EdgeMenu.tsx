import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { isLocked, useEditor } from '../../store/editor'
import { useUi } from '../../store/ui'
import { startAndWatch, watchLatest } from '../capture/actions'
import { IMPAIR_FIRST_INPUT_ID } from '../inspector/LinkImpairSection'

export interface EdgeMenuProps {
  edgeId: string
  /** Ekran koordinatları (clientX/clientY). */
  x: number
  y: number
  onClose: () => void
}

/** Kabloyu tek seçili yapar (Inspector kablo bölümü açılsın diye). */
function selectOnly(edgeId: string): void {
  useEditor.setState((s) => ({
    selectedAnnotation: null,
    nodes: s.nodes.some((n) => n.selected) ? s.nodes.map((n) => (n.selected ? { ...n, selected: false } : n)) : s.nodes,
    edges: s.edges.map((e) => (e.selected === (e.id === edgeId) ? e : { ...e, selected: e.id === edgeId })),
  }))
}

/** Kablo bağlam menüsü: bağlantı bozma, yakalama, canlı izleme, silme. */
export function EdgeMenu({ edgeId, x, y, onClose }: EdgeMenuProps) {
  const labId = useEditor((s) => s.meta?.id ?? '')
  const running = useEditor((s) => s.runtime.status === 'running')
  const locked = useEditor((s) => isLocked(s.runtime.status))
  const removeEdge = useEditor((s) => s.removeEdge)
  const ref = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState({ left: x, top: y })

  // Ekran dışına taşmasın.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const r = el.getBoundingClientRect()
    setPos({ left: Math.max(4, Math.min(x, window.innerWidth - r.width - 4)), top: Math.max(4, Math.min(y, window.innerHeight - r.height - 4)) })
  }, [x, y])

  useEffect(() => {
    ref.current?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus()
    const down = (e: PointerEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) onClose()
    }
    const key = (e: globalThis.KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    document.addEventListener('pointerdown', down, true)
    document.addEventListener('keydown', key)
    return () => {
      document.removeEventListener('pointerdown', down, true)
      document.removeEventListener('keydown', key)
    }
  }, [onClose])

  const onKey = (e: KeyboardEvent) => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    const items = Array.from(ref.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])
    if (items.length === 0) return
    const i = items.indexOf(document.activeElement as HTMLButtonElement)
    items[(i + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length]?.focus()
    e.preventDefault()
  }

  const run = (fn: () => void) => () => {
    onClose()
    fn()
  }

  const openImpair = () => {
    selectOnly(edgeId)
    useUi.getState().setInspectorOpen(true)
    window.setTimeout(() => document.getElementById(IMPAIR_FIRST_INPUT_ID)?.focus(), 80)
  }

  return (
    <div ref={ref} className="edge-menu" style={pos} role="menu" aria-label="Kablo menüsü" onKeyDown={onKey} onContextMenu={(e) => e.preventDefault()}>
      <button type="button" role="menuitem" className="edge-menu-item" onClick={run(openImpair)}>
        Bağlantı bozma…
      </button>
      <button type="button" role="menuitem" className="edge-menu-item" disabled={!running} onClick={run(() => void startAndWatch(labId, edgeId, 'a'))}>
        Yakalamayı başlat (a ucu)
      </button>
      <button type="button" role="menuitem" className="edge-menu-item" disabled={!running} onClick={run(() => void watchLatest(labId, edgeId))}>
        Canlı izle
      </button>
      <button type="button" role="menuitem" className="edge-menu-item is-danger" disabled={locked} onClick={run(() => removeEdge(edgeId))}>
        Kabloyu sil
      </button>
    </div>
  )
}
