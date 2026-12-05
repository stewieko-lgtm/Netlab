import { api, ApiError } from './api/client'
import type { Topology } from './api/types'
import { validateNodes } from './model/rules'
import { useEditor } from './store/editor'
import { useUi } from './store/ui'
import { defaultConsoleKind, hasConsole, webUrl, type ConsoleKind } from './model/console'
import { findVmType } from './model/vm'

const toast = (text: string, kind: 'error' | 'info' = 'error') => useUi.getState().showToast(text, kind)

function content(t: Topology): string {
  return JSON.stringify({ n: t.name, nodes: t.nodes, links: t.links, annotations: t.annotations })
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

export { hasConsole }

/** Düğüm için konsol sekmesi açar (tür verilmezse varsayılan); lab çalışmıyorsa açıklayıcı bir ileti gösterir. */
export function openConsoleFor(nodeId: string, type?: ConsoleKind): void {
  const st = useEditor.getState()
  const n = st.nodes.find((x) => x.id === nodeId)
  if (!n || !hasConsole(n.data.kind)) return
  const s = st.runtime.nodes[nodeId]
  const ok = n.data.kind === 'vm' ? st.runtime.status === 'running' || s === 'queued' || s === 'booting' || s === 'running' : st.runtime.status === 'running'
  if (!ok) {
    toast('Konsol için lab çalışıyor olmalı; önce Başlat\'a basın.', 'info')
    return
  }
  const vt = n.data.kind === 'vm' ? findVmType(st.deviceTypes, n.data.template) : undefined
  const kind = type ?? defaultConsoleKind(n.data.kind, vt, n.data.config)
  useUi.getState().openConsole(nodeId, n.data.name || nodeId, kind)
}

/** Cihazın web arayüzünü açar: boş sekme önce açılır (popup engelleyici), POST sonrası adres atanır. */
export async function openWebUi(nodeId: string): Promise<string | null> {
  const id = useEditor.getState().meta?.id
  if (!id) return null
  const w = window.open('about:blank', '_blank')
  if (w) w.opener = null
  try {
    const r = await api.openWeb(id, nodeId)
    const url = webUrl(r.scheme, location.hostname, r.port)
    if (w) w.location.href = url
    else window.open(url, '_blank', 'noopener')
    return r.scheme
  } catch (e) {
    w?.close()
    throw e
  }
}
