/**
 * Formeln, Diagramme und Tabellen kommen als lesbarer Text vom Server. Was
 * sie schöner macht, lädt nur auf Seiten, die es brauchen.
 */
export function enhance(root: ParentNode) {
  const find = <T extends HTMLElement>(selector: string) => [...root.querySelectorAll<T>(selector)]
  const formulas = find('.formel')
  const diagrams = find('pre.diagramm')
  const tables = find('.datentabelle')
  const videos = find('.youtube')
  if (formulas.length) void import('./formulas').then((m) => m.showFormulas(formulas))
  if (diagrams.length) void import('./diagrams').then((m) => m.showDiagrams(diagrams))
  if (tables.length) void import('./tables').then((m) => tables.forEach(m.enhanceTable))
  if (videos.length) void import('./youtube').then((m) => videos.forEach(m.offerVideo))
}
