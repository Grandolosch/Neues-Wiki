import { defineConfig } from 'vite'

// Das Ergebnis landet im Go-Programm, siehe internal/web/assets.go.
export default defineConfig({
  base: '/-/dateien/',
  build: {
    outDir: '../internal/web/dist',
    emptyOutDir: true,
    manifest: 'manifest.json',
    rollupOptions: { input: 'src/main.tsx' },
  },
})
