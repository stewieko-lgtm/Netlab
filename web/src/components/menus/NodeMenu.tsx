import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import type { NodeAction } from '../../api/types'
import { hasConsole, openConsoleFor } from '../../actions'
import { actionState, actionText, consoleState, hasSnapshots, resetDiskState, resetDiskText } from '../../model/nodeops'
import { resetNodeDisks, runNodeAction } from '../../nodeActions'
import { useEditor } from '../../store/editor'
import { isNarrow, useUi } from '../../store/ui'
import { ConfirmDialog } from '../ConfirmDialog'

export interface NodeMenuProps {
  nodeId: string
  /** Ekran koordinatları (clientX/clientY). */
  x: number
  y: number
  onClose: () => void
}

interface Item {
  key: string
  label: string
  enabled: boolean
  reason?: string
  danger?: boolean
  run: () => void
}

const MARGIN = 8

/** Düğüm bağlam menüsü: çoklu seçimde seçili tüm düğümlere uygulanır. */
export function NodeMenu({ nodeId, x, y, onClose }: NodeMenuProps) {
  const nodes = useEditor((s) => s.nodes)
  const labStatus = useEditor((s) => s.runtime.status)
  const nodeStatus = useEditor((s) => s.runtime.nodes)
  const ref = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState({ left: x, top: y })
  const [confirm, setConfirm] = useState<string[] | null>(null)

  const targets = useMemo(() => {
    const sel = nodes.filter((n) => n.selected)
    return sel.length > 1 && sel.some((n) => n.id === nodeId) ? sel : nodes.filter((n) => n.id === nodeId)
  }, [nodes, nodeId])
  const clicked = nodes.find((n) => n.id === nodeId)

  const items = useMemo<Item[]>(() => {
    const out: Item[] = []
    const st = (id: string) => nodeStatus[id]
    const actions: NodeAction[] = ['start', 'stop', 'restart']
    for (const a of actions) {
      const states = targets.map((n) => ({ id: n.id, r: actionState(a, n.data.kind, labStatus, st(n.id)) })).filter((t) => t.r.visible)
      if (states.length === 0) continue
      const ok = states.filter((t) => t.r.enabled).map((t) => t.id)
      out.push({
        key: a,
        label: actionText(a, ok.length || states.length),
        enabled: ok.length > 0,
        reason: states[0]?.r.reason,
        run: () => void runNodeAction(a, ok),
      })
    }
    if (clicked && targets.length === 1 && hasConsole(clicked.data.kind)) {
      out.push({
        key: 'console',
        label: 'Konsol aç',
        enabled: consoleState(clicked.data.kind, labStatus, st(clicked.id)),
        reason: 'Konsol için lab çalışıyor olmalı.',
        run: () => openConsoleFor(clicked.id),
      })
    }
    const resets = targets.map((n) => ({ id: n.id, r: resetDiskState(n.data.kind, labStatus, st(n.id)) })).filter((t) => t.r.visible)
    if (resets.length > 0) {
      const ok = resets.filter((t) => t.r.enabled).map((t) => t.id)
      out.push({
        key: 'reset',
        label: resetDiskText(ok.length || resets.length),
        enabled: ok.length > 0,
        reason: resets[0]?.r.reason,
        danger: true,
        run: () => setConfirm(ok),
      })
    }
    if (clicked && targets.length === 1 && hasSnapshots(clicked.data.kind)) {
      out.push({
        key: 'snapshots',
        label: 'Snapshot\'lar…',
        enabled: true,
        run: () => {
          // Düğümü tek seçili yap ve özellikler panelindeki snapshot bölümüne götür.
          useEditor.setState((s) => ({
            nodes: s.nodes.map((n) => ({ ...n, selected: n.id === clicked.id })),
            edges: s.edges.map((e) => ({ ...e, selected: false })),
            selectedAnnotation: null,
          }))
          useUi.getState().setInspectorOpen(true)
          requestAnimationFrame(() => requestAnimationFrame(() => document.getElementById('snapshot-section')?.scrollIntoView({ block: 'nearest' })))
        },
      })
    }
    return out
  }, [targets, clicked, labStatus, nodeStatus])

  // Ekran dışına taşmayı önle.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const r = el.getBoundingClientRect()
    const left = Math.max(MARGIN, Math.min(x, window.innerWidth - r.width - MARGIN))
    const top = Math.max(MARGIN, Math.min(y, window.innerHeight - r.height - MARGIN))
    setPos({ left, top })
  }, [x, y, items.length])

  const focusItem = (i: number) => {
    const els = ref.current?.querySelectorAll<HTMLElement>('[role="menuitem"]')
    if (!els || els.length === 0) return
    els[(i + els.length) % els.length]?.focus()
  }

  useEffect(() => {
    if (confirm) return
    focusItem(0)
    const down = (e: PointerEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) onClose()
    }
    const key = (e: globalThis.KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    document.addEventListener('pointerdown', down, true)
    document.addEventListener('keydown', key)
    window.addEventListener('resize', onClose)
    window.addEventListener('blur', onClose)
    return () => {
      document.removeEventListener('pointerdown', down, true)
      document.removeEventListener('keydown', key)
      window.removeEventListener('resize', onClose)
      window.removeEventListener('blur', onClose)
    }
  }, [confirm, onClose])

  const empty = !confirm && items.length === 0
  useEffect(() => {
    // Gösterilecek bir şey yok (ör. yalnız anahtar/internet): menü açılmaz.
    if (empty) onClose()
  }, [empty, onClose])

  if (confirm) {
    const names = confirm.map((id) => nodes.find((n) => n.id === id)?.data.name ?? id)
    return (
      <ConfirmDialog
        title={resetDiskText(confirm.length)}
        confirmLabel="Sıfırla"
        danger
        onConfirm={() => resetNodeDisks(confirm)}
        onClose={onClose}
      >
        <p>
          {names.join(', ')} için kalıcı disk ve tüm snapshot'lar silinecek; sonraki başlatmada cihaz imajdan temiz başlar. Bu işlem geri alınamaz.
        </p>
      </ConfirmDialog>
    )
  }

  if (empty) return null

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const els = [...(ref.current?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])]
    const i = els.indexOf(document.activeElement as HTMLElement)
    if (e.key === 'ArrowDown') focusItem(i + 1)
    else if (e.key === 'ArrowUp') focusItem(i < 0 ? -1 : i - 1)
    else if (e.key === 'Home') focusItem(0)
    else if (e.key === 'End') focusItem(-1)
    else if (e.key === 'Tab') onClose()
    else return
    if (e.key !== 'Tab') e.preventDefault()
  }

  const title = targets.length > 1 ? `${targets.length} düğüm` : (clicked?.data.name ?? nodeId)
  return (
    <div
      ref={ref}
      className={`ctx-menu${isNarrow() ? ' is-narrow' : ''}`}
      style={{ left: pos.left, top: pos.top }}
      role="menu"
      aria-label={`${title} işlemleri`}
      onKeyDown={onKeyDown}
      onContextMenu={(e) => e.preventDefault()}
    >
      <div className="ctx-title" aria-hidden="true">
        {title}
      </div>
      {items.map((it) => (
        <button
          key={it.key}
          type="button"
          role="menuitem"
          className={`ctx-item${it.danger ? ' is-danger' : ''}`}
          aria-disabled={!it.enabled}
          title={!it.enabled ? it.reason : undefined}
          data-testid={`ctx-${it.key}`}
          onClick={() => {
            if (!it.enabled) return
            // Onay gerektiren öğe menüyü açık tutar (diyalog aynı bileşende).
            if (it.key !== 'reset') onClose()
            it.run()
          }}
        >
          {it.label}
        </button>
      ))}
    </div>
  )
}
