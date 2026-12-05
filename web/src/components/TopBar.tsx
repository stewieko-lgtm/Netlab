import { useState } from 'react'
import { useEditor, isLocked } from '../store/editor'
import { useUi } from '../store/ui'
import type { Status } from '../api/types'
import { saveLab, startLab, stopLab } from '../actions'
import { Logo } from './Login'
import { ExportImageButton } from './topbar/ExportImageButton'
import { ResourceIndicator } from './topbar/ResourceIndicator'
import { ResetDisksButton } from './topbar/ResetDisksButton'
import { ExportDialog } from './labzip/ExportDialog'

const STATUS_LABEL: Record<Status, string> = {
  pending: 'Bekliyor',
  deploying: 'Kuruluyor…',
  queued: 'Sırada',
  booting: 'Açılıyor…',
  running: 'Çalışıyor',
  error: 'Hata',
  stopped: 'Durdu',
}

export function StatusPill({ status }: { status: Status }) {
  return (
    <span className={`status-pill status-${status}`} role="status" aria-label={`Durum: ${STATUS_LABEL[status]}`}>
      <span className="status-dot" />
      {STATUS_LABEL[status]}
    </span>
  )
}

export function ThemeButton() {
  const theme = useUi((s) => s.theme)
  const toggle = useUi((s) => s.toggleTheme)
  return (
    <button
      type="button"
      className="btn btn-icon"
      onClick={toggle}
      aria-label={theme === 'dark' ? 'Açık temaya geç' : 'Koyu temaya geç'}
      title={theme === 'dark' ? 'Açık tema' : 'Koyu tema'}
    >
      {theme === 'dark' ? '☀' : '☾'}
    </button>
  )
}

export function TopBar({ onBack, onLogout }: { onBack: () => void; onLogout: () => void }) {
  const meta = useEditor((s) => s.meta)
  const dirty = useEditor((s) => s.dirty)
  const saving = useEditor((s) => s.saving)
  const status = useEditor((s) => s.runtime.status)
  const setLabName = useEditor((s) => s.setLabName)
  const locked = isLocked(status)
  const [zipOpen, setZipOpen] = useState(false)

  return (
    <header className="topbar">
      <button type="button" className="brand brand-btn" onClick={onBack} aria-label="Laboratuvar listesine dön" title="Laboratuvarlar">
        <Logo />
        <span>NetLab</span>
      </button>
      <input
        className="lab-name"
        type="text"
        value={meta?.name ?? ''}
        maxLength={60}
        onChange={(e) => setLabName(e.target.value)}
        aria-label="Lab adı"
        placeholder="Lab adı"
      />
      <span className={`dirty-flag${dirty ? ' is-dirty' : ''}`} role="status" aria-live="polite">
        {dirty ? '● Kaydedilmemiş değişiklik' : meta ? '✓ Kaydedildi' : ''}
      </span>
      <div className="spacer" />
      <ResourceIndicator labId={meta?.id} />
      <StatusPill status={status} />
      <ResetDisksButton disabled={!meta || status !== 'stopped' && status !== 'pending' && status !== 'error'} />
      <ExportImageButton labName={meta?.name} />
      <button type="button" className="btn tb-zip" onClick={() => setZipOpen(true)} disabled={!meta} aria-label="Labı zip olarak dışa aktar" title="Labı zip olarak dışa aktar">
        Zip
      </button>
      <button type="button" className="btn" onClick={() => void saveLab()} disabled={saving || !dirty} aria-label="Kaydet" title="Kaydet (Ctrl+S)">
        {saving ? 'Kaydediliyor…' : 'Kaydet'}
      </button>
      {locked || status === 'error' ? (
        <button type="button" className="btn btn-warn" onClick={() => void stopLab()} aria-label="Durdur">
          ■ Durdur
        </button>
      ) : (
        <button type="button" className="btn btn-success" onClick={() => void startLab()} aria-label="Başlat">
          ▶ Başlat
        </button>
      )}
      <ThemeButton />
      <button type="button" className="btn" onClick={onLogout} aria-label="Çıkış yap">
        Çıkış
      </button>
      {zipOpen && meta && (
        <ExportDialog
          labId={meta.id}
          labName={meta.name}
          running={status !== 'stopped' && status !== 'pending'}
          dirty={dirty}
          onSave={saveLab}
          onClose={() => setZipOpen(false)}
        />
      )}
    </header>
  )
}
