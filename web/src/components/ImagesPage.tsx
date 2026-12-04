import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api, ApiError } from '../api/client'
import type { DeviceType, Image } from '../api/types'
import { guessVersion, startUpload, UploadAborted, type UploadProgress } from '../api/upload'
import { useEditor } from '../store/editor'
import { Logo } from './Login'
import { Modal } from './Modal'
import { ThemeButton } from './TopBar'

const fmtDate = new Intl.DateTimeFormat('tr-TR', { dateStyle: 'medium', timeStyle: 'short' })
const ACCEPT = '.qcow2,.img,.iso,.ova,.vmdk,.raw'

function when(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '—' : fmtDate.format(d)
}

export function fmtSize(n: number): string {
  if (n >= 1024 ** 3) return `${(n / 1024 ** 3).toFixed(2)} GB`
  return `${(n / 1024 ** 2).toFixed(1)} MB`
}

function fmtEta(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return '—'
  const s = Math.round(sec)
  if (s < 60) return `${s} sn`
  if (s < 3600) return `${Math.floor(s / 60)} dk ${s % 60} sn`
  return `${Math.floor(s / 3600)} sa ${Math.floor((s % 3600) / 60)} dk`
}

type ItemState = 'queued' | UploadProgress['state']

interface Item {
  key: number
  file: File
  state: ItemState
  offset: number
  bytesPerSec: number
  uploadId: string
  template: string
  version: string
  error: string
}

function vmTypes(types: DeviceType[]): DeviceType[] {
  return types.filter((d) => d.kind === 'vm' && d.template)
}

function TemplateSelect({
  value,
  vms,
  onChange,
  label,
}: {
  value: string
  vms: DeviceType[]
  onChange: (v: string) => void
  label: string
}) {
  const groups = useMemo(() => {
    const m = new Map<string, DeviceType[]>()
    for (const d of vms) {
      const v = d.vendor || 'Diğer'
      m.set(v, [...(m.get(v) ?? []), d])
    }
    return [...m.entries()]
  }, [vms])
  const known = vms.some((d) => d.template === value)
  return (
    <select className="input" value={value} onChange={(e) => onChange(e.target.value)} aria-label={label}>
      <option value="">— Şablon seçin —</option>
      {value && !known && <option value={value}>{value}</option>}
      {groups.map(([vendor, list]) => (
        <optgroup key={vendor} label={vendor}>
          {list.map((d) => (
            <option key={d.template} value={d.template}>
              {d.label}
            </option>
          ))}
        </optgroup>
      ))}
    </select>
  )
}

export function ImagesPage({ onBack, onLogout }: { onBack: () => void; onLogout: () => void }) {
  const deviceTypes = useEditor((s) => s.deviceTypes)
  const vms = useMemo(() => vmTypes(deviceTypes), [deviceTypes])
  const [images, setImages] = useState<Image[] | null>(null)
  const [error, setError] = useState('')
  const [items, setItems] = useState<Item[]>([])
  const [drag, setDrag] = useState(false)
  const [toDelete, setToDelete] = useState<Image | null>(null)
  const [deleteErr, setDeleteErr] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)
  const nextKey = useRef(1)
  const itemsRef = useRef<Item[]>([])
  const ctrls = useRef(new Map<number, AbortController>())
  const running = useRef(false)

  const refresh = useCallback(() => {
    api
      .listImages()
      .then((l) => {
        setImages(l)
        setError('')
      })
      .catch((e: unknown) => setError(e instanceof Error ? e.message : 'İmaj listesi alınamadı.'))
  }, [])
  useEffect(refresh, [refresh])

  const hasProcessing = images?.some((i) => i.status === 'processing') ?? false
  useEffect(() => {
    if (!hasProcessing) return
    const t = window.setInterval(refresh, 3000)
    return () => window.clearInterval(t)
  }, [hasProcessing, refresh])

  const patchItem = useCallback((key: number, p: Partial<Item>) => {
    itemsRef.current = itemsRef.current.map((i) => (i.key === key ? { ...i, ...p } : i))
    setItems(itemsRef.current)
  }, [])

  const pump = useCallback(() => {
    if (running.current) return
    const next = itemsRef.current.find((i) => i.state === 'queued')
    if (!next) return
    running.current = true
    const ac = new AbortController()
    ctrls.current.set(next.key, ac)
    patchItem(next.key, { state: 'uploading', error: '' })
    const opts = {
      get template() {
        return itemsRef.current.find((i) => i.key === next.key)?.template ?? ''
      },
      get version() {
        return itemsRef.current.find((i) => i.key === next.key)?.version ?? ''
      },
      signal: ac.signal,
      onInit: (init: { id: string; suggest: string[] }) => {
        const cur = itemsRef.current.find((i) => i.key === next.key)
        const s = init.suggest?.[0]
        patchItem(next.key, { uploadId: init.id, ...(cur && !cur.template && s ? { template: s } : {}) })
      },
      onProgress: (p: UploadProgress) =>
        patchItem(next.key, {
          uploadId: p.id,
          offset: p.offset,
          bytesPerSec: p.bytesPerSec,
          state: p.state,
          error: p.error ?? '',
        }),
    }
    startUpload(next.file, opts)
      .then(() => {
        itemsRef.current = itemsRef.current.filter((i) => i.key !== next.key)
        setItems(itemsRef.current)
        refresh()
      })
      .catch((e: unknown) => {
        if (e instanceof UploadAborted) return
        patchItem(next.key, { state: 'error', error: e instanceof Error ? e.message : 'Yükleme başarısız.' })
      })
      .finally(() => {
        ctrls.current.delete(next.key)
        running.current = false
        pump()
      })
  }, [patchItem, refresh])

  const addFiles = (files: FileList | File[]) => {
    const add: Item[] = []
    for (const f of Array.from(files)) {
      add.push({
        key: nextKey.current++,
        file: f,
        state: 'queued',
        offset: 0,
        bytesPerSec: 0,
        uploadId: '',
        template: '',
        version: guessVersion(f.name),
        error: '',
      })
    }
    if (add.length === 0) return
    itemsRef.current = [...itemsRef.current, ...add]
    setItems(itemsRef.current)
    pump()
  }

  const pause = (it: Item) => ctrls.current.get(it.key)?.abort()
  const resume = (it: Item) => {
    patchItem(it.key, { state: 'queued', error: '' })
    pump()
  }
  const cancel = async (it: Item) => {
    ctrls.current.get(it.key)?.abort()
    if (it.uploadId) {
      try {
        await fetch(`/api/uploads/${encodeURIComponent(it.uploadId)}`, { method: 'DELETE', credentials: 'same-origin' })
      } catch {
        /* sunucu kaydı sonra temizlenir */
      }
    }
    try {
      localStorage.removeItem(`netlab.upload.${it.file.name}|${it.file.size}|${it.file.lastModified}`)
    } catch {
      /* yoksay */
    }
    itemsRef.current = itemsRef.current.filter((i) => i.key !== it.key)
    setItems(itemsRef.current)
  }

  const patchImage = async (img: Image, p: { template?: string; version?: string }) => {
    try {
      const u = await api.patchImage(img.id, p)
      setImages((l) => l?.map((i) => (i.id === u.id ? u : i)) ?? l)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'İmaj güncellenemedi.')
    }
  }

  const doDelete = async () => {
    if (!toDelete) return
    try {
      await api.deleteImage(toDelete.id)
      setToDelete(null)
      setDeleteErr('')
      refresh()
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) {
        const labs = Array.isArray(e.body.labs) ? (e.body.labs as string[]) : []
        setDeleteErr(`Şu lab'larda kullanılıyor: ${labs.join(', ')}`)
      } else {
        setDeleteErr(e instanceof Error ? e.message : 'İmaj silinemedi.')
      }
    }
  }

  const label = (tpl: string) => {
    const d = vms.find((x) => x.template === tpl)
    return d ? `${d.vendor ? `${d.vendor} / ` : ''}${d.label}` : tpl || '—'
  }

  return (
    <div className="home">
      <header className="topbar">
        <div className="brand">
          <Logo />
          <span>NetLab</span>
        </div>
        <div className="spacer" />
        <ThemeButton />
        <button type="button" className="btn" onClick={onLogout} aria-label="Çıkış yap">
          Çıkış
        </button>
      </header>
      <main className="home-main images-page">
        <div className="home-head">
          <div>
            <a
              href="#/"
              onClick={(e) => {
                e.preventDefault()
                onBack()
              }}
            >
              ← Lab'lar
            </a>
            <h1>İmajlar</h1>
          </div>
        </div>

        <div className="banner banner-info img-info" role="note">
          NetLab imaj dağıtmaz; imajları üreticinin sitesinden kendi hesabınızla indirin.
        </div>
        {vms.length === 0 && (
          <div className="banner banner-warn img-info" role="alert">
            Şablon kataloğu yüklenemedi
          </div>
        )}

        <div
          className={`dropzone${drag ? ' dropzone-over' : ''}`}
          onDragOver={(e) => {
            e.preventDefault()
            setDrag(true)
          }}
          onDragLeave={() => setDrag(false)}
          onDrop={(e) => {
            e.preventDefault()
            setDrag(false)
            addFiles(e.dataTransfer.files)
          }}
          onClick={() => inputRef.current?.click()}
          role="button"
          tabIndex={0}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') inputRef.current?.click()
          }}
          aria-label="İmaj dosyalarını buraya bırakın veya seçin"
        >
          <p>İmaj dosyalarını buraya bırakın veya seçin</p>
          <p className="muted small">qcow2, img, iso, ova, vmdk, raw</p>
          <input
            ref={inputRef}
            type="file"
            multiple
            accept={ACCEPT}
            hidden
            onChange={(e) => {
              if (e.target.files) addFiles(e.target.files)
              e.target.value = ''
            }}
          />
        </div>

        {items.map((it) => {
          const pct = it.file.size ? Math.min(100, (it.offset / it.file.size) * 100) : 0
          const eta = it.bytesPerSec > 0 ? (it.file.size - it.offset) / it.bytesPerSec : NaN
          return (
            <article key={it.key} className="upload-card">
              <div className="upload-head">
                <strong title={it.file.name}>{it.file.name}</strong>
                <span className="muted small">{fmtSize(it.file.size)}</span>
              </div>
              <div className="upload-fields">
                <TemplateSelect
                  value={it.template}
                  vms={vms}
                  onChange={(v) => patchItem(it.key, { template: v })}
                  label={`${it.file.name} şablonu`}
                />
                <input
                  type="text"
                  className="input"
                  placeholder="Sürüm"
                  value={it.version}
                  onChange={(e) => patchItem(it.key, { version: e.target.value })}
                  aria-label={`${it.file.name} sürümü`}
                />
              </div>
              <div className="progress" role="progressbar" aria-valuenow={Math.round(pct)} aria-valuemin={0} aria-valuemax={100}>
                <div className="progress-bar" style={{ width: `${pct}%` }} />
              </div>
              <div className="upload-meta muted small">
                <span>%{pct.toFixed(1)}</span>
                <span>
                  {it.state === 'queued' && 'Sırada'}
                  {it.state === 'uploading' && `${(it.bytesPerSec / 1024 ** 2).toFixed(1)} MB/sn · kalan ${fmtEta(eta)}`}
                  {it.state === 'paused' && 'Duraklatıldı'}
                  {it.state === 'finishing' && 'Tamamlanıyor…'}
                  {it.state === 'error' && 'Hata'}
                </span>
              </div>
              {it.error && (
                <p className="field-error" role="alert">
                  {it.error}
                </p>
              )}
              <div className="upload-actions">
                {it.state === 'uploading' && (
                  <button type="button" className="btn btn-small" onClick={() => pause(it)}>
                    Duraklat
                  </button>
                )}
                {(it.state === 'paused' || it.state === 'error') && (
                  <button type="button" className="btn btn-small" onClick={() => resume(it)}>
                    Devam
                  </button>
                )}
                <button type="button" className="btn btn-small btn-danger" disabled={it.state === 'finishing'} onClick={() => void cancel(it)}>
                  İptal
                </button>
              </div>
            </article>
          )
        })}

        <h2 className="img-title">İmaj kütüphanesi</h2>
        {error && (
          <p className="field-error" role="alert">
            {error}
          </p>
        )}
        {images && images.length === 0 && <p className="muted">Henüz imaj yok.</p>}
        {images && images.length > 0 && (
          <div className="img-table-wrap">
            <table className="img-table">
              <thead>
                <tr>
                  <th>Şablon</th>
                  <th>Sürüm</th>
                  <th>Dosya</th>
                  <th>Biçim</th>
                  <th>Boyut</th>
                  <th>Durum</th>
                  <th>Tarih</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {images.map((img) => (
                  <tr key={img.id}>
                    <td>
                      <TemplateSelect
                        value={img.template}
                        vms={vms}
                        onChange={(v) => void patchImage(img, { template: v })}
                        label={`${img.name} şablonu (${label(img.template)})`}
                      />
                      {img.status === 'ready' && !img.template && (
                        <p className="img-warn small">Şablon seçin — seçilmeden palette görünmez</p>
                      )}
                    </td>
                    <td>
                      <VersionEdit img={img} onSave={(v) => void patchImage(img, { version: v })} />
                    </td>
                    <td title={img.file}>{img.name || img.file}</td>
                    <td>{img.format}</td>
                    <td>{fmtSize(img.size)}</td>
                    <td>
                      <span className={`img-badge img-${img.status}`}>
                        {img.status === 'processing' ? 'işleniyor' : img.status === 'ready' ? 'hazır' : 'hata'}
                      </span>
                      {img.status === 'error' && img.error && <p className="field-error small">{img.error}</p>}
                    </td>
                    <td>{when(img.createdAt)}</td>
                    <td>
                      <button
                        type="button"
                        className="btn btn-small btn-danger"
                        onClick={() => {
                          setDeleteErr('')
                          setToDelete(img)
                        }}
                        aria-label={`${img.name} imajını sil`}
                      >
                        Sil
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </main>
      {toDelete && (
        <Modal title="İmaj silinsin mi?" onClose={() => setToDelete(null)}>
          <p>"{toDelete.name || toDelete.file}" kalıcı olarak silinecek.</p>
          {deleteErr && (
            <p className="field-error" role="alert">
              {deleteErr}
            </p>
          )}
          <div className="modal-actions">
            <button type="button" className="btn" onClick={() => setToDelete(null)}>
              Vazgeç
            </button>
            <button type="button" className="btn btn-danger" onClick={() => void doDelete()}>
              Sil
            </button>
          </div>
        </Modal>
      )}
    </div>
  )
}

function VersionEdit({ img, onSave }: { img: Image; onSave: (v: string) => void }) {
  const [v, setV] = useState(img.version)
  useEffect(() => setV(img.version), [img.version])
  const commit = () => {
    if (v !== img.version) onSave(v)
  }
  return (
    <input
      type="text"
      className="input img-version"
      value={v}
      onChange={(e) => setV(e.target.value)}
      onBlur={commit}
      onKeyDown={(e) => {
        if (e.key === 'Enter') e.currentTarget.blur()
      }}
      aria-label={`${img.name} sürümü`}
    />
  )
}
