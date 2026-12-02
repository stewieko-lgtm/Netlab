import type { DragEvent } from 'react'
import type { DeviceType, Kind } from '../api/types'
import { useEditor, isLocked, fallbackInterfaces } from '../store/editor'
import { DeviceIcon } from './DeviceIcons'

export const DND_MIME = 'application/x-netlab-kind'

const DESC: Record<Kind, string> = {
  pc: 'Uç kullanıcı cihazı (ping, traceroute)',
  router: 'Ağlar arası IP yönlendirme',
  switch: 'Katman 2 anahtarlama',
  internet: 'Dış dünyaya NAT çıkışı',
}

const LABEL: Record<Kind, string> = { pc: 'Bilgisayar', router: 'Yönlendirici', switch: 'Anahtar', internet: 'İnternet' }

interface Props {
  onAdd: (kind: Kind) => void
}

export function Palette({ onAdd }: Props) {
  const types = useEditor((s) => s.deviceTypes)
  const locked = useEditor((s) => isLocked(s.runtime.status))
  const list: Pick<DeviceType, 'kind' | 'label'>[] =
    types.length > 0
      ? types
      : (['pc', 'router', 'switch', 'internet'] as Kind[]).map((kind) => ({ kind, label: LABEL[kind], defaultInterfaces: fallbackInterfaces(kind) }))

  const onDragStart = (e: DragEvent, kind: Kind) => {
    e.dataTransfer.setData(DND_MIME, kind)
    e.dataTransfer.effectAllowed = 'copy'
  }

  return (
    <aside className="palette" aria-label="Cihaz paleti">
      <h2 className="panel-title">Cihazlar</h2>
      <p className="muted small">Tuvale sürükleyin ya da tıklayın.</p>
      <div className="palette-list">
        {list.map((d) => (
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
              <span className="pcard-desc">{DESC[d.kind]}</span>
            </span>
          </button>
        ))}
      </div>
    </aside>
  )
}
