import { copyFileSync } from 'node:fs'
import { defineConfig } from 'vite'

const here = new URL('.', import.meta.url).pathname
const out = here + '../../internal/web/dist/obsidian'

// Baut die Erweiterung für Obsidian. Sie steckt wie die Oberfläche im
// Go-Programm und lässt sich dort herunterladen, siehe internal/web/sync.go.
export default defineConfig({
  publicDir: false,
  build: {
    outDir: out,
    emptyOutDir: true,
    target: 'es2022',
    lib: { entry: here + 'main.ts', formats: ['cjs'], fileName: () => 'main.js' },
    rollupOptions: { external: ['obsidian'], output: { exports: 'default' } },
  },
  plugins: [
    {
      name: 'beilagen',
      closeBundle() {
        for (const name of ['manifest.json', 'styles.css']) copyFileSync(here + name, out + '/' + name)
      },
    },
  ],
})
