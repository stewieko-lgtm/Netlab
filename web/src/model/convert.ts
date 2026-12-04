import type { Annotation, ApiLink, ApiNode, Topology } from '../api/types'
import type { CableEdge, DeviceNode } from './flow'

export function toFlowNode(n: ApiNode): DeviceNode {
  return {
    id: n.id,
    type: 'device',
    position: { x: n.x, y: n.y },
    data: {
      name: n.name,
      kind: n.kind,
      template: n.template,
      image: n.image,
      interfaces: n.interfaces.map((i) => ({ ...i })),
      config: { ...(n.config ?? {}) },
      ...(n.day0 ? { day0: n.day0 } : {}),
    },
  }
}

export function toFlowEdge(l: ApiLink): CableEdge {
  return {
    id: l.id,
    type: 'cable',
    source: l.a.nodeId,
    target: l.b.nodeId,
    data: { aIf: l.a.interface, bIf: l.b.interface, ...(l.impair ? { impair: { ...l.impair } } : {}) },
  }
}

export function toFlow(t: Topology): { nodes: DeviceNode[]; edges: CableEdge[]; annotations: Annotation[] } {
  return {
    nodes: t.nodes.map(toFlowNode),
    edges: t.links.map(toFlowEdge),
    annotations: (t.annotations ?? []).map((a) => ({ ...a })),
  }
}

export interface TopologyMeta {
  id: string
  name: string
  version: number
  createdAt?: string
  updatedAt?: string
}

export function fromFlowNode(n: DeviceNode): ApiNode {
  const config: Record<string, string> = {}
  for (const [k, v] of Object.entries(n.data.config)) if (v !== '') config[k] = v
  const out: ApiNode = {
    id: n.id,
    name: n.data.name,
    kind: n.data.kind,
    x: Math.round(n.position.x),
    y: Math.round(n.position.y),
    interfaces: n.data.interfaces.map((i) => (i.ipv4 ? { name: i.name, ipv4: i.ipv4.trim() } : { name: i.name })),
  }
  if (n.data.template) out.template = n.data.template
  if (n.data.image) out.image = n.data.image
  if (n.data.day0) out.day0 = n.data.day0
  if (Object.keys(config).length > 0) out.config = config
  return out
}

export function fromFlowEdge(e: CableEdge): ApiLink {
  const out: ApiLink = {
    id: e.id,
    a: { nodeId: e.source, interface: e.data?.aIf ?? '' },
    b: { nodeId: e.target, interface: e.data?.bIf ?? '' },
  }
  if (e.data?.impair) out.impair = { ...e.data.impair }
  return out
}

export function fromFlow(meta: TopologyMeta, nodes: DeviceNode[], edges: CableEdge[], annotations: Annotation[] = []): Topology {
  const t: Topology = {
    id: meta.id,
    name: meta.name,
    version: meta.version,
    createdAt: meta.createdAt,
    updatedAt: meta.updatedAt,
    nodes: nodes.map(fromFlowNode),
    links: edges.map(fromFlowEdge),
  }
  if (annotations.length > 0) t.annotations = annotations.map((a) => ({ ...a }))
  return t
}
