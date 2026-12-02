import type { TraceEvent } from '../api/types'
import { useTrace } from '../store/trace'
import { Player } from './player'

/** Tek, uygulama geneli animasyon zaman çizelgesi. */
export const player = new Player()

let pending: TraceEvent[] = []
let timer: number | undefined

/** Panel listesi için olayları ~100 ms'lik toplu güncellemelerle store'a yazar (ping -f taşkınında render sayısı sınırlı kalır). */
function schedule(): void {
  if (timer !== undefined) return
  timer = window.setTimeout(() => {
    timer = undefined
    const list = pending
    pending = []
    useTrace.getState().pushMany(list)
  }, 100)
}

/** /ws/events'ten gelen iz olayı: listeye eklenir, duraklatılmadıysa animasyona girer. */
export function ingestTrace(e: TraceEvent, animate: boolean): void {
  pending.push(e)
  schedule()
  if (animate && !useTrace.getState().paused) player.ingest(e, performance.now())
}

export function clearTrace(): void {
  pending = []
  window.clearTimeout(timer)
  timer = undefined
  useTrace.getState().clear()
  player.reset()
}
