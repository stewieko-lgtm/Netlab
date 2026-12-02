import { create } from 'zustand'

export type Theme = 'dark' | 'light'
const KEY = 'netlab-theme'

function readTheme(): Theme {
  try {
    const v = localStorage.getItem(KEY)
    if (v === 'light' || v === 'dark') return v
  } catch {
    /* depolama kapalı olabilir */
  }
  return 'dark'
}

function apply(t: Theme): void {
  document.documentElement.dataset.theme = t
}

interface UiState {
  theme: Theme
  toggleTheme: () => void
  /** Alt panel (Paket İzi / Konsol) — Adım 8'e kadar gizli. */
  bottomPanelOpen: boolean
  setBottomPanelOpen: (v: boolean) => void
  toast: { text: string; kind: 'error' | 'info' } | null
  showToast: (text: string, kind?: 'error' | 'info') => void
  clearToast: () => void
}

export const useUi = create<UiState>((set, get) => ({
  theme: readTheme(),
  toggleTheme: () => {
    const t: Theme = get().theme === 'dark' ? 'light' : 'dark'
    apply(t)
    try {
      localStorage.setItem(KEY, t)
    } catch {
      /* yok say */
    }
    set({ theme: t })
  },
  bottomPanelOpen: false,
  setBottomPanelOpen: (bottomPanelOpen) => set({ bottomPanelOpen }),
  toast: null,
  showToast: (text, kind = 'error') => set({ toast: { text, kind } }),
  clearToast: () => set({ toast: null }),
}))

export function initTheme(): void {
  apply(useUi.getState().theme)
}
