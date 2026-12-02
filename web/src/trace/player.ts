import type { TraceEvent } from '../api/types'
import { sessionColor, sessionKey, sortByTime, SESSION_GAP_MS } from './sessions'

export interface PlayerOptions {
  /** Aynı oturumun olaylarının toplandığı tampon süresi (ms). */
  bufferMs: number
  /** Bir hop animasyonunun hız 1× iken süresi (ms). */
  hopMs: number
  /** Oturum başına bekleyen en fazla hop; fazlası atlanır (hızlı mod). */
  maxQueue: number
  /** Aynı anda en fazla etkin paket. */
  maxActive: number
  /** Kenar parıltısının sönme süresi (ms). */
  glowMs: number
  /** Hop rozetinin ömrü (ms). */
  badgeMs: number
  /** Zaman kaynağı (ms); rAF durduktan sonraki temizlik zamanlayıcısı için. */
  clock: () => number
}

export const DEFAULTS: PlayerOptions = { bufferMs: 150, hopMs: 450, maxQueue: 50, maxActive: 100, glowMs: 1500, badgeMs: 10000, clock: () => performance.now() }

export interface ActivePacket {
  uid: number
  session: string
  ev: TraceEvent
  start: number
  dur: number
}

export interface Glow {
  uid: number
  linkId: string
  color: string
  /** Paket bu ana kadar kenardadır; sonra parıltı glowMs boyunca söner. */
  end: number
  /** true: paket hâlâ yolda. */
  moving: boolean
}

export interface Badge {
  uid: number
  nodeId: string
  n: number
  until: number
}

interface SessionState {
  key: string
  buffer: TraceEvent[]
  flushAt: number
  queue: TraceEvent[]
  current: ActivePacket | null
  srcHop: Map<string, number>
  lastSeen: number
}

/**
 * Canlı paket animasyonunun zaman çizelgesi. Saf mantıktır: zaman dışarıdan verilir (`now`, ms),
 * DOM/rAF bilgisi yoktur; bu yüzden birim testlenebilir.
 *
 * Akış: ingest -> oturum tamponu (bufferMs) -> zamana göre sırala -> oturum kuyruğu (en çok maxQueue)
 * -> kuyruk başı bir önceki hop bitince başlar (oturum içinde ardışık, oturumlar arasında paralel).
 */
export class Player {
  readonly opt: PlayerOptions
  active: ActivePacket[] = []
  glows: Glow[] = []
  badges: Badge[] = []
  /** Kuyruk taştı ve hop atlandı: "hızlı mod" göstergesi. Her şey boşalınca söner. */
  fast = false
  dropped = 0
  private sessions = new Map<string, SessionState>()
  /** Yeniden oynatma oturumlarının renkleri (özgün oturum rengiyle aynı). */
  private colorOverride = new Map<string, string>()
  private uid = 0
  private replayN = 0
  private listeners = new Set<() => void>()
  private sweepTimer: ReturnType<typeof setTimeout> | undefined

  constructor(opt: Partial<PlayerOptions> = {}) {
    this.opt = { ...DEFAULTS, ...opt }
  }

  /** Durum değişince (hızlı mod) ya da iş eklenince çağrılacak dinleyici. */
  subscribe(fn: () => void): () => void {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }
  private notify(): void {
    for (const l of this.listeners) l()
  }

  private state(key: string, now: number): SessionState {
    let s = this.sessions.get(key)
    if (!s) {
      s = { key, buffer: [], flushAt: 0, queue: [], current: null, srcHop: new Map(), lastSeen: now }
      this.sessions.set(key, s)
    }
    return s
  }

  private idle(s: SessionState): boolean {
    return s.buffer.length === 0 && s.queue.length === 0 && s.current === null
  }

  /** Yeni gelen olayı oturum tamponuna ekler. */
  ingest(e: TraceEvent, now: number): void {
    const s = this.state(sessionKey(e), now)
    if (this.idle(s) && now - s.lastSeen > SESSION_GAP_MS) s.srcHop.clear() // yeni traceroute: hop numaraları 1'den
    s.lastSeen = now
    if (s.buffer.length === 0) s.flushAt = now + this.opt.bufferMs
    s.buffer.push(e)
    this.notify()
  }

  /** Yeniden oynatma: olaylar zamana göre sıralanıp ayrı bir oturum kuyruğuna eklenir (tampon yok). */
  replay(events: readonly TraceEvent[], now: number): void {
    const sorted = sortByTime(events).slice(0, this.opt.maxQueue * 4)
    if (sorted.length === 0) return
    const key = `replay:${this.replayN++}`
    const s = this.state(key, now)
    s.queue.push(...sorted)
    // Renk ve rozetler özgün oturuma ait olsun diye anahtar yerine kaynak oturum rengi kullanılır.
    this.colorOverride.set(key, sessionColor(sessionKey(sorted[0] as TraceEvent)))
    this.notify()
  }

  /** Bekleyen (başlamamış) her şeyi atar; yoldaki paketler tamamlanır. */
  clearPending(): void {
    for (const s of this.sessions.values()) {
      s.buffer = []
      s.queue = []
    }
    this.fast = false
    this.notify()
  }

  reset(): void {
    this.active = []
    this.glows = []
    this.badges = []
    this.sessions.clear()
    this.colorOverride.clear()
    this.stopSweep()
    this.fast = false
    this.dropped = 0
    this.notify()
  }

  /** Kayıtlı oturum sayısı (test/hata ayıklama). */
  get sessionCount(): number {
    return this.sessions.size
  }

  /** Boşta kalıp süresi dolan oturum kayıtlarını siler; en az bir tane kaldıysa true. */
  private sweep(now: number): boolean {
    let busy = false
    for (const [k, s] of this.sessions) {
      if (!this.idle(s)) busy = true
      else if (now - s.lastSeen > SESSION_GAP_MS * 2) {
        this.sessions.delete(k)
        this.colorOverride.delete(k)
      }
    }
    return busy
  }

  private stopSweep(): void {
    if (this.sweepTimer !== undefined) clearTimeout(this.sweepTimer)
    this.sweepTimer = undefined
  }

  /**
   * rAF döngüsü boşalınca durur ve `tick` bir daha çağrılmaz; kalan boş oturum kayıtlarının yine de silinmesi
   * için hafif bir zamanlayıcı kurulur (kayıt kalmayınca kendini yeniler değil, durur).
   */
  private armSweep(): void {
    if (this.sweepTimer !== undefined || this.sessions.size === 0) return
    this.sweepTimer = setTimeout(() => {
      this.sweepTimer = undefined
      this.sweep(this.opt.clock())
      if (this.sessions.size > 0 && !this.busy()) this.armSweep()
    }, SESSION_GAP_MS * 2 + 50)
  }

  /** Henüz bitmemiş iş (tampon, kuyruk, yoldaki paket, sönen parıltı ya da rozet) var mı. */
  busy(): boolean {
    if (this.active.length > 0 || this.glows.length > 0 || this.badges.length > 0) return true
    for (const s of this.sessions.values()) if (!this.idle(s)) return true
    return false
  }

  private start(s: SessionState, ev: TraceEvent, now: number, speed: number): void {
    // Kuyruk kabarıksa (hızlı mod) hopları kısaltarak birikmeyi azalt.
    const crowd = s.queue.length > 20 ? 0.4 : 1
    const dur = (this.opt.hopMs * crowd) / Math.max(0.1, speed)
    const p: ActivePacket = { uid: ++this.uid, session: s.key, ev, start: now, dur }
    s.current = p
    this.active.push(p)
    const color = this.colorOverride.get(s.key) ?? sessionColor(s.key)
    this.glows.push({ uid: p.uid, linkId: ev.linkId, color, end: now + dur, moving: true })
    if ((ev.type === 'time-exceeded' || ev.type === 'dest-unreachable') && !s.srcHop.has(ev.src)) {
      const n = s.srcHop.size + 1
      s.srcHop.set(ev.src, n)
      this.badges.push({ uid: ++this.uid, nodeId: ev.from, n, until: now + this.opt.badgeMs })
    }
  }

  /**
   * Zamanı ilerletir. Dönüş: yapılacak iş sürüyor mu (rAF döngüsü devam etmeli mi).
   * `speed`: 0.5–2.
   */
  tick(now: number, speed: number): boolean {
    // 1) Biten paketleri kaldır, parıltıyı söndürmeye başla.
    if (this.active.length > 0) {
      const still: ActivePacket[] = []
      for (const p of this.active) {
        if (now >= p.start + p.dur) {
          const s = this.sessions.get(p.session)
          if (s && s.current === p) s.current = null
          const g = this.glows.find((x) => x.uid === p.uid)
          if (g) {
            g.moving = false
            g.end = p.start + p.dur
          }
        } else still.push(p)
      }
      this.active = still
    }
    // 2) Tamponları boşalt (zamana göre sırala, kuyruk sınırını uygula).
    for (const s of this.sessions.values()) {
      if (s.buffer.length > 0 && now >= s.flushAt) {
        const sorted = sortByTime(s.buffer)
        s.buffer = []
        for (const e of sorted) {
          if (s.queue.length >= this.opt.maxQueue) {
            this.dropped++
            if (!this.fast) {
              this.fast = true
              this.notify()
            }
          } else s.queue.push(e)
        }
      }
    }
    // 3) Boştaki oturumların kuyruk başını başlat (global etkin paket sınırı).
    for (const s of this.sessions.values()) {
      if (s.current === null && s.queue.length > 0 && this.active.length < this.opt.maxActive) {
        this.start(s, s.queue.shift() as TraceEvent, now, speed)
      }
    }
    // 4) Süresi dolan parıltı ve rozetleri temizle.
    this.glows = this.glows.filter((g) => g.moving || now - g.end < this.opt.glowMs)
    this.badges = this.badges.filter((b) => now < b.until)
    // 5) Tamamen boşalan oturumları unut; hızlı mod bitsin.
    const anyBusy = this.sweep(now)
    if (this.fast && !anyBusy && this.active.length === 0) {
      this.fast = false
      this.notify()
    }
    const busy = this.busy()
    if (busy) this.stopSweep()
    else this.armSweep()
    return busy
  }
}

/** Paketin kenar üzerindeki ilerlemesi (0..1), yumuşatılmış. */
export function progress(p: ActivePacket, now: number): number {
  const t = Math.min(1, Math.max(0, (now - p.start) / p.dur))
  return t * t * (3 - 2 * t)
}

/** Parıltı saydamlığı 0..1 (yolda 1; sonra doğrusal sönüm). */
export function glowAlpha(g: Glow, now: number, glowMs: number): number {
  if (g.moving) return 1
  return Math.max(0, 1 - (now - g.end) / glowMs)
}
