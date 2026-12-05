import type { ImportResult } from './types'

export class LabImportError extends Error {
  status: number
  serverMsg: string
  constructor(status: number, serverMsg: string) {
    super(serverMsg)
    this.status = status
    this.serverMsg = serverMsg
  }
}

export interface LabImportHandle {
  promise: Promise<ImportResult>
  abort(): void
}

/** Lab zip'ini XHR ile yükler (fetch yükleme ilerlemesi vermez). client.ts request() ile aynı kurallar:
 *  same-origin çerez, Content-Type: application/zip, ek başlık yok. */
export function uploadLabZip(file: File | Blob, onProgress: (sent: number, total: number) => void): LabImportHandle {
  const xhr = new XMLHttpRequest()
  const promise = new Promise<ImportResult>((resolve, reject) => {
    xhr.open('POST', '/api/labs/import')
    xhr.withCredentials = true
    xhr.setRequestHeader('Content-Type', 'application/zip')
    xhr.responseType = 'text'
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(e.loaded, e.total)
    }
    xhr.onload = () => {
      let data: Record<string, unknown> = {}
      try {
        data = JSON.parse(xhr.responseText) as Record<string, unknown>
      } catch {
        /* gövde yok */
      }
      if (xhr.status >= 200 && xhr.status < 300) resolve(data as unknown as ImportResult)
      else reject(new LabImportError(xhr.status, typeof data.error === 'string' ? data.error : ''))
    }
    xhr.onerror = () => reject(new LabImportError(0, ''))
    xhr.onabort = () => reject(new DOMException('İptal edildi', 'AbortError'))
    xhr.send(file)
  })
  return { promise, abort: () => xhr.abort() }
}
