import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError } from '../../api/client'
import type { Snapshot } from '../../api/types'
import { fmtBytes, validateSnapshotName } from '../../model/nodeops'
import { errMsg } from '../../nodeActions'
import { useDisks } from '../../store/disks'
import { ConfirmDialog } from '../ConfirmDialog'

export interface SnapshotListProps {
  labId: string
  nodeId: string
  /** Kalıcı disk var mı; yoksa liste istenmez (VM henüz başlatılmadı). */
  hasDisk: boolean
  /** Düğüm açılış sırasında (queued): al/dön/sil devre dışı. */
  queued?: boolean
}

type Op = { kind: 'take' | 'revert' | 'delete'; name: string }
const OP_TEXT: Record<Op['kind'], string> = {
  take: 'Snapshot alınıyor',
  revert: 'Snapshot\'a dönülüyor',
  delete: 'Snapshot siliniyor',
}

const QUEUED_REASON = 'Düğüm açılış sırasında'

function fmtDate(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString('tr-TR', { dateStyle: 'short', timeStyle: 'short' })
}

/** VM düğümünün snapshot listesi: alma, geri dönme, silme. Backend 501 verirse "henüz yok" notu gösterilir. */
export function SnapshotList({ labId, nodeId, hasDisk, queued = false }: SnapshotListProps) {
  const version = useDisks((s) => s.version)
  const bump = useDisks((s) => s.bump)
  const [list, setList] = useState<Snapshot[] | null>(null)
  const [unsupported, setUnsupported] = useState(false)
  const [error, setError] = useState('')
  const [op, setOp] = useState<Op | null>(null)
  const [name, setName] = useState('')
  const [touched, setTouched] = useState(false)
  const [confirm, setConfirm] = useState<Op | null>(null)

  const refresh = useCallback(async () => {
    if (!hasDisk) {
      setList([])
      setUnsupported(false)
      setError('')
      return
    }
    try {
      const l = await api.listSnapshots(labId, nodeId)
      setList([...l].sort((a, b) => b.created.localeCompare(a.created)))
      setUnsupported(false)
      setError('')
    } catch (e) {
      if (e instanceof ApiError && e.status === 501) setUnsupported(true)
      else if (e instanceof ApiError && e.status === 404) {
        // Eski sunucu: kalıcı disk yokken 404 döner; boş liste say.
        setList([])
        setUnsupported(false)
        setError('')
      }
      else setError(errMsg(e, 'Snapshot listesi alınamadı.'))
    }
  }, [labId, nodeId, hasDisk])

  useEffect(() => {
    void refresh()
  }, [refresh, version])

  const run = async (o: Op) => {
    setOp(o)
    setError('')
    try {
      if (o.kind === 'take') {
        await api.takeSnapshot(labId, nodeId, o.name)
        setName('')
        setTouched(false)
      } else if (o.kind === 'revert') await api.revertSnapshot(labId, nodeId, o.name)
      else await api.deleteSnapshot(labId, nodeId, o.name)
      await refresh()
      bump()
    } catch (e) {
      // 409 iletileri (ör. "VM çalışıyor") olduğu gibi gösterilir.
      setError(errMsg(e, 'İşlem başarısız.'))
    } finally {
      setOp(null)
    }
  }

  const nameErr = validateSnapshotName(name, (list ?? []).map((s) => s.name))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTouched(true)
    if (nameErr || op || !hasDisk || queued) return
    void run({ kind: 'take', name })
  }
  const busy = op !== null
  const locked = busy || queued
  const queuedReason = queued ? QUEUED_REASON : undefined

  return (
    <div className="snap" id="snapshot-section" aria-busy={busy}>
      <h3 className="section-title">Snapshot'lar</h3>
      {unsupported ? (
        <p className="muted small" role="status">
          Snapshot desteği bu sunucuda henüz yok.
        </p>
      ) : !hasDisk ? (
        <p className="muted small" role="status">
          Snapshot almak için VM'i en az bir kez başlatın.
        </p>
      ) : (
        <>
          <form className="snap-form" onSubmit={submit} noValidate>
            <input
              type="text"
              value={name}
              maxLength={32}
              placeholder="Snapshot adı"
              disabled={locked}
              spellCheck={false}
              autoComplete="off"
              aria-label="Snapshot adı"
              aria-invalid={touched && nameErr ? true : undefined}
              onChange={(e) => setName(e.target.value)}
              onBlur={() => name && setTouched(true)}
            />
            <button type="submit" className="btn" disabled={locked} title={queuedReason} aria-label="Snapshot al">
              {op?.kind === 'take' ? <span className="spinner" aria-hidden="true" /> : null}
              Snapshot al
            </button>
          </form>
          {queued && (
            <p className="muted small" role="status">
              {QUEUED_REASON}; snapshot işlemleri açılış bitince yapılabilir.
            </p>
          )}
          {touched && nameErr && (
            <p className="field-error" role="alert">
              {nameErr}
            </p>
          )}
          {op && (
            <p className="snap-busy muted small" role="status">
              <span className="spinner" aria-hidden="true" />
              {OP_TEXT[op.kind]}: {op.name} — dakikalar sürebilir…
            </p>
          )}
          {list === null && !error ? (
            <p className="muted small">Yükleniyor…</p>
          ) : list && list.length === 0 ? (
            <p className="muted small">Henüz snapshot yok.</p>
          ) : (
            <ul className="snap-list" aria-label="Snapshot listesi">
              {(list ?? []).map((s) => (
                <li key={s.name} className="snap-item">
                  <div className="snap-main">
                    <span className="snap-name">{s.name}</span>
                    <span className="muted small">
                      {fmtDate(s.created)} · {s.vmState ? `VM durumu dahil (${fmtBytes(s.vmStateBytes)})` : 'Yalnız disk'}
                    </span>
                  </div>
                  <div className="snap-actions">
                    <button type="button" className="btn btn-sm" disabled={locked} title={queuedReason} onClick={() => setConfirm({ kind: 'revert', name: s.name })} aria-label={`${s.name} snapshot'ına dön`}>
                      Geri dön
                    </button>
                    <button type="button" className="btn btn-sm btn-danger" disabled={locked} title={queuedReason} onClick={() => setConfirm({ kind: 'delete', name: s.name })} aria-label={`${s.name} snapshot'ını sil`}>
                      Sil
                    </button>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      {confirm && (
        <ConfirmDialog
          title={confirm.kind === 'revert' ? `"${confirm.name}" snapshot'ına dön` : `"${confirm.name}" snapshot'ını sil`}
          confirmLabel={confirm.kind === 'revert' ? 'Geri dön' : 'Sil'}
          danger
          onConfirm={() => void run(confirm)}
          onClose={() => setConfirm(null)}
        >
          <p>
            {confirm.kind === 'revert'
              ? 'Sanal makine bu snapshot\'taki duruma döner; sonrasındaki disk değişiklikleri kaybolur.'
              : 'Snapshot kalıcı olarak silinir.'}
          </p>
        </ConfirmDialog>
      )}
    </div>
  )
}
