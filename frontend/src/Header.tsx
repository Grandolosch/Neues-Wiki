import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { remember } from './cookie'
import { isShortcut } from './shortcuts'

type Theme = 'hell' | 'dunkel' | null

const root = document.documentElement
const narrow = matchMedia('(max-width: 899px)')

interface Props {
  sidebarSlot: HTMLElement
  /** submit: braucht ein Formular statt eines Links. first: beginnt einen neuen Abschnitt. */
  links: { url: string; label: string; submit: boolean; first: boolean; count: string }[]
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
      const target = e.target as Node
      if (!sidebar?.contains(target) && !button.current?.contains(target)) setOverlay(false)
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
      aria-label="Seitenleiste"
      title="Seitenleiste ([)"
      aria-expanded={open}
      aria-controls="w-leiste"
      onClick={toggle}
    >
      <svg viewBox="0 0 20 20" aria-hidden="true">
        <path d="M3 5h14M3 10h14M3 15h14" />
      </svg>
    </button>
  )
}

function Menu({ links }: Pick<Props, 'links'>) {
  const [open, setOpen] = useState(false)
  const [theme, setTheme] = useState<Theme>((root.dataset.design as Theme | undefined) ?? null)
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

  function choose(next: Theme) {
    if (next) root.dataset.design = next
    else delete root.dataset.design
    remember('design', next)
    setTheme(next)
  }

  function printPage() {
    setOpen(false)
    // Erst drucken, wenn das Menü wieder zu ist.
    setTimeout(() => window.print(), 50)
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
        <svg viewBox="0 0 20 20" aria-hidden="true">
          <path d="M10 4h.01M10 10h.01M10 16h.01" className="punkte" />
        </svg>
      </button>
      <div className="aufklapp" id="w-menue-inhalt" hidden={!open}>
        {links.map((l) =>
          l.submit ? (
            <form key={l.url} method="post" action={l.url}>
              <button>{l.label}</button>
            </form>
          ) : (
            <a key={l.url} href={l.url} className={l.first ? 'neuer-abschnitt' : undefined}>
              {l.label}
              {l.count && <b> {l.count}</b>}
            </a>
          ),
        )}
        <button type="button" onClick={printPage}>
          Drucken
        </button>
        <fieldset>
          <legend>Design</legend>
          {(
            [
              [null, 'Wie das Gerät'],
              ['hell', 'Hell'],
              ['dunkel', 'Dunkel'],
            ] as const
          ).map(([value, label]) => (
            <label key={label}>
              <input type="radio" name="design" checked={theme === value} onChange={() => choose(value)} />
              {label}
            </label>
          ))}
        </fieldset>
      </div>
    </div>
  )
}
