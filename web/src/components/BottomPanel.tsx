import { lazy, Suspense, useCallback, useEffect, useRef, type KeyboardEvent, type PointerEvent } from 'react'
import { useEditor } from '../store/editor'
import { BOTTOM_MIN, isNarrow, useUi, type ConsoleTab } from '../store/ui'
import { TracePanel } from './TracePanel'
import { LiveCapture } from './capture/LiveCapture'
import { useLiveCapture } from './capture/liveStore'

const TAB_BAR = 44
const VncConsole = lazy(() => import('./VncConsole').then((m) => ({ default: m.VncConsole })))
// xterm büyük olduğundan yalnızca ilk konsol açılınca yüklenir.
const ConsoleTerm = lazy(() => import('./ConsoleTerm').then((m) => ({ default: m.ConsoleTerm })))

const tabTitle = (c: ConsoleTab) => (c.type === 'vnc' ? `${c.name} (grafik)` : c.name)

/**
 * Alt panel: "Paket İzi" sekmesi ve düğüm başına konsol sekmeleri. Katlanabilir (yalnız sekme çubuğu kalır),
 * üst kenarından sürüklenerek yeniden boyutlandırılır. Konsol sekmeleri gizliyken de bağlı kalır.
 */
export function BottomPanel({ labId }: { labId: string }) {
  const open = useUi((s) => s.bottomPanelOpen)
  const setOpen = useUi((s) => s.setBottomPanelOpen)
  const height = useUi((s) => s.bottomHeight)
  const setHeight = useUi((s) => s.setBottomHeight)
  const tab = useUi((s) => s.bottomTab)
  const setTab = useUi((s) => s.setBottomTab)
  const consoles = useUi((s) => s.consoles)
  const closeConsole = useUi((s) => s.closeConsole)
  const status = useEditor((s) => s.runtime.status)
  const live = useLiveCapture((s) => s.live)
  const closeLive = useLiveCapture((s) => s.close)
  const drag = useRef<{ y: number; h: number } | null>(null)

  // Lab ilk kez çalışır duruma geçince iz paneli kendiliğinden açılır.
  const prev = useRef(status)
  useEffect(() => {
    if (prev.current !== 'running' && status === 'running') {
      useUi.getState().setBottomPanelOpen(true)
    }
    prev.current = status
  }, [status])

  const maxH = () => Math.max(BOTTOM_MIN, Math.round(window.innerHeight * (isNarrow() ? 0.26 : 0.7)))
  const onDown = (e: PointerEvent) => {
    drag.current = { y: e.clientY, h: height }
    e.currentTarget.setPointerCapture(e.pointerId)
  }
  const onMove = (e: PointerEvent) => {
    const d = drag.current
    if (!d) return
    setHeight(Math.min(maxH(), Math.max(BOTTOM_MIN, d.h + (d.y - e.clientY))))
  }
  const onUp = () => {
    drag.current = null
  }
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'ArrowUp') setHeight(Math.min(maxH(), height + 24))
    else if (e.key === 'ArrowDown') setHeight(Math.max(BOTTOM_MIN, height - 24))
    else return
    e.preventDefault()
  }
  const select = useCallback(
    (key: string) => {
      setTab(key)
      setOpen(true)
    },
    [setTab, setOpen],
  )

  return (
    <section
      className={`bottom-panel${open ? ' is-open' : ''}`}
      style={open ? { height: Math.min(height, maxH()) } : { height: TAB_BAR }}
      aria-label="Alt panel"
      data-testid="bottom-panel"
    >
      {open && (
        <div
          className="bottom-resize"
          role="separator"
          aria-orientation="horizontal"
          aria-label="Alt panel yüksekliği"
          tabIndex={0}
          onPointerDown={onDown}
          onPointerMove={onMove}
          onPointerUp={onUp}
          onPointerCancel={onUp}
          onKeyDown={onKey}
        />
      )}
      <div className="bottom-tabs" role="tablist">
        <button type="button" role="tab" aria-selected={tab === 'trace'} className="bottom-tab" onClick={() => select('trace')}>
          Paket İzi
        </button>
        {live && (
          <span className="bottom-tab-wrap" data-active={tab === 'capture'}>
            <button type="button" role="tab" aria-selected={tab === 'capture'} className="bottom-tab" onClick={() => select('capture')}>
              Yakalama: {live.linkId}
            </button>
            <button type="button" className="bottom-tab-close" aria-label="Canlı yakalamayı kapat" onClick={closeLive}>
              ×
            </button>
          </span>
        )}
        {consoles.map((c) => (
          <span key={c.key} className="bottom-tab-wrap" data-active={tab === c.key}>
            <button type="button" role="tab" aria-selected={tab === c.key} className="bottom-tab" onClick={() => select(c.key)}>
              {tabTitle(c)}
            </button>
            <button type="button" className="bottom-tab-close" aria-label={`${tabTitle(c)} konsolunu kapat`} onClick={() => closeConsole(c.key)}>
              ×
            </button>
          </span>
        ))}
        <button
          type="button"
          className="bottom-close"
          aria-label={open ? 'Alt paneli katla' : 'Alt paneli aç'}
          aria-expanded={open}
          onClick={() => setOpen(!open)}
        >
          {open ? '▾' : '▴'}
        </button>
      </div>
      <div className="bottom-content" role="tabpanel" hidden={!open}>
          <div className="bottom-pane" hidden={tab !== 'trace'}>
            <TracePanel />
          </div>
          {live && (
            <div className="bottom-pane" hidden={tab !== 'capture'}>
              <LiveCapture key={live.capId} labId={live.labId} capId={live.capId} linkId={live.linkId} onClose={closeLive} />
            </div>
          )}
          {consoles.map((c) => (
            <div key={c.key} className="bottom-pane bottom-pane-console" hidden={tab !== c.key}>
              <Suspense fallback={<p className="muted tempty">Konsol yükleniyor…</p>}>
                {c.type === 'vnc' ? (
                  <VncConsole labId={labId} nodeId={c.nodeId} active={open && tab === c.key} />
                ) : (
                  <ConsoleTerm labId={labId} nodeId={c.nodeId} active={open && tab === c.key} />
                )}
              </Suspense>
            </div>
          ))}
      </div>
    </section>
  )
}
