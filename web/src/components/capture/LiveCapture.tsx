import { useEffect, useMemo, useRef, useState } from 'react'
import { captureWsUrl } from '../../api/client'
import type { CapturePacket } from '../../api/types'
import { matchesProto, parseCaptureMessage, reasonLabel } from './format'
import { MAX_ROWS, RingBuffer } from './ring'

type WsState = 'connecting' | 'live' | 'ended' | 'error'

const STATE_TEXT: Record<WsState, string> = {
  connecting: 'Bağlanıyor…',
  live: 'Canlı',
  ended: 'Yakalama bitti / bağlantı kapandı',
  error: 'Bağlantı hatası',
}

/** Canlı paket tablosu: WebSocket'ten gelen satırlar 1000'lik halka tamponda tutulur. */
export function LiveCapture({ labId, capId, linkId, onClose }: { labId: string; capId: string; linkId: string; onClose: () => void }) {
  const ring = useRef(new RingBuffer<CapturePacket>(MAX_ROWS))
  const total = useRef(0)
  const [rows, setRows] = useState<CapturePacket[]>([])
  const [count, setCount] = useState(0)
  const [state, setState] = useState<WsState>('connecting')
  const [endReason, setEndReason] = useState<string | null>(null)
  const [paused, setPaused] = useState(false)
  const [filter, setFilter] = useState('')
  const pausedRef = useRef(false)
  const dirty = useRef(false)
  const scroller = useRef<HTMLDivElement>(null)
  const stick = useRef(true)

  useEffect(() => {
    pausedRef.current = paused
    if (!paused) dirty.current = true
  }, [paused])

  useEffect(() => {
    const ws = new WebSocket(captureWsUrl(labId, capId))
    ws.onopen = () => setState('live')
    ws.onmessage = (ev) => {
      if (typeof ev.data !== 'string') return
      const m = parseCaptureMessage(ev.data)
      if (m.kind === 'packet') {
        ring.current.push(m.packet)
        total.current++
        dirty.current = true
      } else if (m.kind === 'end') {
        setEndReason(reasonLabel(m.reason) || m.reason)
        setState('ended')
        ws.close(1000)
      }
    }
    ws.onerror = () => setState((s) => (s === 'live' ? s : 'error'))
    ws.onclose = () => setState((s) => (s === 'error' ? s : 'ended'))
    // Ekran en çok 5 kez/sn güncellenir; duraklatılınca görüntü donar (tampon dolmaya devam eder).
    const timer = window.setInterval(() => {
      if (!dirty.current || pausedRef.current) return
      dirty.current = false
      setRows(ring.current.toArray())
      setCount(total.current)
    }, 200)
    return () => {
      window.clearInterval(timer)
      ws.onclose = null
      ws.onerror = null
      ws.onmessage = null
      if (ws.readyState === WebSocket.OPEN) ws.close()
      else if (ws.readyState === WebSocket.CONNECTING) ws.onopen = () => ws.close()
    }
  }, [labId, capId])

  const statusText = state === 'ended' && endReason !== null ? `Bitti${endReason ? ` (${endReason})` : ''}` : STATE_TEXT[state]
  const shown = useMemo(() => rows.filter((p) => matchesProto(p, filter)), [rows, filter])

  useEffect(() => {
    const el = scroller.current
    if (el && stick.current) el.scrollTop = el.scrollHeight
  }, [shown])

  const clear = () => {
    ring.current.clear()
    total.current = 0
    setRows([])
    setCount(0)
  }

  return (
    <div className="live-cap" data-testid="live-capture">
      <div className="live-bar">
        <strong>Yakalama: {linkId}</strong>
        <span className={`live-state is-${state}`} role="status">
          {statusText}
        </span>
        <span className="muted small">
          {count} paket{count > MAX_ROWS ? ` (son ${MAX_ROWS} gösteriliyor)` : ''}
        </span>
        <input
          type="text"
          className="live-filter"
          value={filter}
          placeholder="Protokol filtresi (ör. icmp)"
          aria-label="Protokol filtresi"
          spellCheck={false}
          onChange={(e) => setFilter(e.target.value)}
        />
        <button type="button" className="btn btn-small" onClick={() => setPaused((v) => !v)} aria-pressed={paused}>
          {paused ? 'Devam' : 'Duraklat'}
        </button>
        <button type="button" className="btn btn-small" onClick={clear}>
          Temizle
        </button>
        <button type="button" className="btn btn-small" onClick={onClose}>
          Kapat
        </button>
      </div>
      <div
        className="live-scroll"
        ref={scroller}
        onScroll={(e) => {
          const el = e.currentTarget
          stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24
        }}
      >
        <table className="live-table">
          <thead>
            <tr>
              <th>Zaman</th>
              <th>Kaynak</th>
              <th>Hedef</th>
              <th>Protokol</th>
              <th>Uzunluk</th>
              <th>Bilgi</th>
            </tr>
          </thead>
          <tbody>
            {shown.length === 0 && (
              <tr>
                <td colSpan={6} className="muted tempty">
                  {state === 'live' ? 'Paket bekleniyor…' : statusText}
                </td>
              </tr>
            )}
            {shown.map((p, i) => (
              <tr key={i}>
                <td>{p.t}</td>
                <td>{p.src}</td>
                <td>{p.dst}</td>
                <td>{p.proto}</td>
                <td>{p.len}</td>
                <td className="live-info">{p.info}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
