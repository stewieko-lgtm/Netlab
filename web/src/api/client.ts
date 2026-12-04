import type {
  Capture,
  Day0Skeleton,
  DeviceType,
  Image,
  ImpairResult,
  Impairment,
  ImportResult,
  LabState,
  LabSummary,
  NodeAction,
  NodeActionResult,
  PersistInfo,
  Snapshot,
  SystemInfo,
  Topology,
} from './types'

export class ApiError extends Error {
  status: number
  body: Record<string, unknown>
  constructor(status: number, message: string, body: Record<string, unknown> = {}) {
    super(message)
    this.status = status
    this.body = body
  }
}

let onUnauthorized: () => void = () => {}
/** 401 gelince (giriş hariç) çağrılacak işleyiciyi kaydeder. */
export function setUnauthorizedHandler(fn: () => void): void {
  onUnauthorized = fn
}

async function request<T>(method: string, path: string, body?: unknown, auth = true): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers:
        body === undefined ? undefined : { 'Content-Type': body instanceof Blob ? 'application/zip' : 'application/json' },
      body: body === undefined ? undefined : body instanceof Blob ? body : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'Sunucuya ulaşılamıyor.')
  }
  let data: Record<string, unknown> = {}
  try {
    data = (await res.json()) as Record<string, unknown>
  } catch {
    /* gövde yok ya da JSON değil */
  }
  if (!res.ok) {
    if (res.status === 401 && auth) onUnauthorized()
    const msg = typeof data.error === 'string' ? data.error : `İstek başarısız (${res.status}).`
    throw new ApiError(res.status, msg, data)
  }
  return data as T
}

const enc = encodeURIComponent
const labPath = (id: string) => `/api/labs/${enc(id)}`
const wsBase = () => `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}`

export const api = {
  me: () => request<{ authenticated: boolean }>('GET', '/api/me', undefined, false),
  login: (password: string) => request<{ ok: boolean }>('POST', '/api/login', { password }, false),
  logout: () => request<{ ok: boolean }>('POST', '/api/logout'),
  deviceTypes: () => request<DeviceType[]>('GET', '/api/devicetypes'),
  listLabs: () => request<LabSummary[]>('GET', '/api/labs'),
  createLab: (t: Partial<Topology>) => request<Topology>('POST', '/api/labs', t),
  getLab: (id: string) => request<Topology>('GET', `/api/labs/${encodeURIComponent(id)}`),
  saveLab: (t: Topology) => request<Topology>('PUT', `/api/labs/${encodeURIComponent(t.id)}`, t),
  deleteLab: (id: string) => request<{ ok: boolean }>('DELETE', `/api/labs/${encodeURIComponent(id)}`),
  deploy: (id: string) => request<{ id: string; status: string }>('POST', `/api/labs/${encodeURIComponent(id)}/deploy`),
  destroy: (id: string) => request<LabState>('POST', `/api/labs/${encodeURIComponent(id)}/destroy`),
  listImages: () => request<{ images: Image[] }>('GET', '/api/images').then((r) => r.images ?? []),
  patchImage: (id: string, p: { template?: string; version?: string; name?: string }) =>
    request<Image>('PATCH', `/api/images/${encodeURIComponent(id)}`, p),
  deleteImage: (id: string) => request<Record<string, never>>('DELETE', `/api/images/${encodeURIComponent(id)}`),
  openWeb: (id: string, node: string) =>
    request<{ port: number; scheme: 'https' | 'http' }>('POST', `/api/labs/${encodeURIComponent(id)}/nodes/${encodeURIComponent(node)}/web`),
  state: (id: string) => request<LabState>('GET', `/api/labs/${encodeURIComponent(id)}/state`),
  // Aşama 3 (backend henüz 501 dönebilir; hatalar ApiError olarak fırlatılır).
  getDisks: (lab: string) => request<{ nodes: PersistInfo[] }>('GET', `${labPath(lab)}/disks`).then((r) => r.nodes ?? []),
  resetNode: (lab: string, node: string) => request<{ ok: boolean }>('POST', `${labPath(lab)}/nodes/${enc(node)}/reset`),
  resetLab: (lab: string) => request<{ ok: boolean }>('POST', `${labPath(lab)}/reset`),
  getDay0Skeleton: (kind: string, template = '') =>
    request<Day0Skeleton>('GET', `/api/day0/skeleton?kind=${enc(kind)}&template=${enc(template)}`),
  listSnapshots: (lab: string, node: string) =>
    request<{ snapshots: Snapshot[] }>('GET', `${labPath(lab)}/nodes/${enc(node)}/snapshots`).then((r) => r.snapshots ?? []),
  takeSnapshot: (lab: string, node: string, name: string) =>
    request<Snapshot>('POST', `${labPath(lab)}/nodes/${enc(node)}/snapshots`, { name }),
  revertSnapshot: (lab: string, node: string, snap: string) =>
    request<{ ok: boolean }>('POST', `${labPath(lab)}/nodes/${enc(node)}/snapshots/${enc(snap)}/revert`),
  deleteSnapshot: (lab: string, node: string, snap: string) =>
    request<{ ok: boolean }>('DELETE', `${labPath(lab)}/nodes/${enc(node)}/snapshots/${enc(snap)}`),
  nodeActions: (lab: string, action: NodeAction, nodes: string[]) =>
    request<NodeActionResult>('POST', `${labPath(lab)}/nodes/actions`, { action, nodes }),
  startCapture: (lab: string, link: string, opts: { maxBytes?: number; maxSeconds?: number; end?: 'a' | 'b' | '' } = {}) =>
    request<Capture>('POST', `${labPath(lab)}/links/${enc(link)}/captures`, opts),
  listCaptures: (lab: string) =>
    request<{ captures: Capture[] }>('GET', `${labPath(lab)}/captures`).then((r) => r.captures ?? []),
  stopCapture: (lab: string, id: string) => request<Capture>('POST', `${labPath(lab)}/captures/${enc(id)}/stop`),
  deleteCapture: (lab: string, id: string) => request<{ ok: boolean }>('DELETE', `${labPath(lab)}/captures/${enc(id)}`),
  setLinkImpair: (lab: string, link: string, imp: Impairment) =>
    request<ImpairResult>('PUT', `${labPath(lab)}/links/${enc(link)}/impair`, imp),
  importLab: (file: File | Blob) => request<ImportResult>('POST', '/api/labs/import', file),
  getSystem: (lab?: string) => request<SystemInfo>('GET', lab ? `/api/system?lab=${enc(lab)}` : '/api/system'),
}

/** pcap dosyasını indirme adresi. */
export const captureUrl = (lab: string, id: string): string => `${labPath(lab)}/captures/${enc(id)}/pcap`
/** Bağlantıdan canlı (chunked) pcap akışı adresi. */
export const pcapStreamUrl = (lab: string, link: string, maxSeconds?: number): string =>
  `${labPath(lab)}/links/${enc(link)}/pcap-stream${maxSeconds ? `?maxSeconds=${maxSeconds}` : ''}`
/** Canlı yakalama paket akışı WebSocket adresi. */
export const captureWsUrl = (lab: string, id: string): string => `${wsBase()}/ws/capture/${enc(lab)}/${enc(id)}`
/** Lab dışa aktarma (zip) adresi. */
export const exportLabUrl = (lab: string, disks = false): string => `${labPath(lab)}/export?disks=${disks ? 1 : 0}`
