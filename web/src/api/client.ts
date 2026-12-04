import type { DeviceType, Image, LabState, LabSummary, Topology } from './types'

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
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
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
}
