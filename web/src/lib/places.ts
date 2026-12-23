// Nexus is one canvas, with no pages: what has an address opens in a window
// of the canvas, or in the settings, over it. This says which, for any
// address, and how to go there.

// What has a window of its own: each agent, browser, phone and environment,
// and these.
const each = ['agents', 'browsers', 'phones', 'environments']
const alone = ['chat', 'now', 'control', 'usage', 'map', 'tasks', 'questions', 'files', 'events']
// What is set, in the settings. The general ones are their first section.
const settings = ['settings', 'agents', 'memories', 'skills', 'crons', 'sentinels', 'webhooks', 'integrations', 'engines', 'providers', 'users', 'wallets', 'tokens']

// The addresses Nexus had before, most in Portuguese: they still open, at
// the new one.
const renamed: Record<string, string> = {
  tarefas: 'tasks',
  perguntas: 'questions',
  mapa: 'map',
  agentes: 'agents',
  memorias: 'memories',
  arquivos: 'files',
  ambientes: 'environments',
  navegadores: 'browsers',
  celulares: 'phones',
  eventos: 'events',
  sentinelas: 'sentinels',
  integracoes: 'integrations',
  motores: 'engines',
  usuarios: 'users',
  configuracoes: 'settings',
  conexoes: 'environments',
  carteiras: 'wallets',
  secrets: 'wallets', // which the keys were, before they were in wallets
}

export type Place = { kind: 'window' | 'settings'; path: string }

// placeOf is where an address of Nexus is, and its address there; null for
// the canvas itself, and for what doesn't exist.
export function placeOf(address: string): Place | null {
  const [, path = '', rest = ''] = address.match(/^([^?#]*)(.*)$/s) ?? []
  const [, was = '', slug = '', ...more] = path.split('/')
  const first = renamed[was] ?? was
  const to = '/' + [first, slug, ...more].filter(Boolean).join('/') + rest
  if (each.includes(first) && slug) return { kind: 'window', path: to }
  if (settings.includes(first)) return { kind: 'settings', path: to }
  // The lists of browsers, phones and environments are in the control.
  if (each.includes(first)) return { kind: 'window', path: '/control' + rest }
  if (alone.includes(first)) return { kind: 'window', path: to }
  return null
}

// thingOf is what a window shows, whatever it is at in it: /files is the
// same thing in any folder, and each agent is one.
export function thingOf(address: string) {
  const place = placeOf(address)
  if (place?.kind === 'settings') return 'settings'
  const [, first = '', slug = ''] = (place?.path ?? '').split(/[?#]/)[0].split('/')
  return '/' + (each.includes(first) ? `${first}/${slug}` : first)
}

// The settings open over the canvas, with their section after the #. With
// none, a phone shows the list of them, and a wide screen the general ones,
// beside the list.
export const general = '/settings/general'
export const settingsHash = (path: string) => '#settings' + path.replace(/^\/settings(?=[/?#]|$)/, '').replace(/^[?#].*$/s, '')
export function settingsAt(hash: string) {
  const [all, path] = hash.match(/^#settings(\/.*)?$/s) ?? []
  if (!all) return null
  return path === '/general' ? general : (path ?? '/settings')
}

// A window that takes the whole screen is after the # too, so that going
// back leaves it.
export const fullHash = (id: number) => '#window/' + id
export const fullAt = (hash: string) => Number(hash.match(/^#window\/(\d+)$/)?.[1]) || null

// framed says that this Nexus is in a window of the canvas.
export const framed = window.self !== window.top

// openWindow opens a thing in the canvas, or goes to its window if it has
// one. What is asked before the canvas is there waits for it.
let opener: ((path: string) => void) | undefined
const asked: string[] = []
export function openWindow(path: string) {
  if (opener) opener(path)
  else asked.push(path)
}
export function onOpenWindow(open: (path: string) => void) {
  opener = open
  for (const path of asked.splice(0)) open(path)
  return () => {
    if (opener === open) opener = undefined
  }
}

// How big the window of a thing opens, by the first part of its address.
const sizes: Record<string, [number, number]> = {
  agents: [760, 720],
  browsers: [1080, 800],
  phones: [400, 820],
  environments: [720, 720],
  chat: [460, 700],
  control: [1080, 760],
  questions: [900, 700],
  map: [1080, 720],
}
export const sizeOf = (path: string) => sizes[path.split(/[/?#]/)[1]] ?? [840, 640]
