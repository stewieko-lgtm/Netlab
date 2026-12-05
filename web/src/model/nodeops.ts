import type { Kind, NodeAction, Status } from '../api/types'

/** Snapshot adı kuralı (backend ile aynı): ilk karakter harf/rakam, en fazla 32 karakter. */
export const SNAPSHOT_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$/

/** Snapshot adı geçerliyse null, değilse Türkçe hata iletisi. */
export function validateSnapshotName(name: string, existing: readonly string[] = []): string | null {
  if (name === '') return 'Bir ad girin.'
  if (name.length > 32) return 'En fazla 32 karakter.'
  if (!SNAPSHOT_NAME_RE.test(name)) return 'Harf ya da rakamla başlayın; yalnızca harf, rakam, ".", "_" ve "-" kullanın.'
  if (existing.includes(name)) return 'Bu adla bir snapshot zaten var.'
  return null
}

/** Başlat/durdur/yeniden başlat uygulanabilen türler (anahtar ve internet düğümleri sürece sahip değildir). */
export const hasProcess = (kind: Kind): boolean => kind !== 'switch' && kind !== 'internet'
/** Kalıcı diski olan türler (docker konteyneri ve VM). */
export const hasDisk = (kind: Kind): boolean => kind === 'pc' || kind === 'router' || kind === 'vm'
export const hasSnapshots = (kind: Kind): boolean => kind === 'vm'

const BUSY: readonly Status[] = ['running', 'booting', 'queued', 'deploying']
export const isBusyStatus = (s: Status | undefined): boolean => s !== undefined && BUSY.includes(s)

/** Düğümün etkin durumu: düğüm olayı yoksa lab çalışıyorsa çalışıyor, değilse durmuş sayılır. */
export function effectiveNodeStatus(lab: Status, node: Status | undefined): Status {
  if (node) return node
  return lab === 'running' ? 'running' : 'stopped'
}

export interface Enablement {
  /** Öğe gösterilsin mi (tür uygun mu). */
  visible: boolean
  enabled: boolean
  /** Devre dışıysa nedeni. */
  reason?: string
}

/** Başlat/durdur/yeniden başlat kuralı: lab çalışıyor olmalı, düğüm durumuna göre. */
export function actionState(action: NodeAction, kind: Kind, lab: Status, node: Status | undefined): Enablement {
  if (!hasProcess(kind)) return { visible: false, enabled: false }
  if (lab !== 'running') return { visible: true, enabled: false, reason: 'Lab çalışıyor olmalı.' }
  const st = effectiveNodeStatus(lab, node)
  switch (action) {
    case 'start':
      return st === 'stopped' || st === 'error' ? { visible: true, enabled: true } : { visible: true, enabled: false, reason: 'Düğüm zaten çalışıyor.' }
    case 'stop':
      return st === 'running' || st === 'booting' || st === 'queued' ? { visible: true, enabled: true } : { visible: true, enabled: false, reason: 'Düğüm çalışmıyor.' }
    case 'restart':
      return st === 'running' || st === 'queued' || st === 'error' ? { visible: true, enabled: true } : { visible: true, enabled: false, reason: 'Yeniden başlatmak için düğüm çalışıyor olmalı.' }
  }
}

/** Diski sıfırla: yalnızca diski olan türler; düğüm (ya da lab) çalışmıyorken. */
export function resetDiskState(kind: Kind, lab: Status, node: Status | undefined): Enablement {
  if (!hasDisk(kind)) return { visible: false, enabled: false }
  const labBusy = lab === 'running' || lab === 'booting' || lab === 'deploying'
  if (!labBusy) return { visible: true, enabled: true }
  const st = effectiveNodeStatus(lab, node)
  if (isBusyStatus(st)) return { visible: true, enabled: false, reason: 'Düğüm çalışırken disk sıfırlanamaz; önce durdurun.' }
  return { visible: true, enabled: true }
}

/** Konsol açma kuralı (actions.openConsoleFor ile aynı). */
export function consoleState(kind: Kind, lab: Status, node: Status | undefined): boolean {
  if (kind === 'switch' || kind === 'internet') return false
  return kind === 'vm' ? lab === 'running' || node === 'queued' || node === 'booting' || node === 'running' : lab === 'running'
}

const LABEL: Record<NodeAction, string> = { start: 'Başlat', stop: 'Durdur', restart: 'Yeniden başlat' }
const MULTI: Record<NodeAction, string> = { start: 'başlat', stop: 'durdur', restart: 'yeniden başlat' }

/** Eylem metni: tek düğümde "Durdur", çoklu seçimde "3 düğümü durdur". */
export function actionText(action: NodeAction, count: number): string {
  return count > 1 ? `${count} düğümü ${MULTI[action]}` : LABEL[action]
}

export function resetDiskText(count: number): string {
  return count > 1 ? `${count} düğümün diskini sıfırla` : 'Diski sıfırla'
}

/** İşlem sonucundaki reddedilenleri tek satırlık iletiye çevirir; yoksa null. */
export function rejectedText(rejected: Record<string, string> | undefined, names: Record<string, string> = {}): string | null {
  const ids = Object.keys(rejected ?? {}).sort()
  if (ids.length === 0 || !rejected) return null
  return `Reddedildi: ${ids.map((id) => `${names[id] ?? id} (${rejected[id]})`).join('; ')}`
}

/** Bayt değerini okunur birime çevirir (1024 tabanlı). */
export function fmtBytes(n: number): string {
  if (!(n > 0)) return '0 B'
  const u = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024
    i++
  }
  return `${i === 0 || v >= 100 ? Math.round(v) : v.toFixed(1)} ${u[i]}`
}
