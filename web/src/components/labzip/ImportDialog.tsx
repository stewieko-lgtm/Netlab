import { useEffect, useRef, useState } from 'react'
import { uploadLabZip, LabImportError, type LabImportHandle } from '../../api/labimport'
import type { ImportResult } from '../../api/types'
import { Modal } from '../Modal'
import { formatBytes, labzipErrorMessage, summarizeImport, validateImportFile } from './labzipLogic'

interface Props {
  /** Sürükle-bırak ile gelen ilk dosya. */
  initialFile?: File | null
  onClose: () => void
  onOpenLab: (id: string) => void
  /** İçe aktarma başarılı olunca (liste yenilemek için). */
  onImported: () => void
}

type Phase = 'pick' | 'uploading' | 'done'

export function ImportDialog({ initialFile = null, onClose, onOpenLab, onImported }: Props) {
  const [phase, setPhase] = useState<Phase>('pick')
  const [file, setFile] = useState<File | null>(null)
  const [error, setError] = useState('')
  const [pct, setPct] = useState(0)
  const [result, setResult] = useState<ImportResult | null>(null)
  const handle = useRef<LabImportHandle | null>(null)
  const input = useRef<HTMLInputElement>(null)

  const choose = (f: File | undefined | null) => {
    if (!f) return
    const msg = validateImportFile(f)
    setError(msg)
    setFile(msg ? null : f)
  }
  useEffect(() => {
    if (initialFile) choose(initialFile)
  }, [initialFile])
  useEffect(() => () => handle.current?.abort(), [])

  const start = async () => {
    if (!file) return
    setPhase('uploading')
    setError('')
    setPct(0)
    const h = uploadLabZip(file, (sent, total) => setPct(total > 0 ? Math.round((sent / total) * 100) : 0))
    handle.current = h
    try {
      const r = await h.promise
      setResult(r)
      setPhase('done')
      onImported()
    } catch (e) {
      handle.current = null
      if (e instanceof DOMException && e.name === 'AbortError') {
        setPhase('pick')
        return
      }
      const status = e instanceof LabImportError ? e.status : 0
      setError(labzipErrorMessage('import', status, e instanceof LabImportError ? e.serverMsg : ''))
      setPhase('pick')
    }
  }

  const close = () => {
    if (phase === 'uploading') handle.current?.abort()
    onClose()
  }

  const sum = result ? summarizeImport(result) : null

  return (
    <Modal title="Lab içe aktar" onClose={close}>
      {phase !== 'done' && (
        <>
          <div
            className="lz-drop"
            onDragOver={(e) => e.preventDefault()}
            onDrop={(e) => {
              e.preventDefault()
              if (phase === 'pick') choose(e.dataTransfer.files[0])
            }}
          >
            <p>Bir .zip dosyasını buraya bırakın ya da seçin.</p>
            <input
              ref={input}
              type="file"
              accept=".zip,application/zip"
              disabled={phase === 'uploading'}
              onChange={(e) => choose(e.target.files?.[0])}
              aria-label="Zip dosyası seç"
            />
            {file && (
              <p className="small">
                {file.name} ({formatBytes(file.size)})
              </p>
            )}
          </div>
          {phase === 'uploading' && (
            <div>
              <div className="progress" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-label="Yükleme ilerlemesi">
                <div className="progress-bar" style={{ width: `${pct}%` }} />
              </div>
              <p className="field-hint">{pct >= 100 ? 'Sunucu işliyor…' : `Yükleniyor %${pct}`}</p>
            </div>
          )}
          {error && (
            <p className="field-error" role="alert">
              {error}
            </p>
          )}
          <div className="modal-actions">
            <button type="button" className="btn" onClick={close} aria-label={phase === 'uploading' ? 'İptal' : 'Vazgeç'}>
              {phase === 'uploading' ? 'İptal' : 'Vazgeç'}
            </button>
            <button type="button" className="btn btn-primary" disabled={!file || phase === 'uploading'} onClick={() => void start()} aria-label="İçe aktar">
              İçe aktar
            </button>
          </div>
        </>
      )}
      {phase === 'done' && sum && result && (
        <>
          <p role="status">{sum.headline}</p>
          {sum.warnings.length > 0 && (
            <div className="lz-note lz-warn">
              <strong>Uyarılar</strong>
              <ul>
                {sum.warnings.map((w, i) => (
                  <li key={i}>{w}</li>
                ))}
              </ul>
            </div>
          )}
          {sum.missing.length > 0 && (
            <div className="lz-table-wrap">
              <strong>Eksik imajlar</strong>
              <table className="res-table lz-table">
                <thead>
                  <tr>
                    <th>Düğüm</th>
                    <th>Şablon</th>
                    <th>İmaj</th>
                    <th>Neden</th>
                  </tr>
                </thead>
                <tbody>
                  {sum.missing.map((m, i) => (
                    <tr key={`${m.nodeId}-${i}`}>
                      <td>{m.nodeId}</td>
                      <td>{m.template}</td>
                      <td>{m.image}</td>
                      <td>{m.reason}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <a href="#/images" className="small">
                İmajlar sayfasına git
              </a>
            </div>
          )}
          <div className="modal-actions">
            <button type="button" className="btn" onClick={onClose} aria-label="Kapat">
              Kapat
            </button>
            <button type="button" className="btn btn-primary" onClick={() => onOpenLab(result.lab.id)} aria-label="Labı aç">
              Labı aç
            </button>
          </div>
        </>
      )}
    </Modal>
  )
}
