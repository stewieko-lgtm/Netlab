import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { exportFileName, safeLabName } from './exportName'
import { bootText, bytesToGiB, fmtGiB, fmtKsm, fmtMiB, fmtSwap, isHighUsage, ksmBadge, labNodes, sortNodesByCpu } from './resourceFormat'
import { createPoller } from './resourcePoller'
import type { SystemInfo } from '../../api/types'

const GIB = 1024 ** 3
const sys = (cpu: number, avail: number, total = 16 * GIB): Pick<SystemInfo, 'cpu' | 'mem'> => ({
  cpu: { pct: cpu, cores: 4 },
  mem: { total, used: total - avail, avail },
})

describe('dışa aktarma dosya adı', () => {
  it('YYYYMMDD-HHmm biçimi', () => {
    expect(exportFileName('Lab 1', 'png', new Date(2026, 0, 5, 9, 7))).toBe('Lab-1-20260105-0907.png')
    expect(exportFileName('x', 'svg', new Date(2026, 11, 31, 23, 59))).toBe('x-20261231-2359.svg')
  })
  it('güvenli ad', () => {
    expect(safeLabName('a/b\\c:d')).toBe('a-b-c-d')
    expect(safeLabName('  ')).toBe('lab')
    expect(safeLabName(undefined)).toBe('lab')
    expect(safeLabName('..')).toBe('lab')
  })
})

describe('kaynak biçimlendirme', () => {
  it('bayt -> GiB/MiB', () => {
    expect(bytesToGiB(2 * GIB)).toBe(2)
    expect(fmtGiB(1.5 * GIB)).toBe('1.5')
    expect(fmtMiB(256 * 1024 * 1024)).toBe('256')
  })
  it('cpuPct azalan sıralama, girdiyi değiştirmez', () => {
    const input = [
      { nodeId: 'b', cpuPct: 5, rssBytes: 1 },
      { nodeId: 'a', cpuPct: 5, rssBytes: 1 },
      { nodeId: 'c', cpuPct: 50, rssBytes: 1 },
    ]
    expect(sortNodesByCpu(input).map((n) => n.nodeId)).toEqual(['c', 'a', 'b'])
    expect(input[0]?.nodeId).toBe('b')
  })
  it('eşikler', () => {
    expect(isHighUsage(sys(90, 8 * GIB))).toBe(false)
    expect(isHighUsage(sys(90.5, 8 * GIB))).toBe(true)
    expect(isHighUsage(sys(10, 0.1 * 16 * GIB))).toBe(false)
    expect(isHighUsage(sys(10, 0.09 * 16 * GIB))).toBe(true)
    expect(isHighUsage(sys(10, 0, 0))).toBe(false)
  })
  it('labNodes', () => {
    const s = { ...sys(1, GIB), labs: [{ labId: 'l1', nodes: [{ nodeId: 'a', cpuPct: 1, rssBytes: 1 }, { nodeId: 'b', cpuPct: 9, rssBytes: 1 }] }] } as SystemInfo
    expect(labNodes(s, 'l1').map((n) => n.nodeId)).toEqual(['b', 'a'])
    expect(labNodes(s, 'yok')).toEqual([])
    expect(labNodes(s, undefined)).toEqual([])
  })
})

describe('createPoller', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('3 sn aralık; hatada gizler ve 30 sn sonra yeniden dener', async () => {
    const fetch = vi.fn<() => Promise<number>>()
    fetch.mockResolvedValueOnce(1).mockRejectedValueOnce(new Error('501')).mockResolvedValue(3)
    const onData = vi.fn()
    const onHide = vi.fn()
    const p = createPoller({ fetch, onData, onHide, isVisible: () => true })
    p.start()
    await vi.advanceTimersByTimeAsync(0)
    expect(onData).toHaveBeenLastCalledWith(1)
    await vi.advanceTimersByTimeAsync(3000)
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(onHide).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(29000)
    expect(fetch).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(1000)
    expect(fetch).toHaveBeenCalledTimes(3)
    expect(onData).toHaveBeenLastCalledWith(3)
    p.stop()
    await vi.advanceTimersByTimeAsync(10000)
    expect(fetch).toHaveBeenCalledTimes(3)
  })

  it('sekme gizliyken duraklar, görünür olunca devam eder', async () => {
    let vis = true
    const fetch = vi.fn(() => Promise.resolve(1))
    const p = createPoller({ fetch, onData: () => {}, onHide: () => {}, isVisible: () => vis })
    p.start()
    await vi.advanceTimersByTimeAsync(0)
    expect(fetch).toHaveBeenCalledTimes(1)
    vis = false
    await vi.advanceTimersByTimeAsync(10000)
    expect(fetch).toHaveBeenCalledTimes(1)
    vis = true
    p.notifyVisibility()
    await vi.advanceTimersByTimeAsync(0)
    expect(fetch).toHaveBeenCalledTimes(2)
    p.stop()
  })
})

describe('KSM / swap / açılış metinleri', () => {
  it('fmtKsm', () => {
    expect(fmtKsm({ enabled: true, savedBytes: 2 * GIB, sharedBytes: 3 * GIB })).toBe('açık, tasarruf 2.0 GiB (paylaşılan 3.0 GiB)')
    expect(fmtKsm({ enabled: false, savedBytes: 0, sharedBytes: 0 })).toBe('kapalı')
  })
  it('ksmBadge', () => {
    expect(ksmBadge(undefined)).toBe('')
    expect(ksmBadge({ enabled: true, savedBytes: 0, sharedBytes: 0 })).toBe('')
    expect(ksmBadge({ enabled: false, savedBytes: GIB, sharedBytes: 0 })).toBe('')
    expect(ksmBadge({ enabled: true, savedBytes: 1.5 * GIB, sharedBytes: 0 })).toBe(' · KSM −1.5 GiB')
  })
  it('fmtSwap', () => {
    expect(fmtSwap({ total: 0, free: 0, zram: false })).toBe('yok')
    expect(fmtSwap({ total: 4 * GIB, free: GIB, zram: true })).toBe('1.0/4.0 GiB boş (zram)')
    expect(fmtSwap({ total: 4 * GIB, free: 4 * GIB, zram: false })).toBe('4.0/4.0 GiB boş')
  })
  it('bootText', () => {
    expect(bootText({ limit: 0, active: 1, queued: 2 })).toBe('1 açılıyor, 2 sırada (sınır sınırsız)')
    expect(bootText({ limit: 3, active: 3, queued: 0 })).toBe('3 açılıyor, 0 sırada (sınır 3)')
  })
})
