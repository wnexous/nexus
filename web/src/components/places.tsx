import { type ReactNode, useContext, useMemo } from 'react'
import { createPath, type To, UNSAFE_NavigationContext as NavigationContext } from 'react-router'
import { tell } from '@/lib/frame'
import { framed, openWindow, placeOf, settingsHash, thingOf } from '@/lib/places'

// Places makes every link and every navigation of Nexus go where its address
// is: on the canvas, to a window or to the settings; in a window, what is of
// another thing goes to the canvas around it, which opens it there.
export function Places({ children }: { children: ReactNode }) {
  const context = useContext(NavigationContext)
  const value = useMemo(() => {
    const { navigator } = context
    const text = (to: To) => (typeof to === 'string' ? to : createPath(to))
    const elsewhere = (to: To, instead = false) => {
      const place = placeOf(text(to))
      if (!place) return false
      if (framed) {
        if (thingOf(place.path) === thingOf(window.location.pathname)) return false
        tell({ nexus: 'open', path: place.path })
      } else if (place.kind === 'window') openWindow(place.path)
      else navigator[instead ? 'replace' : 'push']({ pathname: '/', search: '', hash: settingsHash(place.path) })
      return true
    }
    return {
      ...context,
      navigator: {
        createHref: navigator.createHref,
        encodeLocation: navigator.encodeLocation,
        go: (n: number) => navigator.go(n),
        push: (...[to, ...rest]: Parameters<typeof navigator.push>) => void (elsewhere(to) || navigator.push(to, ...rest)),
        // In a window, an address that takes the place of another is of it.
        replace: (...[to, ...rest]: Parameters<typeof navigator.replace>) => void ((!framed && elsewhere(to, true)) || navigator.replace(to, ...rest)),
      },
    }
  }, [context])
  return <NavigationContext.Provider value={value}>{children}</NavigationContext.Provider>
}
