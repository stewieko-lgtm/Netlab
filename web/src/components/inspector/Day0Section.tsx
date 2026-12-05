import { useEditor, isLocked } from '../../store/editor'
import { findVmType } from '../../model/vm'
import { day0MethodFor, day0MethodLabel } from '../../model/day0'
import { Day0Editor } from './Day0Editor'

export interface Day0SectionProps {
  nodeId: string
  disabled?: boolean
}

/** Düğümün açılış (day-0) yapılandırması bölümü. */
export function Day0Section({ nodeId, disabled }: Day0SectionProps) {
  const node = useEditor((s) => s.nodes.find((n) => n.id === nodeId))
  const vmMethod = useEditor((s) => (node?.data.kind === 'vm' ? findVmType(s.deviceTypes, node.data.template)?.day0Method : undefined))
  const locked = useEditor((s) => isLocked(s.runtime.status))
  const setNodeDay0 = useEditor((s) => s.setNodeDay0)
  if (!node) return null

  const kind = node.data.kind
  const method = day0MethodFor(kind, vmMethod)
  const readOnly = locked || !!disabled

  return (
    <details className="advanced day0-section">
      <summary>Başlangıç yapılandırması (day-0)</summary>
      {method === '' ? (
        <p className="muted small">
          {kind === 'vm' ? 'Bu şablon day-0 yapılandırmasını desteklemiyor.' : 'Bu cihaz türü için başlangıç yapılandırması yok.'}
        </p>
      ) : (
        <>
          <p className="muted small">Yöntem: <strong>{day0MethodLabel(method)}</strong></p>
          {locked && <p className="day0-note">Değişiklikler bir sonraki başlatmada uygulanır; düğümü yeniden başlatın.</p>}
          {kind === 'vm' && (
            <p className="muted small">Kalıcı diskli VM'ler day-0'ı yalnızca ilk açılışta uygular; uygulamak için diski sıfırlayın.</p>
          )}
          <Day0Editor
            key={nodeId}
            value={node.data.day0 ?? ''}
            readOnly={readOnly}
            kind={kind}
            template={node.data.template ?? ''}
            onCommit={(t) => setNodeDay0(nodeId, t)}
          />
        </>
      )}
    </details>
  )
}
