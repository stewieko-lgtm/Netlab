import { useState, type FormEvent } from 'react'
import { api, ApiError } from '../api/client'

export function Login({ onSuccess }: { onSuccess: () => void }) {
  const [pw, setPw] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErr('')
    try {
      await api.login(pw)
      setPw('')
      onSuccess()
    } catch (x) {
      if (x instanceof ApiError && x.status === 429) setErr('Çok fazla deneme. Bir dakika sonra tekrar deneyin.')
      else if (x instanceof ApiError && x.status === 401) setErr('Parola yanlış.')
      else setErr(x instanceof Error ? x.message : 'Giriş yapılamadı.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="login-wrap">
      <form className="login-card" onSubmit={submit}>
        <div className="brand brand-large">
          <Logo size={40} />
          <span>NetLab</span>
        </div>
        <p className="muted">Ağ emülatörüne giriş yapın.</p>
        <label className="field">
          <span className="field-label">Parola</span>
          <input
            type="password"
            value={pw}
            onChange={(e) => setPw(e.target.value)}
            autoFocus
            autoComplete="current-password"
            aria-label="Parola"
          />
        </label>
        {err && (
          <p className="field-error" role="alert">
            {err}
          </p>
        )}
        <button type="submit" className="btn btn-primary btn-block" disabled={busy || pw === ''} aria-label="Giriş yap">
          Giriş yap
        </button>
      </form>
    </main>
  )
}

export function Logo({ size = 28 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 32 32" aria-hidden="true" focusable="false">
      <rect width="32" height="32" rx="8" fill="var(--accent)" />
      <g stroke="#fff" strokeWidth="2" strokeLinecap="round" fill="none">
        <path d="M9 22 L16 10 L23 22" />
        <path d="M9 22 H23" />
      </g>
      <g fill="#fff">
        <circle cx="9" cy="22" r="2.6" />
        <circle cx="16" cy="10" r="2.6" />
        <circle cx="23" cy="22" r="2.6" />
      </g>
    </svg>
  )
}
