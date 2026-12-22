import { useEffect, useState } from 'react'
import { framed } from '@/lib/places'
import type { Shown } from '@/lib/viewer'

// What a window of the canvas tells the canvas around it.
export type Told =
  | { nexus: 'route'; path: string } // where it is now
  | { nexus: 'open'; path: string } // to open something else
  | { nexus: 'view'; list: Shown[]; at: number } // to show a picture on the whole screen
  | { nexus: 'key'; key: 'search' | 'undo' | 'redo' }
  | { nexus: 'height'; height: number | null } // how high what it shows is; null for what takes any height

export const tell = (told: Told) => window.parent.postMessage(told, location.origin)

// useTall tells the canvas how high an element is, for a window that is as
// high as what it shows. It gives the ref of the element.
export function useTall() {
  const [el, setEl] = useState<HTMLElement | null>(null)
  useEffect(() => {
    if (!framed || !el) return
    let last = 0
    let timer = 0
    const measure = () => {
      window.clearTimeout(timer)
      const height = Math.ceil(el.offsetHeight)
      // What is loading is small for a moment: it gets smaller only if it stays so.
      timer = window.setTimeout(
        () => {
          if (height === last) return
          last = height
          tell({ nexus: 'height', height })
        },
        height < window.innerHeight ? 1000 : 120,
      )
    }
    const sized = new ResizeObserver(measure)
    sized.observe(el)
    return () => {
      sized.disconnect()
      window.clearTimeout(timer)
      tell({ nexus: 'height', height: null })
    }
  }, [el])
  return setEl
}
