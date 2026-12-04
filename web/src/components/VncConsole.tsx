import { useCallback, useEffect, useRef, useState } from 'react'

/** noVNC için asgari tip tanımı (paket tip sağlamıyor). */
interface RfbLike extends EventTarget {
  scaleViewport: boolean
  resizeSession: boolean
  focusOnClick: boolean
  disconnect(): void
  sendCtrlAltDel(): void
  clipboardPasteFrom(text: string): void
  focus(): void
}
type RfbCtor = new (target: HTMLElement, url: string, opts?: Record<string, unknown>) => RfbLike

type VncState = 'connecting' | 'open' | 'closed'
const STATE_TEXT: Record<VncState, string> = { connecting: 'Bağlanıyor…', open: 'Bağlı', closed: 'Bağlantı kesildi' }

/** Tek düğümün grafik konsolu: /ws/vnc/{lab}/{node} üzerinden ham RFB (noVNC, ilk kullanımda yüklenir). */
export function VncConsole({ labId, nodeId, active }: { labId: string; nodeId: string; active: boolean }) {
  const screen = useRef<HTMLDivElement>(null)
  const rfbRef = useRef<RfbLike | null>(null)
  const [state, setState] = useState<VncState>('connecting')
  const [err, setErr] = useState('')
  const [paste, setPaste] = useState('')
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const el = screen.current
    if (!el) return
    let dead = false
    let rfb: RfbLike | null = null
    setState('connecting')
    setErr('')
    void import('@novnc/novnc')
      .then((m) => {
        if (dead) return
        const RFB = (m as unknown as { default: RfbCtor }).default
        const proto = location.protocol === 'https:' ? 'wss' : 'ws'
        rfb = new RFB(el, `${proto}://${location.host}/ws/vnc/${encodeURIComponent(labId)}/${encodeURIComponent(nodeId)}`)
        rfb.scaleViewport = true
        rfb.resizeSession = false
        rfbRef.current = rfb
        rfb.addEventListener('connect', () => !dead && setState('open'))
        rfb.addEventListener('disconnect', () => {
          if (dead) return
          rfbRef.current = null
          setState('closed')
        })
        rfb.addEventListener('securityfailure', (e) => {
          const reason = (e as CustomEvent<{ reason?: string }>).detail?.reason
          if (!dead) setErr(reason ? `Güvenlik hatası: ${reason}` : 'Güvenlik hatası.')
        })
      })
      .catch(() => {
        if (!dead) {
          setErr('Grafik konsol bileşeni yüklenemedi.')
          setState('closed')
        }
      })
    return () => {
      dead = true
      rfbRef.current = null
      try {
        rfb?.disconnect()
      } catch {
        /* zaten kapalı */
      }
    }
  }, [labId, nodeId, attempt])

  useEffect(() => {
    if (active) rfbRef.current?.focus()
  }, [active, state])

  const sendPaste = useCallback(() => {
    if (!paste) return
    rfbRef.current?.clipboardPasteFrom(paste)
    rfbRef.current?.focus()
  }, [paste])

  const fullscreen = useCallback(() => {
    const wrap = screen.current?.parentElement
    if (!wrap) return
    if (document.fullscreenElement) void document.exitFullscreen()
    else void wrap.requestFullscreen?.()
  }, [])

  const open = state === 'open'
  return (
    <div className="vnc-wrap" data-testid={`vnc-${nodeId}`} data-state={state}>
      <div className="vnc-bar">
        <span className={`vnc-state is-${state}`} role="status">
          {STATE_TEXT[state]}
        </span>
        {err && (
          <span className="vnc-err" role="alert">
            {err}
          </span>
        )}
        <span className="vnc-spacer" />
        {state === 'closed' && (
          <button type="button" className="btn btn-small" onClick={() => setAttempt((n) => n + 1)}>
            Yeniden bağlan
          </button>
        )}
        <button type="button" className="btn btn-small" disabled={!open} onClick={() => rfbRef.current?.sendCtrlAltDel()}>
          Ctrl+Alt+Del
        </button>
        <input
          type="text"
          className="vnc-paste"
          value={paste}
          placeholder="Panoya yapıştır…"
          aria-label="Uzak panoya yapıştırılacak metin"
          disabled={!open}
          onChange={(e) => setPaste(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') sendPaste()
          }}
        />
        <button type="button" className="btn btn-small" disabled={!open || !paste} onClick={sendPaste}>
          Gönder
        </button>
        <button type="button" className="btn btn-small" onClick={fullscreen}>
          Tam ekran
        </button>
      </div>
      <div className="vnc-screen" ref={screen} />
    </div>
  )
}
