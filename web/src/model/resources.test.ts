import { describe, it, expect } from 'vitest'
import { parseCpuLimit, effectiveRamMb, ramBelowMin, formatGb } from './resources'

describe('parseCpuLimit', () => {
  it('boş = sınırsız', () => {
    expect(parseCpuLimit('')).toEqual({})
    expect(parseCpuLimit(undefined)).toEqual({})
    expect(parseCpuLimit('  ')).toEqual({})
  })
  it('geçerli aralık', () => {
    expect(parseCpuLimit('10')).toEqual({ value: 10 })
    expect(parseCpuLimit('100')).toEqual({ value: 100 })
    expect(parseCpuLimit('6400')).toEqual({ value: 6400 })
  })
  it('geçersiz değerler', () => {
    for (const s of ['9', '6401', '0', '-5', '1.5', 'abc', '1e3']) {
      expect(parseCpuLimit(s).error).toBeTruthy()
      expect(parseCpuLimit(s).value).toBeUndefined()
    }
  })
})

describe('effectiveRamMb', () => {
  it('config önce, sonra şablon varsayılanı', () => {
    expect(effectiveRamMb({ ramMb: '2048' }, { ramMb: 4096 })).toBe(2048)
    expect(effectiveRamMb({}, { ramMb: 4096 })).toBe(4096)
    expect(effectiveRamMb({ ramMb: '' }, { ramMb: 4096 })).toBe(4096)
    expect(effectiveRamMb({ ramMb: 'x' }, { ramMb: 4096 })).toBe(4096)
    expect(effectiveRamMb({}, undefined)).toBeUndefined()
  })
})

describe('ramBelowMin', () => {
  it('minRamMb yoksa uyarı yok', () => {
    expect(ramBelowMin({ ramMb: '256' }, { ramMb: 4096 })).toBeUndefined()
    expect(ramBelowMin({}, undefined)).toBeUndefined()
  })
  it('etkin RAM altındaysa min döner', () => {
    expect(ramBelowMin({ ramMb: '2048' }, { ramMb: 8192, minRamMb: 4096 })).toBe(4096)
    expect(ramBelowMin({}, { ramMb: 2048, minRamMb: 4096 })).toBe(4096)
  })
  it('eşit veya üstü uyarı vermez', () => {
    expect(ramBelowMin({ ramMb: '4096' }, { minRamMb: 4096 })).toBeUndefined()
    expect(ramBelowMin({}, { ramMb: 8192, minRamMb: 4096 })).toBeUndefined()
  })
  it('etkin RAM bilinmiyorsa uyarı yok', () => {
    expect(ramBelowMin({}, { minRamMb: 4096 })).toBeUndefined()
  })
})

describe('formatGb', () => {
  it('biçimler', () => {
    expect(formatGb(4096)).toBe('4 GB')
    expect(formatGb(1536)).toBe('1.5 GB')
  })
})
