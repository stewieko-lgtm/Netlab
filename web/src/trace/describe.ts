import type { TraceEvent } from '../api/types'
import type { CableEdge, DeviceNode } from '../model/flow'

export type NameFn = (nodeId: string) => string

export function nameResolver(nodes: readonly DeviceNode[]): NameFn {
  const m = new Map(nodes.map((n) => [n.id, n.data.name || n.id]))
  return (id) => m.get(id) ?? id
}

/** "pc1:eth0 ↔ r1:eth0" */
export function describeLink(linkId: string, edges: readonly CableEdge[], name: NameFn): string {
  const e = edges.find((x) => x.id === linkId)
  if (!e) return linkId
  return `${name(e.source)}:${e.data?.aIf ?? '?'} ↔ ${name(e.target)}:${e.data?.bIf ?? '?'}`
}

/** "pc1 → r1" */
export function describeDirection(e: Pick<TraceEvent, 'from' | 'to'>, name: NameFn): string {
  return `${name(e.from)} → ${name(e.to)}`
}
