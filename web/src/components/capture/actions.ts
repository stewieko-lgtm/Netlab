import { api, ApiError } from '../../api/client'
import type { Capture } from '../../api/types'
import { useEditor } from '../../store/editor'
import { useUi } from '../../store/ui'
import { DEFAULT_MAX_SECONDS, MIB, DEFAULT_MAX_MIB } from './format'
import { useLiveCapture } from './liveStore'

/** Yakalama başlatma hatasını kullanıcı diline çevirir. */
export function captureErrorText(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 409) return e.message || 'Lab çalışmıyor ya da eşzamanlı yakalama sınırına (8) ulaşıldı.'
    if (e.status === 507) return e.message || 'Yakalama disk kotası doldu; eski yakalamaları silin.'
    if (e.status === 404) return 'Kablo ya da yakalama sunucuda bulunamadı; laboratuvarı kaydedin.'
  }
  return e instanceof Error ? e.message : 'Yakalama başarısız.'
}

export interface StartOpts {
  end: 'a' | 'b' | ''
  maxSeconds?: number
  maxBytes?: number
}

/** Yakalamayı başlatır; hata fırlatır (çağıran gösterir). */
export function startCaptureOn(labId: string, linkId: string, o: StartOpts): Promise<Capture> {
  return api.startCapture(labId, linkId, {
    end: o.end,
    maxSeconds: o.maxSeconds ?? DEFAULT_MAX_SECONDS,
    maxBytes: o.maxBytes ?? DEFAULT_MAX_MIB * MIB,
  })
}

export const watchCapture = (labId: string, c: Capture): void => useLiveCapture.getState().watch({ labId, capId: c.id, linkId: c.linkId })

/** Menüden: yakalamayı başlatır ve canlı sekmeyi açar; hatayı toast'la gösterir. */
export async function startAndWatch(labId: string, linkId: string, end: 'a' | 'b'): Promise<void> {
  try {
    watchCapture(labId, await startCaptureOn(labId, linkId, { end }))
  } catch (e) {
    useUi.getState().showToast(captureErrorText(e))
  }
}

/** Kablo için çalışan en yeni yakalamayı bulup canlı izlemeyi açar. */
export async function watchLatest(labId: string, linkId: string): Promise<void> {
  try {
    const list = (await api.listCaptures(labId)).filter((c) => c.linkId === linkId)
    const c = list.find((x) => x.status === 'running') ?? list[list.length - 1]
    if (!c) {
      useUi.getState().showToast('Bu kablo için yakalama yok; önce başlatın.', 'info')
      return
    }
    watchCapture(labId, c)
  } catch (e) {
    useUi.getState().showToast(captureErrorText(e))
  }
}

export const currentLabId = (): string | null => useEditor.getState().meta?.id ?? null
