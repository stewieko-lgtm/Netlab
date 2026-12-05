// VM kaynak alanları için saf yardımcılar (CPU tavanı, RAM uyarısı).

export const CPU_LIMIT_MIN = 10
export const CPU_LIMIT_MAX = 6400

/** CPU tavanı (%) girdisini çözer. Boş = sınırsız (value undefined, hata yok). */
export function parseCpuLimit(s: string | undefined): { value?: number; error?: string } {
  const t = (s ?? '').trim()
  if (t === '') return {}
  if (!/^\d+$/.test(t)) return { error: `CPU tavanı ${CPU_LIMIT_MIN}-${CPU_LIMIT_MAX} arasında bir tam sayı olmalı.` }
  const n = Number(t)
  if (n < CPU_LIMIT_MIN || n > CPU_LIMIT_MAX) return { error: `CPU tavanı ${CPU_LIMIT_MIN}-${CPU_LIMIT_MAX} arasında olmalı.` }
  return { value: n }
}

/** Etkin RAM (MB): config.ramMb geçerliyse o, yoksa şablon varsayılanı; ikisi de yoksa undefined. */
export function effectiveRamMb(config: Record<string, string> | undefined, defaults: { ramMb?: number } | undefined): number | undefined {
  const t = (config?.ramMb ?? '').trim()
  if (t !== '') {
    const n = Number(t)
    if (Number.isFinite(n) && n > 0) return n
  }
  return defaults?.ramMb && defaults.ramMb > 0 ? defaults.ramMb : undefined
}

/** Etkin RAM şablonun önerdiği en az değerin altındaysa minRamMb'yi döndürür, değilse undefined. */
export function ramBelowMin(
  config: Record<string, string> | undefined,
  defaults: { ramMb?: number; minRamMb?: number } | undefined,
): number | undefined {
  const min = defaults?.minRamMb
  if (!min || min <= 0) return undefined
  const eff = effectiveRamMb(config, defaults)
  if (eff === undefined) return undefined
  return eff < min ? min : undefined
}

/** MB değerini "X GB" olarak biçimlendirir (gereksiz ondalık yok). */
export function formatGb(mb: number): string {
  const gb = mb / 1024
  return `${Number.isInteger(gb) ? gb : Math.round(gb * 10) / 10} GB`
}
