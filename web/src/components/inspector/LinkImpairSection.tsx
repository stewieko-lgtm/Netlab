import { useState } from 'react'
import { api, ApiError } from '../../api/client'
import { IMPAIR_LIMITS, IMPAIR_PRESETS, parseImpair, toInput, validateImpair, isImpaired, type ImpairField, type ImpairInput } from '../../model/impair'
import { useEditor } from '../../store/editor'

export interface LinkImpairSectionProps {
  labId: string
  linkId: string
}

export const IMPAIR_SECTION_ID = 'impair-section'
export const IMPAIR_FIRST_INPUT_ID = 'impair-delay'

const FIELDS: { key: ImpairField; label: string; id: string; step: number }[] = [
  { key: 'delayMs', label: 'Gecikme (ms)', id: IMPAIR_FIRST_INPUT_ID, step: 1 },
  { key: 'jitterMs', label: 'Jitter (ms)', id: 'impair-jitter', step: 1 },
  { key: 'lossPct', label: 'Kayıp (%)', id: 'impair-loss', step: 0.1 },
  { key: 'rateMbit', label: 'Hız (Mbit/s, 0 = sınırsız)', id: 'impair-rate', step: 1 },
]

/** Go hata metninde netem/eksik dosya geçiyorsa çekirdek modülü ipucu gösterilir. */
const NETEM_RE = /netem|no such file or directory/i

/** Bağlantı bozulma (gecikme/jitter/kayıp/hız) bölümü. Lab çalışırken de uygulanabilir. */
export function LinkImpairSection({ labId, linkId }: LinkImpairSectionProps) {
  const current = useEditor((s) => s.edges.find((e) => e.id === linkId)?.data?.impair)
  const running = useEditor((s) => s.runtime.status === 'running')
  const [inp, setInp] = useState<ImpairInput>(() => toInput(current))
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<{ text: string; error: boolean; warnings?: string[] } | null>(null)
  const errs = validateImpair(inp)
  const invalid = Object.keys(errs).length > 0

  const set = (k: ImpairField, v: string) => {
    setInp((p) => ({ ...p, [k]: v }))
    setMsg(null)
  }

  const apply = async () => {
    const imp = parseImpair(inp)
    if (!imp || busy) return
    setBusy(true)
    setMsg(null)
    try {
      const r = await api.setLinkImpair(labId, linkId, imp)
      // Sunucu zaten kaydetti: dirty tetiklenmez, yerel sürüm eşitlenir (sonraki kaydetme 409 almasın).
      useEditor.getState().setLinkImpair(linkId, isImpaired(imp) ? imp : undefined, { fromServer: true })
      useEditor.getState().bumpVersion(r.version)
      const lines: string[] = [isImpaired(imp) ? 'Bozma kaydedildi.' : 'Bozma kaldırıldı.']
      if (!r.applied) lines.push('Lab çalışmıyor — başlatıldığında uygulanır.')
      setMsg({ text: lines.join(' '), error: false, warnings: r.warnings ?? [] })
    } catch (e) {
      const text =
        e instanceof ApiError && e.status === 404
          ? 'Kablo sunucuda bulunamadı; önce laboratuvarı kaydedin.'
          : e instanceof Error
            ? e.message
            : 'Uygulanamadı.'
      setMsg({ text, error: true })
    } finally {
      setBusy(false)
    }
  }

  return (
    <section id={IMPAIR_SECTION_ID} className="cap-box" aria-label="Bağlantı bozma">
      <h3 className="section-title">Bağlantı bozma</h3>
      <div className="impair-presets" role="group" aria-label="Hazır ayarlar">
        {IMPAIR_PRESETS.map((p) => (
          <button key={p.id} type="button" className="btn" onClick={() => { setInp(toInput(p.value)); setMsg(null) }}>
            {p.label}
          </button>
        ))}
      </div>
      <div className="impair-grid">
        {FIELDS.map((f) => (
          <label key={f.key} className="field">
            <span className="field-label">{f.label}</span>
            <input
              id={f.id}
              type="number"
              inputMode="decimal"
              min={IMPAIR_LIMITS[f.key].min}
              max={IMPAIR_LIMITS[f.key].max}
              step={f.step}
              value={inp[f.key]}
              aria-label={f.label}
              aria-invalid={errs[f.key] ? true : undefined}
              onChange={(e) => set(f.key, e.target.value)}
            />
            {errs[f.key] && (
              <span className="field-error" role="alert">
                {errs[f.key]}
              </span>
            )}
          </label>
        ))}
      </div>
      <p className="muted small">
        Bozma kablonun her iki ucunun çıkışına uygulanır (simetrik); bu yüzden gidiş-dönüş gecikmesi (RTT) = 2 × gecikme olur.
        {!running && ' Lab çalışmıyorsa ayar kaydedilir, lab başlatılınca uygulanır.'}
      </p>
      <button type="button" className="btn btn-primary" disabled={invalid || busy} onClick={() => void apply()}>
        {busy ? 'Uygulanıyor…' : 'Uygula'}
      </button>
      {msg && (
        <p className={`impair-msg${msg.error ? ' field-error' : ' muted'}`} role={msg.error ? 'alert' : 'status'}>
          {msg.text}
        </p>
      )}
      {msg?.warnings && msg.warnings.length > 0 && (
        <ul className="impair-warnings small" style={{ color: 'var(--warn)', margin: '4px 0', paddingLeft: 18 }} role="status">
          {msg.warnings.map((w, i) => (
            <li key={i} title={w}>
              {NETEM_RE.test(w) ? 'Sunucu çekirdeğinde netem (sch_netem) yok — bkz. Sorun giderme' : w}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
