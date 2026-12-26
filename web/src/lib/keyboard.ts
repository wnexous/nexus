import { useEffect, useState, type RefObject } from 'react'

/** soft tells whether text is written with a keyboard on the screen, as on a phone. */
export const soft = () => matchMedia('(pointer: coarse)').matches

/** useCovered is how many pixels of an element, from its bottom, are under the
 * keyboard of a phone, which opens over the page and doesn't make it shorter. */
export function useCovered(element: RefObject<HTMLElement | null>) {
  const [covered, setCovered] = useState(0)
  useEffect(() => {
    const seen = window.visualViewport
    if (!seen) return
    const measure = () => {
      const bottom = element.current?.getBoundingClientRect().bottom ?? 0
      // Zoomed in, what is out of sight isn't under a keyboard. The bars of
      // the phone's browser are less than 100.
      const under = seen.scale > 1.05 ? 0 : Math.round(bottom - seen.offsetTop - seen.height)
      setCovered(under > 100 ? under : 0)
    }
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
