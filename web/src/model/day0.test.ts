import { describe, expect, it } from 'vitest'
import { DAY0_MAX_BYTES, day0Bytes, day0Lines, day0MethodFor, day0MethodLabel, day0TemplateWarning, day0TooLarge } from './day0'

describe('day0', () => {
  it('UTF-8 bayt sayar', () => {
    expect(day0Bytes('')).toBe(0)
    expect(day0Bytes('abc')).toBe(3)
    expect(day0Bytes('şğ')).toBe(4)
    expect(day0Bytes('€')).toBe(3)
    expect(day0Bytes('😀')).toBe(4)
  })
  it('satır sayar', () => {
    expect(day0Lines('')).toBe(0)
    expect(day0Lines('a')).toBe(1)
    expect(day0Lines('a\nb\n')).toBe(2)
  })
  it('sınırı denetler', () => {
    expect(day0TooLarge('a'.repeat(DAY0_MAX_BYTES))).toBe(false)
    expect(day0TooLarge('a'.repeat(DAY0_MAX_BYTES + 1))).toBe(true)
    expect(day0TooLarge('ş'.repeat(DAY0_MAX_BYTES / 2 + 1))).toBe(true)
  })
  it('{{ }} dengesi', () => {
    expect(day0TemplateWarning('hostname {{.Hostname}}\n{{range .Interfaces}}{{.Name}}{{end}}')).toBeNull()
    expect(day0TemplateWarning('düz metin')).toBeNull()
    expect(day0TemplateWarning('a\n{{.Hostname')).toMatch(/Satır 2.*kapatılmamış/)
    expect(day0TemplateWarning('a }} b')).toMatch(/eşleşmeyen/)
    expect(day0TemplateWarning('{{ {{.X}} }}')).toMatch(/yeni/)
  })
  it('yöntem etiketi', () => {
    expect(day0MethodLabel('frr')).toBe('FRR yapılandırması')
    expect(day0MethodLabel('shell')).toBe('Kabuk betiği')
    expect(day0MethodLabel('NoCloud')).toBe('cloud-init (NoCloud)')
    expect(day0MethodLabel('junos-usb')).toBe('Juniper USB diski (juniper.conf)')
    expect(day0MethodLabel('bilinmeyen')).toBe('bilinmeyen')
    expect(day0MethodFor('router')).toBe('frr')
    expect(day0MethodFor('pc')).toBe('shell')
    expect(day0MethodFor('switch')).toBe('')
    expect(day0MethodFor('internet')).toBe('')
    expect(day0MethodFor('vm')).toBe('')
    expect(day0MethodFor('vm', 'nocloud')).toBe('nocloud')
  })
})
