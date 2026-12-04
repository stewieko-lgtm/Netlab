const pad = (n: number): string => String(n).padStart(2, '0')

/** Dosya adı için güvenli kısa ad: yol/özel karakterler '-' olur, boşsa 'lab'. */
export function safeLabName(name: string | undefined): string {
  const s = (name ?? '')
    .trim()
    .replace(/[\\/:*?"<>|\s]+/g, '-')
    .replace(/^[-.]+|[-.]+$/g, '')
    .slice(0, 60)
  return s || 'lab'
}

/** `<lab-adı>-<YYYYMMDD-HHmm>.png|svg` */
export function exportFileName(labName: string | undefined, ext: 'png' | 'svg', now: Date = new Date()): string {
  const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}`
  return `${safeLabName(labName)}-${stamp}.${ext}`
}
