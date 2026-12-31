import { createRoot } from 'react-dom/client'
import { enhance } from './enhance'
import { enableCopying, enableUploads } from './files'
import { addPasswordToggles, guardForms } from './forms'
import { Header } from './Header'
import { enableSearch, revealTarget } from './search'
import { listenForShortcuts } from './shortcuts'
import { followHeadings, toggleContents } from './toc'
import './style.css'

const menu = document.getElementById('w-menue')
const sidebarSlot = document.getElementById('w-leiste-knopf')
if (menu && sidebarSlot) {
  const links = [...menu.querySelectorAll('a')].map((a) => ({ url: a.href, label: a.textContent ?? '', submit: 'senden' in a.dataset, first: 'gruppe' in a.dataset }))
  createRoot(menu).render(<Header sidebarSlot={sidebarSlot} links={links} />)
}
followHeadings()
listenForShortcuts()
addPasswordToggles()
guardForms()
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

const users = document.getElementById('w-benutzer')
if (users) {
  void import('./users').then(({ mountUsers }) => mountUsers(users))
}
