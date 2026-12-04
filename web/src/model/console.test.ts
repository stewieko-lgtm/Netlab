import { describe, expect, it } from 'vitest'
import type { DeviceType } from '../api/types'
import { consoleKinds, defaultConsoleKind, hasConsole, webUrl } from './console'

const vt = (consoles?: string[], def?: string): DeviceType => ({
  kind: 'vm',
  label: 'X',
  icon: 'x',
  defaultInterfaces: [],
  consoles,
  defaults: def ? { console: def } : undefined,
})

describe('hasConsole', () => {
  it('pc, router ve vm için true; switch/internet için false', () => {
    expect(hasConsole('pc')).toBe(true)
    expect(hasConsole('router')).toBe(true)
    expect(hasConsole('vm')).toBe(true)
    expect(hasConsole('switch')).toBe(false)
    expect(hasConsole('internet')).toBe(false)
  })
})

describe('konsol türü seçimi', () => {
  it('pc/router ve katalogsuz vm seridir', () => {
    expect(consoleKinds('pc', undefined)).toEqual(['serial'])
    expect(consoleKinds('vm', undefined)).toEqual(['serial'])
    expect(defaultConsoleKind('router', undefined, { console: 'vnc' })).toBe('serial')
  })
  it('consoles listesinden türler çıkar', () => {
    expect(consoleKinds('vm', vt(['vnc', 'serial']))).toEqual(['vnc', 'serial'])
    expect(consoleKinds('vm', vt(['serial']))).toEqual(['serial'])
  })
  it('config > defaults > ilk tür sırası', () => {
    const t = vt(['vnc', 'serial'], 'serial')
    expect(defaultConsoleKind('vm', t, { console: 'vnc' })).toBe('vnc')
    expect(defaultConsoleKind('vm', t, {})).toBe('serial')
    expect(defaultConsoleKind('vm', vt(['vnc', 'serial']), undefined)).toBe('vnc')
  })
  it('geçersiz config yok sayılır', () => {
    expect(defaultConsoleKind('vm', vt(['serial'], 'serial'), { console: 'vnc' })).toBe('serial')
  })
})

describe('webUrl', () => {
  it('şema, ana makine ve port', () => {
    expect(webUrl('https', 'lab.example', 8443)).toBe('https://lab.example:8443/')
    expect(webUrl('http', '10.0.0.5', 8080)).toBe('http://10.0.0.5:8080/')
  })
  it('IPv6 köşeli parantez alır', () => {
    expect(webUrl('http', '::1', 80)).toBe('http://[::1]:80/')
  })
})
