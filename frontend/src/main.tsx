import { createRoot } from 'react-dom/client'
import { enhance } from './enhance'
import { enableCopying, enableUploads } from './files'
import { addPasswordToggles, enableQuestions, enableSmallHelpers, guardForms, submitAtOnce } from './forms'
import { Header } from './Header'
import { enablePanel } from './net/panel'
import { enableSearch, revealTarget, suggestPage } from './search'
import { listenForShortcuts } from './shortcuts'
import { followHeadings, toggleContents } from './toc'
import { reportView } from './views'
import './style.css'
import './verwaltung.css'

const menu = document.getElementById('w-menue')
const sidebarSlot = document.getElementById('w-leiste-knopf')
if (menu && sidebarSlot) {
  const links = [...menu.querySelectorAll('a')].map((a) => ({ url: a.href, label: a.textContent ?? '', submit: 'senden' in a.dataset, first: 'gruppe' in a.dataset, count: a.dataset.zahl ?? '', icon: a.querySelector('svg')?.outerHTML ?? '', design: 'designKnopf' in a.dataset }))
  createRoot(menu).render(<Header sidebarSlot={sidebarSlot} links={links} />)
}
followHeadings()
listenForShortcuts()
addPasswordToggles()
enableSmallHelpers()
enableQuestions()
guardForms()
submitAtOnce()
toggleContents()
enableCopying()
enableUploads()
enhance(document)
enableSearch()
revealTarget()

// Eine Meldung wie „Gespeichert“ soll beim Neuladen nicht wieder erscheinen.
const here = new URL(location.href)
if (here.searchParams.has('hinweis')) {
  here.searchParams.delete('hinweis')
  history.replaceState(history.state, '', here)
}

// Der Editor ist ein eigenes Paket und lädt nur, wenn er gebraucht wird.
const editor = document.getElementById('w-editor')
if (editor) {
  void import('./Editor').then(({ mountEditor }) => mountEditor(editor))
}

const directory = document.querySelector<HTMLFormElement>('#v-filter')
if (directory) {
  void import('./directory').then((m) => m.enhanceDirectory(directory))
}

const net = document.getElementById('w-netz')
if (net && 'allein' in net.dataset) void import('./net/page').then((m) => m.showPageNet(net))
else if (net) enablePanel(net)

const map = document.getElementById('w-karte')
if (map) void import('./net/map').then((m) => m.showMap(map))

const legend = document.getElementById('w-legende')
if (legend) void import('./legend').then((m) => m.enhanceLegend(legend))

for (const input of document.querySelectorAll<HTMLInputElement>('input[data-seite]')) suggestPage(input)

// Am Handy sollen die Einstellungen selbst zu sehen sein, nicht erst alle Bereiche.
if (matchMedia('(max-width: 700px)').matches) for (const folder of document.querySelectorAll<HTMLDetailsElement>('.ordner details')) folder.open = false

const menuRows = document.getElementById('w-menuezeilen')
if (menuRows) void import('./settings').then((m) => m.enhanceMenuEditor(menuRows))

const users = document.getElementById('w-benutzer')
if (users) {
  void import('./users').then(({ mountUsers }) => mountUsers(users))
}

reportView()
