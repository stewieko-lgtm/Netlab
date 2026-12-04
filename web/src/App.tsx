import { useCallback, useEffect, useState } from 'react'
import { api, setUnauthorizedHandler } from './api/client'
import { Editor } from './components/Editor'
import { LabList } from './components/LabList'
import { ImagesPage } from './components/ImagesPage'
import { Login } from './components/Login'
import { useEditor } from './store/editor'
import { useUi } from './store/ui'

type Auth = 'loading' | 'login' | 'app'

/** "#/lab/<id>" -> id, aksi halde null. */
export function parseHash(h: string): string | null {
  const m = /^#\/lab\/([a-z0-9][a-z0-9-]{0,14})$/.exec(h)
  return m ? (m[1] ?? null) : null
}

export function isImagesHash(h: string): boolean {
  return h === '#/images'
}

function useHashImages(): boolean {
  const [on, setOn] = useState(() => isImagesHash(location.hash))
  useEffect(() => {
    const h = () => setOn(isImagesHash(location.hash))
    window.addEventListener('hashchange', h)
    return () => window.removeEventListener('hashchange', h)
  }, [])
  return on
}

function useHashLab(): [string | null, (id: string | null) => void] {
  const [id, setId] = useState(() => parseHash(location.hash))
  useEffect(() => {
    const h = () => setId(parseHash(location.hash))
    window.addEventListener('hashchange', h)
    return () => window.removeEventListener('hashchange', h)
  }, [])
  const go = useCallback((next: string | null) => {
    location.hash = next ? `#/lab/${next}` : '#/'
  }, [])
  return [id, go]
}

export function App() {
  const [auth, setAuth] = useState<Auth>('loading')
  const [labId, go] = useHashLab()
  const imagesPage = useHashImages()

  useEffect(() => {
    setUnauthorizedHandler(() => setAuth('login'))
    api
      .me()
      .then(() => setAuth('app'))
      .catch(() => setAuth('login'))
  }, [])

  useEffect(() => {
    if (auth !== 'app') return
    api
      .deviceTypes()
      .then((t) => useEditor.getState().setDeviceTypes(t))
      .catch(() => {})
  }, [auth])

  const logout = useCallback(() => {
    if (useEditor.getState().dirty && !window.confirm('Kaydedilmemiş değişiklikler var. Yine de çıkılsın mı?')) return
    api.logout().finally(() => {
      useEditor.getState().reset()
      setAuth('login')
    })
  }, [])

  const back = useCallback(() => {
    if (useEditor.getState().dirty && !window.confirm('Kaydedilmemiş değişiklikler var. Yine de çıkılsın mı?')) return
    go(null)
  }, [go])

  const toast = useUi((s) => s.toast)
  const clearToast = useUi((s) => s.clearToast)
  useEffect(() => {
    if (!toast) return
    const t = window.setTimeout(clearToast, 8000)
    return () => window.clearTimeout(t)
  }, [toast, clearToast])

  if (auth === 'loading') return <div className="center-note">Yükleniyor…</div>
  if (auth === 'login') return <Login onSuccess={() => setAuth('app')} />
  if (labId) return <Editor key={labId} labId={labId} onBack={back} onLogout={logout} />
  if (imagesPage) return <ImagesPage onBack={() => go(null)} onLogout={logout} />
  return (
    <>
      <LabList onOpen={(id) => go(id)} onLogout={logout} />
      <HomeToast />
    </>
  )
}

function HomeToast() {
  const toast = useUi((s) => s.toast)
  const clear = useUi((s) => s.clearToast)
  if (!toast) return null
  return (
    <div className={`banner toast ${toast.kind === 'error' ? 'banner-error' : 'banner-info'}`} role="alert">
      <span>{toast.text}</span>
      <button type="button" className="banner-close" onClick={clear} aria-label="Mesajı kapat">
        ×
      </button>
    </div>
  )
}
