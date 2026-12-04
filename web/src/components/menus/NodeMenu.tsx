export interface NodeMenuProps {
  nodeId: string
  /** Ekran koordinatları (clientX/clientY). */
  x: number
  y: number
  onClose: () => void
}

/** Düğüm bağlam menüsü (şimdilik içeriksiz). */
export function NodeMenu(props: NodeMenuProps) {
  void props
  return null
}
