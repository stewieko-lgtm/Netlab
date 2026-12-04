import type { ApiInterface, DeviceType } from '../api/types'

/** Sürükle-bırak yükü: yeni MIME JSON {kind, template?}; eski MIME yalnızca kind metni. */
export const DND_MIME = 'application/x-netlab-device'
export const DND_MIME_LEGACY = 'application/x-netlab-kind'

export interface DndPayload {
  kind: string
  template?: string
}

export function encodeDnd(p: DndPayload): string {
  return JSON.stringify(p.template ? { kind: p.kind, template: p.template } : { kind: p.kind })
}

/** Yeni MIME (JSON) öncelikli; yoksa eski MIME (düz kind). Geçersizse null. */
export function parseDnd(get: (mime: string) => string): DndPayload | null {
  const raw = get(DND_MIME)
  if (raw) {
    try {
      const v: unknown = JSON.parse(raw)
      if (v && typeof v === 'object' && typeof (v as DndPayload).kind === 'string' && (v as DndPayload).kind) {
        const t = (v as DndPayload).template
        return { kind: (v as DndPayload).kind, template: typeof t === 'string' && t ? t : undefined }
      }
    } catch {
      /* eski biçime düş */
    }
  }
  const legacy = get(DND_MIME_LEGACY)
  return legacy ? { kind: legacy } : null
}

/** Katalogdaki vm şablonu. */
export function findVmType(types: DeviceType[], template: string | undefined): DeviceType | undefined {
  if (!template) return undefined
  return types.find((d) => d.kind === 'vm' && d.template === template)
}

/** defaultInterfaces hem düz ad hem {name} olabilir. */
export function ifaceList(dt: DeviceType): ApiInterface[] {
  return dt.defaultInterfaces.map((i) => (typeof i === 'string' ? { name: i } : { ...i }))
}

/** Arayüz adının görünen etiketi (ge-0-0-0 -> ge-0/0/0); etiket yoksa ad. */
export function ifaceLabel(labels: Record<string, string> | undefined, name: string): string {
  return labels?.[name] || name
}

/** Yönetim arayüzü kullanıcı kablolamasında listelenmez. */
export const MGMT_IF = 'mgmt0'

const KNOWN_PREFIX: Record<string, string> = {
  'vjunos-switch': 'vjsw',
  'vjunos-router': 'vjr',
  vsrx: 'vsrx',
  'cisco-ise': 'ise',
}

/** Ad öneki: bilinen şablon eşlemesi; yoksa label'dan küçük harf alfanümerik ilk 6 karakter. */
export function vmNamePrefix(template: string, label?: string): string {
  const known = KNOWN_PREFIX[template]
  if (known) return known
  const g = (label || template).toLowerCase().replace(/[^a-z0-9]/g, '').slice(0, 6)
  return g || 'vm'
}

/** Kartın alt yazısı: "4 vCPU · 5 GB". */
export function vmSpecText(dt: DeviceType): string {
  const c = dt.defaults?.cpus
  const r = dt.defaults?.ramMb
  const parts: string[] = []
  if (c) parts.push(`${c} vCPU`)
  if (r) parts.push(r >= 1024 ? `${Math.round((r / 1024) * 10) / 10} GB` : `${r} MB`)
  return parts.join(' · ')
}
