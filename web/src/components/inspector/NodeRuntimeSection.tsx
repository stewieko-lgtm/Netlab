import { useEffect, useState } from 'react'
import { api } from '../../api/client'
import type { NodeAction, PersistInfo } from '../../api/types'
import { actionState, fmtBytes, hasDisk, hasProcess, hasSnapshots, resetDiskState } from '../../model/nodeops'
import { errMsg, resetNodeDisks, runNodeAction } from '../../nodeActions'
import { useDisks } from '../../store/disks'
import { useEditor } from '../../store/editor'
import { ConfirmDialog } from '../ConfirmDialog'
import { StatusPill } from '../TopBar'
import { SnapshotList } from './SnapshotList'

export interface NodeRuntimeSectionProps {
  labId: string
  nodeId: string
}

const BTN: { action: NodeAction; label: string; cls: string }[] = [
  { action: 'start', label: '▶ Başlat', cls: 'btn' },
  { action: 'stop', label: '■ Durdur', cls: 'btn' },
  { action: 'restart', label: '↻ Yeniden başlat', cls: 'btn' },
]

function fmtDate(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) || d.getFullYear() < 2000 ? '—' : d.toLocaleString('tr-TR', { dateStyle: 'short', timeStyle: 'short' })
}

/** Düğüm çalışma zamanı: durum, başlat/durdur, kalıcı disk ve snapshot'lar. */
export function NodeRuntimeSection({ labId, nodeId }: NodeRuntimeSectionProps) {
  const kind = useEditor((s) => s.nodes.find((n) => n.id === nodeId)?.data.kind)
  const lab = useEditor((s) => s.runtime.status)
  const nodeStatus = useEditor((s) => s.runtime.nodes[nodeId])
  const queuePos = useEditor((s) => s.runtime.queuePos[nodeId])
  const version = useDisks((s) => s.version)
  const [info, setInfo] = useState<PersistInfo | null | undefined>(undefined)
  const [diskErr, setDiskErr] = useState('')
  const [confirm, setConfirm] = useState(false)

  const diskKind = kind !== undefined && hasDisk(kind)
  useEffect(() => {
    if (!diskKind) return
    let dead = false
    api
      .getDisks(labId)
      .then((l) => {
        if (dead) return
        setInfo(l.find((d) => d.nodeId === nodeId) ?? null)
        setDiskErr('')
      })
      .catch((e: unknown) => {
        if (!dead) setDiskErr(errMsg(e, 'Disk bilgisi alınamadı.'))
      })
    return () => {
      dead = true
    }
  }, [labId, nodeId, diskKind, version, nodeStatus, lab])

  if (!kind || !hasProcess(kind)) return null
  const reset = resetDiskState(kind, lab, nodeStatus)

  return (
    <section className="runtime" aria-label="Çalışma zamanı">
      <h3 className="section-title">Çalışma zamanı</h3>
      <div className="rt-status">
        <StatusPill status={nodeStatus ?? (lab === 'running' ? 'running' : 'stopped')} />
      </div>
      {nodeStatus === 'queued' && <p className="muted small" role="status">{queuePos !== undefined ? `Açılış sırasında: ${queuePos}.` : 'Açılış sırasında'}</p>}
      <div className="rt-actions" role="group" aria-label="Düğüm eylemleri">
        {BTN.map((b) => {
          const st = actionState(b.action, kind, lab, nodeStatus)
          return (
            <button
              key={b.action}
              type="button"
              className={b.cls}
              disabled={!st.enabled}
              title={st.reason}
              aria-label={b.label.replace(/^\S+\s/, '')}
              onClick={() => void runNodeAction(b.action, [nodeId])}
            >
              {b.label}
            </button>
          )
        })}
      </div>
      {lab !== 'running' && <p className="muted small">Başlat/durdur için lab çalışıyor olmalı.</p>}

      {hasDisk(kind) && (
        <div className="rt-disk">
          <h3 className="section-title">Kalıcı disk</h3>
          {diskErr ? (
            <p className="muted small" role="status">
              {diskErr}
            </p>
          ) : info === undefined ? (
            <p className="muted small">Yükleniyor…</p>
          ) : info === null ? (
            <p className="muted small">Henüz kalıcı disk oluşmadı (ilk başlatmada oluşur).</p>
          ) : (
            <dl className="edge-info rt-dl">
              <dt>Boyut</dt>
              <dd>{fmtBytes(info.sizeBytes)}</dd>
              <dt>Güncellendi</dt>
              <dd>{fmtDate(info.updatedAt)}</dd>
              {hasSnapshots(kind) && (
                <>
                  <dt>Snapshot</dt>
                  <dd>{info.snapshots}</dd>
                </>
              )}
            </dl>
          )}
          <button type="button" className="btn btn-danger" disabled={!reset.enabled} onClick={() => setConfirm(true)} aria-label="Diski sıfırla">
            Diski sıfırla
          </button>
          {reset.reason && <p className="muted small">{reset.reason}</p>}
          {confirm && (
            <ConfirmDialog title="Diski sıfırla" confirmLabel="Sıfırla" danger onConfirm={() => resetNodeDisks([nodeId])} onClose={() => setConfirm(false)}>
              <p>Kalıcı disk{hasSnapshots(kind) ? ' ve tüm snapshot\'lar' : ''} silinecek; sonraki başlatmada cihaz imajdan temiz başlar. Bu işlem geri alınamaz.</p>
            </ConfirmDialog>
          )}
        </div>
      )}

      {hasSnapshots(kind) && <SnapshotList labId={labId} nodeId={nodeId} hasDisk={!!info} queued={nodeStatus === 'queued'} />}
    </section>
  )
}
