/** Von YouTube lädt erst etwas, wenn jemand es möchte. */
export function offerVideo(box: HTMLElement) {
  const { video, titel } = box.dataset
  const link = box.querySelector('a')
  if (!video || !link || box.querySelector('button')) return
  const button = document.createElement('button')
  button.type = 'button'
  button.className = 'knopf'
  button.textContent = titel ? `„${titel}“ abspielen` : 'Video abspielen'
  const hint = document.createElement('p')
  hint.className = 'hilfe'
  hint.append('Beim Abspielen lädt dein Browser Inhalte von YouTube. ', link)
  link.textContent = 'Auf YouTube ansehen'
  box.append(button, hint)
  button.addEventListener('click', () => {
    const frame = document.createElement('iframe')
    const q = new URLSearchParams({ autoplay: '1', rel: '0' })
    if ('stumm' in box.dataset) q.set('mute', '1')
    if ('ohneSteuerung' in box.dataset) q.set('controls', '0')
    if ('wiederholen' in box.dataset) {
      q.set('loop', '1')
      q.set('playlist', video)
    }
    frame.src = `https://www.youtube-nocookie.com/embed/${encodeURIComponent(video)}?${q}`
    frame.title = titel || 'YouTube-Video'
    frame.allow = 'autoplay; fullscreen; encrypted-media; picture-in-picture'
    frame.referrerPolicy = 'strict-origin-when-cross-origin'
    box.replaceChildren(frame)
    box.classList.add('laeuft')
  })
}
