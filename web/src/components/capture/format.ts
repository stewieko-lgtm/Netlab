import type { Capture, CapturePacket } from '../../api/types'

export const MIB = 1024 * 1024
export const DEFAULT_MAX_SECONDS = 300
export const DEFAULT_MAX_MIB = 100

export function fmtBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return '—'
  if (n < 1024) return `${n} B`
  if (n < MIB) return `${(n / 1024).toFixed(1)} KiB`
  if (n < 1024 * MIB) return `${(n / MIB).toFixed(1)} MiB`
  return `${(n / (1024 * MIB)).toFixed(2)} GiB`
}

/** Saniye -> "45 sn", "2 dk 05 sn", "1 sa 02 dk". */
export function fmtDuration(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return '—'
  const s = Math.floor(sec)
  if (s < 60) return `${s} sn`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m} dk ${String(s % 60).padStart(2, '0')} sn`
  return `${Math.floor(m / 60)} sa ${String(m % 60).padStart(2, '0')} dk`
}

/** Yakalama süresi (sn): bitmişse endedAt, sürüyorsa `now` ile. */
export function captureSeconds(c: Pick<Capture, 'startedAt' | 'endedAt' | 'status'>, now = Date.now()): number {
  const start = Date.parse(c.startedAt)
  if (Number.isNaN(start)) return NaN
  const end = c.status === 'running' || !c.endedAt ? now : Date.parse(c.endedAt)
  return Math.max(0, (end - start) / 1000)
}

const REASONS: Record<string, string> = {
  user: 'Kullanıcı durdurdu',
  maxBytes: 'Bayt sınırına ulaşıldı',
  maxSeconds: 'Süre sınırına ulaşıldı',
  'lab-stopped': 'Lab durduruldu',
  error: 'Kaynak kapandı / hata',
}
export const reasonLabel = (r?: string): string => (r ? (REASONS[r] ?? r) : '')

/** Yakalama süresini/baytını sınırlara çevirir; geçersizse hata metni. */
export function parseCaptureLimits(secRaw: string, mibRaw: string): { maxSeconds: number; maxBytes: number } | string {
  const sec = Number(secRaw)
  const mib = Number(mibRaw)
  if (!Number.isInteger(sec) || sec < 1) return 'Süre en az 1 sn ve tam sayı olmalı.'
  if (!Number.isFinite(mib) || mib <= 0) return 'Boyut sıfırdan büyük olmalı.'
  return { maxSeconds: sec, maxBytes: Math.round(mib * MIB) }
}

/** Canlı tablodaki protokol filtresi; boş filtre hepsini geçirir (büyük/küçük harf duyarsız). */
export function matchesProto(p: CapturePacket, filter: string): boolean {
  const f = filter.trim().toLowerCase()
  return f === '' || (typeof p.proto === 'string' ? p.proto : '').toLowerCase().includes(f)
}

export type CaptureMessage = { kind: 'packet'; packet: CapturePacket } | { kind: 'end'; reason: string } | { kind: 'ignore' }

/** WS mesajını ayrıştırır: paket (eksik alanlar varsayılanla), {"event":"end"} ya da yok sayılacak. */
export function parseCaptureMessage(data: string): CaptureMessage {
  let v: unknown
  try {
    v = JSON.parse(data)
  } catch {
    return { kind: 'ignore' }
  }
  if (typeof v !== 'object' || v === null || Array.isArray(v)) return { kind: 'ignore' }
  const o = v as Record<string, unknown>
  if ('event' in o) {
    return o.event === 'end' ? { kind: 'end', reason: typeof o.reason === 'string' ? o.reason : '' } : { kind: 'ignore' }
  }
  const str = (x: unknown) => (typeof x === 'string' ? x : x == null ? '' : String(x))
  return {
    kind: 'packet',
    packet: {
      t: str(o.t),
      len: typeof o.len === 'number' && Number.isFinite(o.len) ? o.len : 0,
      src: str(o.src),
      dst: str(o.dst),
      proto: str(o.proto),
      info: str(o.info),
    },
  }
}

/** Wireshark'a aktarma komutu. `url` mutlak adres olmalı. */
export function wiresharkCommand(url: string, cookie = '<oturum çerezi>'): string {
  return `curl -b 'netlab_session=${cookie}' '${url}' | wireshark -k -i -`
}
