import { api, ApiError } from './api/client'
import type { Topology } from './api/types'
import { validateNodes } from './model/rules'
import { useEditor } from './store/editor'
import { useUi } from './store/ui'

const toast = (text: string, kind: 'error' | 'info' = 'error') => useUi.getState().showToast(text, kind)

function content(t: Topology): string {
  return JSON.stringify({ n: t.name, nodes: t.nodes, links: t.links })
}

/** Topolojiyi kaydeder (PUT, sürüm denetimli). Başarılıysa true. */
export async function saveLab(): Promise<boolean> {
  const st = useEditor.getState()
  if (!st.meta || st.saving) return false
  const problems = validateNodes(st.nodes)
  if (problems.length > 0) {
    toast(`Kaydedilemedi: ${problems[0]?.message ?? 'geçersiz değer'}`)
    return false
  }
  const sent = st.toTopology()
  if (!sent) return false
  st.setSaving(true)
  try {
    const saved = await api.saveLab(sent)
    useEditor.getState().markSaved(saved)
    // Kaydederken kullanıcı bir şey değiştirdiyse değişiklik göstergesi sürsün.
    const now = useEditor.getState().toTopology()
    if (now && content(now) !== content(sent)) useEditor.setState({ dirty: true })
    return true
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) {
      useEditor.getState().setConflict(true)
    } else {
      toast(e instanceof Error ? e.message : 'Kaydedilemedi.')
    }
    return false
  } finally {
    useEditor.getState().setSaving(false)
  }
}

/** Gerekirse önce kaydeder, sonra lab'ı kurmaya başlar (ilerleme WebSocket'ten gelir). */
export async function startLab(): Promise<void> {
  const st = useEditor.getState()
  if (!st.meta) return
  if (st.dirty && !(await saveLab())) return
  const id = useEditor.getState().meta?.id
  if (!id) return
  try {
    await api.deploy(id)
    useEditor.getState().setLabStatus('deploying')
  } catch (e) {
    toast(e instanceof Error ? e.message : 'Lab başlatılamadı.')
  }
}

export async function stopLab(): Promise<void> {
  const id = useEditor.getState().meta?.id
  if (!id) return
  try {
    const s = await api.destroy(id)
    useEditor.getState().applyLabState(s)
  } catch (e) {
    toast(e instanceof Error ? e.message : 'Lab durdurulamadı.')
  }
}

/** Konsolu açılabilen türler (sunucu yalnızca çalışan pc/router için izin verir). */
export function hasConsole(kind: string): boolean {
  return kind === 'pc' || kind === 'router'
}

/** Düğüm için konsol sekmesi açar; lab çalışmıyorsa açıklayıcı bir ileti gösterir. */
export function openConsoleFor(nodeId: string): void {
  const st = useEditor.getState()
  const n = st.nodes.find((x) => x.id === nodeId)
  if (!n || !hasConsole(n.data.kind)) return
  if (st.runtime.status !== 'running') {
    toast('Konsol için lab çalışıyor olmalı; önce Başlat\'a basın.', 'info')
    return
  }
  useUi.getState().openConsole(nodeId, n.data.name || nodeId)
}
