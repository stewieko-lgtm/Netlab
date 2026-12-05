import { useState, type ReactNode } from 'react'
import { Modal } from './Modal'

interface Props {
  title: string
  children: ReactNode
  confirmLabel: string
  danger?: boolean
  /** Hata fırlatırsa pencerede gösterilir ve açık kalır. */
  onConfirm: () => Promise<void> | void
  onClose: () => void
}

/** Onay penceresi: işlem sürerken düğmeler kilitlenir ve ilerleme gösterilir. */
export function ConfirmDialog({ title, children, confirmLabel, danger, onConfirm, onClose }: Props) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const run = async () => {
    setBusy(true)
    setError('')
    try {
      await onConfirm()
      onClose()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'İşlem başarısız.')
      setBusy(false)
    }
  }
  return (
    <Modal title={title} onClose={() => (busy ? undefined : onClose())}>
      <div className="muted">{children}</div>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <div className="modal-actions">
        <button type="button" className="btn" onClick={onClose} disabled={busy} aria-label="Vazgeç">
          Vazgeç
        </button>
        <button type="button" className={`btn ${danger ? 'btn-danger' : 'btn-primary'}`} onClick={() => void run()} disabled={busy} aria-busy={busy} aria-label={confirmLabel}>
          {busy && <span className="spinner" aria-hidden="true" />}
          {confirmLabel}
        </button>
      </div>
    </Modal>
  )
}
