import { useEffect, useRef, useState } from 'react'
import { getNodesBounds, getViewportForBounds } from '@xyflow/react'
import type { Rect } from '@xyflow/react'
import { useEditor } from '../../store/editor'
import { useUi } from '../../store/ui'
import { exportFileName } from './exportName'

export interface ExportImageButtonProps {
  labName?: string
}

type Format = 'png' | 'svg'

const PAD = 40
const MAX_SIDE = 8000
const MIN_SIDE = 200

/** Diyagramı (düğümler + notlar) kapsayan sınırlar; boşsa null. */
function diagramBounds(): Rect | null {
  const { nodes, annotations } = useEditor.getState()
  const rects: Rect[] = []
  if (nodes.length > 0) rects.push(getNodesBounds(nodes))
  for (const a of annotations) rects.push({ x: a.x, y: a.y, width: a.w, height: a.h })
  if (rects.length === 0) return null
  const x1 = Math.min(...rects.map((r) => r.x))
  const y1 = Math.min(...rects.map((r) => r.y))
  const x2 = Math.max(...rects.map((r) => r.x + r.width))
  const y2 = Math.max(...rects.map((r) => r.y + r.height))
  return { x: x1, y: y1, width: x2 - x1, height: y2 - y1 }
}

function download(url: string, name: string): void {
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
}

/** MiniMap/Controls/panel gibi arayüz öğelerini görüntüden çıkarır. */
function keep(el: HTMLElement): boolean {
  const c = el.classList
  if (!c) return true
  return !(
    c.contains('react-flow__minimap') ||
    c.contains('react-flow__controls') ||
    c.contains('react-flow__panel') ||
    c.contains('react-flow__resize-control') ||
    [...c].some((n) => n.startsWith('ann-resize-'))
  )
}

async function exportImage(format: Format, labName: string | undefined): Promise<void> {
  const bounds = diagramBounds()
  if (!bounds) throw new Error('Dışa aktarılacak bir şey yok.')
  const el = document.querySelector<HTMLElement>('.react-flow__viewport')
  if (!el) throw new Error('Tuval bulunamadı.')

  const w = Math.min(MAX_SIDE, Math.max(MIN_SIDE, Math.ceil(bounds.width + PAD * 2)))
  const h = Math.min(MAX_SIDE, Math.max(MIN_SIDE, Math.ceil(bounds.height + PAD * 2)))
  const vp = getViewportForBounds(bounds, w, h, 0.05, 2, PAD / Math.min(w, h))
  const bg = getComputedStyle(document.documentElement).getPropertyValue('--canvas').trim() || '#0f1620'

  const { toPng, toSvg } = await import('html-to-image')
  const opts = {
    backgroundColor: bg,
    width: w,
    height: h,
    skipFonts: true,
    filter: keep,
    style: { width: `${w}px`, height: `${h}px`, transform: `translate(${vp.x}px, ${vp.y}px) scale(${vp.zoom})` },
  }
  el.classList.add('exporting')
  try {
    const url = format === 'png' ? await toPng(el, { ...opts, pixelRatio: 2 }) : await toSvg(el, opts)
    download(url, exportFileName(labName, format))
  } finally {
    el.classList.remove('exporting')
  }
}

/** Üst çubukta "Görüntü" menüsü: PNG / SVG dışa aktarma. */
export function ExportImageButton({ labName }: ExportImageButtonProps) {
  const empty = useEditor((s) => s.nodes.length === 0 && s.annotations.length === 0)
  const showToast = useUi((s) => s.showToast)
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  const run = async (f: Format) => {
    setOpen(false)
    setBusy(true)
    try {
      await exportImage(f, labName)
    } catch (e) {
      showToast(`Görüntü dışa aktarılamadı: ${e instanceof Error ? e.message : String(e)}`)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="tb-menu tb-export" ref={ref}>
      <button
        type="button"
        className="btn"
        onClick={() => setOpen((v) => !v)}
        disabled={empty || busy}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label="Görüntü olarak dışa aktar"
        title={empty ? 'Tuval boş' : 'Diyagramı görüntü olarak dışa aktar'}
      >
        {busy ? 'Hazırlanıyor…' : 'Görüntü ▾'}
      </button>
      {open && (
        <div className="tb-menu-list" role="menu">
          <button type="button" role="menuitem" className="tb-menu-item" onClick={() => void run('png')}>
            PNG
          </button>
          <button type="button" role="menuitem" className="tb-menu-item" onClick={() => void run('svg')}>
            SVG
          </button>
        </div>
      )}
    </div>
  )
}
