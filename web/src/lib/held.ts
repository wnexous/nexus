import { type RefObject, useCallback, useEffect, useRef } from 'react'

// What a key that is held makes of the canvas: with Ctrl (Cmd on a Mac) each
// window is a card, which the mouse takes by any point and the wheel zooms
// over; with the space, the mouse takes the canvas itself.
type Held = 'grab' | 'hand'

const mac = /Mac|iPhone|iPad/.test(navigator.userAgent)
const grabs = (e: { ctrlKey: boolean; metaKey: boolean }) => (mac ? e.metaKey : e.ctrlKey)

// The space is first for a text that is being written, a phone's screen that
// has the keys, a button that the keyboard is on, and what is open over a
// window. The element may be of a window, which has classes of its own.
const taken = (el: Element | null) =>
  !!el?.matches &&
  (el.matches('input, textarea, select, canvas, [contenteditable="true"]') ||
    (el !== el.ownerDocument.body && el.matches(':focus-visible')) ||
    !!el.ownerDocument.querySelector('[role="dialog"], [role="menu"]'))

// useHeld tells the canvas's element which key is held, as data-held: only
// the style changes, and nothing is drawn again. off says when the canvas is
// not what the keys are for.
export function useHeld(stage: RefObject<HTMLElement | null>, off: () => boolean) {
  const isOff = useRef(off)
  useEffect(() => {
    isOff.current = off
  })
  const set = useCallback(
    (held: Held | null) => {
      if (held) stage.current?.setAttribute('data-held', held)
      else stage.current?.removeAttribute('data-held')
    },
    [stage],
  )
  // listen hears the keys of a window: the canvas's own, or one in a frame,
  // which has them while it has the focus.
  const listen = useCallback(
    (win: Window) => {
      const down = (e: KeyboardEvent) => {
        if (isOff.current()) return set(null)
        if (e.key === (mac ? 'Meta' : 'Control')) return set('grab')
        if (e.code !== 'Space' || e.ctrlKey || e.metaKey || e.altKey || taken(e.target as Element | null)) return
        e.preventDefault() // it would scroll the page
        set('hand')
      }
      const up = (e: KeyboardEvent) => (e.code === 'Space' || e.key === (mac ? 'Meta' : 'Control')) && set(null)
      // The focus may only go from a window to the canvas, with the key still down.
      const blur = () => window.setTimeout(() => !document.hasFocus() && set(null))
      win.addEventListener('keydown', down, true)
      win.addEventListener('keyup', up, true)
      win.addEventListener('blur', blur)
      return () => {
        win.removeEventListener('keydown', down, true)
        win.removeEventListener('keyup', up, true)
        win.removeEventListener('blur', blur)
      }
    },
    [set],
  )
  useEffect(() => listen(window), [listen])
  // A key let go where nobody heard it isn't held any more.
  const check = (e: { ctrlKey: boolean; metaKey: boolean }) => {
    if (stage.current?.dataset.held === 'grab' && !grabs(e)) set(null)
  }
  return { listen, check }
}
