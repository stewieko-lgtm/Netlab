import { useCallback, useEffect, useReducer, useRef, useSyncExternalStore } from 'react'
import { Panel, ViewportPortal, useStoreApi } from '@xyflow/react'
import type { TraceType } from '../trace/sessions'
import { cableGeometry, pointAt, type CableGeometry } from '../model/cable'
import { useEditor } from '../store/editor'
import { useTrace } from '../store/trace'
import { glowAlpha, progress } from '../trace/player'
import { player } from '../trace/engine'
import { NODE_CENTER } from './DeviceNode'

const COLORS: Record<TraceType, string> = {
  'echo-request': '#3b82f6',
  'echo-reply': '#22c55e',
  'time-exceeded': '#f59e0b',
  'dest-unreachable': '#ef4444',
  'udp-probe': '#7dd3fc',
}

/** Paket merkezinin kablo uçlarından (ikon kenarı) uzaklığı (px). */
const END_INSET = 12

function Shape({ type }: { type: TraceType }) {
  const fill = COLORS[type]
  const common = { fill, stroke: '#ffffff', strokeWidth: 1.6 }
  switch (type) {
    case 'time-exceeded':
      return <path d="M 0 -9 L 9 0 L 0 9 L -9 0 Z" {...common} />
    case 'dest-unreachable':
      return <path d="M 0 -9 L 9 7 L -9 7 Z" {...common} />
    case 'udp-probe':
      return <rect x={-5} y={-5} width={10} height={10} rx={1.5} {...common} />
    default:
      return <circle r={7.5} {...common} />
  }
}

function useReducedMotion(): boolean {
  return useSyncExternalStore(
    (cb) => {
      const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
      mq.addEventListener('change', cb)
      return () => mq.removeEventListener('change', cb)
    },
    () => window.matchMedia('(prefers-reduced-motion: reduce)').matches,
  )
}

function useFast(): boolean {
  return useSyncExternalStore(
    (cb) => player.subscribe(cb),
    () => player.fast,
  )
}

/**
 * Canlı paket animasyon katmanı (yalnızca lab çalışırken): kenar geometrisi üzerinde hareket eden paketler,
 * sönen kenar parıltıları ve traceroute hop rozetleri. Akış yönetimi `Player` içindedir; burada yalnızca
 * rAF ile ilerletilir ve çizilir.
 */
export function PacketLayer() {
  const running = useEditor((s) => s.runtime.status === 'running')
  const reduced = useReducedMotion()
  const fast = useFast()
  const store = useStoreApi()
  const [, bump] = useReducer((x: number) => x + 1, 0)
  const nowRef = useRef(0)
  const raf = useRef(0)

  const loop = useCallback(
    (t: number) => {
      raf.current = 0
      nowRef.current = t
      const busy = player.tick(t, useTrace.getState().speed)
      bump()
      if (busy) raf.current = requestAnimationFrame(loop)
    },
    [bump],
  )
  const wake = useCallback(() => {
    if (raf.current === 0) raf.current = requestAnimationFrame(loop)
  }, [loop])

  useEffect(() => {
    if (!running) {
      player.reset()
      return
    }
    const off = player.subscribe(wake)
    wake()
    return () => {
      off()
      cancelAnimationFrame(raf.current)
      raf.current = 0
    }
  }, [running, wake])

  if (!running) return null

  const now = nowRef.current || performance.now()
  const { nodeLookup } = store.getState()
  const edges = useEditor.getState().edges
  const geoCache = new Map<string, { g: CableGeometry; source: string } | null>()
  const geo = (linkId: string) => {
    if (geoCache.has(linkId)) return geoCache.get(linkId) ?? null
    let res: { g: CableGeometry; source: string } | null = null
    const e = edges.find((x) => x.id === linkId)
    const sn = e && nodeLookup.get(e.source)
    const tn = e && nodeLookup.get(e.target)
    if (e && sn && tn) {
      const sibs = edges.filter((x) => (x.source === e.source && x.target === e.target) || (x.source === e.target && x.target === e.source))
      const c = (n: typeof sn) => ({ x: n.internals.positionAbsolute.x + NODE_CENTER.x, y: n.internals.positionAbsolute.y + NODE_CENTER.y })
      res = {
        g: cableGeometry(c(sn), c(tn), sibs.findIndex((x) => x.id === e.id), sibs.length, e.source < e.target ? 1 : -1),
        source: e.source,
      }
    }
    geoCache.set(linkId, res)
    return res
  }
  const glowMs = player.opt.glowMs

  return (
    <>
      <ViewportPortal>
        {/* Parıltı kablo katmanında (etiketlerin ve düğümlerin altında) çizilir. */}
        <svg className="packet-glow" width={1} height={1} style={{ position: 'absolute', left: 0, top: 0, overflow: 'visible', pointerEvents: 'none' }} data-testid="glow-layer">
          {player.glows.map((gl) => {
            const r = geo(gl.linkId)
            if (!r) return null
            const a = glowAlpha(gl, now, glowMs)
            return (
              <path
                key={gl.uid}
                d={r.g.path}
                fill="none"
                stroke={gl.color}
                strokeWidth={6}
                strokeLinecap="round"
                opacity={0.45 * a}
                data-testid="edge-glow"
              />
            )
          })}
        </svg>
        <svg className="packet-layer" width={1} height={1} style={{ position: 'absolute', left: 0, top: 0, overflow: 'visible', pointerEvents: 'none' }} data-testid="packet-layer">
          {!reduced &&
            player.active.map((p) => {
              const r = geo(p.ev.linkId)
              if (!r) return null
              const t = progress(p, now)
              // Paket ikonun içine girmesin: yol uçlarından şekil yarıçapı kadar içeride başlar/biter.
              const span = Math.hypot(r.g.p1.x - r.g.p0.x, r.g.p1.y - r.g.p0.y) || 1
              const m = Math.min(0.4, END_INSET / span)
              const tt = m + t * (1 - 2 * m)
              const pos = pointAt(r.g, p.ev.from === r.source ? tt : 1 - tt)
              return (
                <g key={p.uid} transform={`translate(${pos.x} ${pos.y})`} data-testid="packet" data-type={p.ev.type} data-seq={p.ev.seq}>
                  <Shape type={p.ev.type} />
                </g>
              )
            })}
          {player.badges.map((b) => {
            const n = nodeLookup.get(b.nodeId)
            if (!n) return null
            const x = n.internals.positionAbsolute.x + NODE_CENTER.x + 30
            const y = n.internals.positionAbsolute.y - 2
            return (
              <g key={b.uid} transform={`translate(${x} ${y})`} data-testid="hop-badge" data-hop={b.n}>
                <circle r={11} fill="#f59e0b" stroke="#ffffff" strokeWidth={2} />
                <text textAnchor="middle" dominantBaseline="central" fontSize={12} fontWeight={700} fill="#1f1500">
                  {b.n}
                </text>
              </g>
            )
          })}
        </svg>
      </ViewportPortal>
      {fast && (
        <Panel position="top-left">
          <div className="fast-chip" role="status" data-testid="fast-mode">
            Hızlı mod · bazı paketler atlandı
          </div>
        </Panel>
      )}
    </>
  )
}
