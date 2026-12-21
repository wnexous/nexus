// The keys of the canvas, which work inside its windows too: a window tells
// the canvas around it.
export type Shortcut = 'search' | 'undo' | 'redo'

const writing = (el: EventTarget | null) => el instanceof HTMLElement && (el.isContentEditable || el.matches('input, textarea, select'))

// shortcutOf is what a key asks of the canvas; null when it is for something
// else, as a text that is being written or a browser that someone drives.
export function shortcutOf(e: KeyboardEvent): Shortcut | null {
  if (e.defaultPrevented || e.altKey || !(e.ctrlKey || e.metaKey)) return null
  const key = e.key.toLowerCase()
  if (key === 'k' && !e.shiftKey) return 'search'
  if (writing(e.target)) return null
  if (key === 'z') return e.shiftKey ? 'redo' : 'undo'
  return key === 'y' ? 'redo' : null
}
