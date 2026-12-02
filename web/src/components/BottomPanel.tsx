import { useState } from 'react'

type Tab = 'trace' | 'console'

/**
 * Adım 8'in alt paneli için iskelet: sekme başlıkları ve katlanabilir çerçeve.
 * İçerik (paket izi tablosu, xterm konsolu) Adım 8'de eklenir; şimdilik editörde render edilmez.
 */
export function BottomPanel({ onClose }: { onClose: () => void }) {
  const [tab, setTab] = useState<Tab>('trace')
  return (
    <section className="bottom-panel" aria-label="Alt panel">
      <div className="bottom-tabs" role="tablist">
        <button type="button" role="tab" aria-selected={tab === 'trace'} className="bottom-tab" onClick={() => setTab('trace')}>
          Paket İzi
        </button>
        <button type="button" role="tab" aria-selected={tab === 'console'} className="bottom-tab" onClick={() => setTab('console')}>
          Konsol
        </button>
        <button type="button" className="bottom-close" aria-label="Alt paneli kapat" onClick={onClose}>
          ×
        </button>
      </div>
      <div className="bottom-content" role="tabpanel" />
    </section>
  )
}
