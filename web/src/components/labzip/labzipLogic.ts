import type { ImportResult } from '../../api/types'

/** Tarayıcı tarafı ön kontrol için üst sınır (sunucu MaxUploadBytes ayrıca denetler). */
export const MAX_IMPORT_BYTES = 8 * 1024 * 1024 * 1024

const ZIP_MIMES = ['application/zip', 'application/x-zip-compressed', 'application/x-zip', 'application/octet-stream', '']

/** Seçilen dosyayı doğrular; sorun yoksa boş dize, aksi halde Türkçe mesaj döner. */
export function validateImportFile(f: { name: string; size: number; type: string }, max = MAX_IMPORT_BYTES): string {
  if (!/\.zip$/i.test(f.name)) return 'Yalnızca .zip dosyaları içe aktarılabilir.'
  if (!ZIP_MIMES.includes(f.type)) return 'Dosya türü zip arşivi değil.'
  if (f.size <= 0) return 'Dosya boş.'
  if (f.size > max) return `Dosya çok büyük (en çok ${formatBytes(max)}).`
  return ''
}

export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return '—'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024
    i++
  }
  return `${i === 0 ? v : v.toFixed(v >= 10 ? 0 : 1)} ${u[i]}`
}

/** HTTP durum kodunu anlaşılır Türkçe mesaja çevirir; sunucu mesajı varsa ayrıntı olarak eklenir. */
export function labzipErrorMessage(kind: 'import' | 'export', status: number, serverMsg = ''): string {
  const detail = serverMsg ? ` (${serverMsg})` : ''
  switch (status) {
    case 0:
      return 'Sunucuya ulaşılamıyor.'
    case 401:
      return 'Oturum süresi doldu; yeniden giriş yapın.'
    case 409:
      return kind === 'export'
        ? `Disklerle dışa aktarmak için önce labı durdurun (VM'ler çalışıyor).${detail}`
        : `İçe aktarma çakışması: aynı kimlikli bir lab zaten var ya da kaynak meşgul.${detail}`
    case 413:
      return 'Dosya sunucunun kabul ettiği en büyük boyuttan büyük.'
    case 415:
    case 400:
    case 422:
      return `Geçerli bir NetLab lab arşivi değil.${detail}`
    case 501:
      return kind === 'export'
        ? 'Bu sunucu sürümü lab dışa aktarmayı henüz desteklemiyor.'
        : 'Bu sunucu sürümü lab içe aktarmayı henüz desteklemiyor.'
    default:
      if (status >= 500) return `Sunucu hatası (${status}).${detail}`
      return `İşlem başarısız (${status}).${detail}`
  }
}

export interface ImportSummary {
  labName: string
  warnings: string[]
  missing: Array<{ nodeId: string; template: string; image: string; reason: string }>
  ok: boolean
  headline: string
}

/** İçe aktarma sonucunu ekranda göstermek için özetler. */
export function summarizeImport(r: ImportResult): ImportSummary {
  const warnings = r.warnings ?? []
  const missing = r.missingImages ?? []
  const labName = r.lab?.name || r.lab?.id || 'Lab'
  const ok = warnings.length === 0 && missing.length === 0
  const headline = ok
    ? `"${labName}" içe aktarıldı.`
    : `"${labName}" içe aktarıldı; ${missing.length > 0 ? `${missing.length} eksik imaj` : ''}${
        missing.length > 0 && warnings.length > 0 ? ', ' : ''
      }${warnings.length > 0 ? `${warnings.length} uyarı` : ''}.`
  return { labName, warnings, missing, ok, headline }
}
