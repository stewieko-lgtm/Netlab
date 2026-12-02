import { useEditor } from '../store/editor'
import { useUi } from '../store/ui'

export function Banners({ onReload }: { onReload: () => void }) {
  const warnings = useEditor((s) => s.runtime.warnings)
  const dismissed = useEditor((s) => s.warningsDismissed)
  const dismiss = useEditor((s) => s.dismissWarnings)
  const error = useEditor((s) => s.runtime.error)
  const status = useEditor((s) => s.runtime.status)
  const conflict = useEditor((s) => s.conflict)
  const toast = useUi((s) => s.toast)
  const clearToast = useUi((s) => s.clearToast)

  return (
    <div className="banners">
      {conflict && (
        <div className="banner banner-error" role="alert">
          <span>Lab başka yerde değişti; kaydetmeniz sürüm çakışmasına yol açar. Sunucudaki sürümü yükleyin (yerel değişiklikleriniz kaybolur).</span>
          <button type="button" className="btn btn-small" onClick={onReload} aria-label="Yeniden yükle">
            Yeniden yükle
          </button>
        </div>
      )}
      {status === 'error' && error && (
        <div className="banner banner-error" role="alert">
          <span>Hata: {error}</span>
        </div>
      )}
      {warnings.length > 0 && !dismissed && (
        <div className="banner banner-warn" role="status">
          <ul>
            {warnings.map((w, i) => (
              <li key={i}>{w}</li>
            ))}
          </ul>
          <button type="button" className="banner-close" onClick={dismiss} aria-label="Uyarıları kapat">
            ×
          </button>
        </div>
      )}
      {toast && (
        <div className={`banner ${toast.kind === 'error' ? 'banner-error' : 'banner-info'}`} role="alert">
          <span>{toast.text}</span>
          <button type="button" className="banner-close" onClick={clearToast} aria-label="Mesajı kapat">
            ×
          </button>
        </div>
      )}
    </div>
  )
}
