import { redo, undo } from '@codemirror/commands'
import type { EditorView } from '@codemirror/view'
import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { iconMarkup, type IconName } from '../icons'
import * as edit from './commands'
import type { Status, Writer } from './Field'
import type { Action } from './table'

interface Props {
  writer: RefObject<Writer | null>
  status: Status
  /** In der Vorschau ruhen die Werkzeuge. */
  off: boolean
}

const mac = navigator.platform.startsWith('Mac')
const key = (k: string) => ` (${mac ? '⌘' : 'Strg'} + ${k})`

/** Zeichen aus Font Awesome in der Farbe der Schrift. */
export const Sign = ({ name }: { name: IconName }) => <span className="bloss" dangerouslySetInnerHTML={{ __html: iconMarkup(name) }} />

const tableSteps: [Action, string, IconName][] = [
  ['zeile-danach', 'Zeile hinzufügen', 'plus-circle'],
  ['zeile-weg', 'Zeile entfernen', 'minus-circle'],
  ['zeile-hoch', 'Zeile nach oben verschieben', 'arrow-up'],
  ['zeile-runter', 'Zeile nach unten verschieben', 'arrow-down'],
  ['spalte-danach', 'Spalte hinzufügen', 'plus-circle'],
  ['spalte-weg', 'Spalte entfernen', 'minus-circle'],
  ['spalte-links', 'Spalte nach links verschieben', 'arrow-left'],
  ['spalte-rechts', 'Spalte nach rechts verschieben', 'arrow-right'],
  ['links', 'Linksbündig', 'align-left'],
  ['mitte', 'Zentriert', 'align-center'],
  ['rechts', 'Rechtsbündig', 'align-right'],
]

/** Werkzeuge in der Kopfzeile. Am Handy bleiben Rückgängig und Wiederholen. */
export function Toolbar({ writer, status, off }: Props) {
  const act = (run: (view: EditorView) => unknown) => () => {
    const view = writer.current?.view()
    if (view) run(view)
  }
  const block = (open: string, close: string, sample: string, prefix = '') => act((v) => edit.block(v, open, close, sample, prefix))
  const embed = (text: string) => block('', '', text)
  const box = (kind: string) => block(`> [!${kind}]`, '', 'Text', '> ')
  const marks = (mark: string, sample: string) => act((v) => edit.wrap(v, mark, sample))
  const lines = (kind: edit.LineKind) => act((v) => edit.setLines(v, kind))

  return (
    <div className="werkzeuge" role="toolbar" aria-label="Werkzeuge" inert={off}>
      <div>
        <Tool label={'Rückgängig' + key('Z')} icon="undo" disabled={!status.undo} onClick={act((v) => (undo(v), v.focus()))} />
        <Tool label={'Wiederholen' + key('Y')} icon="redo" disabled={!status.redo} onClick={act((v) => (redo(v), v.focus()))} />
      </div>
      <div>
        <Tool label={'Suchen' + key('F')} icon="search" onClick={() => writer.current?.search()} />
        <Tool label={'Suchen und ersetzen' + key('Umschalt + F')} icon="search" flip onClick={() => writer.current?.search(true)} />
      </div>
      <div>
        <Tool label={'Fett' + key('B')} icon="bold" onClick={marks('**', 'fetter Text')} />
        <Tool label={'Kursiv' + key('I')} icon="italic" onClick={marks('*', 'kursiver Text')} />
        <Tool label={'Durchgestrichen' + key('Umschalt + S')} icon="strikethrough" onClick={marks('~~', 'durchgestrichener Text')} />
        <Tool label="Überschrift" icon="heading" onClick={act(edit.nextHeading)} />
        <Tool label="Blockzitat" icon="quote-left" onClick={lines('zitat')} />
      </div>
      <div>
        <Menu label="Listen" icon="list-ul">
          <Item icon="list-ul" onClick={lines('punkte')}>Ungeordnete Liste</Item>
          <Item icon="list-ol" onClick={lines('nummern')}>Nummerierte Liste</Item>
          <Item icon="check-square" onClick={lines('aufgaben')}>Aufgabenliste</Item>
          <Item icon="ruler-horizontal" onClick={embed('---')}>Horizontale Trennlinie</Item>
        </Menu>
      </div>
      <div>
        <Menu label="Code" icon="code">
          <Item icon="code" onClick={marks('`', 'Code')}>Code im Fließtext</Item>
          <Item icon="file-code" onClick={block('```', '```', 'Code')}>Codeblock</Item>
          <Item icon="square-root-alt" first onClick={marks('$', 'a^2 + b^2')}>Formel im Fließtext</Item>
          <Item icon="square-root-alt" onClick={block('$$', '$$', 'a^2 + b^2 = c^2')}>Formelblock</Item>
        </Menu>
      </div>
      <div>
        <Menu label="Blöcke" icon="layer-group">
          <Item icon="eye-slash" onClick={block(':::spoiler', ':::', 'Verborgener Text')}>Spoiler-Block</Item>
          <Item icon="caret-square-down" onClick={block(':::einklappen Titel', ':::', 'Text')}>Eingeklappter Block</Item>
          <Item icon="info-circle" onClick={block(':::info Titel', ':::', 'Text')}>Hinweisfeld</Item>
          <Item icon="exclamation-circle" onClick={block(':::warnung Titel', ':::', 'Text')}>Warnfeld</Item>
          <Item icon="times-circle" onClick={block(':::gefahr Titel', ':::', 'Text')}>Gefahrenfeld</Item>
          <Item icon="check-square" first onClick={block(':::erfolg Titel', ':::', 'Text')}>Erfolgsfeld</Item>
          <Item icon="list" onClick={block('{{InfoBox titel="Titel"}}', '{{/InfoBox}}', 'Name: Wert\nOrt: Wert')}>Infokasten</Item>
          <Item icon="sitemap" onClick={embed('{{PageIndex}}')}>Liste der Unterseiten</Item>
          <Item icon="paperclip" onClick={embed('{{AttachmentList}}')}>Liste der Anhänge</Item>
        </Menu>
        <Menu label="Hinweisfelder" icon="bell">
          <Item icon="info-circle" onClick={box('HINWEIS')}>Hinweis</Item>
          <Item icon="lightbulb" onClick={box('TIPP')}>Tipp</Item>
          <Item icon="star" onClick={box('WICHTIG')}>Wichtig</Item>
          <Item icon="exclamation-circle" onClick={box('WARNUNG')}>Warnung</Item>
          <Item icon="times-circle" onClick={box('VORSICHT')}>Vorsicht</Item>
        </Menu>
      </div>
      <div>
        <Menu label="Verweise" icon="link">
          <Item icon="link" onClick={act(edit.link)}>Link</Item>
          <Item icon="asterisk" onClick={act(edit.footnote)}>Fußnote</Item>
        </Menu>
        <Menu label="Grafiken" icon="images">
          <Item icon="image" onClick={act((v) => edit.insertText(v, '![Beschreibung](bild.png)', 'bild.png'))}>Bild</Item>
          <Item icon="project-diagram" onClick={block('```mermaid', '```', 'flowchart LR\n    A[Anfang] --> B[Ende]')}>Diagramm</Item>
          <Item icon="image" first onClick={embed('{{ImageFrame datei="bild.png" breite=300 titel="Beschriftung"}}')}>Bild mit Rahmen</Item>
          <Item icon="expand" onClick={block('{{Figure titel="Beschriftung"}}', '{{/Figure}}', 'Inhalt')}>Rahmen mit Beschriftung</Item>
          <Item icon="film" onClick={embed('{{Video adresse="https://…"}}')}>Video</Item>
        </Menu>
      </div>
      <div>
        <Menu label="Tabellen" icon="table">
          <Item icon="table" onClick={act(edit.table)}>Tabelle hinzufügen/formatieren</Item>
          {tableSteps.map(([action, label, sign]) => (
            <Item key={action} icon={sign} disabled={!status.table} onClick={act((v) => edit.editTable(v, action))}>
              {label}
            </Item>
          ))}
          <Item icon="file-alt" first onClick={embed('{{DataTable datei="tabelle.csv" zeilen=20}}')}>Tabelle aus CSV-Datei</Item>
        </Menu>
      </div>
    </div>
  )
}

/** Beim Drücken soll das Schreibfeld die Schreibmarke behalten. */
const keepFocus = (e: { preventDefault: () => void }) => e.preventDefault()

function Tool({ label, icon, disabled, flip, onClick }: { label: string; icon: IconName; disabled?: boolean; flip?: boolean; onClick: () => void }) {
  return (
    <button type="button" className={flip ? 'werkzeug gedreht' : 'werkzeug'} title={label} aria-label={label} disabled={disabled} onMouseDown={keepFocus} onClick={onClick}>
      <Sign name={icon} />
    </button>
  )
}

/** first beginnt einen neuen Abschnitt. */
function Item({ children, icon, disabled, first, onClick }: { children: ReactNode; icon: IconName; disabled?: boolean; first?: boolean; onClick: () => void }) {
  return (
    <button type="button" className={first ? 'neuer-abschnitt' : undefined} disabled={disabled} onMouseDown={keepFocus} onClick={onClick}>
      <span className="zeichen">
        <Sign name={icon} />
      </span>
      {children}
    </button>
  )
}

function Menu({ label, icon, children }: { label: string; icon: IconName; children: ReactNode }) {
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
        <Sign name={icon} />
      </button>
      <div className="aufklapp" ref={list} hidden={!open} onClick={() => setOpen(false)}>
        {children}
      </div>
    </div>
  )
}
