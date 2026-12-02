import { create } from 'zustand'
import type { TraceEvent } from '../api/types'

/** Bellekte tutulan en fazla iz olayı. */
export const TRACE_LIMIT = 500

interface TraceState {
  events: TraceEvent[]
  /** Animasyon duraklatıldı (olaylar yine de toplanır ve listelenir). */
  paused: boolean
  /** Animasyon hızı çarpanı (0.5–2). */
  speed: number
  /** Link başına izleyici hatası (tracestatus); boş hata = düzeldi. */
  linkErrors: Record<string, string>
  pushMany: (list: TraceEvent[]) => void
  setPaused: (v: boolean) => void
  setSpeed: (v: number) => void
  setLinkError: (linkId: string, error: string) => void
  clear: () => void
}

export function appendLimited<T>(list: readonly T[], item: T, limit: number): T[] {
  const next = list.length >= limit ? list.slice(list.length - limit + 1) : list.slice()
  next.push(item)
  return next
}

/** Birden çok öğeyi ekler, yalnızca son `limit` tanesini tutar. */
export function appendManyLimited<T>(list: readonly T[], items: readonly T[], limit: number): T[] {
  const all = list.concat(items)
  return all.length > limit ? all.slice(all.length - limit) : all
}

export const useTrace = create<TraceState>((set) => ({
  events: [],
  paused: false,
  speed: 1,
  linkErrors: {},
  pushMany: (list) => set((s) => ({ events: appendManyLimited(s.events, list, TRACE_LIMIT) })),
  setPaused: (paused) => set({ paused }),
  setSpeed: (speed) => set({ speed: Math.min(2, Math.max(0.5, speed)) }),
  setLinkError: (linkId, error) =>
    set((s) => {
      const next = { ...s.linkErrors }
      if (error) next[linkId] = error
      else delete next[linkId]
      return { linkErrors: next }
    }),
  clear: () => set({ events: [], linkErrors: {} }),
}))
