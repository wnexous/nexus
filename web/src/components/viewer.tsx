import { ChevronLeft, ChevronRight, Download, type LucideIcon, X } from 'lucide-react'
import { type PointerEvent, type ReactNode, useEffect, useRef, useState } from 'react'
import type { Told } from '@/lib/frame'
import { t } from '@/lib/i18n'
import { rawURL, saveFile, type Shown, useViewing, view } from '@/lib/viewer'
import { cn } from '@/lib/utils'

// Picture is a picture that opens in the viewer, which goes on to the others
// of the page it is in, as those of the same conversation.
export function Picture({ file, name, className, children }: Shown & { className?: string; children: ReactNode }) {
  const look = (e: { currentTarget: HTMLElement }) => {
    // In the order they are seen: a conversation has its newest first in the page.
    const top = new Map([...document.querySelectorAll<HTMLElement>('[data-picture]')].map((el) => [el, el.getBoundingClientRect().top]))
    const all = [...top.keys()].sort((a, b) => top.get(a)! - top.get(b)!)
    view({ list: all.map((el) => JSON.parse(el.dataset.picture!) as Shown), at: all.indexOf(e.currentTarget) })
  }
  return (
    <button
      type="button"
      data-picture={JSON.stringify({ file, name })}
      aria-label={t('See {name}', { name: name || file.split('/').pop()! })}
      onClick={look}
      className={cn('block w-fit cursor-zoom-in rounded-2xl outline-none focus-visible:ring-3 focus-visible:ring-ring/50', className)}
    >
      {children}
    </button>
  )
}

// Viewer is where they open: over everything, once in the page.
export function Viewer() {
  const viewing = useViewing()
  useEffect(() => {
    const told = (e: MessageEvent) => {
      const told = e.data as Told | undefined
      if (e.origin === location.origin && told?.nexus === 'view') view({ list: told.list, at: told.at })
    }
    window.addEventListener('message', told)
    return () => window.removeEventListener('message', told)
  }, [])
  return viewing && <Opened list={viewing.list} at={viewing.at} />
}

function Opened({ list, at }: { list: Shown[]; at: number }) {
  // The browser's own dialog goes over all there is, a window on the whole
  // screen too, and closes with Esc and with a phone's back.
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    dialog.current?.showModal()
    dialog.current?.focus() // and not its first button, which would show a ring
  }, [])
  const shown = list[at]
  const go = (by: number) => list[at + by] && view({ list, at: at + by })
  const name = shown.name || shown.file.split('/').pop()
  return (
    <dialog
      ref={dialog}
      tabIndex={-1}
      aria-label={name}
      onClose={() => view(null)}
      onKeyDown={(e) => {
        if (e.key === 'ArrowLeft') go(-1)
        if (e.key === 'ArrowRight') go(1)
      }}
      className="fixed inset-0 m-0 h-dvh max-h-none w-screen max-w-none animate-in border-0 bg-black/90 p-0 text-paper duration-150 fade-in-0 outline-none backdrop:bg-transparent"
    >
      <Zoom key={shown.file} src={rawURL(shown.file)} alt={name ?? ''} onClose={() => view(null)} onSwipe={go} />
      <div className="absolute inset-x-0 top-0 flex items-center gap-2 bg-gradient-to-b from-black/70 to-transparent px-3 pt-[max(0.75rem,env(safe-area-inset-top))] pb-6 text-sm">
        <span className="min-w-0 flex-1 truncate">{name}</span>
        {list.length > 1 && <span className="shrink-0 text-paper-dim tabular-nums">{t('{n} of {total}', { n: at + 1, total: list.length })}</span>}
        <Tool label={t('Download')} icon={Download} onClick={() => saveFile(shown)} />
        <Tool label={t('Close')} icon={X} onClick={() => view(null)} />
      </div>
      {at > 0 && <Tool label={t('The one before')} icon={ChevronLeft} onClick={() => go(-1)} className="absolute top-1/2 left-3 -translate-y-1/2" />}
      {at < list.length - 1 && <Tool label={t('The next one')} icon={ChevronRight} onClick={() => go(1)} className="absolute top-1/2 right-3 -translate-y-1/2" />}
    </dialog>
  )
}

// A tip of Nexus's own would open behind the dialog: this one is the browser's.
function Tool({ label, icon: Icon, onClick, className }: { label: string; icon: LucideIcon; onClick: () => void; className?: string }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onClick}
      className={cn('grid size-11 shrink-0 place-items-center rounded-full bg-black/40 outline-none hover:bg-ink-3 focus-visible:ring-3 focus-visible:ring-ring/50', className)}
    >
      <Icon className="size-5" />
    </button>
  )
}

type Place = { zoom: number; x: number; y: number } // from its middle, in pixels
const whole: Place = { zoom: 1, x: 0, y: 0 }
const most = 8

// Zoom is the picture itself: whole at first, closer with two fingers, the
// wheel or two taps, and then dragged. Whole, a swipe to a side goes to
// the next one, and a click beside it closes.
function Zoom({ src, alt, onClose, onSwipe }: { src: string; alt: string; onClose: () => void; onSwipe: (by: number) => void }) {
  const [place, setPlace] = useState(whole)
  const [failed, setFailed] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const down = useRef(new Map<number, { x: number; y: number }>())
  const moved = useRef({ x: 0, y: 0, pinched: false })
  const tapped = useRef({ at: -Infinity, x: 0, y: 0 })
  // to brings it closer or farther, with what is at a point of the screen staying there.
  const to = (p: Place, zoom: number, cx: number, cy: number): Place => {
    const next = Math.min(most, Math.max(1, zoom))
    if (next === 1) return whole
    const { left, top, width, height } = box.current!.getBoundingClientRect()
    const [dx, dy] = [cx - left - width / 2, cy - top - height / 2]
    const by = next / p.zoom
    return { zoom: next, x: dx - (dx - p.x) * by, y: dy - (dy - p.y) * by }
  }
  useEffect(() => {
    const el = box.current!
    const wheel = (e: WheelEvent) => {
      e.preventDefault()
      setPlace((p) => to(p, p.zoom * Math.exp(-e.deltaY / 300), e.clientX, e.clientY))
    }
    el.addEventListener('wheel', wheel, { passive: false })
    return () => el.removeEventListener('wheel', wheel)
  }, [])
  const move = (e: PointerEvent) => {
    const was = down.current.get(e.pointerId)
    if (!was) return
    const now = { x: e.clientX, y: e.clientY }
    const other = [...down.current].find(([id]) => id !== e.pointerId)?.[1]
    down.current.set(e.pointerId, now)
    if (other) {
      moved.current.pinched = true
      const [a, b] = [Math.hypot(was.x - other.x, was.y - other.y), Math.hypot(now.x - other.x, now.y - other.y)]
      setPlace((p) => to(p, p.zoom * (b / Math.max(a, 1)), (now.x + other.x) / 2, (now.y + other.y) / 2))
      return
    }
    moved.current.x += now.x - was.x
    moved.current.y += now.y - was.y
    setPlace((p) => (p.zoom === 1 ? p : { ...p, x: p.x + now.x - was.x, y: p.y + now.y - was.y }))
  }
  const up = (e: PointerEvent) => {
    if (!down.current.delete(e.pointerId) || down.current.size > 0) return
    const { x, y, pinched } = moved.current
    if (pinched) return
    if (Math.hypot(x, y) < 8) {
      // Twice in the same place, counted here: not every phone tells a double click.
      const last = tapped.current
      const twice = e.timeStamp - last.at < 350 && Math.hypot(e.clientX - last.x, e.clientY - last.y) < 30
      tapped.current = { at: twice ? -Infinity : e.timeStamp, x: e.clientX, y: e.clientY }
      if (twice) setPlace((p) => to(p, p.zoom > 1 ? 1 : 2.5, e.clientX, e.clientY))
      else if (place.zoom === 1 && e.target === box.current) onClose()
    } else if (place.zoom === 1 && Math.abs(x) > 60 && Math.abs(x) > 2 * Math.abs(y)) onSwipe(x < 0 ? 1 : -1)
  }
  return (
    <div
      ref={box}
      onPointerDown={(e) => {
        if (e.button !== 0) return
        if (down.current.size === 0) moved.current = { x: 0, y: 0, pinched: false }
        down.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
      }}
      onPointerMove={move}
      onPointerUp={up}
      onPointerCancel={(e) => down.current.delete(e.pointerId)}
      onPointerLeave={(e) => down.current.delete(e.pointerId)}
      className={cn('grid size-full touch-none place-items-center overflow-hidden select-none', place.zoom > 1 ? 'cursor-grab active:cursor-grabbing' : '[&>img]:cursor-zoom-in')}
    >
      {failed ? (
        <p className="text-sm text-paper-dim">{t("The picture couldn't be opened.")}</p>
      ) : (
        <img
          src={src}
          alt={alt}
          draggable={false}
          onError={() => setFailed(true)}
          style={{ transform: `translate(${place.x}px, ${place.y}px) scale(${place.zoom})` }}
          className="max-h-dvh max-w-[100vw] object-contain"
        />
      )}
    </div>
  )
}
