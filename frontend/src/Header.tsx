import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { remember } from './cookie'
import { iconMarkup } from './icons'
import { isShortcut } from './shortcuts'
import { isDark } from './theme'

const root = document.documentElement
const narrow = matchMedia('(max-width: 768px)')

interface Props {
  sidebarSlot: HTMLElement
  /** icon: Zeichen als SVG vom Server. design: schaltet hell und dunkel um. submit: braucht ein Formular statt eines Links. first: beginnt einen neuen Abschnitt. */
  links: { url: string; label: string; submit: boolean; first: boolean; count: string; icon: string; design: boolean }[]
}

export function Header({ sidebarSlot, links }: Props) {
  return (
    <>
      {createPortal(<SidebarButton />, sidebarSlot)}
      <Menu links={links} />
    </>
  )
}

/** Am großen Bildschirm bleibt die Wahl gespeichert, am Handy liegt die Leiste über dem Text. */
function SidebarButton() {
  const [isNarrow, setNarrow] = useState(narrow.matches)
  const [wideOpen, setWideOpen] = useState(root.dataset.leiste !== 'zu')
  const [overlay, setOverlay] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  const open = isNarrow ? overlay : wideOpen

  useEffect(() => {
    const change = () => {
      setNarrow(narrow.matches)
      setOverlay(false)
    }
    narrow.addEventListener('change', change)
    return () => narrow.removeEventListener('change', change)
  }, [])

  useEffect(() => {
    if (isNarrow) root.dataset.leiste = overlay ? 'auf' : ''
    else root.dataset.leiste = wideOpen ? '' : 'zu'
  }, [isNarrow, overlay, wideOpen])

  function toggle() {
    if (isNarrow) {
      setOverlay(!overlay)
    } else {
      remember('leiste', wideOpen ? 'zu' : null)
      setWideOpen(!wideOpen)
    }
  }

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (isShortcut(e) && e.key === '[') toggle()
    }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  })

  useEffect(() => {
    if (!overlay) return
    const sidebar = document.getElementById('w-leiste')
    sidebar?.querySelector('a')?.focus()
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOverlay(false)
        button.current?.focus()
      }
    }
    const outside = (e: Event) => {
      const target = e.target as Element
      if (target.closest('#w-leiste-zu') || (!sidebar?.contains(target) && !button.current?.contains(target))) setOverlay(false)
    }
    addEventListener('keydown', key)
    addEventListener('click', outside)
    return () => {
      removeEventListener('keydown', key)
      removeEventListener('click', outside)
    }
  }, [overlay])

  return (
    <button
      ref={button}
      type="button"
      className="symbol"
      aria-label="Menü öffnen oder schließen"
      title="Seitenleiste umschalten ([)"
      aria-expanded={open}
      aria-controls="w-leiste"
      onClick={toggle}
    >
      <Icon markup={iconMarkup('bars')} />
    </button>
  )
}

function Menu({ links }: Pick<Props, 'links'>) {
  const [open, setOpen] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (!open) return
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        button.current?.focus()
      }
    }
    const outside = (e: Event) => {
      if (!box.current?.contains(e.target as Node)) setOpen(false)
    }
    addEventListener('keydown', key)
    addEventListener('click', outside)
    addEventListener('focusin', outside)
    return () => {
      removeEventListener('keydown', key)
      removeEventListener('click', outside)
      removeEventListener('focusin', outside)
    }
  }, [open])

  function switchTheme() {
    const next = isDark() ? 'hell' : 'dunkel'
    root.dataset.design = next
    remember('design', next)
  }

  return (
    <div className="menue" ref={box}>
      <button
        ref={button}
        type="button"
        className="symbol"
        aria-label="Menü"
        title="Menü"
        aria-expanded={open}
        aria-controls="w-menue-inhalt"
        onClick={() => setOpen(!open)}
      >
        <Icon markup={iconMarkup('ellipsis-v')} />
      </button>
      <div className="aufklapp" id="w-menue-inhalt" hidden={!open}>
        {links.map((l) => {
          const inside = (
            <>
              <Icon markup={l.icon} boxed />
              <span>
                {l.label}
                {l.count && <b> {l.count}</b>}
              </span>
            </>
          )
          const first = l.first ? 'neuer-abschnitt' : undefined
          if (l.design)
            return (
              <button key="design" type="button" className={first} onClick={switchTheme}>
                {inside}
              </button>
            )
          if (l.submit)
            return (
              <form key={l.url} method="post" action={l.url}>
                <button>{inside}</button>
              </form>
            )
          return (
            <a key={l.url} href={l.url} className={first}>
              {inside}
            </a>
          )
        })}
      </div>
    </div>
  )
}

/** markup stammt aus dem eigenen Programm, nie aus Seiteninhalten. */
function Icon({ markup, boxed }: { markup: string; boxed?: boolean }) {
  return <span className={boxed ? 'zeichen' : 'bloss'} dangerouslySetInnerHTML={{ __html: markup }} />
}
