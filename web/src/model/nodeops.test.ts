import { describe, expect, it } from 'vitest'
import { actionState, actionText, consoleState, fmtBytes, isBusyStatus, rejectedText, resetDiskState, resetDiskText, validateSnapshotName } from './nodeops'

describe('actionState', () => {
  it('anahtar/internet için gizli', () => {
    expect(actionState('stop', 'switch', 'running', 'running').visible).toBe(false)
    expect(actionState('start', 'internet', 'running', 'stopped').visible).toBe(false)
  })
  it('lab çalışmıyorsa devre dışı', () => {
    for (const lab of ['stopped', 'pending', 'deploying', 'booting', 'error'] as const) {
      const r = actionState('start', 'pc', lab, 'stopped')
      expect(r.visible).toBe(true)
      expect(r.enabled).toBe(false)
      expect(r.reason).toBeTruthy()
    }
  })
  it('durum x eylem', () => {
    const e = (a: 'start' | 'stop' | 'restart', st: Parameters<typeof actionState>[3]) => actionState(a, 'vm', 'running', st).enabled
    expect([e('start', 'stopped'), e('start', 'error'), e('start', 'running'), e('start', 'booting'), e('start', 'queued')]).toEqual([true, true, false, false, false])
    expect([e('stop', 'running'), e('stop', 'booting'), e('stop', 'stopped'), e('stop', 'error'), e('stop', 'queued')]).toEqual([true, true, false, false, true])
    expect([e('restart', 'running'), e('restart', 'error'), e('restart', 'stopped'), e('restart', 'booting'), e('restart', 'queued')]).toEqual([true, true, false, false, true])
  })
  it('queued: başlat reddedilir, durdur/yeniden başlat etkin', () => {
    expect(actionState('start', 'vm', 'running', 'queued').reason).toBeTruthy()
    expect(isBusyStatus('queued')).toBe(true)
  })
  it('düğüm olayı yoksa çalışıyor sayılır', () => {
    expect(actionState('stop', 'router', 'running', undefined).enabled).toBe(true)
    expect(actionState('start', 'router', 'running', undefined).enabled).toBe(false)
  })
})

describe('resetDiskState', () => {
  it('türe göre görünür', () => {
    expect(resetDiskState('switch', 'stopped', undefined).visible).toBe(false)
    expect(resetDiskState('internet', 'stopped', undefined).visible).toBe(false)
    for (const k of ['pc', 'router', 'vm'] as const) expect(resetDiskState(k, 'stopped', undefined).visible).toBe(true)
  })
  it('lab durmuşken etkin', () => {
    expect(resetDiskState('vm', 'stopped', undefined).enabled).toBe(true)
    expect(resetDiskState('pc', 'error', 'error').enabled).toBe(true)
  })
  it('lab çalışırken yalnızca durmuş düğümde etkin', () => {
    expect(resetDiskState('vm', 'running', 'running').enabled).toBe(false)
    expect(resetDiskState('vm', 'running', 'booting').enabled).toBe(false)
    expect(resetDiskState('vm', 'running', 'queued').enabled).toBe(false)
    expect(resetDiskState('vm', 'running', undefined).enabled).toBe(false)
    expect(resetDiskState('vm', 'running', 'stopped').enabled).toBe(true)
    expect(resetDiskState('vm', 'running', 'running').reason).toMatch(/durdurun/)
  })
})

describe('consoleState', () => {
  it('kurallar', () => {
    expect(consoleState('pc', 'running', 'running')).toBe(true)
    expect(consoleState('pc', 'stopped', undefined)).toBe(false)
    expect(consoleState('vm', 'booting', 'booting')).toBe(true)
    expect(consoleState('vm', 'booting', 'queued')).toBe(true)
    expect(consoleState('pc', 'stopped', 'queued')).toBe(false)
    expect(consoleState('switch', 'running', 'running')).toBe(false)
  })
})

describe('validateSnapshotName', () => {
  it('geçerli adlar', () => {
    for (const n of ['a', 'temiz-1', 'v1.2_x', '0abc', 'A'.repeat(32)]) expect(validateSnapshotName(n)).toBeNull()
  })
  it('geçersiz adlar', () => {
    for (const n of ['', '-a', '.a', '_a', 'a b', 'ş', 'a/b', 'A'.repeat(33)]) expect(validateSnapshotName(n)).not.toBeNull()
  })
  it('yinelenen ad', () => {
    expect(validateSnapshotName('a', ['a'])).toMatch(/zaten/)
  })
})

describe('metinler', () => {
  it('çoklu seçim eylem metni', () => {
    expect(actionText('stop', 1)).toBe('Durdur')
    expect(actionText('stop', 3)).toBe('3 düğümü durdur')
    expect(actionText('start', 2)).toBe('2 düğümü başlat')
    expect(actionText('restart', 5)).toBe('5 düğümü yeniden başlat')
    expect(resetDiskText(1)).toBe('Diski sıfırla')
    expect(resetDiskText(4)).toBe('4 düğümün diskini sıfırla')
  })
  it('reddedilenler', () => {
    expect(rejectedText({}, {})).toBeNull()
    expect(rejectedText(undefined)).toBeNull()
    expect(rejectedText({ r1: 'çalışmıyor', pc1: 'yok' }, { r1: 'R1' })).toBe('Reddedildi: pc1 (yok); R1 (çalışmıyor)')
  })
  it('bayt biçimi', () => {
    expect(fmtBytes(0)).toBe('0 B')
    expect(fmtBytes(512)).toBe('512 B')
    expect(fmtBytes(1536)).toBe('1.5 KiB')
    expect(fmtBytes(5 * 1024 ** 3)).toBe('5.0 GiB')
  })
})
