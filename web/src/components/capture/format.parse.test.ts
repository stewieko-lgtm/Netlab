import { describe, expect, it } from 'vitest'
import { matchesProto, parseCaptureMessage } from './format'

describe('parseCaptureMessage', () => {
  it('geçerli paket', () => {
    const m = parseCaptureMessage('{"t":"0.1","len":60,"src":"a","dst":"b","proto":"ICMP","info":"x"}')
    expect(m).toEqual({ kind: 'packet', packet: { t: '0.1', len: 60, src: 'a', dst: 'b', proto: 'ICMP', info: 'x' } })
  })
  it('eksik alan varsayılanla dolar', () => {
    const m = parseCaptureMessage('{"len":"x","proto":5}')
    expect(m).toEqual({ kind: 'packet', packet: { t: '', len: 0, src: '', dst: '', proto: '5', info: '' } })
    if (m.kind === 'packet') expect(matchesProto(m.packet, 'icmp')).toBe(false)
  })
  it('end olayı', () => {
    expect(parseCaptureMessage('{"event":"end","reason":"maxBytes"}')).toEqual({ kind: 'end', reason: 'maxBytes' })
    expect(parseCaptureMessage('{"event":"end"}')).toEqual({ kind: 'end', reason: '' })
  })
  it('bozuk JSON / dizi / bilinmeyen olay yok sayılır', () => {
    expect(parseCaptureMessage('{oops')).toEqual({ kind: 'ignore' })
    expect(parseCaptureMessage('[1]')).toEqual({ kind: 'ignore' })
    expect(parseCaptureMessage('{"event":"x"}')).toEqual({ kind: 'ignore' })
  })
  it('matchesProto null-güvenli', () => {
    expect(matchesProto({ proto: undefined } as never, 'tcp')).toBe(false)
  })
})
