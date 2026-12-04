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
  /** Alt panel (Paket İzi / Konsol): açık (içerik görünür) ya da katlı (yalnız sekme çubuğu). */
  bottomPanelOpen: boolean
  setBottomPanelOpen: (v: boolean) => void
  bottomHeight: number
  setBottomHeight: (h: number) => void
  /** Etkin alt panel sekmesi: 'trace' ya da konsol anahtarı. */
  bottomTab: string
  setBottomTab: (t: string) => void
  consoles: ConsoleTab[]
  /** Düğüm için konsol sekmesi açar (varsa ona geçer) ve paneli açar. */
  openConsole: (nodeId: string, name: string, type?: 'serial' | 'vnc') => void
  closeConsole: (key: string) => void
  clearConsoles: () => void
  /** Dar ekranda sağ panel (alt sayfa) açık mı. */
  inspectorOpen: boolean
  setInspectorOpen: (v: boolean) => void
  toast: { text: string; kind: 'error' | 'info' } | null
  showToast: (text: string, kind?: 'error' | 'info') => void
  clearToast: () => void
}

export interface ConsoleTab {
  key: string
  nodeId: string
  name: string
  type: 'serial' | 'vnc'
}

const HKEY = 'netlab-bottom-h'
export const BOTTOM_MIN = 120
/** Dar ekran kırılımı (global.css'teki 760px ile aynı). */
export const NARROW_PX = 760
export function isNarrow(): boolean {
  return window.innerWidth <= NARROW_PX
}
function readHeight(): number {
  try {
    const v = Number(localStorage.getItem(HKEY))
    if (v >= BOTTOM_MIN && v <= 2000) return v
  } catch {
    /* yok say */
  }
  return 280
}

let consoleSeq = 0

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
  // Dar ekranda alt sayfa ile alt panel aynı anda açık olmaz (tuvale yer kalsın).
  setBottomPanelOpen: (bottomPanelOpen) => set(bottomPanelOpen && isNarrow() ? { bottomPanelOpen, inspectorOpen: false } : { bottomPanelOpen }),
  bottomHeight: readHeight(),
  setBottomHeight: (h) => {
    const bottomHeight = Math.max(BOTTOM_MIN, Math.round(h))
    try {
      localStorage.setItem(HKEY, String(bottomHeight))
    } catch {
      /* yok say */
    }
    set({ bottomHeight })
  },
  bottomTab: 'trace',
  setBottomTab: (bottomTab) => set({ bottomTab }),
  consoles: [],
  openConsole: (nodeId, name, type = 'serial') => {
    const ex = get().consoles.find((c) => c.nodeId === nodeId && c.type === type)
    if (ex) {
      set({ bottomTab: ex.key, bottomPanelOpen: true, ...(isNarrow() ? { inspectorOpen: false } : {}) })
      return
    }
    const key = `console-${++consoleSeq}`
    set((s) => ({ consoles: [...s.consoles, { key, nodeId, name, type }], bottomTab: key, bottomPanelOpen: true, ...(isNarrow() ? { inspectorOpen: false } : {}) }))
  },
  closeConsole: (key) =>
    set((s) => ({
      consoles: s.consoles.filter((c) => c.key !== key),
      bottomTab: s.bottomTab === key ? 'trace' : s.bottomTab,
    })),
  clearConsoles: () => set({ consoles: [], bottomTab: 'trace' }),
  inspectorOpen: false,
  setInspectorOpen: (inspectorOpen) => set(inspectorOpen && isNarrow() ? { inspectorOpen, bottomPanelOpen: false } : { inspectorOpen }),
  toast: null,
  showToast: (text, kind = 'error') => set({ toast: { text, kind } }),
  clearToast: () => set({ toast: null }),
}))

export function initTheme(): void {
  apply(useUi.getState().theme)
}
