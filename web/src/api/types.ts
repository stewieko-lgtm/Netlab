// Backend JSON sözleşmesi (internal/model, internal/lab, internal/trace).

export type Kind = 'pc' | 'router' | 'switch' | 'internet'
export type Status = 'pending' | 'deploying' | 'running' | 'error' | 'stopped'

export interface ApiInterface {
  name: string
  ipv4?: string
}

export interface ApiNode {
  id: string
  name: string
  kind: Kind
  image?: string
  x: number
  y: number
  interfaces: ApiInterface[]
  config?: Record<string, string>
}

export interface ApiEndpoint {
  nodeId: string
  interface: string
}

export interface ApiLink {
  id: string
  a: ApiEndpoint
  b: ApiEndpoint
}

export interface Topology {
  id: string
  name: string
  version: number
  nodes: ApiNode[]
  links: ApiLink[]
  createdAt?: string
  updatedAt?: string
}

export interface LabSummary {
  id: string
  name: string
  updatedAt: string
  status: Status
}

export interface DeviceType {
  kind: Kind
  label: string
  icon: string
  defaultInterfaces: ApiInterface[]
  defaultImage: string
}

export interface NodeState {
  kind: Kind
  status: Status
  error?: string
}

export interface LabState {
  id: string
  status: Status
  error?: string
  nodes: Record<string, NodeState>
  links: Record<string, unknown>
  warnings: string[]
  trace?: { running: boolean; error?: string }
}

export interface LabEvent {
  type: 'lab.status' | 'node.status'
  labId: string
  nodeId?: string
  status: Status
  message?: string
  time: string
}

export interface TraceEvent {
  labId: string
  linkId: string
  from: string
  to: string
  time: string
  proto: 'icmp' | 'udp'
  type: 'echo-request' | 'echo-reply' | 'time-exceeded' | 'dest-unreachable' | 'udp-probe'
  src: string
  dst: string
  id: number
  seq: number
  ttl: number
  flow: string
  session: string
}

export type WsMessage =
  | { kind: 'state'; state: LabState }
  | { kind: 'lab' | 'node'; event: LabEvent }
  | { kind: 'trace'; event: TraceEvent }
  | { kind: 'tracestatus'; event: unknown }
