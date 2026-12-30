import { createRoot } from 'react-dom/client'
import { Header } from './Header'
import { followHeadings } from './toc'
import './style.css'

const menu = document.getElementById('w-menue')
const sidebarSlot = document.getElementById('w-leiste-knopf')
if (menu && sidebarSlot) {
  createRoot(menu).render(<Header sidebarSlot={sidebarSlot} sourceURL={menu.dataset.quelltext} />)
}
followHeadings()
