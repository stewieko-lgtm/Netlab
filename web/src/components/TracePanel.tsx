import { useMemo, useState, useSyncExternalStore } from 'react'
import { useEditor } from '../store/editor'
import { useTrace } from '../store/trace'
import { clearTrace, player } from '../trace/engine'
import { describeDirection, describeLink, nameResolver } from '../trace/describe'
import { groupSessions, pathSummary, relMs, seqTtlText, sessionColor, sessionTitle, TYPE_LABEL, type TraceSession } from '../trace/sessions'

function useFast(): boolean {
  return useSyncExternalStore(
    (cb) => player.subscribe(cb),
    () => player.fast,
  )
}

function SessionView({ s, open, onToggle }: { s: TraceSession; open: boolean; onToggle: () => void }) {
  const nodes = useEditor((st) => st.nodes)
  const edges = useEditor((st) => st.edges)
  const name = useMemo(() => nameResolver(nodes), [nodes])
  const replayAll = () => player.replay(s.events, performance.now())
  return (
    <div className="tsess" data-testid="trace-session" data-kind={s.kind} data-hops={s.events.length}>
      <div className="tsess-head">
        <button type="button" className="tsess-toggle" onClick={onToggle} aria-expanded={open} aria-label={open ? 'Oturumu daralt' : 'Oturumu genişlet'}>
          {open ? '▾' : '▸'}
        </button>
        <button type="button" className="tsess-title" onClick={replayAll} title="Tüm oturumu yeniden oynat">
          <span className="tsess-dot" style={{ background: sessionColor(s.key) }} />
          <strong>{sessionTitle(s, name)}</strong>
          <span className="muted small">{s.events.length} paket · ▶ yeniden oynat</span>
        </button>
      </div>
      {s.kind === 'traceroute' && s.path.length > 1 && (
        <div className="tsess-path" data-testid="trace-path">
          Yol: {pathSummary(s, name)}
        </div>
      )}
      {open && (
        <table className="ttable">
          <thead>
            <tr>
              <th>Zaman</th>
              <th>Kablo</th>
              <th>Yön</th>
              <th>Tür</th>
              <th>seq / TTL</th>
            </tr>
          </thead>
          <tbody>
            {s.events.map((e, i) => (
              <tr
                key={i}
                data-testid="hop-row"
                className={`ttype-${e.type}`}
                tabIndex={0}
                title="Bu hop'u yeniden oynat"
                onClick={() => player.replay([e], performance.now())}
                onKeyDown={(ev) => {
                  if (ev.key === 'Enter' || ev.key === ' ') {
                    ev.preventDefault()
                    player.replay([e], performance.now())
                  }
                }}
              >
                <td className="mono">{relMs(e, s.t0)}</td>
                <td className="mono">{describeLink(e.linkId, edges, name)}</td>
                <td className="mono">{describeDirection(e, name)}</td>
                <td>
                  <span className={`tchip tchip-${e.type}`}>{TYPE_LABEL[e.type]}</span>
                </td>
                <td className="mono">{seqTtlText(e)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}

export function TracePanel() {
  const events = useTrace((s) => s.events)
  const paused = useTrace((s) => s.paused)
  const speed = useTrace((s) => s.speed)
  const linkErrors = useTrace((s) => s.linkErrors)
  const setPaused = useTrace((s) => s.setPaused)
  const setSpeed = useTrace((s) => s.setSpeed)
  const running = useEditor((s) => s.runtime.status === 'running')
  const stateError = useEditor((s) => s.runtime.traceError)
  const edges = useEditor((s) => s.edges)
  const nodes = useEditor((s) => s.nodes)
  const fast = useFast()
  const name = useMemo(() => nameResolver(nodes), [nodes])
  const sessions = useMemo(() => groupSessions(events), [events])
  // Açık/kapalı durumu: kullanıcı dokunmadıysa yalnızca en yeni oturum açıktır.
  const [opened, setOpened] = useState<Record<string, boolean>>({})
  const latest = sessions[0]?.id
  const isOpen = (id: string) => (id in opened ? (opened[id] as boolean) : id === latest)
  const toggle = (id: string) => setOpened((o) => ({ ...o, [id]: !isOpen(id) }))
  const errs = Object.entries(linkErrors)

  return (
    <div className="tpanel">
      <div className="ttoolbar">
        <button
          type="button"
          className="btn btn-small"
          aria-pressed={paused}
          onClick={() => {
            if (!paused) player.clearPending()
            setPaused(!paused)
          }}
        >
          {paused ? '▶ Devam' : '❚❚ Duraklat'}
        </button>
        <button type="button" className="btn btn-small" onClick={clearTrace}>
          Temizle
        </button>
        <label className="tspeed">
          <span className="small muted">Hız</span>
          <input
            type="range"
            min={0.5}
            max={2}
            step={0.25}
            value={speed}
            aria-label="Animasyon hızı"
            onChange={(e) => setSpeed(Number(e.target.value))}
          />
          <span className="mono small" data-testid="speed-value">
            {speed}×
          </span>
        </label>
        {paused && <span className="tchip tchip-warn">Animasyon duraklatıldı · olaylar toplanıyor</span>}
        {fast && <span className="tchip tchip-warn">Hızlı mod: bazı paketler animasyonda atlandı</span>}
        <span className="spacer" />
        <span className="muted small">{events.length} olay</span>
      </div>
      {(errs.length > 0 || stateError) && (
        <div className="twarn" role="alert">
          Paket izleme uyarısı:{' '}
          {[...(stateError ? [stateError] : []), ...errs.map(([id, m]) => `${describeLink(id, edges, name)}: ${m}`)].join(' · ')}
        </div>
      )}
      <div className="tlist">
        {sessions.length === 0 ? (
          <p className="muted tempty">
            {running
              ? 'Henüz paket yok. Bir cihazın konsolunda ping ya da traceroute çalıştırın; paketlerin yolu burada ve tuvalde canlı görünür.'
              : 'Lab çalışırken ping ve traceroute paketleri burada listelenir.'}
          </p>
        ) : (
          sessions.map((s) => <SessionView key={s.id} s={s} open={isOpen(s.id)} onToggle={() => toggle(s.id)} />)
        )}
      </div>
    </div>
  )
}
