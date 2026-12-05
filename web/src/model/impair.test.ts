import { describe, expect, it } from 'vitest'
import { IMPAIR_PRESETS, impairLabel, isImpaired, matchPreset, parseImpair, toInput, validateImpair, validateImpairField } from './impair'

describe('impair doğrulama', () => {
  it('sınırları kabul eder', () => {
    expect(validateImpair({ delayMs: '60000', jitterMs: '10000', lossPct: '100', rateMbit: '100000' })).toEqual({})
    expect(validateImpair({ delayMs: '0', jitterMs: '0', lossPct: '0', rateMbit: '0' })).toEqual({})
  })
  it('sınır dışı, boş, sayı olmayan ve kesirli değerleri reddeder', () => {
    expect(validateImpairField('delayMs', '60001')).toBeTruthy()
    expect(validateImpairField('delayMs', '-1')).toBeTruthy()
    expect(validateImpairField('jitterMs', '10001')).toBeTruthy()
    expect(validateImpairField('lossPct', '100.1')).toBeTruthy()
    expect(validateImpairField('rateMbit', '100001')).toBeTruthy()
    expect(validateImpairField('lossPct', '')).toBeTruthy()
    expect(validateImpairField('lossPct', 'abc')).toBeTruthy()
    expect(validateImpairField('delayMs', '1.5')).toBeTruthy()
    expect(validateImpairField('lossPct', '0.5')).toBeNull()
    expect(validateImpairField('lossPct', '0,5')).toBeNull()
  })
  it('parseImpair geçerliyi sayıya çevirir, geçersizde null', () => {
    expect(parseImpair({ delayMs: '30', jitterMs: '20', lossPct: '2', rateMbit: '0' })).toEqual({ delayMs: 30, jitterMs: 20, lossPct: 2, rateMbit: 0 })
    expect(parseImpair({ delayMs: 'x', jitterMs: '0', lossPct: '0', rateMbit: '0' })).toBeNull()
  })
})

describe('hazır ayarlar', () => {
  it('hepsi geçerli ve eşleşir', () => {
    for (const p of IMPAIR_PRESETS) {
      expect(parseImpair(toInput(p.value))).toEqual(p.value)
      expect(matchPreset(p.value)).toBe(p.id)
    }
    expect(matchPreset({ delayMs: 7, jitterMs: 0, lossPct: 0, rateMbit: 0 })).toBeNull()
  })
  it('Yok bozma sayılmaz', () => {
    expect(isImpaired(IMPAIR_PRESETS[0]?.value)).toBe(false)
    expect(isImpaired(undefined)).toBe(false)
  })
})

describe('kablo etiketi', () => {
  it('biçimler', () => {
    expect(impairLabel(undefined)).toBe('')
    expect(impairLabel({ delayMs: 0, jitterMs: 0, lossPct: 0, rateMbit: 0 })).toBe('')
    expect(impairLabel({ delayMs: 50, jitterMs: 0, lossPct: 2, rateMbit: 0 })).toBe('50ms, %2')
    expect(impairLabel({ delayMs: 30, jitterMs: 20, lossPct: 2.5, rateMbit: 0 })).toBe('30ms±20, %2.5')
    expect(impairLabel({ delayMs: 0, jitterMs: 0, lossPct: 0, rateMbit: 1 })).toBe('1M')
    expect(impairLabel({ delayMs: 0, jitterMs: 5, lossPct: 0, rateMbit: 0 })).toBe('0ms±5')
  })
})
