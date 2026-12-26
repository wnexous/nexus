import { useEffect, useState, type RefObject } from 'react'

/** soft tells whether text is written with a keyboard on the screen, as on a phone. */
export const soft = () => matchMedia('(pointer: coarse)').matches

/** under is how many pixels of an element, from its bottom, are out of sight
 * under a phone's keyboard, which opens over the page and doesn't make it
 * shorter. A window of Nexus is a frame, and only the page around it knows. */
export function under(element: Element): number {
  let view = element.ownerDocument.defaultView!
  let bottom = element.getBoundingClientRect().bottom
  let scale = 1
  for (let frame = view.frameElement as HTMLElement | null; frame; frame = view.frameElement as HTMLElement | null) {
    const box = frame.getBoundingClientRect()
    const by = box.height / (frame.offsetHeight || 1) || 1
    bottom = box.top + bottom * by
    scale *= by
    view = view.parent as typeof view
  }
  const seen = view.visualViewport
  // Zoomed in, what is out of sight isn't under a keyboard. The bars of the
  // phone's browser are less than 100.
  if (!seen || seen.scale > 1.05) return 0
  const hidden = bottom - seen.offsetTop - seen.height
  return hidden > 100 ? Math.round(hidden / scale) : 0
}

/** useCovered is how much of an element a phone's keyboard covers now. */
export function useCovered(element: RefObject<HTMLElement | null>) {
  const [covered, setCovered] = useState(0)
  useEffect(() => {
    let view: Window = window
    while (view.frameElement) view = view.parent
    const seen = view.visualViewport
    if (!seen) return
    const measure = () => setCovered(element.current ? under(element.current) : 0)
    measure()
    seen.addEventListener('resize', measure)
    seen.addEventListener('scroll', measure)
    return () => {
      seen.removeEventListener('resize', measure)
      seen.removeEventListener('scroll', measure)
    }
  }, [element])
  return covered
}
