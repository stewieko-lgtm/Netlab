import { useCallback, useEffect, useState } from 'react'
import { api } from '../api/client'
import type { LabSummary } from '../api/types'
import { useUi } from '../store/ui'
import { Logo } from './Login'
import { Modal } from './Modal'
import { StatusPill, ThemeButton } from './TopBar'

const fmt = new Intl.DateTimeFormat('tr-TR', { dateStyle: 'medium', timeStyle: 'short' })

function when(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '—' : fmt.format(d)
}

export function LabList({ onOpen, onLogout }: { onOpen: (id: string) => void; onLogout: () => void }) {
  const [labs, setLabs] = useState<LabSummary[] | null>(null)
  const [error, setError] = useState('')
  const [toDelete, setToDelete] = useState<LabSummary | null>(null)
  const showToast = useUi((s) => s.showToast)

  const refresh = useCallback(() => {
    api
      .listLabs()
      .then((l) => {
        setLabs(l)
        setError('')
      })
      .catch((e: unknown) => setError(e instanceof Error ? e.message : 'Liste alınamadı.'))
  }, [])
  useEffect(refresh, [refresh])

  const create = async () => {
    try {
      const t = await api.createLab({ name: 'Yeni lab', nodes: [], links: [] })
      onOpen(t.id)
    } catch (e) {
      showToast(e instanceof Error ? e.message : 'Lab oluşturulamadı.')
    }
  }

  const doDelete = async () => {
    if (!toDelete) return
    try {
      await api.deleteLab(toDelete.id)
      setToDelete(null)
      refresh()
    } catch (e) {
      setToDelete(null)
      showToast(e instanceof Error ? e.message : 'Lab silinemedi.')
      refresh()
    }
  }

  return (
    <div className="home">
      <header className="topbar">
        <div className="brand">
          <Logo />
          <span>NetLab</span>
        </div>
        <div className="spacer" />
        <button type="button" className="btn" onClick={() => { location.hash = '#/images' }} aria-label="İmajlar">
          İmajlar
        </button>
        <ThemeButton />
        <button type="button" className="btn" onClick={onLogout} aria-label="Çıkış yap">
          Çıkış
        </button>
      </header>
      <main className="home-main">
        <div className="home-head">
          <h1>Laboratuvarlar</h1>
          <button type="button" className="btn btn-primary" onClick={() => void create()} aria-label="Yeni lab">
            + Yeni lab
          </button>
        </div>
        {error && (
          <p className="field-error" role="alert">
            {error}
          </p>
        )}
        {labs && labs.length === 0 && (
          <div className="empty-big">
            <p>Henüz bir lab yok.</p>
            <p className="muted">"Yeni lab" ile ilk topolojinizi çizmeye başlayın.</p>
          </div>
        )}
        <div className="lab-grid">
          {labs?.map((l) => {
            const busy = l.status === 'running' || l.status === 'deploying'
            return (
              <article key={l.id} className="lab-card" data-lab-id={l.id}>
                <div className="lab-card-head">
                  <h2 title={l.name}>{l.name || l.id}</h2>
                  <StatusPill status={l.status} />
                </div>
                <p className="muted small">Son güncelleme: {when(l.updatedAt)}</p>
                <p className="muted small">Kimlik: {l.id}</p>
                <div className="lab-card-actions">
                  <button type="button" className="btn btn-primary" onClick={() => onOpen(l.id)} aria-label={`${l.name || l.id} labını aç`}>
                    Aç
                  </button>
                  <button
                    type="button"
                    className="btn btn-danger"
                    disabled={busy}
                    onClick={() => setToDelete(l)}
                    aria-label={`${l.name || l.id} labını sil`}
                    title={busy ? 'Çalışan lab silinemez; önce durdurun.' : undefined}
                  >
                    Sil
                  </button>
                </div>
                {busy && <p className="muted small">Çalışan lab silinemez; önce durdurun.</p>}
              </article>
            )
          })}
        </div>
      </main>
      {toDelete && (
        <Modal title="Lab silinsin mi?" onClose={() => setToDelete(null)}>
          <p>
            "{toDelete.name || toDelete.id}" kalıcı olarak silinecek. Bu işlem geri alınamaz.
          </p>
          <div className="modal-actions">
            <button type="button" className="btn" onClick={() => setToDelete(null)} aria-label="Vazgeç">
              Vazgeç
            </button>
            <button type="button" className="btn btn-danger" onClick={() => void doDelete()} aria-label="Sil">
              Sil
            </button>
          </div>
        </Modal>
      )}
    </div>
  )
}
