import { useEffect, useRef, useState } from 'react'
import { api } from '../../api/client'
import type { SystemInfo } from '../../api/types'
import { createPoller } from './resourcePoller'
import { bootText, fmtGiB, fmtKsm, fmtMiB, fmtPct, fmtSwap, isHighUsage, ksmBadge, labNodes } from './resourceFormat'

export interface ResourceIndicatorProps {
  labId?: string
}

/** CPU/bellek/disk kaynak göstergesi; backend yoksa (501/hata) gizlenir. */
export function ResourceIndicator({ labId }: ResourceIndicatorProps) {
  const [info, setInfo] = useState<SystemInfo | null>(null)
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const poller = createPoller<SystemInfo>({
      fetch: () => api.getSystem(labId),
      onData: setInfo,
      onHide: () => {
        setInfo(null)
        setOpen(false)
      },
    })
    const onVis = () => poller.notifyVisibility()
    document.addEventListener('visibilitychange', onVis)
    poller.start()
    return () => {
      document.removeEventListener('visibilitychange', onVis)
      poller.stop()
    }
  }, [labId])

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

  if (!info) return null
  const high = isHighUsage(info)
  const nodes = labNodes(info, labId)

  return (
    <div className="tb-menu res-ind" ref={ref}>
      <button
        type="button"
        className={`btn res-btn${high ? ' is-high' : ''}`}
        onClick={() => setOpen((v) => !v)}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`Kaynak kullanımı: CPU ${fmtPct(info.cpu.pct)}`}
        title={`Sunucu kaynak kullanımı (disk: ${fmtGiB(info.disk.free)} GiB boş)`}
      >
        <span className="res-cpu">CPU {fmtPct(info.cpu.pct)}</span>
        <span className="res-extra">RAM {fmtGiB(info.mem.used)}/{fmtGiB(info.mem.total)} GiB{ksmBadge(info.ksm)}</span>
        <span className="res-extra res-disk">Disk {fmtGiB(info.disk.free)} GiB boş</span>
      </button>
      {open && (
        <div className="tb-menu-list res-panel" role="dialog" aria-label="Kaynak ayrıntıları">
          <dl className="res-dl">
            <dt>CPU</dt>
            <dd>{fmtPct(info.cpu.pct)} ({info.cpu.cores} çekirdek)</dd>
            <dt>Load</dt>
            <dd>{info.load.map((l) => l.toFixed(2)).join(' / ')}</dd>
            <dt>RAM</dt>
            <dd>{fmtGiB(info.mem.used)} / {fmtGiB(info.mem.total)} GiB (boşta {fmtGiB(info.mem.avail)})</dd>
            <dt>Disk</dt>
            <dd>{fmtGiB(info.disk.free)} / {fmtGiB(info.disk.total)} GiB boş <span className="res-path">{info.disk.path}</span></dd>
            {info.ksm && (
              <>
                <dt>KSM</dt>
                <dd>{fmtKsm(info.ksm)}</dd>
              </>
            )}
            {info.swap && (
              <>
                <dt>Swap</dt>
                <dd>{fmtSwap(info.swap)}</dd>
              </>
            )}
            {info.boot && (
              <>
                <dt>Açılış sırası</dt>
                <dd>{bootText(info.boot)}</dd>
              </>
            )}
          </dl>
          {labId && (
            <table className="res-table">
              <thead>
                <tr><th>Düğüm</th><th>CPU %</th><th>RSS MiB</th></tr>
              </thead>
              <tbody>
                {nodes.length === 0 ? (
                  <tr><td colSpan={3} className="res-empty">Çalışan düğüm yok</td></tr>
                ) : (
                  nodes.map((n) => (
                    <tr key={n.nodeId}>
                      <td>{n.nodeId}</td>
                      <td>{n.unsupported ? '—' : n.cpuPct.toFixed(1)}</td>
                      <td>{n.unsupported ? '—' : fmtMiB(n.rssBytes)}</td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          )}
        </div>
      )}
    </div>
  )
}
