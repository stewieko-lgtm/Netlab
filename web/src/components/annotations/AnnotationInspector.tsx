import type { Annotation } from '../../api/types'
import { ANN_COLORS, ANN_DEFAULT_COLOR } from '../../model/annotations'
import { useEditor } from '../../store/editor'

const KIND_LABEL = { text: 'Metin notu', rect: 'Dikdörtgen alan', ellipse: 'Elips alan' } as const

export function AnnotationInspector({ annotation: a }: { annotation: Annotation }) {
  const update = useEditor((s) => s.updateAnnotation)
  const remove = useEditor((s) => s.removeAnnotation)
  const all = useEditor((s) => s.annotations)
  const color = a.color ?? ANN_DEFAULT_COLOR
  const zs = all.map((x) => x.z ?? 0)
  return (
    <div className="inspector-body" data-testid="annotation-inspector">
      <div className="inspector-head">
        <div>
          <div className="inspector-title">{KIND_LABEL[a.kind]}</div>
          <div className="muted small">Çalışırken de düzenlenebilir</div>
        </div>
      </div>
      <label className="field">
        <span className="field-label">{a.kind === 'text' ? 'Metin' : 'Başlık'}</span>
        <textarea className="ann-input" rows={3} maxLength={2000} value={a.text ?? ''} onChange={(e) => update(a.id, { text: e.target.value })} />
      </label>
      <div className="field">
        <span className="field-label">Renk</span>
        <div className="ann-swatches">
          {ANN_COLORS.map((c) => (
            <button
              key={c}
              type="button"
              className={`ann-swatch${c === color ? ' is-on' : ''}`}
              style={{ background: c }}
              aria-label={`Renk ${c}`}
              aria-pressed={c === color}
              onClick={() => update(a.id, { color: c })}
            />
          ))}
          <input type="color" className="ann-color-input" value={/^#[0-9a-f]{6}$/i.test(color) ? color : ANN_DEFAULT_COLOR} aria-label="Özel renk" onChange={(e) => update(a.id, { color: e.target.value })} />
        </div>
      </div>
      <label className="field">
        <span className="field-label">Opaklık ({Math.round((a.opacity ?? 1) * 100)}%)</span>
        <input type="range" min={0.05} max={1} step={0.05} value={a.opacity ?? 1} aria-label="Opaklık" onChange={(e) => update(a.id, { opacity: Number(e.target.value) })} />
      </label>
      <label className="field">
        <span className="field-label">Yazı boyutu</span>
        <input
          type="number"
          className="ann-input"
          min={8}
          max={96}
          placeholder="Varsayılan"
          value={a.fontSize || ''}
          onChange={(e) => {
            const n = Math.round(Number(e.target.value))
            update(a.id, { fontSize: e.target.value === '' ? 0 : Math.min(96, Math.max(8, n)) })
          }}
        />
      </label>
      <div className="ann-actions">
        <button type="button" className="btn" onClick={() => update(a.id, { z: Math.max(...zs) + 1 })}>
          Öne getir
        </button>
        <button type="button" className="btn" onClick={() => update(a.id, { z: Math.min(...zs) - 1 })}>
          Arkaya gönder
        </button>
      </div>
      <button type="button" className="btn btn-danger" onClick={() => remove(a.id)} aria-label="Notu sil">
        Sil
      </button>
    </div>
  )
}
