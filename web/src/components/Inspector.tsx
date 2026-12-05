import { useEditor, isLocked, nodeIfaceLabel } from '../store/editor'
import { findVmType, MGMT_IF } from '../model/vm'
import { validID } from '../model/ids'
import { ipFieldAllowed, usedInterfaces } from '../model/rules'
import { validateGateway, validateIfaceIP, validateSubnet } from '../model/ipv4'
import type { CableEdge, DeviceNode } from '../model/flow'
import { openConsoleFor, openWebUi } from '../actions'
import { consoleKinds, hasConsole, WEB_HINT, WEB_HTTPS_NOTE } from '../model/console'
import { useState } from 'react'
import { useUi } from '../store/ui'
import { DeviceIcon } from './DeviceIcons'
import { AnnotationInspector } from './annotations/AnnotationInspector'
import { NodeRuntimeSection } from './inspector/NodeRuntimeSection'
import { Day0Section } from './inspector/Day0Section'
import { LinkImpairSection } from './inspector/LinkImpairSection'
import { ResetDisksButton } from './topbar/ResetDisksButton'
import { CaptureSection } from './inspector/CaptureSection'
import { ResourcesSection } from './inspector/ResourcesSection'

const KIND_LABEL = { pc: 'Bilgisayar', router: 'Yönlendirici', switch: 'Anahtar', internet: 'İnternet', vm: 'Sanal makine' } as const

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
  const vt = useEditor((s) => (node.data.kind === 'vm' ? findVmType(s.deviceTypes, node.data.template) : undefined))
  const realMgmtIp = useEditor((s) => s.runtime.mgmt?.hosts?.[node.id] ?? '')
  const catalogLoaded = useEditor((s) => s.deviceTypes.length > 0)
  const nodeStatus = useEditor((s) => s.runtime.nodes[node.id])
  const labId = useEditor((s) => s.meta?.id)
  const [webBusy, setWebBusy] = useState(false)
  const [webMsg, setWebMsg] = useState<{ text: string; error: boolean } | null>(null)
  const d = node.data
  const kinds = consoleKinds(d.kind, vt)
  const canConsole = d.kind === 'vm' ? running || nodeStatus === 'queued' || nodeStatus === 'booting' || nodeStatus === 'running' : running
  const webReady = running && !!realMgmtIp
  const openWeb = async () => {
    setWebBusy(true)
    setWebMsg(null)
    try {
      const scheme = await openWebUi(node.id)
      if (scheme === 'https') setWebMsg({ text: WEB_HTTPS_NOTE, error: false })
    } catch (e) {
      setWebMsg({ text: e instanceof Error ? e.message : 'Web arayüzü açılamadı.', error: true })
    } finally {
      setWebBusy(false)
    }
  }
  const used = usedInterfaces(edges, node.id)

  let nameErr: string | null = null
  if (!validID(d.name)) nameErr = 'Küçük harf, rakam ve "-" kullanın; en fazla 15 karakter.'
  else if (nodes.some((n) => n.id !== node.id && n.data.name === d.name)) nameErr = 'Bu ad başka bir cihazda kullanılıyor.'

  // Arayüz -> karşı uç özeti
  const deviceTypes = useEditor((s) => s.deviceTypes)
  const lbl = (id: string, iface: string) => nodeIfaceLabel({ nodes, deviceTypes }, id, iface)
  const peer = (iface: string): string | null => {
    for (const e of edges) {
      if (e.source === node.id && e.data?.aIf === iface) return `${nodes.find((n) => n.id === e.target)?.data.name} / ${lbl(e.target, e.data.bIf)}`
      if (e.target === node.id && e.data?.bIf === iface) return `${nodes.find((n) => n.id === e.source)?.data.name} / ${lbl(e.source, e.data.aIf)}`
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
          <DeviceIcon kind={d.kind} icon={vt?.icon} size={36} />
        </span>
        <div>
          <div className="inspector-title">{d.name || node.id}</div>
          <div className="muted small">{d.kind === 'vm' && vt ? `${vt.vendor ?? ''} ${vt.label}`.trim() : KIND_LABEL[d.kind]}</div>
        </div>
      </div>

      {hasConsole(d.kind) && (
        <div className="console-open">
          {kinds.length > 1 ? (
            <>
              <button type="button" className="btn btn-block" disabled={!canConsole} onClick={() => openConsoleFor(node.id, 'serial')} aria-label="Seri konsol">
                ⌨ Seri konsol
              </button>
              <button type="button" className="btn btn-block" disabled={!canConsole} onClick={() => openConsoleFor(node.id, 'vnc')} aria-label="Grafik konsol">
                🖥 Grafik konsol
              </button>
            </>
          ) : (
            <button type="button" className="btn btn-block" disabled={!canConsole} onClick={() => openConsoleFor(node.id, kinds[0])} aria-label="Konsol">
              {kinds[0] === 'vnc' ? '🖥 Grafik konsol' : '⌨ Konsol'}
            </button>
          )}
          {!canConsole && <p className="muted small">Konsol için lab çalışıyor olmalı.</p>}
        </div>
      )}

      {d.kind === 'vm' && (vt?.webPort ?? 0) > 0 && (
        <div className="console-open">
          <button type="button" className="btn btn-block" disabled={!webReady || webBusy} onClick={() => void openWeb()} aria-label="Web arayüzünü aç">
            🌐 Web arayüzünü aç
          </button>
          {!webReady && <p className="muted small">{WEB_HINT}</p>}
          {webMsg && (
            <p className={webMsg.error ? 'field-error' : 'muted small'} role={webMsg.error ? 'alert' : 'status'}>
              {webMsg.text}
            </p>
          )}
        </div>
      )}

      {labId && <NodeRuntimeSection labId={labId} nodeId={node.id} />}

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

      {d.kind === 'vm' && (
        <>
          {catalogLoaded && (!vt || vt.available === false) && (
            <p className="vm-warn" role="alert">
              {!vt
                ? `"${d.template ?? ''}" şablonu katalogda yok; bu cihaz başlatılamaz.`
                : 'Bu şablon için imaj yüklenmemiş; lab başlatılamaz. İmajlar sayfasından yükleyin.'}
            </p>
          )}
          <Field label="Şablon">
            <input type="text" value={vt ? `${vt.vendor ?? ''} ${vt.label}`.trim() : (d.template ?? '')} readOnly aria-label="Şablon" />
          </Field>
          <Field label="İmaj sürümü">
            <select
              value={d.image ?? ''}
              disabled={locked}
              aria-label="İmaj sürümü"
              onChange={(e) => updateNodeData(node.id, { image: e.target.value || undefined })}
            >
              <option value="">En yeni</option>
              {d.image && !vt?.images?.some((im) => im.id === d.image) && <option value={d.image}>{d.image} (bulunamadı)</option>}
              {(vt?.images ?? []).map((im) => (
                <option key={im.id} value={im.id}>
                  {im.version || im.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label="vCPU">
            <input
              type="number"
              min={1}
              step={1}
              value={d.config.cpus ?? ''}
              placeholder={vt?.defaults?.cpus ? String(vt.defaults.cpus) : 'varsayılan'}
              disabled={locked}
              aria-label="vCPU"
              onChange={(e) => setConfig(node.id, 'cpus', e.target.value)}
            />
          </Field>
          <Field label="RAM (MB)">
            <input
              type="number"
              min={256}
              step={256}
              value={d.config.ramMb ?? ''}
              placeholder={vt?.defaults?.ramMb ? String(vt.defaults.ramMb) : 'varsayılan'}
              disabled={locked}
              aria-label="RAM (MB)"
              onChange={(e) => setConfig(node.id, 'ramMb', e.target.value)}
            />
          </Field>
          <ResourcesSection node={node} vt={vt} locked={locked} />
          {(vt?.consoles?.length ?? 0) > 1 && (
            <Field label="Konsol türü">
              <select value={d.config.console ?? ''} disabled={locked} aria-label="Konsol türü" onChange={(e) => setConfig(node.id, 'console', e.target.value)}>
                <option value="">Varsayılan{vt?.defaults?.console ? ` (${vt.defaults.console})` : ''}</option>
                {vt?.consoles?.map((c) => (
                  <option key={c} value={c}>
                    {c}
                  </option>
                ))}
              </select>
            </Field>
          )}
          {vt?.mgmt && (
            <Field label="Yönetim IP" hint="Boşsa otomatik atanır.">
              {running && realMgmtIp ? (
                <input type="text" value={realMgmtIp} readOnly aria-label="Yönetim IP (gerçek)" />
              ) : (
                <input
                  type="text"
                  value={d.config.mgmtIp ?? ''}
                  placeholder="otomatik"
                  disabled={locked}
                  spellCheck={false}
                  autoComplete="off"
                  aria-label="Yönetim IP"
                  onChange={(e) => setConfig(node.id, 'mgmtIp', e.target.value)}
                />
              )}
            </Field>
          )}
          {vt && (vt.loginNote || vt.bootNote || vt.requiresKvm) && (
            <div className="vm-note">
              {vt.loginNote && <span>{vt.loginNote}</span>}
              {vt.bootNote && <span>{vt.bootNote}</span>}
              {vt.requiresKvm && <span>KVM + iç içe sanallaştırma gerekir.</span>}
            </div>
          )}
          <p className="muted small">
            {used.size}/{d.interfaces.filter((i) => i.name !== MGMT_IF).length} port bağlı.
          </p>
        </>
      )}

      {d.kind === 'switch' && (
        <p className="muted small">
          {used.size}/{d.interfaces.length} port bağlı. Anahtar katman 2 çalışır; IP gerekmez.
        </p>
      )}

      {d.kind !== 'switch' && d.kind !== 'internet' && <Day0Section nodeId={node.id} disabled={locked} />}

      <details className="advanced">
        <summary>Gelişmiş</summary>
        {d.kind !== 'switch' && d.kind !== 'internet' && d.kind !== 'vm' ? (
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
  const labId = useEditor((s) => s.meta?.id ?? '')
  const aLbl = useEditor((s) => nodeIfaceLabel(s, edge.source, edge.data?.aIf ?? ''))
  const bLbl = useEditor((s) => nodeIfaceLabel(s, edge.target, edge.data?.bIf ?? ''))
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
          {a} / {aLbl}
        </dd>
        <dt>B ucu</dt>
        <dd>
          {b} / {bLbl}
        </dd>
      </dl>
      {labId && (
        <>
          <LinkImpairSection key={`imp-${edge.id}`} labId={labId} linkId={edge.id} />
          <CaptureSection key={`cap-${edge.id}`} labId={labId} linkId={edge.id} />
        </>
      )}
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
  const annotation = useEditor((s) => s.annotations.find((a) => a.id === s.selectedAnnotation))
  const node = selNodes.length === 1 && selEdges.length === 0 ? selNodes[0] : undefined
  const edge = selEdges.length === 1 && selNodes.length === 0 ? selEdges[0] : undefined

  const labStatus = useEditor((s) => s.runtime.status)
  const hasMeta = useEditor((s) => !!s.meta)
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
      {annotation && selNodes.length === 0 && selEdges.length === 0 ? (
        <AnnotationInspector key={annotation.id} annotation={annotation} />
      ) : node ? (
        <NodeInspector key={node.id} node={node} edges={edges} locked={locked} />
      ) : edge ? (
        <EdgeInspector key={edge.id} edge={edge} locked={locked} />
      ) : (
        <div className="empty-note">
          <p>Bir cihaz, kablo ya da not seçin.</p>
          <p className="muted small">
            {nodes.length} cihaz · {edges.length} kablo
          </p>
          <p className="muted small">Kablo çekmek için cihazın sağındaki noktadan başka bir cihaza sürükleyin.</p>
          <ResetDisksButton variant="panel" disabled={!hasMeta || (labStatus !== 'stopped' && labStatus !== 'pending' && labStatus !== 'error')} />
        </div>
      )}
      </div>
    </aside>
  )
}
