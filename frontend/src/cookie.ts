/** Merkt eine Anzeigeoption. Der Server liest sie und baut die Seite gleich passend auf. */
export function remember(name: string, value: string | null) {
  const age = value === null ? 0 : 365 * 24 * 60 * 60
  document.cookie = `${name}=${value ?? ''}; Path=/; Max-Age=${age}; SameSite=Lax`
}
