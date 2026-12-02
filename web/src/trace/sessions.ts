import type { TraceEvent } from '../api/types'

/** Aynı Session anahtarına sahip iki olay arasında bu süreden uzun boşluk varsa yeni oturum başlar. */
export const SESSION_GAP_MS = 8000

export type SessionKind = 'ping' | 'traceroute'
export type TraceType = TraceEvent['type']

/** Türkçe tür etiketleri (iz paneli). */
export const TYPE_LABEL: Record<TraceType, string> = {
  'echo-request': 'İstek',
  'echo-reply': 'Yanıt',
  'time-exceeded': 'Süre doldu (TTL)',
  'dest-unreachable': 'Ulaşılamaz',
  'udp-probe': 'Traceroute denemesi',
}

export const KIND_LABEL: Record<SessionKind, string> = { ping: 'ping', traceroute: 'traceroute' }

/**
 * Çekirdek zaman damgasını (RFC3339, nanosaniye hassasiyetli) milisaniyeye çevirir.
 * Date.parse kesirli kısmı mili saniyeye kırpar; mikro saniye farkları sıralamada gerekli olduğundan
 * kesir ayrıca eklenir.
 */
export function timeMs(s: string): number {
  const m = /^(.*?)(?:\.(\d+))?(Z|[+-]\d\d:\d\d)$/.exec(s)
  if (!m) {
    const t = Date.parse(s)
    return Number.isNaN(t) ? 0 : t
  }
  const base = Date.parse(`${m[1]}${m[3]}`)
  if (Number.isNaN(base)) return 0
  return base + (m[2] ? Number(`0.${m[2]}`) * 1000 : 0)
}

/** Olayın oturum türü: önce akış anahtarına, yoksa türe bakılır. */
export function eventKind(e: Pick<TraceEvent, 'flow' | 'type' | 'proto'>): SessionKind {
  if (e.flow.startsWith('udp:')) return 'traceroute'
  if (e.flow.startsWith('icmp:')) return 'ping'
  if (e.type === 'udp-probe' || e.type === 'time-exceeded' || e.proto === 'udp') return 'traceroute'
  return 'ping'
}

/** Aynı ping/traceroute'un olaylarını toplayan anahtar. */
export function sessionKey(e: TraceEvent): string {
  return `${e.session}|${eventKind(e)}`
}

/** Zamana göre kararlı sıralama (eşitlikte geliş sırası korunur). */
export function sortByTime<T extends TraceEvent>(list: readonly T[]): T[] {
  return list
    .map((e, i) => ({ e, i, t: timeMs(e.time) }))
    .sort((a, b) => a.t - b.t || a.i - b.i)
    .map((x) => x.e)
}

export interface TraceSession {
  /** Kararlı kimlik: anahtar + başlangıç zamanı. */
  id: string
  key: string
  kind: SessionKind
  /** Zamana göre sıralı olaylar. */
  events: TraceEvent[]
  /** İlk olayın zamanı (ms). */
  t0: number
  /** Son olayın zamanı (ms). */
  t1: number
  originId: string
  targetId: string
  /** Traceroute: kaynaktan başlayan düğüm kimlikleri yolu (kaynak, ara düğümler, hedef). */
  path: string[]
  /** Traceroute: hop sayısı (yol - 1). */
  hops: number
}

/**
 * time-exceeded/dest-unreachable'ı ÜRETEN düğümleri sırayla bulur. Yanıt birden çok linkte görüldüğünden
 * (yönlendirici ileterek taşır) üretici, aynı kaynak IP'li (src) olayların zamanca ilkinin `from` düğümüdür.
 * Dönen liste hop sırasındadır (1. hop ilk eleman).
 */
export function tracerouteGenerators(sorted: readonly TraceEvent[]): { src: string; nodeId: string }[] {
  const seen = new Set<string>()
  const out: { src: string; nodeId: string }[] = []
  for (const e of sorted) {
    if (e.type !== 'time-exceeded' && e.type !== 'dest-unreachable') continue
    if (seen.has(e.src)) continue
    seen.add(e.src)
    out.push({ src: e.src, nodeId: e.from })
  }
  return out
}

function buildSession(key: string, kind: SessionKind, events: TraceEvent[]): TraceSession {
  const first = events[0] as TraceEvent
  const t0 = timeMs(first.time)
  const t1 = timeMs((events[events.length - 1] as TraceEvent).time)
  let originId = first.from
  let targetId = first.to
  let path: string[] = []
  let hops = 0
  if (kind === 'ping') {
    const req = events.filter((e) => e.type === 'echo-request')
    const firstReq = req[0]
    const lastReq = req[req.length - 1]
    if (firstReq && lastReq) {
      originId = firstReq.from
      targetId = lastReq.to
    } else {
      // Yalnızca yanıtlar görüldüyse: yanıtın varış düğümü kaynaktır.
      const rep = events[0] as TraceEvent
      originId = rep.to
      targetId = rep.from
    }
  } else {
    const probe = events.find((e) => e.type === 'udp-probe')
    originId = probe ? probe.from : first.type === 'udp-probe' ? first.from : (events.find((e) => e.type !== 'udp-probe')?.to ?? first.from)
    const gens = tracerouteGenerators(events)
    path = [originId]
    for (const g of gens) if (path[path.length - 1] !== g.nodeId) path.push(g.nodeId)
    hops = path.length - 1
    targetId = path[path.length - 1] as string
  }
  return { id: `${key}@${t0}`, key, kind, events, t0, t1, originId, targetId, path, hops }
}

/** Olayları oturumlara ayırır; sonuç başlangıç zamanına göre YENİDEN ESKİYE sıralıdır. */
export function groupSessions(events: readonly TraceEvent[]): TraceSession[] {
  const sorted = sortByTime(events)
  const open = new Map<string, { events: TraceEvent[]; last: number }>()
  const done: { key: string; kind: SessionKind; events: TraceEvent[] }[] = []
  const flush = (key: string, g: { events: TraceEvent[] }) => {
    const first = g.events[0] as TraceEvent
    done.push({ key, kind: eventKind(first), events: g.events })
  }
  for (const e of sorted) {
    const key = sessionKey(e)
    const t = timeMs(e.time)
    const g = open.get(key)
    if (g && t - g.last > SESSION_GAP_MS) {
      flush(key, g)
      open.delete(key)
    }
    const cur = open.get(key)
    if (cur) {
      cur.events.push(e)
      cur.last = t
    } else {
      open.set(key, { events: [e], last: t })
    }
  }
  for (const [key, g] of open) flush(key, g)
  return done.map((d) => buildSession(d.key, d.kind, d.events)).sort((a, b) => b.t0 - a.t0)
}

/** "pc1 → r1 → pc2 (2 hop)" biçiminde yol özeti. */
export function pathSummary(s: TraceSession, name: (id: string) => string): string {
  return `${s.path.map(name).join(' → ')} (${s.hops} hop)`
}

/** "pc1 → pc2 ping" başlığı. */
export function sessionTitle(s: TraceSession, name: (id: string) => string): string {
  return `${name(s.originId)} → ${name(s.targetId)} ${KIND_LABEL[s.kind]}`
}

/** seq/TTL sütunu: seq yalnızca ICMP echo ve iç echo için anlamlıdır (UDP'de hedef portu). */
export function seqTtlText(e: TraceEvent): string {
  const showSeq = e.proto === 'icmp' && (e.type === 'echo-request' || e.type === 'echo-reply')
  return showSeq ? `seq ${e.seq} · TTL ${e.ttl}` : `TTL ${e.ttl}`
}

/** Göreli zaman etiketi: "12.4 ms". */
export function relMs(e: TraceEvent, t0: number): string {
  return `${Math.max(0, timeMs(e.time) - t0).toFixed(1)} ms`
}

/** Oturum rengi (parıltı): kimlikten kararlı seçilir. */
const SESSION_COLORS = ['#5aa9ff', '#f472b6', '#34d399', '#fbbf24', '#a78bfa', '#fb7185', '#22d3ee']
export function sessionColor(key: string): string {
  let h = 0
  for (let i = 0; i < key.length; i++) h = (h * 31 + key.charCodeAt(i)) >>> 0
  return SESSION_COLORS[h % SESSION_COLORS.length] as string
}
