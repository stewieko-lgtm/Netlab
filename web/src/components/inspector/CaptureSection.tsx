import { useCallback, useEffect, useState } from 'react'
import { api, captureUrl, pcapStreamUrl } from '../../api/client'
import type { Capture } from '../../api/types'
import { captureErrorText, startCaptureOn, watchCapture } from '../capture/actions'
import {
  DEFAULT_MAX_MIB,
  DEFAULT_MAX_SECONDS,
  captureSeconds,
  fmtBytes,
  fmtDuration,
  parseCaptureLimits,
  reasonLabel,
  wiresharkCommand,
} from '../capture/format'
import { nodeIfaceLabel, useEditor } from '../../store/editor'

export interface CaptureSectionProps {
  labId: string
  linkId: string
}

/** Bağlantı paket yakalama bölümü (lab çalışırken başlatılır). */
export function CaptureSection({ labId, linkId }: CaptureSectionProps) {
  const running = useEditor((s) => s.runtime.status === 'running')
  const aName = useEditor((s) => {
    const e = s.edges.find((x) => x.id === linkId)
    return e ? `${s.nodes.find((n) => n.id === e.source)?.data.name ?? e.source} / ${nodeIfaceLabel(s, e.source, e.data?.aIf ?? '')}` : 'A ucu'
  })
  const bName = useEditor((s) => {
    const e = s.edges.find((x) => x.id === linkId)
    return e ? `${s.nodes.find((n) => n.id === e.target)?.data.name ?? e.target} / ${nodeIfaceLabel(s, e.target, e.data?.bIf ?? '')}` : 'B ucu'
  })
  const [end, setEnd] = useState<'a' | 'b'>('a')
  const [secs, setSecs] = useState(String(DEFAULT_MAX_SECONDS))
  const [mib, setMib] = useState(String(DEFAULT_MAX_MIB))
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)
  const [caps, setCaps] = useState<Capture[]>([])
  const [now, setNow] = useState(() => Date.now())
  const [copied, setCopied] = useState(false)

  const refresh = useCallback(async () => {
    try {
      const all = await api.listCaptures(labId)
      setCaps(all.filter((c) => c.linkId === linkId))
      setNow(Date.now())
    } catch {
      /* geçici hata: bir sonraki yenilemede düzelir */
    }
  }, [labId, linkId])

  useEffect(() => {
    void refresh()
  }, [refresh, running])

  const anyRunning = caps.some((c) => c.status === 'running')
  useEffect(() => {
    if (!anyRunning) return
    const t = window.setInterval(() => void refresh(), 3000)
    return () => window.clearInterval(t)
  }, [anyRunning, refresh])

  const limits = parseCaptureLimits(secs, mib)
  const limitErr = typeof limits === 'string' ? limits : null

  const start = async () => {
    if (typeof limits === 'string') return
    setBusy(true)
    setErr(null)
    try {
      await startCaptureOn(labId, linkId, { end, ...limits })
      await refresh()
    } catch (e) {
      setErr(captureErrorText(e))
    } finally {
      setBusy(false)
    }
  }

  const act = async (fn: () => Promise<unknown>) => {
    setErr(null)
    try {
      await fn()
    } catch (e) {
      setErr(captureErrorText(e))
    }
    await refresh()
  }

  const streamUrl = `${location.origin}${pcapStreamUrl(labId, linkId, typeof limits === 'string' ? undefined : limits.maxSeconds)}`
  const cmd = wiresharkCommand(streamUrl)
  const copy = () => {
    void navigator.clipboard?.writeText(cmd).then(() => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    })
  }

  return (
    <section className="cap-box" aria-label="Paket yakalama" data-testid="capture-section">
      <h3 className="section-title">Paket yakalama</h3>
      <label className="field">
        <span className="field-label">Yakalanacak uç</span>
        <select value={end} aria-label="Yakalama ucu" onChange={(e) => setEnd(e.target.value as 'a' | 'b')}>
          <option value="a">A ucu — {aName}</option>
          <option value="b">B ucu — {bName}</option>
        </select>
      </label>
      <div className="impair-grid">
        <label className="field">
          <span className="field-label">En çok süre (sn)</span>
          <input type="number" min={1} step={1} value={secs} aria-label="En çok süre (sn)" onChange={(e) => setSecs(e.target.value)} />
        </label>
        <label className="field">
          <span className="field-label">En çok boyut (MiB)</span>
          <input type="number" min={1} step={1} value={mib} aria-label="En çok boyut (MiB)" onChange={(e) => setMib(e.target.value)} />
        </label>
      </div>
      {limitErr && (
        <p className="field-error" role="alert">
          {limitErr}
        </p>
      )}
      <button type="button" className="btn btn-primary" disabled={!running || busy || !!limitErr} onClick={() => void start()}>
        Yakalamayı başlat
      </button>
      {!running && <p className="muted small">Yakalama için lab çalışıyor olmalı.</p>}
      {err && (
        <p className="field-error" role="alert">
          {err}
        </p>
      )}

      {caps.length > 0 && (
        <ul className="cap-list" aria-label="Yakalamalar">
          {caps.map((c) => (
            <li key={c.id} className="cap-item" data-testid="capture-item">
              <div className="cap-item-head">
                <span>{c.id}</span>
                <span className={`cap-state-${c.status}`}>{c.status === 'running' ? 'Çalışıyor' : 'Durdu'}</span>
              </div>
              <div className="muted">
                {c.packets} paket · {fmtBytes(c.bytes)} · {fmtDuration(captureSeconds(c, now))}
                {c.reason ? ` · ${reasonLabel(c.reason)}` : ''}
              </div>
              <div className="cap-actions">
                <a className="btn" href={captureUrl(labId, c.id)} download={`${linkId}-${c.id}.pcap`}>
                  İndir (.pcap)
                </a>
                {c.status === 'running' && (
                  <>
                    <button type="button" className="btn" onClick={() => watchCapture(labId, c)}>
                      Canlı izle
                    </button>
                    <button type="button" className="btn" onClick={() => void act(() => api.stopCapture(labId, c.id))}>
                      Durdur
                    </button>
                  </>
                )}
                <button type="button" className="btn btn-danger" onClick={() => void act(() => api.deleteCapture(labId, c.id))}>
                  Sil
                </button>
              </div>
            </li>
          ))}
        </ul>
      )}

      <details className="cap-wire">
        <summary>Wireshark'a canlı aktar</summary>
        <p className="muted small">
          Oturum çerezi httpOnly olduğundan sayfadan okunamaz: tarayıcı geliştirici araçlarından (Uygulama / Depolama → Çerezler) <code>netlab_session</code> değerini
          kopyalayıp komuttaki yere yazın. Akış {typeof limits === 'string' ? DEFAULT_MAX_SECONDS : limits.maxSeconds} sn sonra biter.
        </p>
        <code className="cap-cmd">{cmd}</code>
        <button type="button" className="btn btn-small" onClick={copy} disabled={!running}>
          {copied ? 'Kopyalandı' : 'Komutu kopyala'}
        </button>
      </details>
    </section>
  )
}
