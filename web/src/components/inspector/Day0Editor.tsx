import { useEffect, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { api, ApiError } from '../../api/client'
import { DAY0_MAX_BYTES, day0Bytes, day0Lines, day0TemplateWarning } from '../../model/day0'

export interface Day0EditorProps {
  /** Mağazadaki (kaydedilmiş) değer. */
  value: string
  /** 64 KiB sınırı aşılmadığında, 300 ms debounce ile çağrılır. */
  onCommit: (text: string) => void
  readOnly: boolean
  /** Iskelet isteği için tür ve şablon. */
  kind: string
  template: string
}

const VARS: [string, string][] = [
  ['{{.Hostname}}', 'cihaz adı'],
  ['{{.NodeID}}', 'düğüm kimliği'],
  ['{{.LabID}}', 'laboratuvar kimliği'],
  ['{{.MgmtIP}}', 'yönetim IP adresi'],
  ['{{range .Interfaces}}…{{end}}', 'arayüz döngüsü: {{.Name}} {{.Label}} {{.IPv4}} {{.Peer}}'],
  ['upper / lower / trim', 'işlevler, örn. {{upper .Hostname}}'],
]
const EXAMPLE = 'hostname {{.Hostname}}\n{{range .Interfaces}}interface {{.Name}}\n description {{.Peer}}\n{{end}}'

export function Day0Editor({ value, onCommit, readOnly, kind, template }: Day0EditorProps) {
  const [text, setText] = useState(value)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const timer = useRef<number | null>(null)
  const pending = useRef<string | null>(null)
  const commitRef = useRef(onCommit)
  commitRef.current = onCommit

  const flush = () => {
    if (timer.current !== null) window.clearTimeout(timer.current)
    timer.current = null
    if (pending.current !== null) {
      const t = pending.current
      pending.current = null
      commitRef.current(t)
    }
  }

  // Dışarıdan (yükleme, kilit) gelen değişiklik: bekleyen yazma yoksa yerel metni eşitle.
  useEffect(() => {
    if (pending.current === null) setText(value)
  }, [value])
  // Ayrılırken bekleyen yazma kaybolmasın.
  useEffect(() => flush, [])

  const change = (t: string) => {
    setText(t)
    if (day0Bytes(t) > DAY0_MAX_BYTES) {
      // Sınır aşıldı: mağazaya yazılmaz.
      pending.current = null
      if (timer.current !== null) window.clearTimeout(timer.current)
      timer.current = null
      return
    }
    pending.current = t
    if (timer.current !== null) window.clearTimeout(timer.current)
    timer.current = window.setTimeout(flush, 300)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    // Ctrl/Cmd+S köpürerek Editor'daki genel kısayola ulaşır; burada durdurulmaz.
    if (e.key === 'Tab' && !e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey && !readOnly) {
      e.preventDefault()
      const el = e.currentTarget
      const { selectionStart: a, selectionEnd: b } = el
      change(text.slice(0, a) + '  ' + text.slice(b))
      requestAnimationFrame(() => el.setSelectionRange(a + 2, a + 2))
    }
  }

  const addSkeleton = async () => {
    if (text.trim() !== '' && !window.confirm('Mevcut içerik iskeletle değiştirilsin mi?')) return
    setBusy(true)
    setErr('')
    try {
      const sk = await api.getDay0Skeleton(kind, template)
      change(sk.text)
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      setErr(e instanceof ApiError && e.status === 404 ? 'Bu cihaz için iskelet yok.' : `İskelet alınamadı: ${msg}`)
    } finally {
      setBusy(false)
    }
  }

  const bytes = day0Bytes(text)
  const over = bytes > DAY0_MAX_BYTES
  const warn = day0TemplateWarning(text)

  return (
    <div className="day0-editor">
      <textarea
        className="day0-text"
        value={text}
        readOnly={readOnly}
        spellCheck={false}
        autoComplete="off"
        wrap="off"
        rows={12}
        aria-label="Day-0 yapılandırma metni"
        aria-invalid={over}
        onChange={(e) => change(e.target.value)}
        onKeyDown={onKeyDown}
        onBlur={flush}
      />
      <div className={`day0-count${over ? ' is-over' : ''}`}>
        {day0Lines(text)} satır · {bytes.toLocaleString('tr-TR')} / {DAY0_MAX_BYTES.toLocaleString('tr-TR')} bayt
      </div>
      {over && <p className="day0-warn is-error" role="alert">64 KiB sınırı aşıldı; değişiklik kaydedilmeyecek. Metni kısaltın.</p>}
      {warn && <p className="day0-warn" role="status">Şablon uyarısı: {warn}</p>}
      {err && <p className="day0-warn is-error" role="alert">{err}</p>}
      {!readOnly && (
        <div className="day0-actions">
          <button type="button" className="btn" disabled={busy} onClick={() => void addSkeleton()}>
            İskelet ekle
          </button>
        </div>
      )}
      <details className="advanced day0-vars">
        <summary>Değişkenler</summary>
        <dl className="day0-dl">
          {VARS.map(([k, d]) => (
            <div key={k}>
              <dt><code>{k}</code></dt>
              <dd>{d}</dd>
            </div>
          ))}
        </dl>
        <p className="muted small">Örnek:</p>
        <pre className="day0-example">{EXAMPLE}</pre>
      </details>
    </div>
  )
}
