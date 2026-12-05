import type { Impairment } from '../api/types'

/** Sunucudaki model.Impairment.Validate sınırlarıyla aynı. */
export const IMPAIR_LIMITS = {
  delayMs: { min: 0, max: 60000 },
  jitterMs: { min: 0, max: 10000 },
  lossPct: { min: 0, max: 100 },
  rateMbit: { min: 0, max: 100000 },
} as const

export type ImpairField = keyof typeof IMPAIR_LIMITS
/** Giriş kutularının ham (metin) değerleri. */
export type ImpairInput = Record<ImpairField, string>

export const IMPAIR_NONE: Impairment = { delayMs: 0, jitterMs: 0, lossPct: 0, rateMbit: 0 }

export const IMPAIR_PRESETS: { id: string; label: string; value: Impairment }[] = [
  { id: 'none', label: 'Yok', value: IMPAIR_NONE },
  { id: 'wan', label: 'WAN 50ms', value: { delayMs: 50, jitterMs: 0, lossPct: 0, rateMbit: 0 } },
  { id: 'wifi', label: 'Kötü Wi-Fi 30ms±20 %2', value: { delayMs: 30, jitterMs: 20, lossPct: 2, rateMbit: 0 } },
  { id: 'sat', label: 'Uydu 600ms', value: { delayMs: 600, jitterMs: 0, lossPct: 0, rateMbit: 0 } },
  { id: 'slow', label: '1 Mbit', value: { delayMs: 0, jitterMs: 0, lossPct: 0, rateMbit: 1 } },
]

export const toInput = (i: Impairment | undefined): ImpairInput => ({
  delayMs: String(i?.delayMs ?? 0),
  jitterMs: String(i?.jitterMs ?? 0),
  lossPct: String(i?.lossPct ?? 0),
  rateMbit: String(i?.rateMbit ?? 0),
})

const NAMES: Record<ImpairField, string> = { delayMs: 'Gecikme', jitterMs: 'Jitter', lossPct: 'Kayıp', rateMbit: 'Hız' }
const INTEGER: Record<ImpairField, boolean> = { delayMs: true, jitterMs: true, lossPct: false, rateMbit: false }

/** Tek alanı doğrular; geçerliyse null döner. */
export function validateImpairField(field: ImpairField, raw: string): string | null {
  const t = raw.trim().replace(',', '.')
  if (t === '') return `${NAMES[field]} boş olamaz (0 girin).`
  const n = Number(t)
  if (!Number.isFinite(n)) return `${NAMES[field]} sayı olmalı.`
  const { min, max } = IMPAIR_LIMITS[field]
  if (n < min || n > max) return `${NAMES[field]} ${min}–${max} arasında olmalı.`
  if (INTEGER[field] && !Number.isInteger(n)) return `${NAMES[field]} tam sayı olmalı.`
  return null
}

export function validateImpair(inp: ImpairInput): Partial<Record<ImpairField, string>> {
  const errs: Partial<Record<ImpairField, string>> = {}
  for (const f of Object.keys(IMPAIR_LIMITS) as ImpairField[]) {
    const e = validateImpairField(f, inp[f])
    if (e) errs[f] = e
  }
  return errs
}

/** Geçerli girişten Impairment üretir; geçersizse null. */
export function parseImpair(inp: ImpairInput): Impairment | null {
  if (Object.keys(validateImpair(inp)).length > 0) return null
  const n = (f: ImpairField) => Number(inp[f].trim().replace(',', '.'))
  return { delayMs: n('delayMs'), jitterMs: n('jitterMs'), lossPct: n('lossPct'), rateMbit: n('rateMbit') }
}

export const isImpaired = (i: Impairment | undefined): i is Impairment =>
  !!i && (i.delayMs > 0 || i.jitterMs > 0 || i.lossPct > 0 || i.rateMbit > 0)

const num = (v: number) => String(Math.round(v * 100) / 100)

/** Kablo üstü kısa etiket: "50ms±10, %2, 1M". Bozma yoksa boş. */
export function impairLabel(i: Impairment | undefined): string {
  if (!isImpaired(i)) return ''
  const parts: string[] = []
  if (i.delayMs > 0 || i.jitterMs > 0) parts.push(`${i.delayMs}ms${i.jitterMs > 0 ? `±${i.jitterMs}` : ''}`)
  if (i.lossPct > 0) parts.push(`%${num(i.lossPct)}`)
  if (i.rateMbit > 0) parts.push(`${num(i.rateMbit)}M`)
  return parts.join(', ')
}

/** Giriş değerleri verilen ön ayardan biriyle eşleşiyorsa kimliğini döndürür. */
export function matchPreset(i: Impairment): string | null {
  const p = IMPAIR_PRESETS.find(
    (x) => x.value.delayMs === i.delayMs && x.value.jitterMs === i.jitterMs && x.value.lossPct === i.lossPct && x.value.rateMbit === i.rateMbit,
  )
  return p?.id ?? null
}
