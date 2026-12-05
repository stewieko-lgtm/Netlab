// Backend JSON sözleşmesi (internal/model, internal/lab, internal/trace).

export type Kind = 'pc' | 'router' | 'switch' | 'internet' | 'vm'
export type Status = 'pending' | 'deploying' | 'queued' | 'booting' | 'running' | 'error' | 'stopped'

export interface ApiInterface {
  name: string
  ipv4?: string
}

export interface ApiNode {
  id: string
  name: string
  kind: Kind
  template?: string
  image?: string
  x: number
  y: number
  interfaces: ApiInterface[]
  config?: Record<string, string>
  /** Açılış (day-0) yapılandırma metni. */
  day0?: string
}

export interface ApiEndpoint {
  nodeId: string
  interface: string
}

export interface ApiLink {
  id: string
  a: ApiEndpoint
  b: ApiEndpoint
  impair?: Impairment
}

export interface Impairment {
  delayMs: number
  jitterMs: number
  lossPct: number
  /** 0 = sınırsız. */
  rateMbit: number
}

export type AnnotationKind = 'text' | 'rect' | 'ellipse'

export interface Annotation {
  id: string
  kind: AnnotationKind
  x: number
  y: number
  w: number
  h: number
  text?: string
  color?: string
  opacity?: number // yoksa 1
  fontSize?: number
  z?: number
}

export interface Topology {
  id: string
  name: string
  version: number
  nodes: ApiNode[]
  links: ApiLink[]
  annotations?: Annotation[]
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
  /** Temel türlerde {name} nesneleri, vm şablonlarında düz ad dizisi. */
  defaultInterfaces: (ApiInterface | string)[]
  defaultImage?: string
  // vm şablonları (kind: 'vm') için isteğe bağlı alanlar.
  template?: string
  vendor?: string
  model?: string
  available?: boolean
  interfaceLabels?: Record<string, string>
  /** Day-0 yöntemi (vm şablonları); boşsa desteklenmiyor. */
  day0Method?: string
  mgmt?: boolean
  defaults?: { cpus?: number; ramMb?: number; minRamMb?: number; console?: string }
  consoles?: string[]
  webPort?: number
  loginNote?: string
  bootNote?: string
  downloadNote?: string
  requiresKvm?: boolean
  installFromIso?: boolean
  images?: VmImageInfo[]
}

export interface VmImageInfo {
  id: string
  version: string
  name: string
  createdAt?: string
}

export type ImageStatus = 'processing' | 'ready' | 'error'

export interface Image {
  id: string
  name: string
  file: string
  format: string
  size: number
  sha256: string
  template: string
  version: string
  status: ImageStatus
  error: string
  createdAt: string
}

export interface UploadInit {
  id: string
  name: string
  size: number
  offset: number
  chunkSize: number
  suggest: string[]
}

export interface NodeState {
  kind: Kind
  status: Status
  /** status 'queued' iken kuyruk sırası. */
  queuePos?: number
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
  mgmt?: { subnet: string; gateway: string; hosts: Record<string, string> }
}

export interface LabEvent {
  type: 'lab.status' | 'node.status'
  labId: string
  nodeId?: string
  status: Status
  queuePos?: number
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

// Aşama 3 API yanıtları (docs/asama3-plan.md).

export interface PersistInfo {
  nodeId: string
  runtime: string
  sizeBytes: number
  snapshots: number
  updatedAt: string
}

export interface Snapshot {
  name: string
  created: string
  vmState: boolean
  vmStateBytes: number
}

export interface Capture {
  id: string
  linkId: string
  status: 'running' | 'stopped'
  bytes: number
  packets: number
  startedAt: string
  endedAt?: string
  reason?: string
}

export type NodeAction = 'start' | 'stop' | 'restart'

export interface NodeActionResult {
  accepted: string[]
  rejected: Record<string, string>
}

export interface ImpairResult {
  version: number
  applied: boolean
  warnings: string[]
}

export interface MissingImage {
  nodeId: string
  template: string
  image: string
  reason: string
}

export interface ImportResult {
  lab: Topology
  warnings: string[]
  missingImages: MissingImage[]
}

export interface Day0Skeleton {
  method: string
  text: string
}

/** WS /ws/capture mesajı. */
export interface CapturePacket {
  t: string
  len: number
  src: string
  dst: string
  proto: string
  info: string
}

export interface SystemInfo {
  cpu: { pct: number; cores: number }
  mem: { total: number; used: number; avail: number }
  disk: { path: string; total: number; free: number }
  load: [number, number, number]
  ksm?: { enabled: boolean; sharedBytes: number; savedBytes: number }
  swap?: { total: number; free: number; zram: boolean }
  /** limit 0 = sınırsız. */
  boot?: { limit: number; active: number; queued: number }
  labs: { labId: string; nodes: { nodeId: string; cpuPct: number; rssBytes: number; unsupported?: boolean }[] }[]
  time: string
}
