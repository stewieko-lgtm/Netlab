import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type MouseEvent as ReactMouseEvent } from 'react'
import {
  Background,
  BackgroundVariant,
  ConnectionMode,
  Controls,
  MiniMap,
  Panel,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  type Connection,
  type FinalConnectionState,
  type IsValidConnection,
  type Node,
  type NodeChange,
} from '@xyflow/react'
import { api, ApiError } from '../api/client'
import { EventsClient } from '../api/events'
import type { AnnotationKind, Kind, WsMessage } from '../api/types'
import { saveLab } from '../actions'
import { annChangeToPatch, annotationsToNodes, splitChanges } from '../model/annotations'
import { canConnect } from '../model/rules'
import { isLocked, useEditor } from '../store/editor'
import { useTrace } from '../store/trace'
import { clearTrace, ingestTrace } from '../trace/engine'
import { freePosition } from '../model/place'
import { isNarrow, useUi } from '../store/ui'
import { Banners } from './Banners'
import { AnnotationNodeComponent } from './annotations/AnnotationNode'
import { AnnotationToolbar } from './annotations/AnnotationToolbar'
import { BottomPanel } from './BottomPanel'
import { CableEdgeComponent } from './CableEdge'
import { ConnectDialog } from './ConnectDialog'
import type { DeviceNode } from '../model/flow'
import { DeviceNodeComponent, NODE_CENTER } from './DeviceNode'
import { Inspector } from './Inspector'
import { useLiveCapture } from './capture/liveStore'
import { EdgeMenu } from './menus/EdgeMenu'
import { NodeMenu } from './menus/NodeMenu'
import { PacketLayer } from './PacketLayer'
import { DND_MIME, DND_MIME_LEGACY, Palette } from './Palette'
import { parseDnd } from '../model/vm'
import { TopBar } from './TopBar'

const nodeTypes = { device: DeviceNodeComponent, annotation: AnnotationNodeComponent }
const edgeTypes = { cable: CableEdgeComponent }
const KIND_COLOR: Record<Kind, string> = { pc: '#4c9aff', router: '#ff9f43', switch: '#3ddc97', internet: '#a78bfa', vm: '#2fb3a5' }

function handleMessage(labId: string, m: WsMessage): void {
  const ed = useEditor.getState()
  switch (m.kind) {
    case 'state':
      ed.applyLabState(m.state)
      break
    case 'lab':
      ed.setLabStatus(m.event.status, m.event.message)
      // Uyarılar yalnızca durum belgesinde bulunur.
      api.state(labId).then((s) => useEditor.getState().applyLabState(s)).catch(() => {})
      break
    case 'node':
      if (m.event.nodeId) ed.setNodeStatus(m.event.nodeId, m.event.status, m.event.queuePos)
      break
    case 'trace':
      ingestTrace(m.event, ed.runtime.status === 'running')
      break
    case 'tracestatus': {
      const ev = m.event as { linkId?: string; error?: string } | null
      if (ev?.linkId) useTrace.getState().setLinkError(ev.linkId, ev.error ?? '')
      break
    }
    default:
      break
  }
}

function EditorInner({ labId, onBack, onLogout }: { labId: string; onBack: () => void; onLogout: () => void }) {
  const nodes = useEditor((s) => s.nodes)
  const edges = useEditor((s) => s.edges)
  const annotations = useEditor((s) => s.annotations)
  const selectedAnn = useEditor((s) => s.selectedAnnotation)
  const onDeviceChanges = useEditor((s) => s.onNodesChange)
  const onEdgesChange = useEditor((s) => s.onEdgesChange)
  const addNode = useEditor((s) => s.addNode)
  const locked = useEditor((s) => isLocked(s.runtime.status))
  const dirty = useEditor((s) => s.dirty)
  const theme = useUi((s) => s.theme)
  const showToast = useUi((s) => s.showToast)
  const status = useEditor((s) => s.runtime.status)
  const flowNodes = useMemo<Node[]>(() => [...nodes, ...annotationsToNodes(annotations, selectedAnn)], [nodes, annotations, selectedAnn])
  // Not düğümlerinin değişiklikleri (taşıma, boyut, seçim, silme) not store'una yönlenir; kilitten etkilenmez.
  const onNodesChange = useCallback(
    (changes: NodeChange[]) => {
      const { device, ann } = splitChanges(changes)
      if (device.length) onDeviceChanges(device as NodeChange<DeviceNode>[])
      const st = useEditor.getState()
      for (const c of ann) {
        const r = annChangeToPatch(c)
        if (!r) continue
        if ('patch' in r) st.updateAnnotation(r.id, r.patch)
        else if ('remove' in r) st.removeAnnotation(r.id)
        else if (r.select) st.selectAnnotation(r.id)
        else if (useEditor.getState().selectedAnnotation === r.id) st.selectAnnotation(null)
      }
    },
    [onDeviceChanges],
  )
  const { screenToFlowPosition, fitView } = useReactFlow()
  const wrapRef = useRef<HTMLDivElement>(null)
  // fitView kimliği değişebilir; yükleme efektini tetiklemesin diye ref'te tutulur.
  const fitRef = useRef(fitView)
  fitRef.current = fitView
  // Kullanıcı görünümü elle değiştirmediği sürece tuval boyutu değişince topoloji yeniden sığdırılır.
  const autoFit = useRef(true)
  const refit = useCallback((animate: boolean) => {
    void fitRef.current({ maxZoom: 1, minZoom: isNarrow() ? 0.5 : 0.2, padding: isNarrow() ? 0.08 : 0.2, duration: animate ? 250 : 0 })
  }, [])
  const [pending, setPending] = useState<{ source: string; target: string } | null>(null)
  const [menu, setMenu] = useState<{ kind: 'node' | 'edge'; id: string; x: number; y: number } | null>(null)
  const [loadError, setLoadError] = useState('')
  const [loading, setLoading] = useState(true)

  const load = useCallback(() => {
    setLoading(true)
    return api
      .getLab(labId)
      .then((t) => {
        useEditor.getState().load(t)
        setLoadError('')
        // Yüklenen topolojiyi görünüme sığdır (yeni cihaz eklenince görünüm kaymasın diye yalnızca burada).
        autoFit.current = true
        if (t.nodes.length > 0) requestAnimationFrame(() => refit(false))
      })
      .catch((e: unknown) => {
        if (e instanceof ApiError && e.status === 401) return
        setLoadError(e instanceof ApiError && e.status === 404 ? 'Lab bulunamadı.' : e instanceof Error ? e.message : 'Lab yüklenemedi.')
      })
      .finally(() => setLoading(false))
  }, [labId, refit])

  useEffect(() => {
    void load()
    clearTrace()
    const ws = new EventsClient(labId, { onMessage: (m) => handleMessage(labId, m) })
    return () => {
      ws.close()
      useEditor.getState().reset()
      useUi.getState().clearConsoles()
      useLiveCapture.getState().close()
      clearTrace()
    }
  }, [labId, load])

  // Alt panel/sayfa açılıp kapanınca ya da pencere boyutu değişince tuval yeniden sığdırılır.
  useEffect(() => {
    const el = wrapRef.current
    if (!el) return
    let timer: number | undefined
    let last = ''
    const ro = new ResizeObserver(() => {
      const r = el.getBoundingClientRect()
      const sig = `${Math.round(r.width)}x${Math.round(r.height)}`
      if (sig === last || r.width < 50 || r.height < 50) return
      const first = last === ''
      last = sig
      if (first || !autoFit.current) return
      window.clearTimeout(timer)
      timer = window.setTimeout(() => {
        if (useEditor.getState().nodes.length > 0) refit(true)
      }, 80)
    })
    ro.observe(el)
    return () => {
      ro.disconnect()
      window.clearTimeout(timer)
    }
  }, [refit])

  // Yeni çalıştırmada eski iz olayları temizlenir.
  useEffect(() => {
    if (status === 'deploying') clearTrace()
  }, [status])

  // Ctrl/Cmd+S ve kaydedilmemiş değişiklikte sayfadan ayrılma uyarısı.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault()
        void saveLab()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  useEffect(() => {
    if (!dirty) return
    const h = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', h)
    return () => window.removeEventListener('beforeunload', h)
  }, [dirty])

  const isValidConnection: IsValidConnection = useCallback((c) => {
    const s = useEditor.getState()
    return canConnect(s.nodes, s.edges, c.source, c.target).ok
  }, [])

  const closeMenu = useCallback(() => setMenu(null), [])
  const onNodeContextMenu = useCallback((e: ReactMouseEvent, n: { id: string }) => {
    e.preventDefault()
    setMenu({ kind: 'node', id: n.id, x: e.clientX, y: e.clientY })
  }, [])
  const onEdgeContextMenu = useCallback((e: ReactMouseEvent, ed: { id: string }) => {
    e.preventDefault()
    setMenu({ kind: 'edge', id: ed.id, x: e.clientX, y: e.clientY })
  }, [])

  const onConnect = useCallback((c: Connection) => setPending({ source: c.source, target: c.target }), [])

  const onConnectEnd = useCallback(
    (_: unknown, st: FinalConnectionState) => {
      if (st.isValid === false && st.fromNode && st.toNode) {
        const s = useEditor.getState()
        const r = canConnect(s.nodes, s.edges, st.fromNode.id, st.toNode.id)
        if (!r.ok) showToast(r.reason)
      }
    },
    [showToast],
  )

  const onDragOver = (e: DragEvent) => {
    if (e.dataTransfer.types.includes(DND_MIME) || e.dataTransfer.types.includes(DND_MIME_LEGACY)) {
      e.preventDefault()
      e.dataTransfer.dropEffect = locked ? 'none' : 'copy'
    }
  }
  const onDrop = (e: DragEvent) => {
    const dnd = parseDnd((m) => e.dataTransfer.getData(m))
    if (!dnd || loading || !['pc', 'router', 'switch', 'internet', 'vm'].includes(dnd.kind)) return
    e.preventDefault()
    const p = screenToFlowPosition({ x: e.clientX, y: e.clientY })
    addNode(dnd.kind as Kind, { x: p.x - NODE_CENTER.x, y: p.y - NODE_CENTER.y }, dnd.template)
  }
  const addAtCenter = (kind: Kind, template?: string) => {
    if (loading) return
    const r = wrapRef.current?.getBoundingClientRect()
    if (!r) return
    const p = screenToFlowPosition({ x: r.left + r.width / 2, y: r.top + r.height / 2 })
    // Aynı noktaya art arda eklenen cihazlar üst üste binmesin.
    const pos = freePosition(useEditor.getState().nodes.map((n) => n.position), { x: p.x - NODE_CENTER.x, y: p.y - NODE_CENTER.y })
    addNode(kind, pos, template)
  }

  const addAnnotationAtCenter = (kind: AnnotationKind) => {
    if (loading) return
    const r = wrapRef.current?.getBoundingClientRect()
    if (!r) return
    const p = screenToFlowPosition({ x: r.left + r.width / 2, y: r.top + r.height / 2 })
    const size = kind === 'text' ? { w: 180, h: 60 } : kind === 'rect' ? { w: 240, h: 160 } : { w: 220, h: 150 }
    // Art arda eklenenler tam üst üste binmesin.
    const n = useEditor.getState().annotations.length % 6
    const id = useEditor.getState().addAnnotation({
      kind,
      x: Math.round(p.x - size.w / 2) + n * 20,
      y: Math.round(p.y - size.h / 2) + n * 20,
      ...size,
      ...(kind === 'text' ? {} : { opacity: 0.25, color: '#4c9aff' }),
      text: kind === 'text' ? 'Not' : '',
    })
    useEditor.getState().selectAnnotation(id)
  }

  if (loadError) {
    return (
      <div className="center-note">
        <p className="field-error">{loadError}</p>
        <button type="button" className="btn" onClick={onBack} aria-label="Laboratuvar listesine dön">
          Laboratuvarlara dön
        </button>
      </div>
    )
  }

  return (
    <div className="editor">
      <TopBar onBack={onBack} onLogout={onLogout} />
      <Banners onReload={() => void load()} />
      <div className="editor-main">
        <Palette onAdd={addAtCenter} />
        <div className="canvas-wrap" ref={wrapRef} onDragOver={onDragOver} onDrop={onDrop} data-testid="canvas">
          {loading && <div className="loading">Yükleniyor…</div>}
          <ReactFlow
            nodes={flowNodes}
            edges={edges}
            nodeTypes={nodeTypes}
            edgeTypes={edgeTypes}
            onNodesChange={onNodesChange}
            onEdgesChange={onEdgesChange}
            onConnect={onConnect}
            onNodeContextMenu={onNodeContextMenu}
            onEdgeContextMenu={onEdgeContextMenu}
            onPaneClick={closeMenu}
            onConnectEnd={onConnectEnd}
            isValidConnection={isValidConnection}
            connectionMode={ConnectionMode.Loose}
            nodesConnectable={!locked}
            // Kilitliyken cihaz silme store'da süzülür; not silme yine çalışır.
            deleteKeyCode={['Delete', 'Backspace']}
            colorMode={theme}
            minZoom={0.2}
            maxZoom={2}
            snapToGrid
            snapGrid={[10, 10]}
            selectNodesOnDrag={false}
            connectionRadius={30}
            // event yalnızca kullanıcı etkileşiminde doludur (fitView/zoom düğmeleri null verir).
            onMoveStart={(e) => {
              if (e) {
                autoFit.current = false
                closeMenu()
              }
            }}
            aria-label="Topoloji tuvali"
          >
            <Background variant={BackgroundVariant.Dots} gap={22} size={1.6} />
            <Controls
              showInteractive={false}
              aria-label="Yakınlaştırma denetimleri"
              onZoomIn={() => {
                autoFit.current = false
              }}
              onZoomOut={() => {
                autoFit.current = false
              }}
              onFitView={() => {
                autoFit.current = true
                refit(true)
              }}
            />
            <AnnotationToolbar onAdd={addAnnotationAtCenter} />
            <PacketLayer />
            <MiniMap position="top-right" pannable zoomable ariaLabel="Mini harita" nodeColor={(n) => KIND_COLOR[(n.data as { kind: Kind }).kind] ?? '#888'} />
            {locked && (
              <Panel position="top-center">
                <div className="lock-hint" role="status">
                  Düzenlemek için durdurun
                </div>
              </Panel>
            )}
            {nodes.length === 0 && !loading && (
              <Panel position="top-center" className="empty-hint">
                <div>Soldaki paletten cihazları buraya sürükleyin.</div>
              </Panel>
            )}
          </ReactFlow>
        </div>
        <Inspector />
      </div>
      <BottomPanel labId={labId} />
      {menu?.kind === 'node' && <NodeMenu nodeId={menu.id} x={menu.x} y={menu.y} onClose={closeMenu} />}
      {menu?.kind === 'edge' && <EdgeMenu edgeId={menu.id} x={menu.x} y={menu.y} onClose={closeMenu} />}
      {pending && <ConnectDialog source={pending.source} target={pending.target} onClose={() => setPending(null)} />}
    </div>
  )
}

export function Editor(props: { labId: string; onBack: () => void; onLogout: () => void }) {
  return (
    <ReactFlowProvider>
      <EditorInner {...props} />
    </ReactFlowProvider>
  )
}
