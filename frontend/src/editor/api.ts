export const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

async function answer(response: Response): Promise<unknown> {
  const data: unknown = await response.json().catch(() => null)
  if (!response.ok && response.status !== 409) {
    throw new Error((data as { error?: string } | null)?.error ?? `Das Wiki meldet einen Fehler (${response.status}).`)
  }
  return data
}

export async function post(url: string, body: unknown): Promise<{ status: number; data: unknown }> {
  let response: Response
  try {
    response = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
  } catch {
    throw new Error('Das Wiki ist nicht erreichbar. Dein Text ist noch hier im Fenster.')
  }
  return { status: response.status, data: await answer(response) }
}

export interface Attachment {
  name: string
  kind: 'bild' | 'film' | 'tabelle' | 'datei'
  size: string
  thumb: string
}

const filesURL = (path: string) => '/-/api/anhaenge/' + path.split('/').map(encodeURIComponent).join('/')

async function get(url: string): Promise<unknown> {
  let response: Response
  try {
    response = await fetch(url)
  } catch {
    throw new Error('Das Wiki ist nicht erreichbar.')
  }
  return answer(response)
}

export const findPages = async (query: string) => ((await get('/-/api/seiten?suche=' + encodeURIComponent(query))) as string[] | null) ?? []

export const listFiles = async (path: string) => ((await get(filesURL(path))) as Attachment[] | null) ?? []

export function upload(path: string, files: { file: File; name: string }[], replace: boolean, onProgress: (percent: number) => void): Promise<Attachment[]> {
  const form = new FormData()
  if (replace) form.append('ersetzen', 'ja')
  for (const f of files) form.append('datei', f.file, f.name)
  return new Promise((resolve, reject) => {
    // Nur XMLHttpRequest meldet, wie viel schon übertragen ist.
    const x = new XMLHttpRequest()
    x.responseType = 'json'
    x.upload.addEventListener('progress', (p) => onProgress(Math.round((100 * p.loaded) / Math.max(p.total, 1))))
    x.addEventListener('error', () => reject(new Error('Die Übertragung ist abgebrochen. Bitte versuche es noch einmal.')))
    x.addEventListener('load', () => {
      if (x.status < 400) resolve(x.response as Attachment[])
      else reject(new Error((x.response as { error?: string } | null)?.error ?? `Das Wiki meldet einen Fehler (${x.status}).`))
    })
    x.open('POST', filesURL(path))
    x.send(form)
  })
}
