import { api, ApiError } from './api/client'
import type { NodeAction } from './api/types'
import { rejectedText } from './model/nodeops'
import { useDisks } from './store/disks'
import { useEditor } from './store/editor'
import { useUi } from './store/ui'

export function errMsg(e: unknown, fallback: string): string {
  if (e instanceof ApiError && e.status === 501) return 'Bu özellik sunucuda henüz desteklenmiyor.'
  return e instanceof Error && e.message ? e.message : fallback
}

/** Düğümlere başlat/durdur/yeniden başlat uygular; durum değişikliği olaylarla gelir. Reddedilenler toast ile gösterilir. */
export async function runNodeAction(action: NodeAction, ids: string[]): Promise<void> {
  const st = useEditor.getState()
  const labId = st.meta?.id
  if (!labId || ids.length === 0) return
  const names = Object.fromEntries(st.nodes.map((n) => [n.id, n.data.name || n.id]))
  try {
    const r = await api.nodeActions(labId, action, ids)
    const msg = rejectedText(r.rejected, names)
    if (msg) useUi.getState().showToast(msg)
  } catch (e) {
    useUi.getState().showToast(errMsg(e, 'İşlem başarısız.'))
  } finally {
    useDisks.getState().bump()
  }
}

/** Düğümlerin kalıcı diskini sıfırlar (art arda); hata varsa birleşik iletiyle fırlatır. */
export async function resetNodeDisks(ids: string[]): Promise<void> {
  const st = useEditor.getState()
  const labId = st.meta?.id
  if (!labId) return
  const errs: string[] = []
  for (const id of ids) {
    try {
      await api.resetNode(labId, id)
    } catch (e) {
      const name = st.nodes.find((n) => n.id === id)?.data.name || id
      errs.push(ids.length > 1 ? `${name}: ${errMsg(e, 'başarısız')}` : errMsg(e, 'Disk sıfırlanamadı.'))
    }
  }
  useDisks.getState().bump()
  if (errs.length) throw new Error(errs.join('; '))
}

export async function resetAllDisks(): Promise<void> {
  const labId = useEditor.getState().meta?.id
  if (!labId) return
  try {
    await api.resetLab(labId)
  } finally {
    useDisks.getState().bump()
  }
}
