import { create } from 'zustand'
import {
  applyEdgeChanges,
  applyNodeChanges,
  type EdgeChange,
  type NodeChange,
  type XYPosition,
} from '@xyflow/react'
import type { Annotation, ApiInterface, Impairment, DeviceType, Kind, LabState, Status, Topology } from '../api/types'
import { fromFlow, toFlow, type TopologyMeta } from '../model/convert'
import type { CableEdge, DeviceData, DeviceNode } from '../model/flow'
import { nextLinkId, nextNodeId } from '../model/ids'
import { checkLink } from '../model/rules'
import { findVmType, ifaceLabel, ifaceList, vmNamePrefix } from '../model/vm'

export interface RuntimeInfo {
  status: Status
  error: string
  nodes: Record<string, Status>
  queuePos: Record<string, number>
  warnings: string[]
  traceError: string
  mgmt?: { subnet: string; gateway: string; hosts: Record<string, string> }
}

const emptyRuntime = (): RuntimeInfo => ({ status: 'stopped', error: '', nodes: {}, queuePos: {}, warnings: [], traceError: '' })

/** Çalışırken (ya da kurulurken) topoloji düzenlemesi kilitlidir. */
export const isLocked = (s: Status): boolean => s === 'running' || s === 'deploying' || s === 'booting'

// Sunucudan tür listesi gelmezse kullanılan yedek (internal/model.DefaultInterfaces ile aynı).
export function fallbackInterfaces(kind: Kind): ApiInterface[] {
  const mk = (prefix: string, from: number, n: number) =>
    Array.from({ length: n }, (_, i) => ({ name: `${prefix}${from + i}` }))
  switch (kind) {
    case 'pc':
      return mk('eth', 0, 4)
    case 'router':
      return mk('eth', 0, 8)
    case 'switch':
      return mk('p', 1, 16)
    case 'internet':
      return [{ name: 'nat0' }]
    case 'vm':
      return []
  }
}

/** Düğümün arayüzünün görünen etiketi (vm için ge-0-0-0 -> ge-0/0/0). */
export function nodeIfaceLabel(s: Pick<EditorState, 'nodes' | 'deviceTypes'>, nodeId: string, iface: string): string {
  const n = s.nodes.find((x) => x.id === nodeId)
  if (!n || n.data.kind !== 'vm') return iface
  return ifaceLabel(findVmType(s.deviceTypes, n.data.template)?.interfaceLabels, iface)
}

interface EditorState {
  meta: TopologyMeta | null
  nodes: DeviceNode[]
  edges: CableEdge[]
  annotations: Annotation[]
  /** Seçili not (RF'de `ann:<id>` düğümü). */
  selectedAnnotation: string | null
  dirty: boolean
  saving: boolean
  conflict: boolean
  deviceTypes: DeviceType[]
  runtime: RuntimeInfo
  warningsDismissed: boolean

  setDeviceTypes: (t: DeviceType[]) => void
  load: (t: Topology) => void
  reset: () => void
  markSaved: (t: Topology) => void
  setSaving: (v: boolean) => void
  setConflict: (v: boolean) => void
  setLabName: (name: string) => void

  onNodesChange: (changes: NodeChange<DeviceNode>[]) => void
  onEdgesChange: (changes: EdgeChange<CableEdge>[]) => void
  addNode: (kind: Kind, position: XYPosition, template?: string) => string | null
  addLink: (a: { nodeId: string; iface: string }, b: { nodeId: string; iface: string }) => string | null
  updateNodeData: (id: string, patch: Partial<DeviceData>) => void
  setInterfaceIP: (id: string, iface: string, ipv4: string) => void
  setConfig: (id: string, key: string, value: string) => void
  removeSelected: () => void
  removeEdge: (id: string) => void
  removeNode: (id: string) => void
  addAnnotation: (a: Omit<Annotation, 'id'> & { id?: string }) => string
  updateAnnotation: (id: string, patch: Partial<Omit<Annotation, 'id'>>) => void
  removeAnnotation: (id: string) => void
  /** Notu seçer (null = seçimi kaldırır); not seçilince cihaz/kablo seçimi temizlenir. */
  selectAnnotation: (id: string | null) => void
  setNodeDay0: (id: string, day0: string) => void
  /** fromServer: sunucu zaten kaydetti (PUT .../impair); dirty işaretlenmez. */
  setLinkImpair: (id: string, impair: Impairment | undefined, opts?: { fromServer?: boolean }) => void
  /** Sunucu yeni sürüm döndürünce (ör. impair PUT) yerel sürümü eşitler; dirty'ye dokunmaz. */
  bumpVersion: (version: number) => void

  applyLabState: (s: LabState) => void
  setLabStatus: (status: Status, message?: string) => void
  setNodeStatus: (id: string, status: Status, queuePos?: number) => void
  dismissWarnings: () => void
  toTopology: () => Topology | null
}

export const useEditor = create<EditorState>((set, get) => ({
  meta: null,
  nodes: [],
  edges: [],
  annotations: [],
  selectedAnnotation: null,
  dirty: false,
  saving: false,
  conflict: false,
  deviceTypes: [],
  runtime: emptyRuntime(),
  warningsDismissed: false,

  setDeviceTypes: (deviceTypes) => set({ deviceTypes }),

  load: (t) => {
    const { nodes, edges, annotations } = toFlow(t)
    set({
      meta: { id: t.id, name: t.name, version: t.version, createdAt: t.createdAt, updatedAt: t.updatedAt },
      nodes,
      edges,
      annotations,
      selectedAnnotation: null,
      dirty: false,
      conflict: false,
      saving: false,
      // runtime burada sıfırlanmaz: WS durum mesajı yüklemeden önce gelmiş olabilir (reset() zaten çıkışta sıfırlar).
    })
  },

  reset: () => set({ meta: null, nodes: [], edges: [], annotations: [], selectedAnnotation: null, dirty: false, conflict: false, runtime: emptyRuntime() }),

  // Kaydetme sırasında kullanıcı başka bir şey değiştirmiş olabilir; yalnızca sürüm bilgisi güncellenir.
  markSaved: (t) =>
    set((s) => ({
      meta: s.meta ? { ...s.meta, version: t.version, updatedAt: t.updatedAt, createdAt: t.createdAt } : s.meta,
      dirty: false,
      conflict: false,
    })),
  setSaving: (saving) => set({ saving }),
  setConflict: (conflict) => set({ conflict }),
  setLabName: (name) =>
    set((s) => (s.meta && s.meta.name !== name ? { meta: { ...s.meta, name }, dirty: true } : {})),

  onNodesChange: (changes) => {
    const locked = isLocked(get().runtime.status)
    const allowed = locked ? changes.filter((c) => c.type !== 'remove' && c.type !== 'add' && c.type !== 'replace') : changes
    if (allowed.length === 0) return
    const structural = allowed.some((c) => c.type === 'position' || c.type === 'remove')
    set((s) => ({ nodes: applyNodeChanges(allowed, s.nodes), dirty: s.dirty || structural }))
    // Düğüm silinince bağlı kablolar da gider.
    const removed = allowed.filter((c) => c.type === 'remove').map((c) => c.id)
    if (removed.length) {
      set((s) => ({ edges: s.edges.filter((e) => !removed.includes(e.source) && !removed.includes(e.target)) }))
    }
  },

  onEdgesChange: (changes) => {
    const locked = isLocked(get().runtime.status)
    const allowed = locked ? changes.filter((c) => c.type === 'select') : changes
    if (allowed.length === 0) return
    const structural = allowed.some((c) => c.type === 'remove')
    set((s) => ({ edges: applyEdgeChanges(allowed, s.edges), dirty: s.dirty || structural }))
  },

  addNode: (kind, position, template) => {
    const s = get()
    if (isLocked(s.runtime.status)) return null
    const taken = [...s.nodes.map((n) => n.id), ...s.nodes.map((n) => n.data.name)]
    let id: string
    let interfaces: ApiInterface[]
    const config: Record<string, string> = {}
    let tpl: string | undefined
    if (kind === 'vm') {
      const vt = findVmType(s.deviceTypes, template)
      // İmajsız (pasif) ya da katalogda olmayan şablon eklenemez.
      if (!vt || !vt.available) return null
      tpl = vt.template
      id = nextNodeId(kind, taken, vmNamePrefix(vt.template ?? '', vt.label))
      interfaces = ifaceList(vt)
      if (vt.defaults?.cpus) config.cpus = String(vt.defaults.cpus)
      if (vt.defaults?.ramMb) config.ramMb = String(vt.defaults.ramMb)
      if (vt.defaults?.console) config.console = vt.defaults.console
    } else {
      id = nextNodeId(kind, taken)
      const dt = s.deviceTypes.find((d) => d.kind === kind)
      interfaces = dt ? ifaceList(dt) : fallbackInterfaces(kind)
    }
    const node: DeviceNode = {
      id,
      type: 'device',
      position: { x: Math.round(position.x), y: Math.round(position.y) },
      data: { name: id, kind, ...(tpl ? { template: tpl } : {}), interfaces, config },
      selected: true,
    }
    set((st) => ({
      nodes: [...st.nodes.map((n) => (n.selected ? { ...n, selected: false } : n)), node],
      edges: st.edges.map((e) => (e.selected ? { ...e, selected: false } : e)),
      dirty: true,
    }))
    return id
  },

  addLink: (a, b) => {
    const s = get()
    if (isLocked(s.runtime.status)) return 'Çalışırken topoloji düzenlenemez; önce durdurun.'
    const chk = checkLink(s.nodes, s.edges, a, b)
    if (!chk.ok) return chk.reason
    const id = nextLinkId(s.edges.map((e) => e.id))
    const edge: CableEdge = {
      id,
      type: 'cable',
      source: a.nodeId,
      target: b.nodeId,
      data: { aIf: a.iface, bIf: b.iface },
    }
    set((st) => ({ edges: [...st.edges, edge], dirty: true }))
    return null
  },

  updateNodeData: (id, patch) => {
    if (isLocked(get().runtime.status)) return
    set((s) => ({
      nodes: s.nodes.map((n) => (n.id === id ? { ...n, data: { ...n.data, ...patch } } : n)),
      dirty: true,
    }))
  },

  setInterfaceIP: (id, iface, ipv4) => {
    if (isLocked(get().runtime.status)) return
    set((s) => ({
      nodes: s.nodes.map((n) =>
        n.id === id
          ? { ...n, data: { ...n.data, interfaces: n.data.interfaces.map((i) => (i.name === iface ? { ...i, ipv4 } : i)) } }
          : n,
      ),
      dirty: true,
    }))
  },

  setConfig: (id, key, value) => {
    if (isLocked(get().runtime.status)) return
    set((s) => ({
      nodes: s.nodes.map((n) => (n.id === id ? { ...n, data: { ...n.data, config: { ...n.data.config, [key]: value } } } : n)),
      dirty: true,
    }))
  },

  removeSelected: () => {
    const s = get()
    if (isLocked(s.runtime.status)) return
    const rmNodes = new Set(s.nodes.filter((n) => n.selected).map((n) => n.id))
    const rmEdges = new Set(s.edges.filter((e) => e.selected).map((e) => e.id))
    if (rmNodes.size === 0 && rmEdges.size === 0) return
    set({
      nodes: s.nodes.filter((n) => !rmNodes.has(n.id)),
      edges: s.edges.filter((e) => !rmEdges.has(e.id) && !rmNodes.has(e.source) && !rmNodes.has(e.target)),
      dirty: true,
    })
  },

  removeEdge: (id) => {
    if (isLocked(get().runtime.status)) return
    set((s) => ({ edges: s.edges.filter((e) => e.id !== id), dirty: true }))
  },

  removeNode: (id) => {
    if (isLocked(get().runtime.status)) return
    set((s) => ({
      nodes: s.nodes.filter((n) => n.id !== id),
      edges: s.edges.filter((e) => e.source !== id && e.target !== id),
      dirty: true,
    }))
  },

  // Notlar lab çalışırken de düzenlenebilir (kilit yok).
  addAnnotation: (a) => {
    const taken = new Set(get().annotations.map((x) => x.id))
    let id = a.id && !taken.has(a.id) ? a.id : ''
    for (let i = taken.size + 1; !id; i++) if (!taken.has(`note${i}`)) id = `note${i}`
    set((s) => ({ annotations: [...s.annotations, { ...a, id }], dirty: true }))
    return id
  },

  updateAnnotation: (id, patch) =>
    set((s) => ({ annotations: s.annotations.map((a) => (a.id === id ? { ...a, ...patch, id } : a)), dirty: true })),

  removeAnnotation: (id) =>
    set((s) => ({
      annotations: s.annotations.filter((a) => a.id !== id),
      selectedAnnotation: s.selectedAnnotation === id ? null : s.selectedAnnotation,
      dirty: true,
    })),

  selectAnnotation: (id) =>
    set((s) =>
      id === null
        ? s.selectedAnnotation === null ? {} : { selectedAnnotation: null }
        : {
            selectedAnnotation: id,
            nodes: s.nodes.some((n) => n.selected) ? s.nodes.map((n) => (n.selected ? { ...n, selected: false } : n)) : s.nodes,
            edges: s.edges.some((e) => e.selected) ? s.edges.map((e) => (e.selected ? { ...e, selected: false } : e)) : s.edges,
          },
    ),

  setNodeDay0: (id, day0) => {
    if (isLocked(get().runtime.status)) return
    set((s) => ({
      nodes: s.nodes.map((n) => {
        if (n.id !== id) return n
        const { day0: _old, ...rest } = n.data
        void _old
        return { ...n, data: day0 ? { ...rest, day0 } : rest }
      }),
      dirty: true,
    }))
  },

  // Bağlantı kayıpları çalışırken de uygulanabilir (PUT .../impair), bu yüzden kilit yok.
  setLinkImpair: (id, impair, opts) =>
    set((s) => ({
      edges: s.edges.map((e) => {
        if (e.id !== id || !e.data) return e
        const { impair: _old, ...rest } = e.data
        void _old
        return { ...e, data: impair ? { ...rest, impair } : rest }
      }),
      dirty: opts?.fromServer ? s.dirty : true,
    })),

  bumpVersion: (version) =>
    set((s) => (s.meta && version > s.meta.version ? { meta: { ...s.meta, version } } : {})),

  applyLabState: (st) =>
    set((s) => {
      const nodes: Record<string, Status> = {}
      const queuePos: Record<string, number> = {}
      for (const [id, ns] of Object.entries(st.nodes ?? {})) {
        nodes[id] = ns.status
        if (ns.status === 'queued' && ns.queuePos !== undefined) queuePos[id] = ns.queuePos
      }
      const warnings = st.warnings ?? []
      const same = warnings.join('\n') === s.runtime.warnings.join('\n')
      return {
        runtime: { status: st.status, error: st.error ?? '', nodes, queuePos, warnings, traceError: st.trace?.error ?? '', mgmt: st.mgmt },
        warningsDismissed: same ? s.warningsDismissed : false,
      }
    }),

  setLabStatus: (status, message) =>
    set((s) => ({
      runtime: {
        ...s.runtime,
        status,
        error: status === 'error' ? (message ?? s.runtime.error) : status === 'stopped' ? '' : s.runtime.error,
        nodes: status === 'stopped' ? {} : s.runtime.nodes,
        queuePos: status === 'stopped' ? {} : s.runtime.queuePos,
      },
    })),

  setNodeStatus: (id, status, queuePos) =>
    set((s) => {
      const queue = { ...s.runtime.queuePos }
      if (status === 'queued' && queuePos !== undefined) queue[id] = queuePos
      else delete queue[id]
      return { runtime: { ...s.runtime, nodes: { ...s.runtime.nodes, [id]: status }, queuePos: queue } }
    }),

  dismissWarnings: () => set({ warningsDismissed: true }),

  toTopology: () => {
    const s = get()
    return s.meta ? fromFlow(s.meta, s.nodes, s.edges, s.annotations) : null
  },
}))
