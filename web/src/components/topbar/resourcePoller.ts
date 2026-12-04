export const POLL_MS = 3000
export const RETRY_MS = 30000

export interface PollerOptions<T> {
  fetch: () => Promise<T>
  onData: (v: T) => void
  /** Hata (501 dahil) alınınca çağrılır: gösterge gizlenmeli. */
  onHide: () => void
  isVisible?: () => boolean
  pollMs?: number
  retryMs?: number
}

/**
 * Periyodik yoklama: sekme gizliyken duraklar, görünür olunca (notify) hemen yeniler.
 * Hatada onHide çağırır ve retryMs sonra tekrar dener.
 */
export function createPoller<T>(o: PollerOptions<T>): { start: () => void; stop: () => void; notifyVisibility: () => void } {
  const pollMs = o.pollMs ?? POLL_MS
  const retryMs = o.retryMs ?? RETRY_MS
  const visible = o.isVisible ?? (() => typeof document === 'undefined' || document.visibilityState !== 'hidden')
  let timer: ReturnType<typeof setTimeout> | undefined
  let stopped = true
  let inflight = false

  const schedule = (ms: number): void => {
    if (timer) clearTimeout(timer)
    timer = stopped ? undefined : setTimeout(() => void tick(), ms)
  }

  async function tick(): Promise<void> {
    if (stopped || inflight) return
    if (!visible()) {
      timer = undefined // görünür olunca notifyVisibility yeniden başlatır
      return
    }
    inflight = true
    let next = pollMs
    try {
      const v = await o.fetch()
      if (!stopped) o.onData(v)
    } catch {
      if (!stopped) o.onHide()
      next = retryMs
    } finally {
      inflight = false
    }
    schedule(next)
  }

  return {
    start() {
      stopped = false
      void tick()
    },
    stop() {
      stopped = true
      if (timer) clearTimeout(timer)
      timer = undefined
    },
    notifyVisibility() {
      if (!stopped && !timer && !inflight && visible()) void tick()
    },
  }
}
