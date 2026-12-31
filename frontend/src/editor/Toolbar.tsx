import { redo, undo } from '@codemirror/commands'
import type { EditorView } from '@codemirror/view'
import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import * as edit from './commands'
import type { Status, Writer } from './Field'
import type { Panel } from './Helper'
import type { Action } from './table'

interface Props {
  writer: RefObject<Writer | null>
  status: Status
  panel: Panel | null
  onPanel: (panel: Panel | null) => void
}

const mac = navigator.platform.startsWith('Mac')
const key = (k: string) => ` (${mac ? '⌘' : 'Strg'} + ${k})`

export function Toolbar({ writer, status, panel, onPanel }: Props) {
  const act = (run: (view: EditorView) => unknown) => () => {
    const view = writer.current?.view()
    if (view) run(view)
  }
  const block = (open: string, close: string, sample: string, prefix = '') => act((v) => edit.block(v, open, close, sample, prefix))
  const embed = (text: string) => block('', '', text)
  const box = (kind: string) => block(`> [!${kind}]`, '', 'Text', '> ')
  const change = (action: Action) => act((v) => edit.editTable(v, action))
  const toggle = (p: Panel) => () => onPanel(panel === p ? null : p)
  const off = !status.table

  return (
    <>
      <Tool label={'Rückgängig' + key('Z')} icon="M4 8h8a4 4 0 0 1 0 8H8M4 8l3-3M4 8l3 3" disabled={!status.undo} onClick={act((v) => (undo(v), v.focus()))} />
      <Tool label={'Wiederholen' + key('Y')} icon="M16 8H8a4 4 0 0 0 0 8h4M16 8l-3-3M16 8l-3 3" disabled={!status.redo} wide onClick={act((v) => (redo(v), v.focus()))} />
      <hr />
      <Tool label={'Fett' + key('B')} onClick={act((v) => edit.wrap(v, '**', 'fetter Text'))}>
        <b>F</b>
      </Tool>
      <Tool label={'Kursiv' + key('I')} onClick={act((v) => edit.wrap(v, '*', 'kursiver Text'))}>
        <i>K</i>
      </Tool>
      <Tool label={'Durchgestrichen' + key('Umschalt + S')} wide onClick={act((v) => edit.wrap(v, '~~', 'durchgestrichener Text'))}>
        <s>D</s>
      </Tool>
      <Menu label="Überschrift" text="Ü">
        {([2, 3, 4, 1] as const).map((n) => (
          <Item key={n} onClick={act((v) => edit.setLines(v, n))}>
            {n === 1 ? 'Überschrift 1, wie der Seitentitel' : `Überschrift ${n}`}
          </Item>
        ))}
      </Menu>
      <Tool label="Zitat" icon="M4 4v12M8 6h8M8 10h8M8 14h5" wide onClick={act((v) => edit.setLines(v, 'zitat'))} />
      <hr />
      <Tool label="Liste mit Punkten" icon="M4 5h.01M4 10h.01M4 15h.01M8 5h8M8 10h8M8 15h8" onClick={act((v) => edit.setLines(v, 'punkte'))} />
      <Tool label="Nummerierte Liste" icon="M3.5 4L4.5 3.5V7.5M3 12.2c.4-1 2-.9 2 .1 0 .8-2 1.6-2 2.7h2.2M9 5h7M9 10h7M9 15h7" wide onClick={act((v) => edit.setLines(v, 'nummern'))} />
      <Tool label="Aufgabenliste" icon="M3 5l1.5 1.5L7 3.5M3 14l1.5 1.5L7 12.5M10 5h7M10 14h7" wide onClick={act((v) => edit.setLines(v, 'aufgaben'))} />
      <Tool label="Trennlinie" icon="M3 10h14" wide onClick={embed('---')} />
      <hr />
      <Tool label="Code im Text" icon="M7 6l-4 4 4 4M13 6l4 4-4 4" wide onClick={act((v) => edit.wrap(v, '`', 'Code'))} />
      <Menu label="Block einfügen" text="Block">
        <Item onClick={block('```', '```', 'Code')}>Codeblock</Item>
        <Item onClick={block(':::spoiler', ':::', 'Verborgener Text')}>Spoiler</Item>
        <Item onClick={block(':::einklappen Titel', ':::', 'Text')}>Einklappbarer Abschnitt</Item>
        <hr className="trenner" />
        <Item onClick={block(':::info Titel', ':::', 'Text')}>Farbig: Information</Item>
        <Item onClick={block(':::erfolg Titel', ':::', 'Text')}>Farbig: Erfolg</Item>
        <Item onClick={block(':::warnung Titel', ':::', 'Text')}>Farbig: Warnung</Item>
        <Item onClick={block(':::gefahr Titel', ':::', 'Text')}>Farbig: Gefahr</Item>
        <Item onClick={block(':::neutral Titel', ':::', 'Text')}>Farbig: Neutral</Item>
        <hr className="trenner" />
        <Item onClick={box('HINWEIS')}>Kasten: Hinweis</Item>
        <Item onClick={box('TIPP')}>Kasten: Tipp</Item>
        <Item onClick={box('WICHTIG')}>Kasten: Wichtig</Item>
        <Item onClick={box('WARNUNG')}>Kasten: Warnung</Item>
        <Item onClick={box('VORSICHT')}>Kasten: Vorsicht</Item>
      </Menu>
      <hr />
      <Tool label={'Link ins Internet' + key('K')} icon="M8.5 11.5a3 3 0 0 0 4.2 0l3-3a3 3 0 0 0-4.2-4.2l-1 1M11.5 8.5a3 3 0 0 0-4.2 0l-3 3a3 3 0 0 0 4.2 4.2l1-1" onClick={act(edit.link)} />
      <Tool label="Seite verlinken" icon="M5 3h7l3 3v11H5zM8 9h4M8 12h4" pressed={panel === 'seiten'} onClick={toggle('seiten')} />
      <Tool label="Bild oder Anhang" icon="M3 5h14v10H3zM3 13l4-4 4 4 2-2 4 4M13 8h.01" pressed={panel === 'anhaenge'} onClick={toggle('anhaenge')} />
      <Tool label="Fußnote" wide onClick={act(edit.footnote)}>
        a<sup>1</sup>
      </Tool>
      <Menu label="Mehr einfügen" text="Einfügen">
        <Item onClick={act((v) => edit.wrap(v, '$', 'a^2 + b^2'))}>Formel im Text</Item>
        <Item onClick={block('$$', '$$', 'a^2 + b^2 = c^2')}>Formel in eigener Zeile</Item>
        <Item onClick={block('```mermaid', '```', 'flowchart LR\n    A[Anfang] --> B[Ende]')}>Diagramm</Item>
        <hr className="trenner" />
        <Item onClick={block('{{InfoBox titel="Titel"}}', '{{/InfoBox}}', 'Name: Wert\nOrt: Wert')}>Infokasten</Item>
        <Item onClick={embed('{{ImageFrame datei="bild.png" breite=300 titel="Beschriftung"}}')}>Bild mit Rahmen</Item>
        <Item onClick={block('{{Figure titel="Beschriftung"}}', '{{/Figure}}', 'Inhalt')}>Rahmen mit Beschriftung</Item>
        <Item onClick={embed('{{DataTable datei="tabelle.csv" zeilen=20}}')}>Tabelle aus CSV-Datei</Item>
        <Item onClick={embed('{{Video adresse="https://…"}}')}>Video</Item>
        <Item onClick={embed('{{AttachmentList}}')}>Liste der Anhänge</Item>
        <Item onClick={embed('{{PageIndex}}')}>Liste der Unterseiten</Item>
      </Menu>
      <Menu label="Tabelle" text="Tabelle">
        <Item onClick={act(edit.table)}>{off ? 'Tabelle einfügen' : 'Tabelle ordnen'}</Item>
        <hr className="trenner" />
        {(
          [
            ['zeile-davor', 'Zeile darüber'],
            ['zeile-danach', 'Zeile darunter'],
            ['zeile-hoch', 'Zeile nach oben'],
            ['zeile-runter', 'Zeile nach unten'],
            ['zeile-weg', 'Zeile entfernen'],
            null,
            ['spalte-davor', 'Spalte links davon'],
            ['spalte-danach', 'Spalte rechts davon'],
            ['spalte-links', 'Spalte nach links'],
            ['spalte-rechts', 'Spalte nach rechts'],
            ['spalte-weg', 'Spalte entfernen'],
            null,
            ['links', 'Spalte linksbündig'],
            ['mitte', 'Spalte zentriert'],
            ['rechts', 'Spalte rechtsbündig'],
          ] as const
        ).map((entry, i) =>
          entry ? (
            <Item key={i} disabled={off} onClick={change(entry[0])}>
              {entry[1]}
            </Item>
          ) : (
            <hr key={i} className="trenner" />
          ),
        )}
      </Menu>
      <hr />
      <Tool label={'Suchen und ersetzen' + key('F')} icon="M8.5 14a5.5 5.5 0 1 0 0-11 5.5 5.5 0 0 0 0 11zM12.5 12.5L17 17" wide onClick={() => writer.current?.search()} />
      <Tool label="Kurzhilfe" pressed={panel === 'hilfe'} onClick={toggle('hilfe')}>
        ?
      </Tool>
    </>
  )
}

interface ToolProps {
  label: string
  icon?: string
  children?: ReactNode
  disabled?: boolean
  /** Nur auf großen Bildschirmen. */
  wide?: boolean
  pressed?: boolean
  onClick: () => void
}

/** Beim Drücken soll das Schreibfeld die Schreibmarke behalten. */
const keepFocus = (e: { preventDefault: () => void }) => e.preventDefault()

function Tool({ label, icon, children, disabled, wide, pressed, onClick }: ToolProps) {
  return (
    <button
      type="button"
      className={wide ? 'werkzeug weit-nur' : 'werkzeug'}
      title={label}
      aria-label={label}
      aria-pressed={pressed}
      disabled={disabled}
      onMouseDown={keepFocus}
      onClick={onClick}
    >
      {icon ? (
        <svg viewBox="0 0 20 20" aria-hidden="true">
          <path d={icon} />
        </svg>
      ) : (
        children
      )}
    </button>
  )
}

function Item({ children, disabled, onClick }: { children: ReactNode; disabled?: boolean; onClick: () => void }) {
  return (
    <button type="button" disabled={disabled} onMouseDown={keepFocus} onClick={onClick}>
      {children}
    </button>
  )
}

function Menu({ label, text, children }: { label: string; text: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const list = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open || !list.current) return
    // Am rechten Rand würde die Liste sonst aus dem Bild ragen.
    const over = list.current.getBoundingClientRect().right - document.documentElement.clientWidth + 8
    list.current.style.left = over > 0 ? `${-over}px` : ''
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        box.current?.querySelector('button')?.focus()
      }
      if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
      if (!box.current?.contains(document.activeElement)) return
      e.preventDefault()
      const items = [...list.current!.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')]
      const at = items.indexOf(document.activeElement as HTMLButtonElement)
      items[(at + (e.key === 'ArrowDown' ? 1 : at < 0 ? 0 : -1) + items.length) % items.length]?.focus()
    }
    const outside = (e: Event) => {
      if (!box.current?.contains(e.target as Node)) setOpen(false)
    }
    addEventListener('keydown', onKey)
    addEventListener('click', outside)
    addEventListener('focusin', outside)
    return () => {
      removeEventListener('keydown', onKey)
      removeEventListener('click', outside)
      removeEventListener('focusin', outside)
    }
  }, [open])

  return (
    <div className="menue" ref={box}>
      <button type="button" className="werkzeug" title={label} aria-label={label} aria-expanded={open} onMouseDown={keepFocus} onClick={() => setOpen(!open)}>
        {text} <span aria-hidden="true">▾</span>
      </button>
      <div className="aufklapp" ref={list} hidden={!open} onClick={() => setOpen(false)}>
        {children}
      </div>
    </div>
  )
}
