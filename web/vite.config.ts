import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import { fileURLToPath } from 'node:url'

// Derleme çıktısı Go binary'sine gömülen dizine yazılır (go:embed all:webdist).
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: fileURLToPath(new URL('../internal/api/webdist', import.meta.url)),
    emptyOutDir: true,
    sourcemap: false,
    // noVNC (core/util/browser.js) top-level await içerir; es2022 gerekir.
    target: 'es2022',
  },
  optimizeDeps: { rolldownOptions: { transform: { target: 'es2022' } } },
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/ws': { target: 'ws://127.0.0.1:8080', ws: true },
    },
  },
  test: { environment: 'node', include: ['src/**/*.test.ts'] },
})
