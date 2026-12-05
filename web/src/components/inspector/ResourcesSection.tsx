import { useEditor } from '../../store/editor'
import type { DeviceNode } from '../../model/flow'
import type { DeviceType } from '../../api/types'
import { formatGb, parseCpuLimit, ramBelowMin } from '../../model/resources'

/** VM kaynak alanları: CPU tavanı + RAM uyarısı (vCPU/RAM girişleri Inspector'da). */
export function ResourcesSection({ node, vt, locked }: { node: DeviceNode; vt?: DeviceType; locked: boolean }) {
  const updateNodeData = useEditor((s) => s.updateNodeData)
  const cfg = node.data.config
  const raw = cfg.cpuLimitPct ?? ''
  const { error } = parseCpuLimit(raw)
  const minRam = ramBelowMin(cfg, vt?.defaults)

  const onChange = (v: string) => {
    const next = { ...cfg }
    if (v.trim() === '') delete next.cpuLimitPct
    else next.cpuLimitPct = v
    updateNodeData(node.id, { config: next })
  }

  return (
    <>
      {minRam !== undefined && (
        <p
          role="alert"
          style={{ color: 'var(--warn)', background: 'var(--warn-bg)', fontSize: 12.5, padding: '6px 10px', borderRadius: 8, margin: '4px 0' }}
        >
          {`Bu şablon için önerilen en az ${formatGb(minRam)}; cihaz açılmayabilir.`}
        </p>
      )}
      <label className="field" title="100 = 1 çekirdek; cihaz bu kadar CPU'dan fazlasını kullanamaz">
        <span className="field-label">CPU tavanı (%)</span>
        <input
          type="number"
          min={10}
          max={6400}
          step={10}
          value={raw}
          placeholder="sınırsız"
          disabled={locked}
          aria-label="CPU tavanı (%)"
          onChange={(e) => onChange(e.target.value)}
        />
        {error ? (
          <span className="field-error" role="alert">
            {error}
          </span>
        ) : (
          <span className="field-hint">100 = 1 çekirdek; cihaz bu kadar CPU'dan fazlasını kullanamaz. Sunucuda cgroup v2 + Delegate gerekir.</span>
        )}
      </label>
      <p className="muted small">Değişiklikler düğümün bir sonraki başlatılışında geçerli olur.</p>
    </>
  )
}
