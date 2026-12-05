import { useState } from 'react'
import { exportLabUrl } from '../../api/client'
import { Modal } from '../Modal'

interface Props {
  labId: string
  labName: string
  /** Çalışan/kuruluyor ise disk dahil edilemez. */
  running: boolean
  /** Kaydedilmemiş değişiklik var mı (yalnızca açık lab için). */
  dirty?: boolean
  onSave?: () => Promise<boolean>
  onClose: () => void
}

export function ExportDialog({ labId, labName, running, dirty = false, onSave, onClose }: Props) {
  const [disks, setDisks] = useState(false)
  const [saving, setSaving] = useState(false)
  const [saveErr, setSaveErr] = useState('')
  const withDisks = disks && !running
  const href = exportLabUrl(labId, withDisks)

  const save = async () => {
    if (!onSave) return
    setSaving(true)
    setSaveErr('')
    const ok = await onSave()
    setSaving(false)
    if (!ok) setSaveErr('Kaydedilemedi; dışa aktarma sunucudaki son kayıtlı sürümü içerir.')
  }

  return (
    <Modal title="Labı dışa aktar" onClose={onClose}>
      <p>
        "{labName || labId}" bir zip arşivi olarak indirilecek.
      </p>
      {dirty && (
        <div className="lz-note lz-warn" role="alert">
          <p>Kaydedilmemiş değişiklikler var; arşiv yalnızca kayıtlı sürümü içerir.</p>
          {onSave && (
            <button type="button" className="btn" disabled={saving} onClick={() => void save()} aria-label="Önce kaydet">
              {saving ? 'Kaydediliyor…' : 'Önce kaydet'}
            </button>
          )}
          {saveErr && <p className="field-error">{saveErr}</p>}
        </div>
      )}
      <label className="lz-check">
        <input type="checkbox" checked={withDisks} disabled={running} onChange={(e) => setDisks(e.target.checked)} />
        <span>Diskleri dahil et</span>
      </label>
      <p className="field-hint">
        VM'lerin kalıcı disk değişiklikleri arşive eklenir; dosya çok büyük olabilir.
        {running && ' Lab çalışıyor: diskleri dahil etmek için önce labı durdurun.'}
      </p>
      <p className="field-hint">Snapshot'lar arşive dahil edilmez, taşınmaz.</p>
      <div className="modal-actions">
        <button type="button" className="btn" onClick={onClose} aria-label="Kapat">
          Kapat
        </button>
        <a className="btn btn-primary" href={href} download onClick={() => setTimeout(onClose, 300)} aria-label="Zip indir">
          İndir
        </a>
      </div>
    </Modal>
  )
}
