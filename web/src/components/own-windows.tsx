import { Loader2, Minus, PanelRight, PictureInPicture2, X } from 'lucide-react'
import { type ReactNode, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useNavigate } from 'react-router'
import { IconButton } from '@/components/icon-button'
import type { Section } from '@/components/settings-window'
import { useIsMobile } from '@/hooks/use-mobile'
import type { Told } from '@/lib/frame'
import { t, tn } from '@/lib/i18n'
import type { Shortcut } from '@/lib/keys'
import { type Box, changeOwn, closeOwn, dockOwn, dockWidth, fit, minimiseOwn, type Own, openOwn, raiseOwn, resized, useOwn } from '@/lib/own'
import { placeOf, thingOf } from '@/lib/places'
import { useThings } from '@/lib/things'
import { cn } from '@/lib/utils'

// OwnPage is a page that may count what is new in it, for its button at the
// bottom of the screen. showing says whether the person is seeing it.
export type OwnPage = Section & { useCount?: (showing: boolean) => number }

const useScreen = () => {
  const size = useSyncExternalStore(
    (changed) => {
      window.addEventListener('resize', changed)
      return () => window.removeEventListener('resize', changed)
    },
    () => `${window.innerWidth} ${window.innerHeight}`,
  )
  return size.split(' ').map(Number) as [number, number]
}

// useOwnRoom is the room the canvas leaves at its right for the window that
// is docked there, in pixels; 0 if there is none.
export function useOwnRoom() {
  const mobile = useIsMobile()
  const [vw] = useScreen()
  const docked = useOwn().find((w) => w.docked && !w.small)
  return docked && !mobile ? dockWidth(docked, vw) + 8 : 0
}

const noCount = () => 0

// OwnWindows are the person's own windows, over the canvas: they stay where
// they were put while it moves and zooms, and nobody else sees them. A phone
// shows one at a time, whole. full says that a window of the canvas has the
// whole screen: they go over it too.
export function OwnWindows({ pages, full }: { pages: OwnPage[]; full: boolean }) {
  const mobile = useIsMobile()
  const all = useOwn()
  const room = useOwnRoom()
  const [vw] = useScreen()
  // The minimised ones go beside the canvas's bar, or over it if they don't fit.
  const beside = vw - room >= 1024
  const { nameOf, faceOf } = useThings(pages)
  const pageOf = (path: string) => pages.find((p) => p.path === thingOf(path))
  // What has the whole screen is in the browser's top layer: over it goes
  // only what enters that layer after it.
  const layer = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const el = layer.current
    if (!full || !el) return
    el.setAttribute('popover', 'manual')
    el.showPopover()
    return () => el.removeAttribute('popover')
  }, [full])
  const small = all.filter((w) => w.small)
  return (
    <div ref={layer} className="own-layer pointer-events-none fixed inset-0 z-40">
      {all.map((w) => (
        <OwnWindow key={w.id} win={w} mobile={mobile} name={nameOf(w.path)} useCount={pageOf(w.path)?.useCount} />
      ))}
      {small.length > 0 && !full && (
        <nav
          aria-label={t('Minimized windows')}
          style={{ right: `calc(${room}px + 1rem)`, maxWidth: beside ? `calc(${(vw - room) / 2}px - 17.5rem)` : `calc(${vw - room}px - 2rem)` }}
          className={cn(
            'absolute flex gap-1.5 overflow-x-auto p-1 [scrollbar-width:none] md:flex-wrap-reverse md:justify-end',
            beside ? 'bottom-3' : 'bottom-[calc(5.25rem+env(safe-area-inset-bottom))]',
          )}
        >
          {small.map((w) => (
            <Small key={w.id} win={w} name={nameOf(w.path)} face={faceOf(w.path)} useCount={pageOf(w.path)?.useCount} />
          ))}
        </nav>
      )}
    </div>
  )
}

// Small is a window at the bottom of the screen: its picture, its name and
// how much is new in it.
function Small({ win, name, face, useCount = noCount }: { win: Own; name: string; face: ReactNode; useCount?: (showing: boolean) => number }) {
  const count = useCount(false)
  return (
    <button
      type="button"
      aria-label={count ? tn(count, '{name}: 1 new', '{name}: {n} new', { name }) : name}
      onClick={() => raiseOwn(win.id)}
      className="glass-float pointer-events-auto flex h-10 shrink-0 animate-in items-center gap-2 rounded-full pr-3.5 pl-3 text-sm text-paper duration-200 fade-in-0 zoom-in-90 outline-none hover:bg-ink-3 focus-visible:bg-ink-3"
    >
      {face}
      <span className="max-w-28 truncate">{name}</span>
      {count > 0 && (
        <span className="-mr-1 grid h-5 min-w-5 place-items-center rounded-full bg-paper px-1 text-[11px] font-semibold text-ink-0">{count > 99 ? '99+' : count}</span>
      )}
    </button>
  )
}

// Where each edge and corner is taken, to change the size.
const edges = {
  n: 'inset-x-3 -top-1 h-2 cursor-ns-resize',
  s: 'inset-x-3 -bottom-1 h-2 cursor-ns-resize',
  e: 'inset-y-3 -right-1 w-2 cursor-ew-resize',
  w: 'inset-y-3 -left-1 w-2 cursor-ew-resize',
  ne: '-top-1 -right-1 size-4 cursor-nesw-resize',
  sw: '-bottom-1 -left-1 size-4 cursor-nesw-resize',
  nw: '-top-1 -left-1 size-4 cursor-nwse-resize',
  se: '-right-1 -bottom-1 size-4 cursor-nwse-resize',
}

function OwnWindow({ win, mobile, name, useCount = noCount }: { win: Own; mobile: boolean; name: string; useCount?: (showing: boolean) => number }) {
  const [vw, vh] = useScreen()
  useCount(!win.small) // what is new in it is seen while it is open
  const docked = win.docked && !mobile
  // Where it is while it is dragged; it is kept when the drag ends.
  const [moved, setMoved] = useState<Box | null>(null)
  const drag = useRef<{ x: number; y: number; from: Box; edges: string } | null>(null)
  const box = moved ?? (docked ? { x: vw - dockWidth(win, vw) - 8, y: 8, w: dockWidth(win, vw), h: vh - 16 } : fit(win, vw, vh))
  const at = (e: React.PointerEvent) => {
    const { x, y, from, edges } = drag.current!
    const [dx, dy] = [e.clientX - x, e.clientY - y]
    return edges ? resized(from, edges, dx, dy, vw, vh) : fit({ ...from, x: from.x + dx, y: from.y + dy }, vw, vh)
  }
  // What takes the window by its bar, or by some of its edges.
  const taken = (edges: string) => ({
    onPointerDown: (e: React.PointerEvent) => {
      if (e.button !== 0 || (e.target as HTMLElement).closest('button')) return
      e.preventDefault()
      e.currentTarget.setPointerCapture(e.pointerId)
      drag.current = { x: e.clientX, y: e.clientY, from: box, edges }
      setMoved(box)
    },
    onPointerMove: (e: React.PointerEvent) => drag.current && setMoved(at(e)),
    onPointerUp: (e: React.PointerEvent) => {
      if (!drag.current) return
      const to = at(e)
      drag.current = null
      setMoved(null)
      if (docked) changeOwn(win.id, { dock: to.w })
      else changeOwn(win.id, to)
    },
    onPointerCancel: () => {
      drag.current = null
      setMoved(null)
    },
  })
  // Minimised, its page goes on for a while, to come back as it was; then it
  // is let go, unless something written in it wasn't sent.
  const shell = useRef<HTMLDivElement>(null)
  const [resting, setResting] = useState(win.small)
  useEffect(() => {
    if (!win.small) {
      const timer = window.setTimeout(() => setResting(false))
      return () => window.clearTimeout(timer)
    }
    const timer = window.setInterval(() => {
      if (!shell.current?.querySelector('iframe')?.contentDocument?.querySelector('[data-unsent]')) setResting(true)
    }, 10 * 60_000)
    return () => window.clearInterval(timer)
  }, [win.small])
  return (
    <section
      ref={shell}
      aria-label={name}
      hidden={win.small}
      onPointerDownCapture={() => raiseOwn(win.id)}
      style={{ zIndex: win.z, ...(!mobile && { left: box.x, top: box.y, width: box.w, height: box.h }) }}
      className={cn('pointer-events-auto absolute transition-none duration-200', mobile && 'inset-0', moved && 'will-change-transform', !win.small && 'animate-in fade-in-0 zoom-in-95')}
    >
      <div
        className={cn(
          'glass-window flex size-full flex-col overflow-hidden text-foreground',
          mobile ? 'rounded-none border-0 bg-ink-1 pb-[env(safe-area-inset-bottom)]' : 'rounded-2xl',
        )}
      >
        <div
          {...(!mobile && !docked && taken(''))}
          className={cn('flex h-9 shrink-0 items-center gap-2 border-b pr-1 pl-3 select-none', mobile ? 'h-11' : !docked && 'cursor-grab touch-none active:cursor-grabbing')}
        >
          <span className="min-w-0 truncate text-sm font-medium">{name}</span>
          <span className="ml-auto flex shrink-0 items-center">
            {!mobile && (
              <IconButton
                label={docked ? t('Let it loose') : t('Dock at the right, beside the canvas')}
                icon={docked ? PictureInPicture2 : PanelRight}
                className="size-7 text-muted-foreground"
                onClick={() => dockOwn(win.id, !docked)}
              />
            )}
            <IconButton label={t('Minimize')} icon={Minus} className={mobile ? 'size-9' : 'size-7'} onClick={() => (mobile ? minimiseOwn() : changeOwn(win.id, { small: true }))} />
            <IconButton label={t('Close the window')} icon={X} className={mobile ? 'size-9' : 'size-7'} onClick={() => closeOwn(win.id)} />
          </span>
        </div>
        <div className="relative min-h-0 flex-1">{(!win.small || !resting) && <OwnFrame win={win} name={name} still={!!moved} />}</div>
      </div>
      {!mobile &&
        Object.entries(edges)
          .filter(([edge]) => !docked || edge === 'w')
          .map(([edge, place]) => <div key={edge} aria-hidden {...taken(edge)} className={cn('absolute touch-none select-none', place)} />)}
    </section>
  )
}

const keys: Record<Shortcut, string> = { search: 'k', undo: 'z', redo: 'y' }

// OwnFrame is the page a window shows. What is of another thing opens in a
// window of one's own too: the canvas is everyone's. still lets a drag go
// over it.
function OwnFrame({ win, name, still }: { win: Own; name: string; still: boolean }) {
  const navigate = useNavigate()
  const frame = useRef<HTMLIFrameElement>(null)
  const [src] = useState(win.path)
  const [there, setThere] = useState(false)
  const shown = useRef(win.path) // where the frame is now
  const go = useRef(navigate)
  useEffect(() => {
    go.current = navigate
  })
  useEffect(() => {
    if (win.path === shown.current) return
    shown.current = win.path
    frame.current?.contentWindow?.location.replace(win.path)
  }, [win.path])
  useEffect(() => {
    const told = (e: MessageEvent) => {
      if (e.source !== frame.current?.contentWindow || e.origin !== location.origin) return
      const told = e.data as Told | undefined
      switch (told?.nexus) {
        case 'open':
          if (placeOf(told.path)?.kind === 'window') openOwn(told.path)
          else go.current(told.path)
          return
        case 'key':
          return void window.dispatchEvent(new KeyboardEvent('keydown', { key: keys[told.key], ctrlKey: true }))
        case 'route':
          setThere(true)
          if (told.path === shown.current) return
          shown.current = told.path
          changeOwn(win.id, { path: told.path })
      }
    }
    window.addEventListener('message', told)
    return () => window.removeEventListener('message', told)
  }, [win.id])
  return (
    <>
      <iframe
        ref={frame}
        src={src}
        title={name}
        onLoad={() => frame.current?.contentWindow?.addEventListener('pointerdown', () => raiseOwn(win.id), true)}
        className={cn('size-full border-0 bg-transparent', still && 'pointer-events-none')}
      />
      {!there && <Loader2 className="pointer-events-none absolute top-1/2 left-1/2 -mt-2.5 -ml-2.5 size-5 animate-spin text-muted-foreground" />}
    </>
  )
}
