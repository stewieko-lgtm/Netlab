import type { SystemInfo } from '../../api/types'

const GIB = 1024 ** 3
const MIB = 1024 ** 2

export const CPU_WARN_PCT = 90
export const MEM_AVAIL_WARN_FRAC = 0.1

export const bytesToGiB = (b: number): number => b / GIB
export const bytesToMiB = (b: number): number => b / MIB

export const fmtGiB = (b: number): string => bytesToGiB(b).toFixed(1)
export const fmtMiB = (b: number): string => String(Math.round(bytesToMiB(b)))
export const fmtPct = (p: number): string => `${Math.round(p)}%`

export interface NodeUsage {
  nodeId: string
  cpuPct: number
  rssBytes: number
  unsupported?: boolean
}

/** cpuPct'ye göre azalan, eşitlikte nodeId'ye göre artan (girdiyi değiştirmez). */
export function sortNodesByCpu(nodes: readonly NodeUsage[]): NodeUsage[] {
  return [...nodes].sort((a, b) => b.cpuPct - a.cpuPct || a.nodeId.localeCompare(b.nodeId))
}

/** Yüksek kullanım: CPU > 90 ya da kullanılabilir bellek < %10. */
export function isHighUsage(s: Pick<SystemInfo, 'cpu' | 'mem'>): boolean {
  const memLow = s.mem.total > 0 && s.mem.avail / s.mem.total < MEM_AVAIL_WARN_FRAC
  return s.cpu.pct > CPU_WARN_PCT || memLow
}

/** Etkin laba ait düğüm kullanımı (sıralı); lab yoksa boş. */
export function labNodes(s: SystemInfo, labId: string | undefined): NodeUsage[] {
  const lab = s.labs.find((l) => l.labId === labId)
  return lab ? sortNodesByCpu(lab.nodes) : []
}
