import { defineConfig } from 'vite'

// Von den Schriften für Formeln genügt das Format, das jeder heutige Browser kennt.
const onlyWoff2 = {
  name: 'nur-woff2',
  enforce: 'pre',
  transform(code, id) {
    if (!id.includes('katex.min.css') && !id.includes('katex.css')) return null
    return code.replace(/,url\([^)]*\.(?:woff|ttf)\) format\("(?:woff|truetype)"\)/g, '')
  },
}

// Das Ergebnis landet im Go-Programm, siehe internal/web/assets.go.
export default defineConfig({
  base: '/-/dateien/',
  plugins: [onlyWoff2],
  build: {
    outDir: '../internal/web/dist',
    emptyOutDir: true,
    manifest: 'manifest.json',
    assetsInlineLimit: 0, // Eingebettete Schriften verbietet die Schutzregel des Wikis.
    // Der Browser holt sich so nur, was eine Seite braucht. Der Editor und die
    // Diagramme sind groß, laden aber erst bei Bedarf.
    chunkSizeWarningLimit: 1500,
    rollupOptions: { input: 'src/main.tsx' },
  },
})
