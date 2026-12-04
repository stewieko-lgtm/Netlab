import type { Edge, Node } from '@xyflow/react'
import type { ApiInterface, Impairment, Kind } from '../api/types'

export interface DeviceData extends Record<string, unknown> {
  name: string
  kind: Kind
  template?: string
  image?: string
  interfaces: ApiInterface[]
  config: Record<string, string>
  day0?: string
}

export interface CableData extends Record<string, unknown> {
  aIf: string
  bIf: string
  impair?: Impairment
}

export type DeviceNode = Node<DeviceData, 'device'>
export type CableEdge = Edge<CableData, 'cable'>
