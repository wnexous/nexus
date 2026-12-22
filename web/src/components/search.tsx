import { Search as SearchIcon } from 'lucide-react'
import { type ReactNode, useCallback, useEffect, useRef, useState } from 'react'
import { Sign, type SignKind } from '@/components/brand'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { useSaid } from '@/components/said'
import { t } from '@/lib/i18n'
import { cn } from '@/lib/utils'
import { plain, wordsOf } from '@/lib/words'

// Thing is something of Nexus to go to, and how. text is what it says, where
// that is why it was found.
// mine opens it in a window that only the person sees.
export type Thing = { key: string; name: string; face: ReactNode; sign?: SignKind; note?: string; text?: ReactNode; go: () => void; mine?: () => void }
// add is what makes another one, where there may be more.
export type Group = { name: string; things: Thing[]; add?: { label: string; go: () => void } }

// finding keeps of the groups what has every word that was typed, with the
// names that start with it first.
export function finding(groups: Group[], find: string): Group[] {
  const words = wordsOf(find)
  const first = (x: Thing) => (words.length > 0 && plain(x.name).startsWith(words[0]) ? 0 : 1)
  return groups
    .map((g) => ({
      ...g,
      things: g.things.filter((x) => words.every((w) => plain(`${x.name} ${g.name}`).includes(w))).sort((a, b) => first(a) - first(b)),
    }))
    .filter((g) => g.things.length > 0 || (words.length === 0 && g.add))
}

// Search finds anything of Nexus by its name, and what was said and written in
// it by its words, and goes there, by the keyboard alone if one likes. over says that a window has the whole screen, which
// is over everything: this then goes over it the same way.
export function Search({ groups, over, onClose }: { groups: Group[]; over: boolean; onClose: () => void }) {
  const [find, setFind] = useState('')
  const [at, setAt] = useState(0)
  const list = useRef<HTMLDivElement>(null)
  // The dialog's box comes to the page after this is drawn, so it is shown
  // over everything when it comes.
  const box = useCallback(
    (el: HTMLDivElement | null) => {
      if (!over || !el) return
      el.setAttribute('popover', 'manual')
      el.showPopover()
    },
    [over],
  )
  const said = useSaid(find)
  const shown = [...finding(groups, find), ...said.groups].filter((g) => g.things.length > 0)
  const things = shown.flatMap((g) => g.things)
  const chosen = things[Math.min(at, things.length - 1)]
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
  }, [chosen?.key])
  const go = (x: Thing) => {
    onClose()
    x.go()
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        ref={box}
        showCloseButton={false}
        aria-describedby={undefined}
        className="glass-float top-[12dvh] right-auto bottom-auto m-0 flex max-h-[min(34rem,76dvh)] translate-y-0 flex-col gap-0 overflow-hidden rounded-3xl p-0 sm:max-w-xl"
      >
        <DialogTitle className="sr-only">{t('Search Nexus')}</DialogTitle>
        <label className="flex h-13 shrink-0 items-center gap-3 border-b px-5">
          <SearchIcon className="size-4 shrink-0 text-muted-foreground" />
          <input
            autoFocus
            role="combobox"
            aria-expanded
            aria-controls="search-found"
            aria-activedescendant={chosen && 'search-' + chosen.key}
            aria-label={t('Search Nexus')}
            placeholder={t('A name, or something that was said or written...')}
            className="min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-muted-foreground"
            value={find}
            onChange={(e) => {
              setFind(e.target.value)
              setAt(0)
            }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return
              const step = { ArrowDown: 1, ArrowUp: -1 }[e.key]
              if (step) {
                e.preventDefault()
                setAt((Math.min(at, things.length - 1) + step + things.length) % Math.max(1, things.length))
              } else if (e.key === 'Enter' && chosen) {
                e.preventDefault()
                go(chosen)
              }
            }}
          />
        </label>
        <div ref={list} id="search-found" role="listbox" aria-label={t('Search Nexus')} className="grid min-h-0 gap-2 overflow-y-auto p-2.5">
          {shown.map((g) => (
            <section key={g.name} className="grid gap-0.5">
              <h3 className="label-caps px-2.5 pt-1.5 pb-0.5 text-muted-foreground">{g.name}</h3>
              {g.things.map((x) => (
                <button
                  key={x.key}
                  id={'search-' + x.key}
                  type="button"
                  role="option"
                  tabIndex={-1}
                  aria-selected={x === chosen}
                  onPointerMove={() => x !== chosen && setAt(things.indexOf(x))}
                  onClick={() => go(x)}
                  className={cn('flex min-h-10 min-w-0 items-center gap-3 rounded-xl px-2.5 text-left text-sm outline-none', x === chosen && 'bg-ink-3')}
                >
                  <span className="grid w-5 shrink-0 place-items-center text-muted-foreground">{x.face}</span>
                  <span className={cn('grid min-w-0', x.text && 'flex-1 py-1.5')}>
                    <span className="truncate">{x.name}</span>
                    {x.text && <span className="line-clamp-2 text-xs [overflow-wrap:anywhere] text-muted-foreground">{x.text}</span>}
                  </span>
                  <span className="ml-auto flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
                    {x.note}
                    {x.sign && <Sign kind={x.sign} />}
                  </span>
                </button>
              ))}
            </section>
          ))}
          {said.searching ? (
            <p className="px-2.5 py-2 text-xs text-muted-foreground">{t('Searching…')}</p>
          ) : (
            things.length === 0 && <p className="px-2.5 py-4 text-sm text-muted-foreground">{t('Nothing found.')}</p>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
