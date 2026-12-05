import { describe, expect, it } from 'vitest'
import { captureSeconds, fmtBytes, fmtDuration, matchesProto, parseCaptureLimits, reasonLabel, wiresharkCommand } from './format'
import { RingBuffer } from './ring'

describe('halka tampon', () => {
  it('kapasiteyi aşınca en eskiyi atar', () => {
    const r = new RingBuffer<number>(3)
    for (let i = 1; i <= 5; i++) r.push(i)
    expect(r.toArray()).toEqual([3, 4, 5])
    expect(r.size).toBe(3)
  })
  it('1000 satır sınırı ve temizleme', () => {
    const r = new RingBuffer<number>(1000)
    for (let i = 0; i < 1500; i++) r.push(i)
    expect(r.size).toBe(1000)
    expect(r.toArray()[0]).toBe(500)
    r.clear()
    expect(r.size).toBe(0)
  })
  it('anlık görüntü kopyadır', () => {
    const r = new RingBuffer<number>(2)
    r.push(1)
    const a = r.toArray()
    r.push(2)
    expect(a).toEqual([1])
  })
})

describe('yakalama biçimleme', () => {
  it('bayt', () => {
    expect(fmtBytes(0)).toBe('0 B')
    expect(fmtBytes(1536)).toBe('1.5 KiB')
    expect(fmtBytes(100 * 1024 * 1024)).toBe('100.0 MiB')
    expect(fmtBytes(-1)).toBe('—')
  })
  it('süre', () => {
    expect(fmtDuration(5.9)).toBe('5 sn')
    expect(fmtDuration(125)).toBe('2 dk 05 sn')
    expect(fmtDuration(3720)).toBe('1 sa 02 dk')
  })
  it('captureSeconds çalışan ve biten', () => {
    const start = '2026-01-01T00:00:00Z'
    expect(captureSeconds({ startedAt: start, status: 'running' }, Date.parse(start) + 12000)).toBe(12)
    expect(captureSeconds({ startedAt: start, status: 'stopped', endedAt: '2026-01-01T00:01:00Z' }, Date.now())).toBe(60)
  })
  it('neden etiketi', () => {
    expect(reasonLabel('maxBytes')).toBe('Bayt sınırına ulaşıldı')
    expect(reasonLabel('x')).toBe('x')
    expect(reasonLabel(undefined)).toBe('')
  })
  it('sınır ayrıştırma', () => {
    expect(parseCaptureLimits('300', '100')).toEqual({ maxSeconds: 300, maxBytes: 100 * 1024 * 1024 })
    expect(typeof parseCaptureLimits('0', '100')).toBe('string')
    expect(typeof parseCaptureLimits('1.5', '100')).toBe('string')
    expect(typeof parseCaptureLimits('10', '0')).toBe('string')
  })
  it('protokol filtresi ve komut', () => {
    const p = { t: '0', len: 1, src: 'a', dst: 'b', proto: 'ICMP', info: '' }
    expect(matchesProto(p, 'icmp')).toBe(true)
    expect(matchesProto(p, '')).toBe(true)
    expect(matchesProto(p, 'tcp')).toBe(false)
    expect(wiresharkCommand('http://h/x')).toContain("wireshark -k -i -")
  })
})
