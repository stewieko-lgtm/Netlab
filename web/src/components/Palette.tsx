import { useState, type DragEvent } from 'react'
import type { DeviceType, Kind } from '../api/types'
import { useEditor, isLocked } from '../store/editor'
import { DND_MIME, DND_MIME_LEGACY, encodeDnd, vmSpecText } from '../model/vm'
import { DeviceIcon } from './DeviceIcons'

export { DND_MIME, DND_MIME_LEGACY }

const DESC: Record<Exclude<Kind, 'vm'>, string> = {
  pc: 'Uç kullanıcı cihazı (ping, traceroute)',
  router: 'Ağlar arası IP yönlendirme',
  switch: 'Katman 2 anahtarlama',
  internet: 'Dış dünyaya NAT çıkışı',
}

const LABEL: Record<Exclude<Kind, 'vm'>, string> = { pc: 'Bilgisayar', router: 'Yönlendirici', switch: 'Anahtar', internet: 'İnternet' }
const BASE_KINDS: Exclude<Kind, 'vm'>[] = ['pc', 'router', 'switch', 'internet']

export const INACTIVE_HINT = 'İmaj yüklenmemiş — İmajlar sayfasından yükleyin'

interface Props {
  onAdd: (kind: Kind, template?: string) => void
}

/** Arama: label ya da vendor içinde (büyük/küçük harf duyarsız). */
export function matchesQuery(d: Pick<DeviceType, 'label' | 'vendor' | 'model'>, q: string): boolean {
  const s = q.trim().toLowerCase()
  if (!s) return true
  return [d.label, d.vendor, d.model].some((x) => (x ?? '').toLowerCase().includes(s))
}

export function Palette({ onAdd }: Props) {
  const types = useEditor((s) => s.deviceTypes)
  const locked = useEditor((s) => isLocked(s.runtime.status))
  const [query, setQuery] = useState('')
  const [closed, setClosed] = useState<Record<string, boolean>>({})

  const base: Pick<DeviceType, 'kind' | 'label' | 'vendor'>[] = BASE_KINDS.map((kind) => ({
    kind,
    label: types.find((t) => t.kind === kind)?.label ?? LABEL[kind],
  }))
  const vms = types.filter((d) => d.kind === 'vm' && d.template && matchesQuery(d, query))
  const baseShown = base.filter((d) => matchesQuery(d, query))
  const groups = new Map<string, DeviceType[]>()
  for (const d of vms) {
    const v = d.vendor || 'Diğer'
    groups.set(v, [...(groups.get(v) ?? []), d])
  }
  const searching = query.trim() !== ''

  const onDragStart = (e: DragEvent, kind: Kind, template?: string) => {
    e.dataTransfer.setData(DND_MIME, encodeDnd({ kind, template }))
    e.dataTransfer.effectAllowed = 'copy'
  }

  return (
    <aside className="palette" aria-label="Cihaz paleti">
      <h2 className="panel-title">Cihazlar</h2>
      <p className="muted small">Tuvale sürükleyin ya da tıklayın.</p>
      <input
        type="search"
        className="palette-search"
        value={query}
        placeholder="Cihaz ara…"
        aria-label="Cihaz ara"
        spellCheck={false}
        autoComplete="off"
        onChange={(e) => setQuery(e.target.value)}
      />
      {baseShown.length > 0 && (
        <>
          <h3 className="palette-group-title">Temel</h3>
          <div className="palette-list">
            {baseShown.map((d) => (
              <button
                key={d.kind}
                type="button"
                className={`pcard kind-${d.kind}`}
                draggable={!locked}
                disabled={locked}
                onDragStart={(e) => onDragStart(e, d.kind)}
                onClick={() => onAdd(d.kind)}
                aria-label={`${d.label} ekle`}
                data-kind={d.kind}
              >
                <span className="pcard-icon">
                  <DeviceIcon kind={d.kind} size={40} />
                </span>
                <span className="pcard-text">
                  <span className="pcard-name">{d.label}</span>
                  <span className="pcard-desc">{DESC[d.kind as Exclude<Kind, 'vm'>]}</span>
                </span>
              </button>
            ))}
          </div>
        </>
      )}
      {[...groups.entries()].map(([vendor, list]) => {
        const open = searching || !closed[vendor]
        return (
          <section key={vendor} className="palette-group" data-vendor={vendor}>
            <button
              type="button"
              className="palette-group-head"
              aria-expanded={open}
              onClick={() => setClosed((c) => ({ ...c, [vendor]: open }))}
            >
              <span aria-hidden="true">{open ? '▾' : '▸'}</span> {vendor}
              <span className="muted small"> ({list.length})</span>
            </button>
            {open && (
              <div className="palette-list">
                {list.map((d) => {
                  const active = d.available === true
                  const tpl = d.template
                  return (
                    <div key={tpl} className={`pcard-wrap${active ? '' : ' is-inactive'}`}>
                      <button
                        type="button"
                        className={`pcard kind-vm${active ? '' : ' is-inactive'}`}
                        draggable={active && !locked}
                        disabled={locked}
                        aria-disabled={!active}
                        title={active ? d.label : INACTIVE_HINT}
                        onDragStart={(e) => (active ? onDragStart(e, 'vm', tpl) : e.preventDefault())}
                        onClick={() => active && onAdd('vm', tpl)}
                        aria-label={`${d.label} ekle`}
                        data-kind="vm"
                        data-template={tpl}
                      >
                        <span className="pcard-icon">
                          <DeviceIcon kind="vm" icon={d.icon} size={40} />
                        </span>
                        <span className="pcard-text">
                          <span className="pcard-name">{d.label}</span>
                          <span className="pcard-desc">{vmSpecText(d)}</span>
                        </span>
                      </button>
                      {!active && (
                        <a className="pcard-link" href="#/images" title={INACTIVE_HINT}>
                          İmaj yükle
                        </a>
                      )}
                    </div>
                  )
                })}
              </div>
            )}
          </section>
        )
      })}
      {searching && baseShown.length === 0 && groups.size === 0 && <p className="muted small">Eşleşen cihaz yok.</p>}
    </aside>
  )
}
