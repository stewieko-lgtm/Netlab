import { create } from 'zustand'
import { useUi } from '../../store/ui'

export interface LiveCapture {
  labId: string
  capId: string
  linkId: string
}

interface LiveState {
  live: LiveCapture | null
  /** Canlı yakalama sekmesini açar ve alt paneli gösterir. */
  watch: (c: LiveCapture) => void
  close: () => void
}

export const useLiveCapture = create<LiveState>((set) => ({
  live: null,
  watch: (live) => {
    set({ live })
    const ui = useUi.getState()
    ui.setBottomTab('capture')
    ui.setBottomPanelOpen(true)
  },
  close: () => {
    set({ live: null })
    if (useUi.getState().bottomTab === 'capture') useUi.getState().setBottomTab('trace')
  },
}))
