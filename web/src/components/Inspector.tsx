import { useEditor, isLocked } from '../store/editor'
import { validID } from '../model/ids'
import { ipFieldAllowed, usedInterfaces } from '../model/rules'
import { validateGateway, validateIfaceIP, validateSubnet } from '../model/ipv4'
import type { CableEdge, DeviceNode } from '../model/flow'
import { hasConsole, openConsoleFor } from '../actions'
import { useUi } from '../store/ui'
import { DeviceIcon } from './DeviceIcons'

const KIND_LABEL = { pc: 'Bilgisayar', router: 'Yönlendirici', switch: 'Anahtar', internet: 'İnternet' } as const

function Field(props: { label: string; error?: string | null; hint?: string; children: React.ReactNode }) {
  return (
    <label className="field">
      <span className="field-label">{props.label}</span>
      {props.children}
      {props.error ? (
        <span className="field-error" role="alert">
          {props.error}
        </span>
      ) : props.hint ? (
        <span className="field-hint">{props.hint}</span>
      ) : null}
    </label>
  )
}

function NodeInspector({ node, edges, locked }: { node: DeviceNode; edges: CableEdge[]; locked: boolean }) {
  const updateNodeData = useEditor((s) => s.updateNodeData)
  const setInterfaceIP = useEditor((s) => s.setInterfaceIP)
  const setConfig = useEditor((s) => s.setConfig)
  const removeNode = useEditor((s) => s.removeNode)
  const nodes = useEditor((s) => s.nodes)
  const running = useEditor((s) => s.runtime.status === 'running')
  const defaultImage = useEditor((s) => s.deviceTypes.find((d) => d.kind === node.data.kind)?.defaultImage ?? '')
  const d = node.data
  const used = usedInterfaces(edges, node.id)

  let nameErr: string | null = null
  if (!validID(d.name)) nameErr = 'Küçük harf, rakam ve "-" kullanın; en fazla 15 karakter.'
  else if (nodes.some((n) => n.id !== node.id && n.data.name === d.name)) nameErr = 'Bu ad başka bir cihazda kullanılıyor.'

  // Arayüz -> karşı uç özeti
  const peer = (iface: string): string | null => {
    for (const e of edges) {
      if (e.source === node.id && e.data?.aIf === iface) return `${nodes.find((n) => n.id === e.target)?.data.name} / ${e.data.bIf}`
      if (e.target === node.id && e.data?.bIf === iface) return `${nodes.find((n) => n.id === e.source)?.data.name} / ${e.data.aIf}`
    }
    return null
  }

  // Bağlı ya da IP girilmiş arayüzler açık; boşlar katlanır.
  const renderIface = (i: (typeof d.interfaces)[number]) => {
    const err = validateIfaceIP(i.ipv4 ?? '')
    const p = peer(i.name)
    return (
      <Field key={i.name} label={`${i.name}${p ? ` → ${p}` : ''}`} error={err}>
        <input
          type="text"
          className={used.has(i.name) ? 'is-linked' : ''}
          value={i.ipv4 ?? ''}
          placeholder="boş"
          disabled={locked}
          spellCheck={false}
          autoComplete="off"
          aria-label={`${i.name} IPv4`}
          aria-invalid={err ? true : undefined}
          onChange={(e) => setInterfaceIP(node.id, i.name, e.target.value)}
        />
      </Field>
    )
  }
  const usedIfaces = d.interfaces.filter((i) => used.has(i.name) || i.ipv4)
  const emptyIfaces = d.interfaces.filter((i) => !used.has(i.name) && !i.ipv4)

  return (
    <div className="inspector-body">
      <div className={`inspector-head kind-${d.kind}`}>
        <span className="inspector-icon">
          <DeviceIcon kind={d.kind} size={36} />
        </span>
        <div>
          <div className="inspector-title">{d.name || node.id}</div>
          <div className="muted small">{KIND_LABEL[d.kind]}</div>
        </div>
      </div>

      {hasConsole(d.kind) && (
        <div className="console-open">
          <button type="button" className="btn btn-block" disabled={!running} onClick={() => openConsoleFor(node.id)} aria-label="Konsol">
            ⌨ Konsol
          </button>
          {!running && <p className="muted small">Konsol için lab çalışıyor olmalı.</p>}
        </div>
      )}

      <Field label="Ad" error={nameErr}>
        <input
          type="text"
          value={d.name}
          maxLength={15}
          disabled={locked}
          aria-label="Cihaz adı"
          aria-invalid={nameErr ? true : undefined}
          onChange={(e) => updateNodeData(node.id, { name: e.target.value })}
        />
      </Field>

      {ipFieldAllowed(d.kind) && (
        <>
          <h3 className="section-title">Arayüzler (IPv4)</h3>
          <p className="muted small">Boş bırakın, "dhcp" yazın ya da CIDR girin (10.1.1.10/24).</p>
          <div className="iface-list">
            {usedIfaces.map(renderIface)}
          </div>
          {emptyIfaces.length > 0 && (
            <details className="advanced empty-ifaces">
              <summary>+{emptyIfaces.length} boş arayüz</summary>
              <div className="iface-list">{emptyIfaces.map(renderIface)}</div>
            </details>
          )}
          <Field label="Varsayılan ağ geçidi" error={validateGateway(d.config.gateway ?? '')}>
            <input
              type="text"
              value={d.config.gateway ?? ''}
              placeholder="ör. 10.1.1.1"
              disabled={locked}
              spellCheck={false}
              autoComplete="off"
              aria-label="Varsayılan ağ geçidi"
              onChange={(e) => setConfig(node.id, 'gateway', e.target.value)}
            />
          </Field>
        </>
      )}

      {d.kind === 'internet' && (
        <Field
          label="Alt ağ"
          error={validateSubnet(d.config.subnet ?? '')}
          hint="Boşsa 10.255.0.0/24 kullanılır; ağ geçidi ilk adres (.1) olur."
        >
          <input
            type="text"
            value={d.config.subnet ?? ''}
            placeholder="10.255.0.0/24"
            disabled={locked}
            spellCheck={false}
            autoComplete="off"
            aria-label="Alt ağ"
            onChange={(e) => setConfig(node.id, 'subnet', e.target.value)}
          />
        </Field>
      )}

      {d.kind === 'switch' && (
        <p className="muted small">
          {used.size}/{d.interfaces.length} port bağlı. Anahtar katman 2 çalışır; IP gerekmez.
        </p>
      )}

      <details className="advanced">
        <summary>Gelişmiş</summary>
        {d.kind !== 'switch' && d.kind !== 'internet' ? (
          <Field label="İmaj" hint="Boşsa türün varsayılan imajı kullanılır.">
            <input
              type="text"
              value={d.image ?? ''}
              placeholder={defaultImage || 'varsayılan'}
              disabled={locked}
              spellCheck={false}
              autoComplete="off"
              aria-label="İmaj"
              onChange={(e) => updateNodeData(node.id, { image: e.target.value || undefined })}
            />
          </Field>
        ) : (
          <p className="muted small">Bu tür için imaj ayarı yok.</p>
        )}
        <p className="muted small">Kimlik: {node.id}</p>
      </details>

      <button type="button" className="btn btn-danger" disabled={locked} onClick={() => removeNode(node.id)} aria-label="Cihazı sil">
        Cihazı sil
      </button>
    </div>
  )
}

function EdgeInspector({ edge, locked }: { edge: CableEdge; locked: boolean }) {
  const nodes = useEditor((s) => s.nodes)
  const removeEdge = useEditor((s) => s.removeEdge)
  const a = nodes.find((n) => n.id === edge.source)?.data.name ?? edge.source
  const b = nodes.find((n) => n.id === edge.target)?.data.name ?? edge.target
  return (
    <div className="inspector-body">
      <div className="inspector-head">
        <div>
          <div className="inspector-title">Kablo {edge.id}</div>
          <div className="muted small">Ethernet bağlantısı</div>
        </div>
      </div>
      <dl className="edge-info">
        <dt>A ucu</dt>
        <dd>
          {a} / {edge.data?.aIf}
        </dd>
        <dt>B ucu</dt>
        <dd>
          {b} / {edge.data?.bIf}
        </dd>
      </dl>
      <button type="button" className="btn btn-danger" disabled={locked} onClick={() => removeEdge(edge.id)} aria-label="Kabloyu sil">
        Kabloyu sil
      </button>
    </div>
  )
}

export function Inspector() {
  const nodes = useEditor((s) => s.nodes)
  const edges = useEditor((s) => s.edges)
  const locked = useEditor((s) => isLocked(s.runtime.status))
  const selNodes = nodes.filter((n) => n.selected)
  const selEdges = edges.filter((e) => e.selected)
  const node = selNodes.length === 1 && selEdges.length === 0 ? selNodes[0] : undefined
  const edge = selEdges.length === 1 && selNodes.length === 0 ? selEdges[0] : undefined

  const open = useUi((s) => s.inspectorOpen)
  const setOpen = useUi((s) => s.setInspectorOpen)

  return (
    <aside className={`inspector${open ? ' is-open' : ''}`} aria-label="Özellikler">
      <div className="panel-head">
        <h2 className="panel-title">Özellikler</h2>
        {/* Yalnızca dar ekranda görünür: alt sayfayı aç/kapat. */}
        <button type="button" className="sheet-toggle" aria-expanded={open} aria-label={open ? 'Özellikleri katla' : 'Özellikleri aç'} onClick={() => setOpen(!open)}>
          {open ? '▾' : '▴'}
        </button>
      </div>
      {locked && <span className="readonly-tag">Çalışırken salt okunur</span>}
      <div className="inspector-scroll">
      {node ? (
        <NodeInspector key={node.id} node={node} edges={edges} locked={locked} />
      ) : edge ? (
        <EdgeInspector key={edge.id} edge={edge} locked={locked} />
      ) : (
        <div className="empty-note">
          <p>Bir cihaz ya da kablo seçin.</p>
          <p className="muted small">
            {nodes.length} cihaz · {edges.length} kablo
          </p>
          <p className="muted small">Kablo çekmek için cihazın sağındaki noktadan başka bir cihaza sürükleyin.</p>
        </div>
      )}
      </div>
    </aside>
  )
}
