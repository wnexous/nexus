import { useSyncExternalStore } from 'react'
import { tell } from '@/lib/frame'
import { framed } from '@/lib/places'

// The viewer shows a picture on the whole screen, without leaving Nexus: an
// installed app opens a link of a new tab outside it, where nobody is logged
// in. What is inside a window asks the page around it, so that the picture
// has all the screen and not only the window's.

export type Shown = { file: string; name?: string } // its path in the files
type Viewing = { list: Shown[]; at: number }

export const rawURL = (path: string) => '/api/files/' + path.split('/').map(encodeURIComponent).join('/') + '?raw'

export function saveFile({ file, name }: Shown) {
  const a = document.createElement('a')
  a.href = rawURL(file)
  a.download = name || file.split('/').pop() || ''
  a.click()
}

let viewing: Viewing | null = null
const watchers = new Set<() => void>()

export function view(next: Viewing | null) {
  if (next && framed) return tell({ nexus: 'view', ...next })
  viewing = next
  for (const watch of watchers) watch()
}

export const useViewing = () =>
  useSyncExternalStore(
    (changed) => {
      watchers.add(changed)
      return () => watchers.delete(changed)
    },
    () => viewing,
  )
