import { useMemo, useState } from 'react'
import { freeInterfaces } from '../model/rules'
import { findVmType, ifaceLabel } from '../model/vm'
import { useEditor } from '../store/editor'
import { Modal } from './Modal'

interface Props {
  source: string
  target: string
  onClose: () => void
}

export function ConnectDialog({ source, target, onClose }: Props) {
  const nodes = useEditor((s) => s.nodes)
  const edges = useEditor((s) => s.edges)
  const addLink = useEditor((s) => s.addLink)
  const a = nodes.find((n) => n.id === source)
  const b = nodes.find((n) => n.id === target)
  const deviceTypes = useEditor((s) => s.deviceTypes)
  const labelsOf = (n: typeof a) => (n?.data.kind === 'vm' ? findVmType(deviceTypes, n.data.template)?.interfaceLabels : undefined)
  const freeA = useMemo(() => (a ? freeInterfaces(a, edges) : []), [a, edges])
  const freeB = useMemo(() => (b ? freeInterfaces(b, edges) : []), [b, edges])
  const [ifA, setIfA] = useState(freeA[0] ?? '')
  const [ifB, setIfB] = useState(freeB[0] ?? '')
  const [error, setError] = useState('')

  if (!a || !b) return null
  const noFree = freeA.length === 0 || freeB.length === 0

  const submit = () => {
    const err = addLink({ nodeId: source, iface: ifA }, { nodeId: target, iface: ifB })
    if (err) setError(err)
    else onClose()
  }

  const field = (label: string, name: string, free: string[], value: string, set: (v: string) => void, labels?: Record<string, string>) => (
    <label className="field">
      <span className="field-label">{label}</span>
      {free.length === 0 ? (
        <span className="field-error">"{name}" üzerinde boş arayüz yok.</span>
      ) : (
        <select value={value} onChange={(e) => set(e.target.value)} aria-label={`${name} arayüzü`}>
          {free.map((f) => (
            <option key={f} value={f}>
              {ifaceLabel(labels, f)}
            </option>
          ))}
        </select>
      )}
    </label>
  )

  return (
    <Modal title="Kablo bağla" onClose={onClose}>
      <p className="muted">Her iki uç için boşta olan bir arayüz seçin.</p>
      <div className="connect-grid">
        {field(`${a.data.name} (A ucu)`, a.data.name, freeA, ifA, setIfA, labelsOf(a))}
        <span className="connect-arrow" aria-hidden="true">
          ↔
        </span>
        {field(`${b.data.name} (B ucu)`, b.data.name, freeB, ifB, setIfB, labelsOf(b))}
      </div>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <div className="modal-actions">
        <button type="button" className="btn" onClick={onClose} aria-label="Vazgeç">
          Vazgeç
        </button>
        <button type="button" className="btn btn-primary" onClick={submit} disabled={noFree} aria-label="Tamam">
          Tamam
        </button>
      </div>
    </Modal>
  )
}
