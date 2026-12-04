import type { Kind } from '../api/types'
import type { CableEdge, DeviceNode } from './flow'
import { validateGateway, validateIfaceIP, validateSubnet } from './ipv4'
import { validID } from './ids'
import { MGMT_IF } from './vm'

/** Düğümün kablo bağlı arayüz adları. */
export function usedInterfaces(edges: CableEdge[], nodeId: string): Set<string> {
  const used = new Set<string>()
  for (const e of edges) {
    if (e.source === nodeId && e.data) used.add(e.data.aIf)
    if (e.target === nodeId && e.data) used.add(e.data.bIf)
  }
  return used
}

/** Boştaki arayüz adları (tanım sırasıyla). */
export function freeInterfaces(node: DeviceNode, edges: CableEdge[]): string[] {
  const used = usedInterfaces(edges, node.id)
  return node.data.interfaces.map((i) => i.name).filter((n) => !used.has(n) && !(node.data.kind === 'vm' && n === MGMT_IF))
}

export type Check = { ok: true } | { ok: false; reason: string }

/** İki düğüm arasında kablo çekilip çekilemeyeceği (arayüz seçiminden önceki denetim). */
export function canConnect(nodes: DeviceNode[], edges: CableEdge[], srcId: string, tgtId: string): Check {
  if (srcId === tgtId) return { ok: false, reason: 'Bir cihaz kendisine bağlanamaz.' }
  const a = nodes.find((n) => n.id === srcId)
  const b = nodes.find((n) => n.id === tgtId)
  if (!a || !b) return { ok: false, reason: 'Cihaz bulunamadı.' }
  if (a.data.kind === 'internet' && b.data.kind === 'internet') {
    return { ok: false, reason: 'İki İnternet bulutu birbirine bağlanamaz.' }
  }
  for (const n of [a, b]) {
    if (n.data.kind === 'internet' && usedInterfaces(edges, n.id).size >= 1) {
      return { ok: false, reason: `"${n.data.name}" en fazla 1 kabloya bağlanabilir.` }
    }
    if (freeInterfaces(n, edges).length === 0) {
      return { ok: false, reason: `"${n.data.name}" üzerinde boş arayüz yok.` }
    }
  }
  return { ok: true }
}

/** Seçilen arayüz çifti için son denetim (aynı arayüz iki kez kullanılamaz). */
export function checkLink(
  nodes: DeviceNode[],
  edges: CableEdge[],
  a: { nodeId: string; iface: string },
  b: { nodeId: string; iface: string },
): Check {
  const pre = canConnect(nodes, edges, a.nodeId, b.nodeId)
  if (!pre.ok) return pre
  for (const ep of [a, b]) {
    const n = nodes.find((x) => x.id === ep.nodeId)
    if (!n || !n.data.interfaces.some((i) => i.name === ep.iface)) {
      return { ok: false, reason: `"${ep.nodeId}" üzerinde "${ep.iface}" arayüzü yok.` }
    }
    if (usedInterfaces(edges, ep.nodeId).has(ep.iface)) {
      return { ok: false, reason: `"${n.data.name}" ${ep.iface} arayüzü zaten kullanılıyor.` }
    }
  }
  return { ok: true }
}

export function ipFieldAllowed(kind: Kind): boolean {
  return kind === 'pc' || kind === 'router'
}

export interface Problem {
  nodeId: string
  message: string
}

/** Kaydetmeden önce istemci tarafı doğrulaması (sunucu yine de doğrular). */
export function validateNodes(nodes: DeviceNode[]): Problem[] {
  const out: Problem[] = []
  const names = new Map<string, string>()
  for (const n of nodes) {
    const nm = n.data.name
    if (!validID(nm)) {
      out.push({ nodeId: n.id, message: `${n.id}: ad geçersiz (küçük harf, rakam ve "-", en çok 15 karakter).` })
    } else if (names.has(nm)) {
      out.push({ nodeId: n.id, message: `${n.id}: "${nm}" adı başka bir cihazda da kullanılıyor.` })
    }
    names.set(nm, n.id)
    if (ipFieldAllowed(n.data.kind)) {
      for (const i of n.data.interfaces) {
        const e = validateIfaceIP(i.ipv4 ?? '')
        if (e) out.push({ nodeId: n.id, message: `${nm} ${i.name}: ${e}` })
      }
      const g = validateGateway(n.data.config.gateway ?? '')
      if (g) out.push({ nodeId: n.id, message: `${nm} ağ geçidi: ${g}` })
    }
    if (n.data.kind === 'internet') {
      const s = validateSubnet(n.data.config.subnet ?? '')
      if (s) out.push({ nodeId: n.id, message: `${nm} alt ağ: ${s}` })
    }
  }
  return out
}
