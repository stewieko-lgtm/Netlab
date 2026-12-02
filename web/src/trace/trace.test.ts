import { afterEach, describe, expect, it, vi } from 'vitest'
import type { TraceEvent } from '../api/types'
import { freePosition } from '../model/place'
import { appendManyLimited } from '../store/trace'
import { Player } from './player'
import { eventKind, groupSessions, pathSummary, relMs, seqTtlText, sessionKey, sessionTitle, sortByTime, timeMs, TYPE_LABEL } from './sessions'

let n = 0
function ev(p: Partial<TraceEvent> & Pick<TraceEvent, 'type' | 'from' | 'to'>): TraceEvent {
  n++
  const udp = p.type === 'udp-probe' || p.flow?.startsWith('udp:')
  return {
    labId: 'lab-1',
    linkId: `l-${p.from}-${p.to}`,
    time: `2026-01-01T10:00:00.${String(100000 + n).padStart(9, '0')}Z`,
    proto: udp ? 'udp' : 'icmp',
    src: '10.1.1.10',
    dst: '10.1.2.10',
    id: 1,
    seq: 1,
    ttl: 64,
    flow: udp ? 'udp:10.1.1.10>10.1.2.10:40000' : 'icmp:10.1.1.10>10.1.2.10:1',
    session: '10.1.1.10>10.1.2.10',
    ...p,
  }
}
const names: Record<string, string> = { pc1: 'pc1', r1: 'r1', pc2: 'pc2' }
const name = (id: string) => names[id] ?? id

describe('zaman', () => {
  it('nanosaniye kesrini korur', () => {
    const a = timeMs('2026-01-01T10:00:00.000000100Z')
    const b = timeMs('2026-01-01T10:00:00.000000900Z')
    expect(b - a).toBeGreaterThan(0.0005)
    expect(timeMs('2026-01-01T10:00:01Z') - timeMs('2026-01-01T10:00:00Z')).toBe(1000)
    expect(timeMs('2026-01-01T13:00:00+03:00')).toBe(timeMs('2026-01-01T10:00:00Z'))
  })
  it('olayları mikro saniye farkıyla sıralar, eşitlikte geliş sırasını korur', () => {
    const late = ev({ type: 'echo-reply', from: 'pc2', to: 'r1', time: '2026-01-01T10:00:00.000300000Z' })
    const early = ev({ type: 'echo-request', from: 'pc1', to: 'r1', time: '2026-01-01T10:00:00.000100000Z' })
    const tie1 = ev({ type: 'echo-request', from: 'r1', to: 'pc2', time: '2026-01-01T10:00:00.000200000Z' })
    const tie2 = ev({ type: 'echo-reply', from: 'pc2', to: 'r1', time: '2026-01-01T10:00:00.000200000Z' })
    expect(sortByTime([late, tie1, tie2, early])).toEqual([early, tie1, tie2, late])
  })
})

describe('tür tespiti ve etiketler', () => {
  it('akış anahtarından ping/traceroute ayırır', () => {
    expect(eventKind(ev({ type: 'echo-request', from: 'pc1', to: 'r1' }))).toBe('ping')
    expect(eventKind(ev({ type: 'udp-probe', from: 'pc1', to: 'r1' }))).toBe('traceroute')
    expect(eventKind(ev({ type: 'time-exceeded', from: 'r1', to: 'pc1', flow: 'udp:a>b:1' }))).toBe('traceroute')
    // ping'in TTL'si dolarsa time-exceeded yine ping oturumundadır
    expect(eventKind(ev({ type: 'time-exceeded', from: 'r1', to: 'pc1', flow: 'icmp:a>b:1' }))).toBe('ping')
    // akış yoksa türe bakılır
    expect(eventKind({ flow: '', type: 'time-exceeded', proto: 'icmp' })).toBe('traceroute')
    expect(eventKind({ flow: '', type: 'echo-reply', proto: 'icmp' })).toBe('ping')
  })
  it('ping ve traceroute aynı Session anahtarında ayrı oturum olur', () => {
    const a = ev({ type: 'echo-request', from: 'pc1', to: 'r1' })
    const b = ev({ type: 'udp-probe', from: 'pc1', to: 'r1' })
    expect(sessionKey(a)).not.toBe(sessionKey(b))
    expect(groupSessions([a, b]).map((s) => s.kind).sort()).toEqual(['ping', 'traceroute'])
  })
  it('Türkçe tür etiketleri', () => {
    expect(TYPE_LABEL).toEqual({
      'echo-request': 'İstek',
      'echo-reply': 'Yanıt',
      'time-exceeded': 'Süre doldu (TTL)',
      'dest-unreachable': 'Ulaşılamaz',
      'udp-probe': 'Traceroute denemesi',
    })
  })
  it('seq/TTL metni', () => {
    expect(seqTtlText(ev({ type: 'echo-request', from: 'pc1', to: 'r1', seq: 3, ttl: 64 }))).toBe('seq 3 · TTL 64')
    expect(seqTtlText(ev({ type: 'udp-probe', from: 'pc1', to: 'r1', seq: 33434, ttl: 1 }))).toBe('TTL 1')
  })
})

describe('oturum gruplama', () => {
  it('ping: başlık ve göreli zaman', () => {
    const list = [
      ev({ type: 'echo-reply', from: 'r1', to: 'pc1', time: '2026-01-01T10:00:00.002000000Z' }),
      ev({ type: 'echo-request', from: 'pc1', to: 'r1', time: '2026-01-01T10:00:00.000000000Z' }),
      ev({ type: 'echo-request', from: 'r1', to: 'pc2', time: '2026-01-01T10:00:00.001000000Z' }),
    ]
    const [s] = groupSessions(list)
    expect(s).toBeDefined()
    expect(s?.kind).toBe('ping')
    expect(s?.events.map((e) => e.type)).toEqual(['echo-request', 'echo-request', 'echo-reply'])
    expect(sessionTitle(s!, name)).toBe('pc1 → pc2 ping')
    expect(relMs(s!.events[2]!, s!.t0)).toBe('2.0 ms')
  })
  it('8 sn boşluk yeni oturum başlatır, yeniler önce gelir', () => {
    const a = ev({ type: 'echo-request', from: 'pc1', to: 'r1', time: '2026-01-01T10:00:00.000000000Z' })
    const b = ev({ type: 'echo-request', from: 'pc1', to: 'r1', time: '2026-01-01T10:00:20.000000000Z' })
    const g = groupSessions([a, b])
    expect(g).toHaveLength(2)
    expect(g[0]?.events[0]).toBe(b)
  })
  it('traceroute yol özeti: üretici düğüm aynı src IP\'li ilk olayın from değeridir', () => {
    const t = (us: number) => `2026-01-01T10:00:00.${String(us * 1000).padStart(9, '0')}Z`
    const U = 'udp:10.1.1.10>10.1.2.10:40000'
    const list = [
      ev({ type: 'udp-probe', from: 'pc1', to: 'r1', ttl: 1, time: t(0), flow: U }),
      ev({ type: 'time-exceeded', from: 'r1', to: 'pc1', src: '10.1.1.1', ttl: 64, time: t(100), flow: U }),
      ev({ type: 'udp-probe', from: 'pc1', to: 'r1', ttl: 2, time: t(200), flow: U }),
      ev({ type: 'udp-probe', from: 'r1', to: 'pc2', ttl: 1, time: t(250), flow: U }),
      // hedef port ulaşılamaz: pc2 üretir, r1 iletir (aynı src IP)
      ev({ type: 'dest-unreachable', from: 'pc2', to: 'r1', src: '10.1.2.10', time: t(300), flow: U }),
      ev({ type: 'dest-unreachable', from: 'r1', to: 'pc1', src: '10.1.2.10', time: t(350), flow: U }),
    ]
    const [s] = groupSessions(list)
    expect(s?.kind).toBe('traceroute')
    expect(s?.path).toEqual(['pc1', 'r1', 'pc2'])
    expect(s?.hops).toBe(2)
    expect(pathSummary(s!, name)).toBe('pc1 → r1 → pc2 (2 hop)')
    expect(sessionTitle(s!, name)).toBe('pc1 → pc2 traceroute')
  })
})

describe('traceroute yol senaryoları', () => {
  const U = 'udp:10.1.1.10>10.9.9.10:40000'
  // Zaman damgası: mikro saniye cinsinden, nanosaniye hassasiyetli.
  const at = (us: number) => `2026-01-01T10:00:00.${String(Math.round(us * 1000)).padStart(9, '0')}Z`
  const tr = (us: number, type: TraceEvent['type'], from: string, to: string, linkId: string, src: string, ttl: number) =>
    ev({ type, from, to, linkId, src, dst: type === 'udp-probe' ? '10.9.9.10' : '10.1.1.10', ttl, time: at(us), flow: U, session: '10.1.1.10>10.9.9.10', seq: 33434 })
  const nm = (id: string) => id

  it('pc1–sw1–r1–pc2: anahtar yola girmez, yanıtlar birden çok linkte görünür', () => {
    const P = '10.1.1.10'
    const list = [
      // TTL 1: r1 süreyi doldurur; yanıt sw1 üzerinden döner.
      tr(0, 'udp-probe', 'pc1', 'sw1', 'l1', P, 1),
      tr(40, 'udp-probe', 'sw1', 'r1', 'l2', P, 1),
      tr(95, 'time-exceeded', 'r1', 'sw1', 'l2', '10.1.1.1', 64),
      tr(130, 'time-exceeded', 'sw1', 'pc1', 'l1', '10.1.1.1', 64),
      // TTL 2: pc2 portu kapalı, ulaşılamaz üretir.
      tr(1200, 'udp-probe', 'pc1', 'sw1', 'l1', P, 2),
      tr(1240, 'udp-probe', 'sw1', 'r1', 'l2', P, 2),
      tr(1290, 'udp-probe', 'r1', 'pc2', 'l3', P, 1),
      tr(1350, 'dest-unreachable', 'pc2', 'r1', 'l3', '10.1.2.10', 64),
      tr(1400, 'dest-unreachable', 'r1', 'sw1', 'l2', '10.1.2.10', 63),
      tr(1445, 'dest-unreachable', 'sw1', 'pc1', 'l1', '10.1.2.10', 63),
    ]
    const [s] = groupSessions(list)
    expect(s?.kind).toBe('traceroute')
    expect(s?.path).toEqual(['pc1', 'r1', 'pc2'])
    expect(s?.path).not.toContain('sw1')
    expect(s?.hops).toBe(2)
    expect(pathSummary(s!, nm)).toBe('pc1 → r1 → pc2 (2 hop)')
  })

  it('pc1–r1–r2–pc2: iki yönlendirici, 3 hop', () => {
    const P = '10.1.1.10'
    const list = [
      tr(0, 'udp-probe', 'pc1', 'r1', 'l1', P, 1),
      tr(60, 'time-exceeded', 'r1', 'pc1', 'l1', '10.1.1.1', 64),
      tr(1100, 'udp-probe', 'pc1', 'r1', 'l1', P, 2),
      tr(1150, 'udp-probe', 'r1', 'r2', 'l2', P, 1),
      tr(1210, 'time-exceeded', 'r2', 'r1', 'l2', '10.1.12.2', 64),
      tr(1255, 'time-exceeded', 'r1', 'pc1', 'l1', '10.1.12.2', 63),
      tr(2300, 'udp-probe', 'pc1', 'r1', 'l1', P, 3),
      tr(2340, 'udp-probe', 'r1', 'r2', 'l2', P, 2),
      tr(2385, 'udp-probe', 'r2', 'pc2', 'l3', P, 1),
      tr(2450, 'dest-unreachable', 'pc2', 'r2', 'l3', '10.1.3.10', 64),
      tr(2490, 'dest-unreachable', 'r2', 'r1', 'l2', '10.1.3.10', 63),
      tr(2530, 'dest-unreachable', 'r1', 'pc1', 'l1', '10.1.3.10', 62),
    ]
    // Geliş sırası karışık olsa da (farklı link soketleri) sonuç aynıdır.
    const [s] = groupSessions([...list].reverse())
    expect(s?.path).toEqual(['pc1', 'r1', 'r2', 'pc2'])
    expect(s?.hops).toBe(3)
    expect(pathSummary(s!, nm)).toBe('pc1 → r1 → r2 → pc2 (3 hop)')
    expect(sessionTitle(s!, nm)).toBe('pc1 → pc2 traceroute')
  })

  it('hedefe ulaşılamayan traceroute: yalnızca time-exceeded, son hop yok', () => {
    const P = '10.1.1.10'
    const list = [
      tr(0, 'udp-probe', 'pc1', 'r1', 'l1', P, 1),
      tr(60, 'time-exceeded', 'r1', 'pc1', 'l1', '10.1.1.1', 64),
      tr(1100, 'udp-probe', 'pc1', 'r1', 'l1', P, 2),
      tr(1150, 'udp-probe', 'r1', 'r2', 'l2', P, 1),
      tr(1210, 'time-exceeded', 'r2', 'r1', 'l2', '10.1.12.2', 64),
      tr(1255, 'time-exceeded', 'r1', 'pc1', 'l1', '10.1.12.2', 63),
      // TTL 3: r2'den sonra yanıt gelmez (pc2 kapalı / yol yok).
      tr(2300, 'udp-probe', 'pc1', 'r1', 'l1', P, 3),
      tr(2340, 'udp-probe', 'r1', 'r2', 'l2', P, 2),
      tr(2385, 'udp-probe', 'r2', 'pc2', 'l3', P, 1),
    ]
    const [s] = groupSessions(list)
    expect(s?.events.some((e) => e.type === 'dest-unreachable')).toBe(false)
    expect(s?.path).toEqual(['pc1', 'r1', 'r2'])
    expect(s?.hops).toBe(2)
    expect(s?.path).not.toContain('pc2')
    expect(pathSummary(s!, nm)).toBe('pc1 → r1 → r2 (2 hop)')
  })
})

describe('Player: tampon, sıra ve kuyruk', () => {
  const T = (us: number) => `2026-01-01T10:00:00.${String(us * 1000).padStart(9, '0')}Z`
  it('tampon süresi dolmadan başlamaz; olaylar time sırasıyla ve ardışık oynar', () => {
    const p = new Player()
    // geliş sırası bozuk (farklı link soketleri)
    const e2 = ev({ type: 'echo-request', from: 'r1', to: 'pc2', time: T(20), linkId: 'l2' })
    const e1 = ev({ type: 'echo-request', from: 'pc1', to: 'r1', time: T(10), linkId: 'l1' })
    const e3 = ev({ type: 'echo-reply', from: 'pc2', to: 'r1', time: T(30), linkId: 'l2' })
    p.ingest(e2, 0)
    p.ingest(e3, 5)
    p.ingest(e1, 10)
    p.tick(100, 1)
    expect(p.active).toHaveLength(0) // tampon (150 ms) sürüyor
    p.tick(150, 1)
    expect(p.active.map((a) => a.ev)).toEqual([e1])
    p.tick(150 + 449, 1)
    expect(p.active.map((a) => a.ev)).toEqual([e1]) // ilk hop bitmeden ikincisi başlamaz
    p.tick(150 + 450, 1)
    expect(p.active.map((a) => a.ev)).toEqual([e2])
    p.tick(150 + 900, 1)
    expect(p.active.map((a) => a.ev)).toEqual([e3])
  })
  it('hız çarpanı süreyi böler', () => {
    const p = new Player()
    p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1' }), 0)
    p.tick(150, 2)
    expect(p.active[0]?.dur).toBe(225)
  })
  it('farklı oturumlar paralel oynar', () => {
    const p = new Player()
    p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1' }), 0)
    p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1', session: 'x>y', flow: 'icmp:x>y:2' }), 0)
    p.tick(150, 1)
    expect(p.active).toHaveLength(2)
  })
  it('kuyruk sınırı: oturum başına en çok 50 bekleyen, fazlası atlanır ve hızlı mod yanar', () => {
    const p = new Player()
    for (let i = 0; i < 120; i++) p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1', seq: i }), 0)
    expect(p.fast).toBe(false)
    p.tick(150, 1)
    // 50 kuyruğa girdi, biri hemen başladı
    expect(p.active).toHaveLength(1)
    expect(p.dropped).toBe(70)
    expect(p.fast).toBe(true)
    // her şey oynayıp bitince hızlı mod söner
    let t = 150
    while (p.busy() && t < 120000) {
      t += 100
      p.tick(t, 1)
    }
    expect(p.busy()).toBe(false)
    expect(p.fast).toBe(false)
  })
  it('en çok 100 etkin paket', () => {
    const p = new Player({ maxActive: 100 })
    for (let s = 0; s < 150; s++) p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1', session: `a>${s}`, flow: `icmp:a>${s}:1` }), 0)
    p.tick(150, 1)
    expect(p.active).toHaveLength(100)
  })
  it('parıltı paket bittikten sonra 1.5 sn içinde söner', () => {
    const p = new Player()
    p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1' }), 0)
    p.tick(150, 1)
    expect(p.glows).toHaveLength(1)
    p.tick(150 + 450, 1)
    expect(p.glows[0]?.moving).toBe(false)
    p.tick(150 + 450 + 1499, 1)
    expect(p.glows).toHaveLength(1)
    p.tick(150 + 450 + 1500, 1)
    expect(p.glows).toHaveLength(0)
  })
  it('traceroute hop rozetleri: üretici düğümde 1, 2 ... ve 10 sn sonra kaybolur', () => {
    const p = new Player()
    const U = 'udp:10.1.1.10>10.1.2.10:40000'
    p.ingest(ev({ type: 'time-exceeded', from: 'r1', to: 'pc1', src: '10.1.1.1', time: T(1), flow: U }), 0)
    p.ingest(ev({ type: 'dest-unreachable', from: 'pc2', to: 'r1', src: '10.1.2.10', time: T(2), flow: U }), 0)
    p.ingest(ev({ type: 'dest-unreachable', from: 'r1', to: 'pc1', src: '10.1.2.10', time: T(3), flow: U }), 0)
    let t = 150
    p.tick(t, 1)
    t += 450
    p.tick(t, 1)
    t += 450
    p.tick(t, 1)
    t += 450
    p.tick(t, 1)
    expect(p.badges.map((b) => [b.nodeId, b.n])).toEqual([
      ['r1', 1],
      ['pc2', 2],
    ])
    p.tick(150 + 10000 + 1, 1)
    expect(p.badges.map((b) => b.n)).toEqual([2]) // r1 rozeti (t=150) süresi dolup gitti
    p.tick(20000, 1)
    expect(p.badges).toHaveLength(0)
  })
  it('yeniden oynatma: sıralı tek oturum, tampon yok', () => {
    const p = new Player()
    const a = ev({ type: 'echo-request', from: 'pc1', to: 'r1', time: T(1) })
    const b = ev({ type: 'echo-reply', from: 'r1', to: 'pc1', time: T(2) })
    p.replay([b, a], 0)
    p.tick(0, 1)
    expect(p.active.map((x) => x.ev)).toEqual([a])
    p.tick(450, 1)
    expect(p.active.map((x) => x.ev)).toEqual([b])
  })
  it('clearPending bekleyenleri atar, yoldakiler biter', () => {
    const p = new Player()
    for (let i = 0; i < 5; i++) p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1' }), 0)
    p.tick(150, 1)
    p.clearPending()
    p.tick(150 + 450, 1)
    expect(p.active).toHaveLength(0)
  })
})

describe('Player: oturum temizliği', () => {
  afterEach(() => vi.useRealTimers())
  it('döngü durduktan sonra da süresi dolan boş oturum kayıtları zamanlayıcıyla silinir', () => {
    vi.useFakeTimers()
    let clock = 0
    const p = new Player({ clock: () => clock })
    p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1' }), 0)
    // rAF döngüsü: tampon boşalır, paket oynar, hepsi biter (tick artık false döner ve döngü durur).
    let now = 150
    p.tick(now, 1)
    now += 450
    p.tick(now, 1)
    now += 2000
    expect(p.tick(now, 1)).toBe(false)
    expect(p.sessionCount).toBe(1) // tick içinde silinmedi: lastSeen yakın
    // Döngü durdu; yalnızca zamanlayıcı çalışır.
    clock = now + 20000
    vi.advanceTimersByTime(16100)
    expect(p.sessionCount).toBe(0)
    expect(vi.getTimerCount()).toBe(0)
  })
  it('yeni iş gelince bekleyen temizlik iptal olur, reset zamanlayıcıyı temizler', () => {
    vi.useFakeTimers()
    const p = new Player({ clock: () => 0 })
    p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1' }), 0)
    p.tick(150, 1)
    p.tick(5000, 1)
    expect(vi.getTimerCount()).toBe(1)
    p.ingest(ev({ type: 'echo-request', from: 'pc1', to: 'r1' }), 5100)
    p.tick(5300, 1) // meşgul: zamanlayıcı kalkar
    expect(vi.getTimerCount()).toBe(0)
    p.tick(9000, 1)
    p.reset()
    expect(vi.getTimerCount()).toBe(0)
    expect(p.sessionCount).toBe(0)
  })
})

describe('yardımcılar', () => {
  it('appendManyLimited son N öğeyi tutar', () => {
    expect(appendManyLimited([1, 2, 3], [4, 5], 4)).toEqual([2, 3, 4, 5])
    expect(appendManyLimited([], [1], 4)).toEqual([1])
  })
  it('freePosition çakışmayı önler', () => {
    const taken = [{ x: 100, y: 100 }]
    expect(freePosition([], { x: 5, y: 5 })).toEqual({ x: 5, y: 5 })
    const p = freePosition(taken, { x: 100, y: 100 })
    expect(p).not.toEqual({ x: 100, y: 100 })
    const many = [{ x: 0, y: 0 }]
    for (let i = 0; i < 6; i++) many.push(freePosition(many, { x: 0, y: 0 }))
    expect(new Set(many.map((m) => `${m.x},${m.y}`)).size).toBe(7)
  })
})
