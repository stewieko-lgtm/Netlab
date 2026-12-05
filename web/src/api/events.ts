import type { WsMessage } from './types'
import { api } from './client'

export interface EventsHandlers {
  onMessage: (m: WsMessage) => void
  onConnection?: (connected: boolean) => void
}

/** Backoff süresi (ms): 0.5 s'den başlar, her denemede ikiye katlanır, 15 s'de durur. */
export function backoffDelay(attempt: number): number {
  return Math.min(15000, 500 * 2 ** attempt)
}

/** /ws/events istemcisi: üstel geri çekilmeyle yeniden bağlanır. */
export class EventsClient {
  private ws: WebSocket | null = null
  private timer: number | undefined
  private attempt = 0
  private closed = false

  constructor(
    private labId: string,
    private h: EventsHandlers,
  ) {
    this.connect()
  }

  private connect(): void {
    if (this.closed) return
    const proto = location.protocol === 'https:' ? 'wss' : 'ws'
    const ws = new WebSocket(`${proto}://${location.host}/ws/events?lab=${encodeURIComponent(this.labId)}`)
    this.ws = ws
    ws.onopen = () => {
      this.attempt = 0
      this.h.onConnection?.(true)
    }
    ws.onmessage = (ev: MessageEvent) => {
      try {
        const m = JSON.parse(String(ev.data)) as WsMessage & { event?: string }
        // Sunucu normal kapanıştan önce {"event":"end"} gönderir: istemci kapatır
        // (çift kapanış çerçevesini önler), onclose yeniden bağlanmayı yönetir.
        if (m && m.event === 'end' && !('kind' in m)) {
          ws.close(1000)
          return
        }
        this.h.onMessage(m)
      } catch {
        /* bozuk mesaj yok sayılır */
      }
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.ws = null
      this.h.onConnection?.(false)
      if (this.closed) return
      // Oturum düşmüş olabilir: durum isteği 401 alırsa giriş ekranına dönülür.
      if (this.attempt >= 1) api.state(this.labId).catch(() => {})
      this.timer = window.setTimeout(() => this.connect(), backoffDelay(this.attempt++))
    }
  }

  close(): void {
    this.closed = true
    window.clearTimeout(this.timer)
    const ws = this.ws
    this.ws = null
    ws?.close()
  }
}
