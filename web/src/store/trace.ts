import { create } from 'zustand'
import type { TraceEvent } from '../api/types'

/** Bellekte tutulan en fazla iz olayı (Adım 8: animasyon ve iz paneli). */
export const TRACE_LIMIT = 500

interface TraceState {
  events: TraceEvent[]
  push: (e: TraceEvent) => void
  clear: () => void
}

export function appendLimited<T>(list: readonly T[], item: T, limit: number): T[] {
  const next = list.length >= limit ? list.slice(list.length - limit + 1) : list.slice()
  next.push(item)
  return next
}

export const useTrace = create<TraceState>((set) => ({
  events: [],
  push: (e) => set((s) => ({ events: appendLimited(s.events, e, TRACE_LIMIT) })),
  clear: () => set({ events: [] }),
}))
