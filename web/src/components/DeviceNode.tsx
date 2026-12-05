import { memo } from 'react'
import { Handle, Position, useConnection, type NodeProps } from '@xyflow/react'
import type { Status } from '../api/types'
import type { DeviceNode as DeviceNodeT } from '../model/flow'
import { usedInterfaces } from '../model/rules'
import { useEditor } from '../store/editor'
import { findVmType } from '../model/vm'
import { openConsoleFor } from '../actions'
import { DeviceIcon } from './DeviceIcons'

export const NODE_WIDTH = 124
export const ICON_BOX = 68
/** Kablo uçlarının bağlandığı noktanın düğüm içindeki konumu (ikon merkezi). */
export const NODE_CENTER = { x: NODE_WIDTH / 2, y: ICON_BOX / 2 }

const STATUS_TEXT: Record<Status, string> = {
  pending: 'Bekliyor',
  deploying: 'Kuruluyor',
  queued: 'Sırada',
  booting: 'Açılıyor…',
  running: 'Çalışıyor',
  error: 'Hata',
  stopped: 'Durdu',
}

function summary(d: DeviceNodeT['data'], linked: number, vmLabel?: string): string {
  switch (d.kind) {
    case 'pc':
    case 'router': {
      const ips = d.interfaces.filter((i) => i.ipv4)
      if (ips.length === 0) return 'IP atanmadı'
      const first = ips[0]
      const more = ips.length > 1 ? ` +${ips.length - 1}` : ''
      return `${first?.name} ${first?.ipv4}${more}`
    }
    case 'switch':
      return `${linked}/${d.interfaces.length} bağlantı`
    case 'internet':
      return d.config.subnet || 'NAT · 10.255.0.0/24'
    case 'vm':
      return vmLabel || d.template || 'VM'
  }
}

function DeviceNodeView({ id, data, selected }: NodeProps<DeviceNodeT>) {
  const status = useEditor((s) => s.runtime.nodes[id] ?? (s.runtime.status === 'deploying' ? 'deploying' : 'stopped'))
  const queuePos = useEditor((s) => s.runtime.queuePos[id])
  const linked = useEditor((s) => usedInterfaces(s.edges, id).size)
  const vt = useEditor((s) => (data.kind === 'vm' ? findVmType(s.deviceTypes, data.template) : undefined))
  const sub = summary(data, linked, vt?.label)
  const conn = useConnection()
  const connecting = conn.inProgress
  const statusText = status === 'queued' && queuePos !== undefined ? `Sırada (${queuePos})` : STATUS_TEXT[status]

  return (
    <div className={`dnode kind-${data.kind} status-${status}${selected ? ' is-selected' : ''}`} style={{ width: NODE_WIDTH }} onDoubleClick={() => openConsoleFor(id)}>
      <div className="dnode-icon" style={{ width: ICON_BOX, height: ICON_BOX }}>
        <DeviceIcon kind={data.kind} icon={vt?.icon} size={56} />
        <span className="dnode-badge" role="img" aria-label={statusText} title={statusText} />
        {/* Bağlantı başlatma noktası (sürükle). */}
        <Handle id="out" type="source" position={Position.Right} className="dnode-port" aria-label={`${data.name} kablo bağla`} />
      </div>
      <div className="dnode-name">{data.name}</div>
      <div className="dnode-sub" title={sub}>
        {sub}
      </div>
      {/* Bırakma hedefi: yalnızca kablo sürüklenirken tüm düğümü kaplar. */}
      <Handle
        id="in"
        type="target"
        position={Position.Left}
        className="dnode-drop"
        style={{ pointerEvents: connecting ? 'all' : 'none' }}
      />
    </div>
  )
}

export const DeviceNodeComponent = memo(DeviceNodeView)
