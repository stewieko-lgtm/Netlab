import { beforeEach, describe, expect, it } from 'vitest'
import { guessVersion, startUpload, uploadKey, UploadAborted, type UploadProgress } from './upload'
import type { Image } from './types'

const img = { id: 'i1', name: 'x', status: 'processing' } as unknown as Image
const json = (s: number, b: unknown) => new Response(JSON.stringify(b), { status: s })

function mkFile(n: number) {
  return new File([new Uint8Array(n)], 'vios-15.9.qcow2', { lastModified: 42 })
}

class Mem {
  m = new Map<string, string>()
  getItem(k: string) { return this.m.get(k) ?? null }
  setItem(k: string, v: string) { this.m.set(k, v) }
  removeItem(k: string) { this.m.delete(k) }
}

let mem: Mem
beforeEach(() => {
  mem = new Mem()
  ;(globalThis as unknown as { localStorage: Mem }).localStorage = mem
})

const base = { onProgress: () => {}, sleep: async () => {} }

describe('startUpload', () => {
  it('3 parçalık yükleme ve complete', async () => {
    const calls: string[] = []
    const fetchImpl = (async (url: string, init?: RequestInit) => {
      const m = init?.method ?? 'GET'
      calls.push(`${m} ${url}`)
      if (m === 'POST' && url === '/api/uploads') return json(201, { id: 'u1', name: 'a', size: 25, offset: 0, chunkSize: 10, suggest: ['vios'] })
      if (m === 'PUT') {
        const off = Number(new URL(url, 'http://x').searchParams.get('offset'))
        return json(200, { offset: Math.min(off + 10, 25) })
      }
      if (url.endsWith('/complete')) {
        expect(JSON.parse(init?.body as string)).toEqual({ template: 'vios', version: '15.9' })
        return json(202, img)
      }
      return json(404, {})
    }) as unknown as typeof fetch
    const prog: UploadProgress[] = []
    const r = await startUpload(mkFile(25), { ...base, template: 'vios', version: '15.9', fetchImpl, onProgress: (p) => prog.push(p) })
    expect(r.id).toBe('i1')
    expect(calls.filter((c) => c.startsWith('PUT'))).toHaveLength(3)
    expect(prog.at(-1)?.state).toBe('done')
    expect(mem.m.size).toBe(0)
  })

  it('409 ile offset düzeltir', async () => {
    const offs: number[] = []
    let first = true
    const fetchImpl = (async (url: string, init?: RequestInit) => {
      const m = init?.method ?? 'GET'
      if (m === 'POST' && url === '/api/uploads') return json(201, { id: 'u1', name: 'a', size: 20, offset: 0, chunkSize: 10, suggest: [] })
      if (m === 'PUT') {
        const off = Number(new URL(url, 'http://x').searchParams.get('offset'))
        offs.push(off)
        if (first) { first = false; return json(409, { error: 'x', offset: 10 }) }
        return json(200, { offset: off + 10 })
      }
      return json(202, img)
    }) as unknown as typeof fetch
    await startUpload(mkFile(20), { ...base, fetchImpl })
    expect(offs).toEqual([0, 10])
  })

  it('ağ hatasından sonra GET ile devam eder', async () => {
    let fail = true
    let gets = 0
    const fetchImpl = (async (url: string, init?: RequestInit) => {
      const m = init?.method ?? 'GET'
      if (m === 'POST' && url === '/api/uploads') return json(201, { id: 'u1', name: 'a', size: 20, offset: 0, chunkSize: 10, suggest: [] })
      if (m === 'PUT') {
        if (fail) { fail = false; throw new TypeError('network') }
        const off = Number(new URL(url, 'http://x').searchParams.get('offset'))
        return json(200, { offset: off + 10 })
      }
      if (m === 'GET') { gets++; return json(200, { id: 'u1', offset: 0 }) }
      return json(202, img)
    }) as unknown as typeof fetch
    await startUpload(mkFile(20), { ...base, fetchImpl })
    expect(gets).toBe(1)
  })

  it('localStorage kaydıyla kaldığı yerden devam eder', async () => {
    const f = mkFile(20)
    mem.setItem(uploadKey(f), 'u9')
    const puts: number[] = []
    const fetchImpl = (async (url: string, init?: RequestInit) => {
      const m = init?.method ?? 'GET'
      if (m === 'GET') return json(200, { id: 'u9', name: 'a', size: 20, offset: 10 })
      if (m === 'PUT') {
        puts.push(Number(new URL(url, 'http://x').searchParams.get('offset')))
        return json(200, { offset: 20 })
      }
      if (m === 'POST' && url === '/api/uploads') throw new Error('yeni yükleme olmamalı')
      return json(202, img)
    }) as unknown as typeof fetch
    await startUpload(f, { ...base, fetchImpl })
    expect(puts).toEqual([10])
  })

  it('404 ise yeni yükleme başlatır', async () => {
    const f = mkFile(5)
    mem.setItem(uploadKey(f), 'old')
    let created = false
    const fetchImpl = (async (url: string, init?: RequestInit) => {
      const m = init?.method ?? 'GET'
      if (m === 'GET') return json(404, { error: 'yok' })
      if (m === 'POST' && url === '/api/uploads') { created = true; return json(201, { id: 'n', name: 'a', size: 5, offset: 0, chunkSize: 10, suggest: [] }) }
      if (m === 'PUT') return json(200, { offset: 5 })
      return json(202, img)
    }) as unknown as typeof fetch
    await startUpload(f, { ...base, fetchImpl })
    expect(created).toBe(true)
  })

  it('abort paused olur ve kayıt korunur', async () => {
    const f = mkFile(20)
    const ac = new AbortController()
    const prog: UploadProgress[] = []
    const fetchImpl = (async (url: string, init?: RequestInit) => {
      const m = init?.method ?? 'GET'
      if (m === 'POST' && url === '/api/uploads') return json(201, { id: 'u1', name: 'a', size: 20, offset: 0, chunkSize: 10, suggest: [] })
      if (m === 'PUT') { ac.abort(); throw new DOMException('aborted', 'AbortError') }
      return json(202, img)
    }) as unknown as typeof fetch
    await expect(startUpload(f, { ...base, fetchImpl, signal: ac.signal, onProgress: (p) => prog.push(p) })).rejects.toBeInstanceOf(UploadAborted)
    expect(prog.at(-1)?.state).toBe('paused')
    expect(mem.getItem(uploadKey(f))).toBe('u1')
  })
})

describe('guessVersion', () => {
  it('sürümü tahmin eder', () => {
    expect(guessVersion('vios-15.9.3M6.qcow2')).toBe('15.9.3M6')
    expect(guessVersion('a.qcow2')).toBe('')
  })
})
