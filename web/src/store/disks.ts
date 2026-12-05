import { create } from 'zustand'

/** Disk bilgisi (kalıcı disk boyutu, snapshot sayısı) değişince artırılır; ilgili bileşenler yeniden okur. */
export const useDisks = create<{ version: number; bump: () => void }>((set) => ({
  version: 0,
  bump: () => set((s) => ({ version: s.version + 1 })),
}))
