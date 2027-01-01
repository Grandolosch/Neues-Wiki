/** Verweise auf Seiten und Anhänge so schreiben, dass das Wiki sie versteht. */

export type FileKind = 'bild' | 'film' | 'tabelle' | 'datei'
export type RefKind = 'bild' | 'link' | 'vorschau' | 'rahmen' | 'einbetten'

export const refLabels: Record<RefKind, string> = {
  bild: 'Bild',
  link: 'Link',
  vorschau: 'Link mit Vorschaubild',
  rahmen: 'Bild mit Rahmen',
  einbetten: 'Einbetten',
}

export function refKinds(kind: FileKind): RefKind[] {
  if (kind === 'bild') return ['bild', 'vorschau', 'rahmen', 'link']
  return kind === 'datei' ? ['link'] : ['einbetten', 'link']
}

/** Gleiche Regel wie LinkTarget in internal/markup/rewrite.go */
export function linkTarget(name: string): string {
  return /[ ()%&\\]/.test(name) ? '<' + name.replace(/%/g, '%25').replace(/\\/g, '\\\\') + '>' : name
}

export function fileRef(name: string, kind: FileKind, as: RefKind, width = 0, folder = ''): string {
  const target = linkTarget(folder + name)
  const stem = name.replace(/(.)\.[^.]*$/, '$1').replace(/[[\]|]/g, '')
  switch (as) {
    case 'bild':
      return `![${stem}${width ? '|' + width : ''}](${target})`
    case 'vorschau':
      return `[![${stem}|${width || 160}](${target})](${target})`
    case 'rahmen':
      return `{{ImageFrame datei="${name}" breite=${width || 300} titel="${stem}"}}`
    case 'einbetten':
      return kind === 'tabelle' ? `{{DataTable datei="${name}" zeilen=20}}` : `{{Video datei="${name}"}}`
    case 'link':
      return `[${stem}](${target})`
  }
}

export function pageRef(path: string, label: string, labelFirst: boolean): string {
  const text = label.trim().replace(/[[\]|\n]/g, ' ')
  if (!text || text === path) return `[[${path}]]`
  return labelFirst ? `[[${text}|${path}]]` : `[[${path}|${text}]]`
}

/** Eingefügte Bilder heißen im Browser immer gleich, besser ist Datum und Uhrzeit. */
export function suggestName(name: string, now: Date): string {
  const m = /^image\.(\w+)$/.exec(name)
  if (!m) return name
  const two = (n: number) => String(n).padStart(2, '0')
  return `Bild ${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())} ${two(now.getHours())}.${two(now.getMinutes())}.${two(now.getSeconds())}.${m[1]}`
}

export const kindByName = (name: string): FileKind =>
  /\.(png|jpe?g|gif|webp|svg|avif)$/i.test(name)
    ? 'bild'
    : /\.(mp4|webm|ogv|mov|m4v|mp3|ogg|oga|wav|m4a|flac|opus)$/i.test(name)
      ? 'film'
      : /\.csv$/i.test(name)
        ? 'tabelle'
        : 'datei'
