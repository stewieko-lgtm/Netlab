import type { Image, UploadInit } from './types'

export interface UploadProgress {
  id: string
  name: string
  size: number
  offset: number
  bytesPerSec: number
  state: 'uploading' | 'paused' | 'finishing' | 'done' | 'error'
  error?: string
}

export interface UploadOpts {
  template?: string
  version?: string
  onProgress(p: UploadProgress): void
  /** Sunucu kaydı oluşturulunca (öneriler dahil) çağrılır. */
  onInit?(init: UploadInit): void
  signal?: AbortSignal
  fetchImpl?: typeof fetch
  /** Testlerde bekleme süresini kısaltmak için. */
  sleep?(ms: number): Promise<void>
}

export class UploadError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export class UploadAborted extends Error {
  constructor() {
    super('Yükleme duraklatıldı.')
  }
}

export const MAX_RETRIES = 5

export function uploadKey(f: { name: string; size: number; lastModified: number }): string {
  return `netlab.upload.${f.name}|${f.size}|${f.lastModified}`
}

function store(): Pick<Storage, 'getItem' | 'setItem' | 'removeItem'> | null {
  try {
    return typeof localStorage === 'undefined' ? null : localStorage
  } catch {
    return null
  }
}

const defaultSleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms))

export function startUpload(file: File, opts: UploadOpts): Promise<Image> {
  return run(file, opts)
}

async function run(file: File, opts: UploadOpts): Promise<Image> {
  const f = opts.fetchImpl ?? ((i, n) => fetch(i, n))
  const sleep = opts.sleep ?? defaultSleep
  const key = uploadKey(file)
  const ls = store()
  const base = { name: file.name, size: file.size }
  let id = ''
  let offset = 0
  let chunkSize = 8 * 1024 * 1024
  let bytesPerSec = 0
  const samples: Array<{ t: number; o: number }> = []

  const emit = (state: UploadProgress['state'], error?: string) =>
    opts.onProgress({ id, ...base, offset, bytesPerSec, state, ...(error ? { error } : {}) })

  const errMsg = async (res: Response, fallback: string): Promise<string> => {
    try {
      const j = (await res.json()) as { error?: string }
      if (typeof j.error === 'string') return j.error
    } catch {
      /* gövde yok */
    }
    return `${fallback} (${res.status}).`
  }

  const call = (url: string, init: RequestInit) => f(url, { credentials: 'same-origin', ...init, signal: opts.signal })

  const paused = (): never => {
    emit('paused')
    throw new UploadAborted()
  }

  const sample = () => {
    const now = Date.now()
    samples.push({ t: now, o: offset })
    while (samples.length > 2 && now - (samples[0]?.t ?? now) > 5000) samples.shift()
    const a = samples[0]
    const b = samples[samples.length - 1]
    if (a && b && b.t > a.t) bytesPerSec = ((b.o - a.o) * 1000) / (b.t - a.t)
  }

  const create = async () => {
    const res = await call('/api/uploads', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(base),
    })
    if (!res.ok) throw new UploadError(res.status, await errMsg(res, 'Yükleme başlatılamadı'))
    const init = (await res.json()) as UploadInit
    id = init.id
    offset = init.offset ?? 0
    if (init.chunkSize > 0) chunkSize = init.chunkSize
    ls?.setItem(key, id)
    opts.onInit?.(init)
  }

  try {
    // Devam: kayıtlı kimlik varsa sunucudaki offset'i sor.
    const saved = ls?.getItem(key)
    let resumed = false
    if (saved) {
      const res = await call(`/api/uploads/${encodeURIComponent(saved)}`, { method: 'GET' })
      if (res.ok) {
        const j = (await res.json()) as { id: string; offset: number }
        id = j.id || saved
        offset = j.offset
        resumed = true
        opts.onInit?.({ id, name: file.name, size: file.size, offset, chunkSize, suggest: [] })
      } else if (res.status === 404) {
        ls?.removeItem(key)
      } else {
        throw new UploadError(res.status, await errMsg(res, 'Yükleme durumu alınamadı'))
      }
    }
    if (!resumed) await create()

    emit('uploading')
    sample()
    let retries = 0
    while (offset < file.size) {
      if (opts.signal?.aborted) paused()
      const end = Math.min(offset + chunkSize, file.size)
      try {
        const res = await call(`/api/uploads/${encodeURIComponent(id)}?offset=${offset}`, {
          method: 'PUT',
          headers: { 'Content-Type': 'application/octet-stream' },
          body: file.slice(offset, end),
        })
        if (res.ok) {
          const j = (await res.json()) as { offset: number }
          offset = typeof j.offset === 'number' ? j.offset : end
          retries = 0
          sample()
          emit('uploading')
        } else if (res.status === 409) {
          const j = (await res.json().catch(() => ({}))) as { offset?: number }
          if (typeof j.offset !== 'number') throw new UploadError(409, 'Offset çakışması.')
          offset = j.offset
          emit('uploading')
        } else if (res.status >= 500) {
          throw new Error(`sunucu hatası ${res.status}`)
        } else {
          throw new UploadError(res.status, await errMsg(res, 'Parça yüklenemedi'))
        }
      } catch (e) {
        if (opts.signal?.aborted) paused()
        if (e instanceof UploadError) throw e
        retries++
        if (retries > MAX_RETRIES) throw new UploadError(0, 'Sunucuya ulaşılamıyor; yükleme durduruldu.')
        await sleep(Math.min(500 * 2 ** (retries - 1), 8000))
        if (opts.signal?.aborted) paused()
        try {
          const res = await call(`/api/uploads/${encodeURIComponent(id)}`, { method: 'GET' })
          if (res.ok) offset = ((await res.json()) as { offset: number }).offset
        } catch {
          if (opts.signal?.aborted) paused()
          /* bir sonraki denemede tekrar */
        }
      }
    }

    emit('finishing')
    const res = await call(`/api/uploads/${encodeURIComponent(id)}/complete`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ template: opts.template ?? '', version: opts.version ?? '' }),
    })
    if (!res.ok) throw new UploadError(res.status, await errMsg(res, 'Yükleme tamamlanamadı'))
    const img = (await res.json()) as Image
    ls?.removeItem(key)
    emit('done')
    return img
  } catch (e) {
    if (opts.signal?.aborted && !(e instanceof UploadAborted)) {
      emit('paused')
      throw new UploadAborted()
    }
    if (!(e instanceof UploadAborted)) emit('error', e instanceof Error ? e.message : 'Yükleme başarısız.')
    throw e
  }
}

/** Dosya adından sürüm tahmini: ilk `\d+(\.\d+)+[A-Za-z0-9.]*` eşleşmesi. */
export function guessVersion(name: string): string {
  const m = /\d+(\.\d+)+[A-Za-z0-9.]*/.exec(name)
  return m ? m[0].replace(/\.(qcow2|img|iso|ova|vmdk|raw)$/i, '') : ''
}
