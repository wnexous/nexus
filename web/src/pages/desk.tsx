import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Background,
  BackgroundVariant,
  type Node,
  type NodeProps,
  NodeResizer,
  NodeToolbar,
  Panel,
  Position,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  useViewportStore,
  type Viewport,
  ViewportPortal,
} from '@xyflow/react'
import '@xyflow/react/dist/base.css'
import {
  Bot,
  CircleHelp,
  Copy,
  FoldVertical,
  Frame,
  Globe,
  Loader2,
  Maximize2,
  Minimize2,
  MousePointer2,
  Pencil,
  PictureInPicture2,
  Pin,
  PinOff,
  Plus,
  Redo2,
  Scan,
  Search as SearchIcon,
  Server,
  Settings,
  Smartphone,
  StickyNote,
  Trash2,
  Undo2,
  UserCheck,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { Popover } from 'radix-ui'
import { createContext, type ReactNode, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { AgentForm } from '@/components/agent-form'
import { Mark, Sign } from '@/components/brand'
import { ask } from '@/components/confirm'
import { IconButton } from '@/components/icon-button'
import { Modal } from '@/components/modal'
import { finding, type Group, Search } from '@/components/search'
import type { Section } from '@/components/settings-window'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ContextMenu, type MenuAction } from '@/components/ui/menu'
import { NativeSelect } from '@/components/ui/native-select'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useIsMobile } from '@/hooks/use-mobile'
import { type Agent, api, type Browsers, type Canvas, type CanvasItem, type CanvasPeer, type Environment, type Phones } from '@/lib/api'
import { GAP, type Guide, isIn, type Rect as Box, snap, type Spot } from '@/lib/arrange'
import { type Patch, useItems } from '@/lib/desk'
import type { Told } from '@/lib/frame'
import { useHeld } from '@/lib/held'
import { t } from '@/lib/i18n'
import { type Shortcut, shortcutOf } from '@/lib/keys'
import { useVersion } from '@/lib/version'
import { BrowserForm } from '@/pages/browsers'
import { EnvironmentForm } from '@/pages/environments'
import { kinds as environmentKinds } from '@/pages/environments/kinds'
import { PhoneForm } from '@/pages/phones'
import { hash, Looks, markColors } from '@/lib/marks'
import { type Mice, newMice } from '@/lib/mice'
import { minimiseOwn, openOwn } from '@/lib/own'
import { fullAt, fullHash, onOpenWindow, openWindow, sizeOf, thingOf } from '@/lib/places'
import { useWaiting } from '@/lib/questions'
import { useSame } from '@/lib/same'
import { useThings } from '@/lib/things'
import { isOpen, turnState, useNow } from '@/lib/turns'

// The desk is Nexus: one endless canvas that everyone shares, with windows,
// each a thing of Nexus in a frame of its own, notes, and named areas behind
// them, where someone put them. What isn't a window is set in the settings, over it.
// Everyone sees the same, live, with the others' mice; each one goes about
// it as they like, or follows someone. Agents given it see it, and those
// given it to change also arrange it.

type ItemNode = Node<{ item: CanvasItem }, 'window' | 'note' | 'area'>
type Rect = { x: number; y: number; width: number; height: number }

// A window as high as what it shows: up to so much, for lists that go on and
// on, and with the bar of its title.
const TALLEST = 6000
const TITLE = 36

const VIEW = 'nexus.canvas.view' // where this browser was looking
const noteColors: CanvasItem['color'][] = ['', 'white', 'yellow', 'orange', 'red', 'pink', 'purple', 'indigo', 'blue', 'teal', 'green', 'lime']
// From here on away, what a window shows can't be read: it is a card.
const FAR = 0.4
const REST = 450 // ms without the wheel until a zoom is over

// thingAt is what a window shows that has a form to edit it, if it is one.
const editable = ['agents', 'browsers', 'phones', 'environments'] as const
type Editable = { list: (typeof editable)[number]; slug: string }
function thingAt(item: CanvasItem): Editable | null {
  const [, first, slug] = item.path.split(/[?#]/)[0].split('/')
  const list = editable.find((x) => x === first)
  return item.kind === 'window' && list && slug ? { list, slug } : null
}

// What is over what, on the canvas: the areas under all, the smaller ones
// over those they are in, then the lines, the windows and notes, and what is
// only of the moment.
const LINES = 10_000
const ITEMS = 20_000
const MOMENT = 2_147_483_000

const spotOf = (n: ItemNode): Spot => ({
  id: n.id,
  x: n.position.x,
  y: n.position.y,
  w: n.width ?? n.data.item.w,
  h: n.height ?? n.data.item.h,
  area: n.type === 'area',
  pinned: n.data.item.pinned,
})
const around = (spots: Box[]): Box => {
  const [x, y] = [Math.min(...spots.map((s) => s.x)), Math.min(...spots.map((s) => s.y))]
  return { x, y, w: Math.max(...spots.map((s) => s.x + s.w)) - x, h: Math.max(...spots.map((s) => s.y + s.h)) - y }
}

// Board is what the windows and notes do through the canvas, with functions
// that stay the same, and what they show of it. What moves with the mouse
// isn't here: each window would be drawn again with it.
type Board = {
  titles: Map<string, string> // of the windows, by their addresses
  save: (id: number, patch: Patch) => void // what a person did, to be undone
  adjust: (id: number, patch: Patch) => void // what isn't: where a window went, a text as it is written
  remove: (id: number) => void
  sizing: (id: number, rect: Rect | null, done?: boolean) => void
  pointer: (screen: { x: number; y: number } | null) => void
  full: number | null // the window that takes the whole screen, only here
  fill: (id: number | null) => void
  go: (path: string) => void // to anything of Nexus, from a window
  press: (key: Shortcut) => void
  tall: Map<number, number> // how high the windows that tell it would be
  measured: (id: number, height: number | null) => void
  see: (item: CanvasItem) => void
  edit: (item: CanvasItem) => void // the form of what a window shows
  discard: (item: CanvasItem) => void // remove, asking first if it has what was written
  listen: (win: Window) => () => void // to the keys held in a window
  zoom: (e: WheelEvent, at: { x: number; y: number }) => void // the canvas, by a wheel turned in a window
  naming: number | null // the area whose name is being written
  name: (id: number | null) => void
}
const BoardOf = createContext<Board | null>(null)
const useBoard = () => useContext(BoardOf)!
const useZoom = () => useViewportStore((s) => s.transform[2])

type Known = { windows: Section[]; sections: Section[] }

export default function Desk(props: Known) {
  return (
    <ReactFlowProvider>
      <Stage {...props} />
    </ReactFlowProvider>
  )
}

function Stage({ windows, sections }: Known) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const { hash: at } = useLocation()
  const mobile = useIsMobile()
  const flow = useReactFlow<ItemNode>()
  const looks = useContext(Looks)
  const stage = useRef<HTMLDivElement>(null)
  const menu = useRef<HTMLSpanElement>(null) // where the right button's menu opens from
  const canvas = useQuery({ queryKey: ['canvas'], queryFn: () => api<Canvas>('GET', '/canvas') })
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const browsers = useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers') })
  const phones = useQuery({ queryKey: ['phones'], queryFn: () => api<Phones>('GET', '/phones') })
  const environments = useQuery({ queryKey: ['environments'], queryFn: () => api<Environment[]>('GET', '/environments') })
  const news = useVersion().data?.outdated
  const desk = useItems()
  const { items, put, top } = desk
  const [tall, setTall] = useState<Map<number, number>>(new Map())
  const [nodes, setNodes] = useState<ItemNode[]>([])
  const [peers, setPeers] = useState<Map<string, CanvasPeer>>(new Map())
  const [acted, setActed] = useState<{ key: number; who: string; x: number; y: number }[]>([])
  const [following, setFollowing] = useState('')
  const [mice] = useState(newMice)
  const views = useRef(new Map<string, CanvasPeer['view']>()) // where each of the others looks
  const [moving, setMoving] = useState(false)
  const [access, setAccess] = useState(false)
  const [searching, setSearching] = useState(false)
  const [adding, setAdding] = useState<'agent' | 'browser' | 'phone' | 'environment'>()
  const [naming, setNaming] = useState<number | null>(null)
  const [editing, setEditing] = useState<(Editable & { back: number | null }) | null>(null)
  const [clicked, setClicked] = useState<{ id: number | null; x: number; y: number; far: boolean }>({ id: null, x: 0, y: 0, far: false }) // by the right button
  const [guides, setGuides] = useState<Guide[]>([])
  const resting = useRef(0) // until a zoom by the wheel is over
  const busy = useRef(new Set<string>()) // what this browser drags or resizes now
  const socket = useRef<WebSocket | null>(null)
  const follow = useRef('')
  useEffect(() => {
    follow.current = following
  })

  const { nameOf: names } = useThings([...windows, ...sections])
  const nameOf = (who: string) =>
    who.startsWith('agent:') ? (agents.data?.find((a) => 'agent:' + a.slug === who)?.name ?? who.slice(6)) : who
  const colorOf = (who: string) => {
    const handle = who.replace(/^agent:/, '')
    return `var(--mark-${looks.get(handle)?.color ?? (hash(handle) >>> 13) % markColors})`
  }

  // What the server has, as it changes.
  const puts = useRef(put)
  useEffect(() => {
    puts.current = put
  })
  useEffect(() => {
    if (!canvas.data) return
    puts.current((all) => {
      all.clear()
      for (const i of canvas.data.items) all.set(i.id, i)
    })
  }, [canvas.data])
  useEffect(() => {
    setNodes((before) => {
      const was = new Map(before.map((n) => [n.id, n]))
      // Always in the same order: a frame that changes place in the page loads
      // again. What covers what is in the zIndex.
      const all = [...items.values()].sort((a, b) => a.id - b.id)
      const areas = all.filter((i) => i.kind === 'area').sort((a, b) => b.w * b.h - a.w * a.h)
      return all.map((item): ItemNode => {
        const id = String(item.id)
        const old = was.get(id)
        const mine = busy.current.has(id) && old
        return {
          id,
          type: item.kind,
          data: { item },
          position: mine ? old.position : { x: item.x, y: item.y },
          width: mine ? old.width : item.w,
          height: mine ? old.height : item.fit ? (tall.get(item.id) ?? item.h) : item.h,
          zIndex: mine ? old.zIndex : item.kind === 'area' ? areas.indexOf(item) : ITEMS + item.z,
          selected: old?.selected,
          draggable: !item.pinned,
          dragHandle: item.kind === 'note' ? undefined : '.canvas-handle',
        }
      })
    })
  }, [items, tall])

  // Far away, what a window shows is not for the mouse: the window is.
  const away = (zoom: number) => stage.current?.toggleAttribute('data-far', zoom < FAR)
  // While the view moves, the canvas is one picture that the graphics card
  // moves (data-gliding, in index.css). It is drawn at the zoom it had when
  // that began: much nearer or farther it is drawn again, so that it is
  // neither blurred nor of more points than the screen has. It ends a little
  // after the view stops, as a wheel stops between two turns.
  const gliding = useRef({ zoom: 0, timer: 0 })
  const glide = (zoom: number | null) => {
    const g = gliding.current
    window.clearTimeout(g.timer)
    if (zoom === null) {
      g.timer = window.setTimeout(() => {
        g.zoom = 0
        stage.current?.removeAttribute('data-gliding')
      }, 200)
      return
    }
    if (g.zoom && zoom < g.zoom * 1.5 && g.zoom < zoom * 1.5) return
    const again = g.zoom !== 0
    g.zoom = zoom
    const on = () => void (g.zoom && stage.current?.setAttribute('data-gliding', ''))
    if (!again) return on()
    stage.current?.removeAttribute('data-gliding')
    requestAnimationFrame(() => requestAnimationFrame(on)) // one frame without it
  }
  // Where this browser looked last, or all there is the first time.
  const fitted = useRef(false)
  useEffect(() => {
    if (fitted.current || !canvas.data) return
    fitted.current = true
    const kept = localStorage.getItem(VIEW)
    if (kept) {
      try {
        const view = JSON.parse(kept) as Viewport
        flow.setViewport(view)
        stage.current?.toggleAttribute('data-far', view.zoom < FAR)
        return
      } catch {
        /* a view that can't be read: all there is, then */
      }
    }
    if (canvas.data.items.length) window.requestAnimationFrame(() => flow.fitView({ padding: 0.15, maxZoom: 1 }))
  }, [canvas.data, flow])

  // An agent that acted shows its mouse there for a while.
  const mark = (who: string, x: number, y: number) => {
    const key = Date.now() + Math.random()
    setActed((all) => [...all.filter((a) => a.who !== who), { key, who, x, y }])
    window.setTimeout(() => setActed((all) => all.filter((a) => a.key !== key)), 6000)
  }

  // look shows what someone followed shows.
  const look = (view: CanvasPeer['view']) => {
    if (!view) return
    const box = stage.current?.getBoundingClientRect()
    flow.setViewport({ x: (box?.width ?? 0) / 2 - view.x * view.zoom, y: (box?.height ?? 0) / 2 - view.y * view.zoom, zoom: view.zoom }, { duration: 150 })
  }

  // The live canvas: the others, their mice and drags, and what changes.
  const send = (message: object) => {
    if (socket.current?.readyState === WebSocket.OPEN) socket.current.send(JSON.stringify(message))
  }
  const handler = useRef<(m: Record<string, unknown>) => void>(() => {})
  const handle = (m: Record<string, unknown>) => {
    switch (m.type) {
      case 'hello': {
        const you = m.you as string
        const there = (m.peers as CanvasPeer[]).filter((p) => p.id !== you)
        setPeers(new Map(there.map((p) => [p.id, p])))
        mice.start(there)
        views.current = new Map(there.map((p) => [p.id, p.view]))
        client.invalidateQueries({ queryKey: ['canvas'] }) // what changed while it was away
        break
      }
      case 'join': {
        const p = m.peer as CanvasPeer
        setPeers((all) => new Map(all).set(p.id, p))
        break
      }
      case 'leave':
        setPeers((all) => {
          const next = new Map(all)
          next.delete(m.id as string)
          return next
        })
        if (follow.current === m.id) setFollowing('')
        break
      case 'cursor':
        mice.move(m.id as string, m.cursor as CanvasPeer['cursor'])
        break
      case 'view':
        views.current.set(m.id as string, m.view as CanvasPeer['view'])
        if (follow.current === m.id) look(m.view as CanvasPeer['view'])
        break
      case 'drag': {
        const moved = new Map((m.items as (Box & { id: number })[]).map((i) => [String(i.id), i]))
        for (const id of busy.current) moved.delete(id)
        setNodes((all) =>
          all.map((n) => {
            const to = moved.get(n.id)
            return to ? { ...n, position: { x: to.x, y: to.y }, width: to.w, height: to.h } : n
          }),
        )
        break
      }
      case 'item': {
        const item = m.item as CanvasItem
        put((all) => all.set(item.id, item))
        if (String(m.by).startsWith('agent:')) mark(m.by as string, item.x + item.w / 2, item.y)
        break
      }
      case 'removed':
        put((all) => all.delete(m.id as number))
        if (String(m.by).startsWith('agent:')) mark(m.by as string, m.x as number, m.y as number)
        break
      case 'agents':
        client.invalidateQueries({ queryKey: ['canvas'] })
        break
    }
  }
  useEffect(() => {
    handler.current = handle
  })
  useEffect(() => {
    let retry = 0
    let closed = false
    const open = () => {
      const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/canvas`)
      socket.current = ws
      ws.onmessage = (e) => {
        try {
          handler.current(JSON.parse(e.data as string))
        } catch {
          /* not for us */
        }
      }
      ws.onclose = () => {
        if (!closed) retry = window.setTimeout(open, 2000)
      }
    }
    open()
    return () => {
      closed = true
      window.clearTimeout(retry)
      socket.current?.close()
    }
  }, [])

  // A few times a second at most: what this browser tells the others.
  const [throttled] = useState(() => new Map<string, Throttle>())
  const often = (key: string, f: () => void, every = 50) => throttle(throttled, key, f, every)
  const pointer = (screen: { x: number; y: number } | null) => {
    if (!screen) return often('cursor', () => send({ type: 'cursor' }))
    const at = flow.screenToFlowPosition(screen)
    often('cursor', () => send({ type: 'cursor', x: at.x, y: at.y }))
  }
  const middle = (v: Viewport) => {
    const box = stage.current?.getBoundingClientRect()
    const w = box?.width ?? 0
    const h = box?.height ?? 0
    return { x: (w / 2 - v.x) / v.zoom, y: (h / 2 - v.y) / v.zoom, zoom: v.zoom }
  }
  const { remove, create } = desk
  const save = (id: number, patch: Patch) => desk.change({ id, ...patch })
  const adjust = (id: number, patch: Patch) => desk.adjust({ id, ...patch })
  const raise = (ids: string[]) =>
    setNodes((all) => all.map((n) => (ids.includes(n.id) && n.type !== 'area' ? { ...n, zIndex: ITEMS + top() + 1 } : n)))
  const front = (item: CanvasItem) => item.kind !== 'area' && item.z < top()

  // What this browser drags: from where each thing started, what is dragged
  // itself and what an area takes along, and what stays, to be in line with.
  const drag = useRef<{ grabbed: string[]; from: Map<string, Spot>; box: Box & { area?: boolean }; still: Spot[]; at: Map<string, { x: number; y: number }> } | null>(null)
  const dragStart = (grabbed: ItemNode[]) => {
    const all = flow.getNodes().map(spotOf)
    const ids = grabbed.map((n) => n.id)
    const held = all.filter((s) => ids.includes(s.id))
    if (held.length === 0) return
    const along = all.filter((s) => !ids.includes(s.id) && !s.pinned && held.some((h) => h.area && isIn(s, h)))
    const moved = [...held, ...along]
    const view = seen()
    drag.current = {
      grabbed: ids,
      from: new Map(moved.map((s) => [s.id, s])),
      box: held.length === 1 ? held[0] : around(held),
      still: all.filter((s) => !moved.includes(s) && s.x < view.x + view.w && view.x < s.x + s.w && s.y < view.y + view.h && view.y < s.y + s.h),
      at: new Map(),
    }
    for (const s of moved) busy.current.add(s.id)
    setMoving(true)
    raise(ids)
  }
  const placed = (at: Map<string, { x: number; y: number }>) =>
    setNodes((all) => all.map((n) => (at.has(n.id) ? { ...n, position: at.get(n.id)! } : n)))
  const dragging = (node: ItemNode) => {
    const d = drag.current
    const start = d?.from.get(node.id)
    if (!d || !start) return
    const [dx, dy] = [node.position.x - start.x, node.position.y - start.y]
    const by = snap({ ...d.box, x: d.box.x + dx, y: d.box.y + dy }, d.still, 8 / flow.getZoom())
    d.at = new Map([...d.from.values()].map((s) => [s.id, { x: s.x + dx + by.dx, y: s.y + dy + by.dy }]))
    placed(d.at)
    setGuides(by.guides)
    const items = [...d.from.values()].map((s) => ({ id: Number(s.id), ...d.at.get(s.id)!, w: s.w, h: s.h }))
    often('drag', () => send({ type: 'drag', items }))
  }
  const dragStop = () => {
    const d = drag.current
    if (!d) return
    drag.current = null
    for (const id of d.from.keys()) busy.current.delete(id)
    setMoving(false)
    setGuides([])
    placed(d.at)
    desk.change(
      ...[...d.at].flatMap(([key, at]) => {
        const item = items.get(Number(key))
        if (!item) return []
        const up = d.grabbed.includes(key) && front(item)
        return item.x !== at.x || item.y !== at.y || up ? [{ id: item.id, ...at, ...(up && { front: true }) }] : []
      }),
    )
  }
  // A drag that the canvas gave up, as when a second finger zooms, ends
  // without telling: everything goes back to where it is.
  const letGo = useRef(() => {})
  useEffect(() => {
    letGo.current = () => {
      if (!drag.current) return
      for (const id of drag.current.from.keys()) busy.current.delete(id)
      drag.current = null
      setMoving(false)
      setGuides([])
      put(() => {})
    }
  })
  useEffect(() => {
    const up = (e: Event) => {
      if ('touches' in e && (e as TouchEvent).touches.length > 0) return
      window.setTimeout(() => letGo.current(), 50)
    }
    const kinds = ['mouseup', 'touchend', 'touchcancel']
    for (const kind of kinds) window.addEventListener(kind, up, true)
    return () => {
      for (const kind of kinds) window.removeEventListener(kind, up, true)
    }
  }, [])

  const high = useRef(0) // how high what is resized was
  const sizing = (id: number, rect: Rect | null, done = false) => {
    const key = String(id)
    if (!rect) {
      busy.current.add(key)
      high.current = flow.getNode(key)?.height ?? 0
      setMoving(true)
      raise([key])
      return
    }
    const at = { x: rect.x, y: rect.y, w: rect.width, h: rect.height }
    if (!done) return often('drag', () => send({ type: 'drag', items: [{ id, ...at }] }))
    busy.current.delete(key)
    setMoving(false)
    const item = items.get(id)
    if (!item) return
    // A height that a person chose is no longer that of what it shows.
    const { h, ...rest } = at
    const chosen = !item.fit || Math.abs(h - high.current) > 2
    desk.change({ id, ...rest, ...(chosen && { h, ...(item.fit && { fit: false }) }), ...(front(item) && { front: true }) })
  }
  // How high what a window shows is. On the whole screen it is another, and
  // doesn't count. Each browser shows its own; the server keeps the last, for
  // who opens the canvas and for the agents.
  const measured = (id: number, height: number | null) => {
    if (full === id) return
    const h = height === null ? null : Math.max(180, Math.min(TALLEST, height + TITLE))
    setTall((all) => {
      if ((all.get(id) ?? null) === h) return all
      const next = new Map(all)
      if (h === null) next.delete(id)
      else next.set(id, h)
      return next
    })
    if (h !== null) later('fit-' + id, () => {
      const item = latest.current.get(id)
      if (item?.fit && Math.abs(item.h - h) > 4) adjust(id, { h })
    })
  }
  const latest = useRef(items)
  useEffect(() => {
    latest.current = items
  })

  const note = (at: { x: number; y: number } = middle(flow.getViewport())) => create({ kind: 'note', text: '', x: at.x - 130, y: at.y - 90 })
  // seen is the part of the canvas this browser shows.
  const seen = (): Box => {
    const v = flow.getViewport()
    const box = stage.current?.getBoundingClientRect()
    return { x: -v.x / v.zoom, y: -v.y / v.zoom, w: (box?.width ?? 0) / v.zoom, h: (box?.height ?? 0) / v.zoom }
  }
  // A new area goes around what is chosen, or in the middle of what is seen.
  const area = (where?: { x: number; y: number }) => {
    const chosen = nodes.filter((n) => n.selected && n.type !== 'area').map(spotOf)
    const view = seen()
    const at =
      chosen.length > 1
        ? around(chosen.map((s) => ({ x: s.x - GAP, y: s.y - GAP, w: s.w + 2 * GAP, h: s.h + 2 * GAP })))
        : where
          ? { x: where.x, y: where.y, w: Math.max(300, view.w * 0.4), h: Math.max(200, view.h * 0.4) }
          : { x: view.x + view.w * 0.2, y: view.y + view.h * 0.2, w: Math.max(300, view.w * 0.6), h: Math.max(200, view.h * 0.6) }
    create({ kind: 'area', text: '', color: 'blue', ...at }).then((item) => item && setNaming(item.id))
  }

  // A window that takes the whole screen does it only for who asked: it is
  // in the address, and going back leaves it.
  const full = fullAt(at)
  const fill = (id: number | null) => navigate(id === null ? '/' : { pathname: '/', hash: fullHash(id) })

  // show brings a window to the front and into view, or to the whole screen
  // where that is how windows are seen: on a phone, or while another is so.
  const show = (item: CanvasItem) => {
    if (mobile) minimiseOwn() // one of one's own would cover it
    if (item.kind === 'window' && (mobile || full)) return fill(item.id)
    if (at) navigate('/') // the settings, or a window, over the canvas
    setFollowing('')
    setNodes((all) => all.map((n) => ({ ...n, selected: n.id === String(item.id) })))
    const box = stage.current?.getBoundingClientRect()
    const [w, h] = [item.w, item.fit ? (tall.get(item.id) ?? item.h) : item.h]
    const side = mobile ? 24 : 160 // for the agents' bar
    const zoom = Math.min(1, ((box?.width ?? 1280) - side) / w, ((box?.height ?? 800) - 140) / h)
    flow.setCenter(item.x + w / 2, item.y + h / 2, { zoom, duration: 350 })
  }
  const opened = useRef(new Set<string>()) // on their way: asked twice, they open once
  const open = (path: string) => {
    const thing = thingOf(path)
    const there = [...items.values()].find((i) => i.kind === 'window' && thingOf(i.path) === thing)
    if (there) {
      const elsewhere = path !== thing && path !== there.path
      if (elsewhere || front(there)) desk.adjust({ id: there.id, front: true, ...(elsewhere && { path }) })
      return show(there)
    }
    if (opened.current.has(thing)) return
    opened.current.add(thing)
    const center = middle(flow.getViewport())
    const [w, h] = sizeOf(path)
    let [x, y] = [center.x - w / 2, center.y - h / 2]
    while ([...items.values()].some((i) => Math.hypot(i.x - x, i.y - y) < 24)) [x, y] = [x + 40, y + 40]
    create({ kind: 'window', path, x, y, w, h })
      .then((item) => item && show(item))
      .finally(() => opened.current.delete(thing))
  }
  const opens = useRef(open)
  useEffect(() => {
    opens.current = open
  })
  const ready = canvas.isSuccess && (items.size > 0 || canvas.data.items.length === 0)
  useEffect(() => (ready ? onOpenWindow((path) => opens.current(path)) : undefined), [ready])
  // The window that took the screen was closed, here or by someone else.
  const gone = full !== null && ready && !items.has(full)
  useEffect(() => {
    if (gone) navigate('/', { replace: true })
  }, [gone, navigate])

  const press = (key: Shortcut) => {
    if (key === 'search') return setSearching(true)
    if (at) return // over the canvas is something else
    if (key === 'undo') desk.undo()
    else desk.redo()
  }
  const pressed = useRef(press)
  useEffect(() => {
    pressed.current = press
  })
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      const key = shortcutOf(e)
      if (!key) return
      e.preventDefault()
      pressed.current(key)
    }
    window.addEventListener('keydown', down)
    return () => window.removeEventListener('keydown', down)
  }, [])

  // The keys that are held, and the wheel, over the canvas and its windows.
  const held = useHeld(stage, () => !!at || !!document.querySelector('[role="dialog"], [role="menu"]'))
  const zoom = (e: WheelEvent, where: { x: number; y: number }) => {
    const { deltaX, deltaY, deltaMode, ctrlKey, metaKey } = e
    stage.current
      ?.querySelector('.react-flow__pane')
      ?.dispatchEvent(new WheelEvent('wheel', { clientX: where.x, clientY: where.y, deltaX, deltaY, deltaMode, ctrlKey, metaKey, bubbles: true, cancelable: true }))
  }
  const zooms = useRef(zoom)
  useEffect(() => {
    zooms.current = zoom
  })
  useEffect(() => {
    // Two fingers on a note zoom the canvas, and not the page around it.
    const el = stage.current
    const wheel = (e: WheelEvent) => {
      if (!(e.ctrlKey || e.metaKey) || !(e.target as Element).closest('.nowheel')) return
      e.preventDefault()
      e.stopPropagation()
      zooms.current(e, { x: e.clientX, y: e.clientY })
    }
    el?.addEventListener('wheel', wheel, { capture: true, passive: false })
    return () => el?.removeEventListener('wheel', wheel, { capture: true })
  }, [])
  // With the space held, the mouse takes the canvas, over anything on it.
  const hand = useRef<{ x: number; y: number; view: Viewport } | null>(null)

  const edit = (item: CanvasItem) => {
    const thing = thingAt(item)
    if (!thing) return
    // A window on the whole screen is over everything: it comes back after.
    if (full !== null) navigate('/')
    setEditing({ ...thing, back: full })
  }
  const edited = (list: Editable['list'], message?: string) => {
    client.invalidateQueries({ queryKey: [list] })
    if (message) toast.success(message)
    if (editing?.back) fill(editing.back)
    setEditing(null)
  }
  const discard = (item: CanvasItem) =>
    (item.kind === 'note' && item.text.trim() ? ask(t('Delete this note?')) : Promise.resolve(true)).then((yes) => yes && remove(item.id))

  // What the right button offers, by what is under it.
  const under = clicked.id === null ? undefined : items.get(clicked.id)
  const far = clicked.far // two clicks bring a window near from there, and else give it the whole screen
  const several = nodes.filter((n) => n.selected && n.type !== 'area').length > 1
  const pin = (item: CanvasItem): MenuAction => ({
    label: item.pinned ? t('Unpin') : t('Pin'),
    icon: item.pinned ? PinOff : Pin,
    onSelect: () => save(item.id, { pinned: !item.pinned }),
  })
  const together: MenuAction[] = several ? [{ label: t('Area around what is chosen'), icon: Frame, onSelect: () => area() }] : []
  const offered = (item?: CanvasItem): MenuAction[] => {
    switch (item?.kind) {
      case 'window': {
        const height = tall.get(item.id)
        return [
          ...(thingAt(item) ? [{ label: t('Edit'), icon: Pencil, onSelect: () => edit(item) }] : []),
          { label: t('See up close'), icon: Scan, keys: far ? t('double click') : undefined, onSelect: () => show(item) },
          { label: t('Full screen'), icon: Maximize2, keys: far ? undefined : t('double click'), onSelect: () => fill(item.id) },
          ...(item.fit || height !== undefined
            ? [
                {
                  label: item.fit ? t('Choose the height') : t('As high as what it shows'),
                  icon: FoldVertical,
                  onSelect: () => save(item.id, item.fit ? { fit: false } : { fit: true, h: height ?? item.h }),
                },
              ]
            : []),
          { label: t('Only for me'), icon: PictureInPicture2, onSelect: () => openOwn(item.path) },
          pin(item),
          ...together,
          'separator',
          { label: t('Close the window'), icon: X, onSelect: () => remove(item.id) },
        ]
      }
      case 'note':
        return [
          { label: t('See up close'), icon: Scan, onSelect: () => show(item) },
          {
            label: t('Duplicate'),
            icon: Copy,
            onSelect: () => create({ kind: 'note', text: item.text, color: item.color, x: item.x + GAP, y: item.y + GAP, w: item.w, h: item.h }),
          },
          pin(item),
          ...together,
          'separator',
          { label: t('Delete the note'), icon: Trash2, danger: true, onSelect: () => discard(item) },
        ]
      case 'area':
        return [
          { label: t('Rename'), icon: Pencil, keys: t('double click'), onSelect: () => setNaming(item.id) },
          { label: t('Go to the area'), icon: Scan, onSelect: () => show(item) },
          pin(item),
          'separator',
          { label: t('Delete the area'), icon: Trash2, danger: true, onSelect: () => remove(item.id) },
        ]
    }
    return [
      { label: t('Open a window'), icon: Plus, keys: 'Ctrl+K', onSelect: () => setSearching(true) },
      { label: t('Note here'), icon: StickyNote, keys: t('double click'), onSelect: () => note(clicked) },
      several ? together[0] : { label: t('Area here'), icon: Frame, onSelect: () => area(clicked) },
      'separator',
      { label: t('Undo'), icon: Undo2, keys: 'Ctrl+Z', onSelect: () => desk.undo() },
      { label: t('Redo'), icon: Redo2, keys: 'Ctrl+Shift+Z', onSelect: () => desk.redo() },
      'separator',
      { label: t('See everything'), icon: Scan, onSelect: () => flow.fitView({ padding: 0.15, maxZoom: 1, duration: 250 }) },
    ]
  }

  const does = useSame({
    save,
    adjust,
    remove,
    sizing,
    pointer,
    fill,
    go: (path: string) => void navigate(path),
    press,
    measured,
    see: show,
    edit,
    discard,
    listen: held.listen,
    zoom,
    name: setNaming,
  })
  // The same names are the same map, however many times what has them came.
  const named = JSON.stringify([...new Set([...items.values()].filter((i) => i.kind === 'window').map((i) => i.path))].map((path) => [path, names(path)]))
  const titles = useMemo(() => new Map(JSON.parse(named) as [string, string][]), [named])
  const board: Board = useMemo(() => ({ ...does, titles, full, tall, naming }), [does, titles, full, tall, naming])
  // What was made here opens at once.
  const added = (list: 'browsers' | 'phones' | 'environments') => (slug: string) => {
    client.invalidateQueries({ queryKey: [list] })
    setAdding(undefined)
    openWindow(`/${list}/${slug}`)
  }
  const there = new Set([...items.values()].filter((i) => i.kind === 'window').map((i) => thingOf(i.path)))
  // What opens in a window: the things of Nexus that are one each, and every
  // agent, browser, phone and environment.
  const thing = (path: string, name: string, face: ReactNode, sign?: Group['things'][number]['sign']) => ({
    key: path,
    name,
    face,
    sign,
    note: there.has(path) ? t('is open') : undefined,
    go: () => openWindow(path),
    mine: () => openOwn(path),
  })
  const openable: Group[] = [
    { name: t('Nexus'), things: windows.map((w) => thing(w.path, t(w.name), <w.icon className="size-4" />)) },
    {
      name: t('Agents'),
      add: { label: t('New agent'), go: () => setAdding('agent') },
      things: (agents.data ?? []).map((a) => thing('/agents/' + a.slug, a.name, <Mark name={a.slug} size={18} />)),
    },
    {
      name: t('Browsers'),
      add: { label: t('New browser'), go: () => setAdding('browser') },
      things: (browsers.data?.browsers ?? []).map((b) =>
        thing('/browsers/' + b.slug, b.name, <Globe className="size-4" />, b.requests.length > 0 ? 'waiting' : b.state ? 'live' : 'off'),
      ),
    },
    {
      name: t('Phones'),
      add: { label: t('New phone'), go: () => setAdding('phone') },
      things: (phones.data?.phones ?? []).map((p) =>
        thing('/phones/' + p.slug, p.name, <Smartphone className="size-4" />, p.state.booting ? 'waiting' : p.state.running ? 'live' : 'off'),
      ),
    },
    {
      name: t('Environments'),
      add: { label: t('New environment'), go: () => setAdding('environment') },
      things: (environments.data ?? []).map((e) => thing('/environments/' + e.slug, e.name, <Server className="size-4" />, e.enabled ? 'live' : 'off')),
    },
  ]
  const placesOf = (kind: 'area' | 'note', face: ReactNode) =>
    [...items.values()]
      .filter((i) => i.kind === kind && i.text.trim())
      .map((i) => ({ key: String(i.id), name: i.text.trim().replace(/\s+/g, ' ').slice(0, 200), face, go: () => show(i) }))

  // A line from the window of each agent to those of what it uses now: the
  // browser and the phone it drives, and the environment it works in.
  const windowAt = (path: string) => {
    const item = [...items.values()].find((i) => i.kind === 'window' && thingOf(i.path) === path)
    return item && nodes.find((n) => n.id === String(item.id))
  }
  const lines = (agents.data ?? []).flatMap((a) => {
    const from = isOpen(a.turn) || a.jobs.length > 0 ? windowAt('/agents/' + a.slug) : undefined
    if (!from) return []
    const who = 'agent:' + a.slug
    const running = isOpen(a.turn)
    const uses = [
      ...(running ? (browsers.data?.browsers ?? []).filter((b) => b.state?.tabs.some((tab) => tab.driver === who)).map((b) => '/browsers/' + b.slug) : []),
      ...(running ? (phones.data?.phones ?? []).filter((p) => p.state.driver === who).map((p) => '/phones/' + p.slug) : []),
      ...(environments.data ?? [])
        .filter((e) => (running && a.environment_slug === e.slug) || a.jobs.some((j) => j.connection === e.slug))
        .map((e) => '/environments/' + e.slug),
    ]
    return uses.flatMap((path) => {
      const to = windowAt(path)
      return to ? [{ key: who + path, from: spotOf(from), to: spotOf(to), color: colorOf(who) }] : []
    })
  })
  const others = [...peers.values()]
  const given = canvas.data?.agents ?? []
  const empty = canvas.isSuccess && items.size === 0

  return (
    <div
      ref={stage}
      className={`desk absolute inset-0 overflow-hidden ${moving ? 'canvas-moving' : ''}`}
      onPointerMove={(e) => {
        held.check(e)
        pointer({ x: e.clientX, y: e.clientY })
      }}
      onContextMenu={(e) => {
        const el = e.target as HTMLElement
        // The bars, what is open over the canvas and a text that is written
        // have the browser's own menu.
        if (!el.closest('.react-flow') || el.closest('.react-flow__panel, .canvas-window[popover], textarea, input')) return
        e.preventDefault()
        const id = el.closest<HTMLElement>('.react-flow__node')?.dataset.id
        setClicked({ id: id ? Number(id) : null, far: flow.getZoom() < FAR, ...flow.screenToFlowPosition({ x: e.clientX, y: e.clientY }) })
        menu.current?.dispatchEvent(new MouseEvent('contextmenu', { clientX: e.clientX, clientY: e.clientY, bubbles: true, cancelable: true }))
      }}
      onPointerLeave={() => pointer(null)}
      onDoubleClick={(e) => {
        if ((e.target as HTMLElement).classList.contains('react-flow__pane')) note(flow.screenToFlowPosition({ x: e.clientX, y: e.clientY }))
      }}
    >
      <BoardOf.Provider value={board}>
        <ReactFlow<ItemNode>
          nodes={nodes}
          nodeTypes={nodeTypes}
          onNodesChange={(changes) => setNodes((all) => changes.applyTo(all))}
          onNodeClick={(_, node) => {
            if (front(node.data.item)) desk.adjust({ id: node.data.item.id, front: true })
          }}
          onNodeDragStart={(_, node, all) => dragStart(all.length ? all : [node])}
          onNodeDrag={(_, node) => dragging(node)}
          onNodeDragStop={dragStop}
          onSelectionDragStart={(_, all) => dragStart(all)}
          onSelectionDrag={(_, all) => all[0] && dragging(all[0])}
          onSelectionDragStop={dragStop}
          onMoveStart={(e, v) => {
            glide(v.zoom)
            window.clearTimeout(resting.current)
            setMoving(true)
            if (e && follow.current) setFollowing('') // who moves on their own stops following
          }}
          onMove={(_, v) => {
            away(v.zoom)
            glide(v.zoom)
            often('view', () => send({ type: 'view', ...middle(v) }), 120)
          }}
          onMoveEnd={(e, v) => {
            glide(null)
            // Between two turns of the wheel the zoom goes on: a window that
            // came under the mouse must not take the next one.
            window.clearTimeout(resting.current)
            if (e?.type === 'wheel') resting.current = window.setTimeout(() => setMoving(false), REST)
            else setMoving(false)
            localStorage.setItem(VIEW, JSON.stringify(v))
          }}
          minZoom={0.05}
          maxZoom={2}
          deleteKeyCode={null}
          zoomOnDoubleClick={false}
          elevateNodesOnSelect={false}
          nodesConnectable={false}
          panOnScroll={false}
          multiSelectionKeyCode="Shift"
          panActivationKeyCode={null}
          zoomActivationKeyCode={null}
          proOptions={{ hideAttribution: true }}
          forceColorMode="dark"
        >
          <Background variant={BackgroundVariant.Dots} gap={28} size={1.4} color="rgb(255 255 255 / 0.13)" />
          <ViewportPortal>
            <Lines lines={lines} />
            <div className="pointer-events-none absolute top-0 left-0" style={{ zIndex: MOMENT }}>
              {guides.length > 0 && (
                <svg className="absolute size-px overflow-visible" aria-hidden>
                  {guides.map((g, i) => (
                    <line key={i} {...g} vectorEffect="non-scaling-stroke" strokeWidth={1.5} stroke="var(--ocre)" />
                  ))}
                </svg>
              )}
              <Others mice={mice} people={others.map((p) => ({ id: p.id, name: p.name, color: colorOf(p.who) }))} />
              {acted.map((a) => (
                <Cursor key={a.key} x={a.x} y={a.y} name={nameOf(a.who)} color={colorOf(a.who)} agent />
              ))}
            </div>
          </ViewportPortal>

          <div
            className="canvas-hand"
            onPointerDown={(e) => {
              if (e.button !== 0) return
              e.currentTarget.setPointerCapture(e.pointerId)
              hand.current = { x: e.clientX, y: e.clientY, view: flow.getViewport() }
              setFollowing('')
            }}
            onPointerMove={(e) => {
              const from = hand.current
              if (from) flow.setViewport({ ...from.view, x: from.view.x + e.clientX - from.x, y: from.view.y + e.clientY - from.y })
            }}
            onLostPointerCapture={() => (hand.current = null)}
          />

          <Panel position="bottom-center" className="canvas-tools">
            <div className="glass-float flex items-center gap-1 rounded-full p-1.5">
              <WindowMenu groups={openable} />
              <QuestionsButton />
              <IconButton label={t('Note')} icon={StickyNote} onClick={() => note()} />
              <IconButton label={t('Area')} icon={Frame} hint={t('Area: a named ground that takes its windows along')} className="max-md:hidden" onClick={() => area()} />
              <IconButton label={t('Search')} icon={SearchIcon} hint={t('Search: Ctrl+K')} onClick={() => setSearching(true)} />
              <span className="mx-1 h-5 w-px bg-border" />
              <IconButton label={t('Zoom out')} icon={ZoomOut} className="max-md:hidden" onClick={() => flow.zoomOut({ duration: 150 })} />
              <IconButton label={t('Zoom in')} icon={ZoomIn} className="max-md:hidden" onClick={() => flow.zoomIn({ duration: 150 })} />
              <IconButton label={t('See everything')} icon={Scan} onClick={() => flow.fitView({ padding: 0.15, maxZoom: 1, duration: 250 })} />
              <span className="mx-1 h-5 w-px bg-border" />
              <IconButton label={t('Agents on the desk')} icon={Bot} onClick={() => setAccess(true)} />
              <span className="relative inline-flex">
                <IconButton label={t('Settings')} icon={Settings} to="/settings" hint={news ? t('Settings: a newer Nexus is out') : undefined} />
                {news && <span className="pointer-events-none absolute top-0.5 right-0.5 size-2 rounded-full bg-paper" />}
              </span>
            </div>
          </Panel>

          <Panel position="top-right" className="canvas-people">
            <div className="flex flex-col items-end gap-1.5">
              {others.length > 0 && (
                <div className="glass-pill flex items-center gap-1 p-1">
                  {others.map((p) => (
                    <button
                      key={p.id}
                      type="button"
                      title={following === p.id ? t('Stop following {name}', { name: p.name }) : t('Follow {name}', { name: p.name })}
                      aria-pressed={following === p.id}
                      className="rounded-[30%] p-0.5 outline-offset-2 aria-pressed:outline-2"
                      style={{ outlineColor: colorOf(p.who) }}
                      onClick={() => {
                        if (following === p.id) return setFollowing('')
                        setFollowing(p.id)
                        look(views.current.get(p.id))
                      }}
                    >
                      <Mark name={p.who} size={24} />
                    </button>
                  ))}
                </div>
              )}
              {following && peers.get(following) && (
                <span className="glass-pill flex items-center gap-1.5 py-1 pr-1 pl-3 text-xs">
                  <UserCheck className="size-3.5" />
                  {t('Following {name}', { name: peers.get(following)!.name })}
                  <IconButton label={t('Stop following')} icon={X} className="size-6" onClick={() => setFollowing('')} />
                </span>
              )}
            </div>
          </Panel>

          {empty && (
            <Panel position="top-center" className="pointer-events-none" style={{ marginTop: '30vh' }}>
              <p className="text-center text-sm text-muted-foreground">
                {t('The desk is empty. Open a window or put a note, below; a double click puts a note there.')}
              </p>
            </Panel>
          )}
        </ReactFlow>
      </BoardOf.Provider>
      <AgentsBar agents={agents.data ?? []} />
      {searching && (
        <Search
          groups={[
            { name: t('Areas'), things: placesOf('area', <Frame className="size-4" />) },
            ...openable,
            { name: t('Notes'), things: placesOf('note', <StickyNote className="size-4" />) },
            { name: t('Settings'), things: sections.map((x) => ({ key: x.path, name: t(x.name), face: <x.icon className="size-4" />, go: () => navigate(x.path) })) },
          ]}
          over={full !== null}
          onClose={() => setSearching(false)}
        />
      )}
      {adding === 'agent' && <AgentForm onClose={() => setAdding(undefined)} />}
      {adding === 'browser' && agents.data && <BrowserForm agents={agents.data} onSaved={added('browsers')} onClose={() => setAdding(undefined)} />}
      {adding === 'environment' && agents.data && <EnvironmentForm agents={agents.data} onSaved={added('environments')} onClose={() => setAdding(undefined)} />}
      {adding === 'phone' && agents.data && environments.data && (
        <PhoneForm
          agents={agents.data}
          environments={environments.data.filter((e) => e.kind === 'ssh')}
          onSaved={added('phones')}
          onClose={() => setAdding(undefined)}
        />
      )}
      {access && <Access agents={agents.data ?? []} given={given} onClose={() => setAccess(false)} />}
      {editing?.list === 'agents' && agents.data?.some((a) => a.slug === editing.slug) && (
        <AgentForm agent={agents.data.find((a) => a.slug === editing.slug)} onClose={() => edited('agents')} />
      )}
      {editing?.list === 'browsers' && agents.data && browsers.data?.browsers.some((b) => b.slug === editing.slug) && (
        <BrowserForm
          browser={browsers.data.browsers.find((b) => b.slug === editing.slug)}
          agents={agents.data}
          onSaved={() => edited('browsers', t('Browser saved'))}
          onClose={() => edited('browsers')}
        />
      )}
      {editing?.list === 'phones' && agents.data && environments.data && phones.data?.phones.some((p) => p.slug === editing.slug) && (
        <PhoneForm
          phone={phones.data.phones.find((p) => p.slug === editing.slug)}
          agents={agents.data}
          environments={environments.data.filter((e) => e.kind === 'ssh')}
          onSaved={() => edited('phones', t('Phone saved'))}
          onClose={() => edited('phones')}
        />
      )}
      {editing?.list === 'environments' && agents.data && environments.data?.some((e) => e.slug === editing.slug && environmentKinds[e.kind]) && (
        <EnvironmentForm
          environment={environments.data.find((e) => e.slug === editing.slug)}
          agents={agents.data}
          onSaved={() => edited('environments', t('Environment saved'))}
          onClose={() => edited('environments')}
        />
      )}
      {/* The menu opens at the mouse from here, and not from the canvas itself:
          on a phone it would take a long touch from what is over it. */}
      <ContextMenu actions={offered(under)} focusBack={false}>
        <span ref={menu} className="fixed size-0" aria-hidden />
      </ContextMenu>
    </div>
  )
}

type Throttle = { at: number; timer: number }

// throttle runs f now if it didn't run in the last every milliseconds, or
// then, with the last f given.
function throttle(kept: Map<string, Throttle>, key: string, f: () => void, every: number) {
  const was = kept.get(key) ?? { at: 0, timer: 0 }
  window.clearTimeout(was.timer)
  const wait = was.at + every - Date.now()
  if (wait <= 0) {
    f()
    kept.set(key, { at: Date.now(), timer: 0 })
  } else {
    kept.set(key, { at: was.at, timer: window.setTimeout(() => throttle(kept, key, f, every), wait) })
  }
}

// later runs f once nothing asked for it again for two seconds.
const waiting = new Map<string, number>()
function later(key: string, f: () => void) {
  window.clearTimeout(waiting.get(key))
  waiting.set(key, window.setTimeout(f, 2000))
}

// Lines go from an agent's window to those of what it uses, under them.
function Lines({ lines }: { lines: { key: string; from: Box; to: Box; color: string }[] }) {
  if (lines.length === 0) return null
  return (
    <svg className="pointer-events-none absolute top-0 left-0 size-px overflow-visible" style={{ zIndex: LINES }} aria-hidden>
      {lines.map(({ key, from, to, color }) => {
        // From the sides that face each other.
        const [dx, dy] = [to.x + to.w / 2 - from.x - from.w / 2, to.y + to.h / 2 - from.y - from.h / 2]
        const beside = Math.abs(dx) / (from.w + to.w) > Math.abs(dy) / (from.h + to.h)
        const end = (b: Box, side: number) =>
          beside ? { x: b.x + b.w / 2 + (side * b.w) / 2, y: b.y + b.h / 2 } : { x: b.x + b.w / 2, y: b.y + b.h / 2 + (side * b.h) / 2 }
        const side = Math.sign(beside ? dx : dy) || 1
        const [a, b] = [end(from, side), end(to, -side)]
        const [mx, my] = [(a.x + b.x) / 2, (a.y + b.y) / 2]
        const curve = beside ? `${mx},${a.y} ${mx},${b.y}` : `${a.x},${my} ${b.x},${my}`
        return (
          <g key={key} stroke={color} fill={color}>
            <path d={`M${a.x},${a.y} C${curve} ${b.x},${b.y}`} fill="none" strokeWidth={2.5} strokeLinecap="round" vectorEffect="non-scaling-stroke" />
            <circle cx={a.x} cy={a.y} r={6} stroke="none" />
            <circle cx={b.x} cy={b.y} r={6} stroke="none" />
          </g>
        )
      })}
    </svg>
  )
}

// Others are the mice of the other people on the canvas.
function Others({ mice, people }: { mice: Mice; people: { id: string; name: string; color: string }[] }) {
  const at = useSyncExternalStore(mice.watch, mice.all)
  return people.map((p) => {
    const cursor = at.get(p.id)
    return cursor && <Cursor key={p.id} {...cursor} name={p.name} color={p.color} />
  })
}

// Cursor is someone's mouse, the same size at any zoom.
function Cursor({ x, y, name, color, agent }: { x: number; y: number; name: string; color: string; agent?: boolean }) {
  const zoom = useZoom()
  return (
    <div className="absolute top-0 left-0 transition-transform duration-75 ease-linear" style={{ transform: `translate(${x}px, ${y}px) scale(${1 / zoom})`, transformOrigin: '0 0' }}>
      <MousePointer2 className="size-5 drop-shadow" style={{ color, fill: color }} />
      <span
        className="absolute top-4 left-4 flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap text-ink-1 shadow"
        style={{ background: color }}
      >
        {agent && <Bot className="size-3" />}
        {name}
      </span>
    </div>
  )
}

// The pages of the windows in sight load first; then those of the others, one
// after another, so that they are there when someone gets to them.
let queued = 0 // how many windows there are
function useTurn() {
  const [come, setCome] = useState(false)
  useEffect(() => {
    const timer = window.setTimeout(() => setCome(true), 1500 + 250 * queued++)
    return () => {
      queued--
      window.clearTimeout(timer)
    }
  }, [])
  return come
}

// Window is a page of Nexus in a frame. Where its page goes, the window
// goes for everyone.
function WindowNode({ data, selected }: NodeProps<ItemNode>) {
  const board = useBoard()
  const item = data.item
  const frame = useRef<HTMLIFrameElement>(null)
  const [src] = useState(item.path)
  const [there, setThere] = useState(false) // what it shows has come
  const turn = useTurn()
  const shown = useRef(item.path) // where the frame is now
  const latest = useRef(item)
  useEffect(() => {
    latest.current = item
    // Someone took the window to another page: the frame goes there too.
    if (item.path !== shown.current && frame.current) {
      shown.current = item.path
      frame.current.contentWindow?.location.replace(item.path)
    }
  }, [item])
  const full = board.full === item.id
  const name = board.titles.get(item.path) ?? item.path
  const height = board.tall.get(item.id)
  const adjust = useRef(board.adjust)
  const go = useRef(board.go)
  const press = useRef(board.press)
  const measured = useRef(board.measured)
  const pointer = useRef(board.pointer)
  const zoom = useRef(board.zoom)
  useEffect(() => {
    adjust.current = board.adjust
    go.current = board.go
    press.current = board.press
    measured.current = board.measured
    zoom.current = full ? () => {} : board.zoom
    // On the whole screen, the mouse isn't on the canvas.
    pointer.current = full ? () => board.pointer(null) : board.pointer
  })
  // The whole screen is the browser's top layer, which takes the window as it
  // is, out of the canvas's zoom, without loading its page again.
  const shell = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const el = shell.current
    if (!full || !el) return
    el.setAttribute('popover', 'manual')
    el.showPopover()
    return () => el.removeAttribute('popover')
  }, [full])
  useEffect(() => {
    if (!full) return
    // An Escape that closed what is over the window isn't for it.
    const leave = (e: KeyboardEvent) => e.key === 'Escape' && !e.defaultPrevented && go.current('/')
    window.addEventListener('keydown', leave)
    return () => window.removeEventListener('keydown', leave)
  }, [full])
  useEffect(() => {
    const told = (e: MessageEvent) => {
      if (e.source !== frame.current?.contentWindow || e.origin !== location.origin) return
      const told = e.data as Told | undefined
      switch (told?.nexus) {
        case 'open':
          return go.current(told.path)
        case 'key':
          return press.current(told.key)
        case 'height':
          return measured.current(latest.current.id, told.height)
        case 'route':
          setThere(true)
          shown.current = told.path
          if (told.path !== latest.current.path) adjust.current(latest.current.id, { path: told.path })
      }
    }
    window.addEventListener('message', told)
    return () => window.removeEventListener('message', told)
  }, [])
  // The mouse over the page is the mouse on the canvas too.
  const watch = () => {
    const win = frame.current?.contentWindow
    if (!win) return
    const on = (e: MouseEvent) => {
      const f = frame.current!
      const box = f.getBoundingClientRect()
      const scale = box.width / (f.offsetWidth || 1)
      return { x: box.left + e.clientX * scale, y: box.top + e.clientY * scale }
    }
    win.addEventListener('pointermove', (e) => frame.current && pointer.current(on(e)))
    // So are the keys held in it, and two fingers that zoom.
    board.listen(win)
    win.addEventListener(
      'wheel',
      (e) => {
        if (!(e.ctrlKey || e.metaKey) || !frame.current) return
        e.preventDefault()
        e.stopPropagation()
        zoom.current(e, on(e))
      },
      { capture: true, passive: false },
    )
  }
  return (
    <>
    <Edges item={item} width={280} height={180} />
    <div
      ref={shell}
      className={`canvas-window glass-window flex size-full flex-col overflow-hidden rounded-2xl text-foreground ${selected ? 'ring-1 ring-paper/40' : ''}`}
    >
      <div
        className={`flex h-9 shrink-0 items-center gap-2 border-b pr-1 pl-3 ${full ? 'nodrag' : item.pinned ? '' : 'canvas-handle cursor-grab active:cursor-grabbing'}`}
        onDoubleClick={() => board.fill(full ? null : item.id)}
      >
        <span className="min-w-0 truncate text-sm font-medium">{name}</span>
        <span className="nodrag ml-auto flex shrink-0 items-center">
          {!full && (item.fit || height !== undefined) && (
            <IconButton
              label={item.fit ? t('Choose the height') : t('As high as what it shows')}
              icon={FoldVertical}
              aria-pressed={item.fit}
              className="size-7 text-muted-foreground aria-pressed:text-ocre"
              onClick={() => board.save(item.id, item.fit ? { fit: false } : { fit: true, h: height ?? item.h })}
            />
          )}
          {thingAt(item) && <IconButton label={t('Edit')} icon={Pencil} className="size-7 text-muted-foreground" onClick={() => board.edit(item)} />}
          {!full && (
            <IconButton
              label={t('Only for me')}
              hint={t('Only for me: a copy fixed on my screen')}
              icon={PictureInPicture2}
              className="size-7 text-muted-foreground"
              onClick={() => openOwn(item.path)}
            />
          )}
          {!full && <PinButton item={item} />}
          <IconButton
            label={full ? t('Leave full screen') : t('Full screen')}
            icon={full ? Minimize2 : Maximize2}
            className="size-7"
            onClick={() => board.fill(full ? null : item.id)}
          />
          <IconButton label={t('Close the window')} icon={X} className="size-7" onClick={() => board.remove(item.id)} />
        </span>
      </div>
      <div className="canvas-page relative min-h-0 flex-1">
        <iframe ref={frame} src={src} loading={turn ? 'eager' : 'lazy'} title={name} onLoad={watch} className="nodrag nowheel size-full border-0 bg-transparent" />
        {!full && <Cover item={item} />}
        {!there && <Loader2 className="pointer-events-none absolute top-1/2 left-1/2 -mt-2.5 -ml-2.5 size-5 animate-spin text-muted-foreground" />}
      </div>
    </div>
    </>
  )
}

// Cover makes a card of a window, far away or while Ctrl is held: it is then
// taken by any point, and two clicks bring it near; on a phone, one.
function Cover({ item }: { item: CanvasItem }) {
  const board = useBoard()
  const mobile = useIsMobile()
  const see = () => board.see(item)
  return (
    <div
      className={`canvas-cover ${item.pinned ? '' : 'canvas-handle cursor-grab active:cursor-grabbing'}`}
      onClick={mobile ? see : undefined}
      onDoubleClick={mobile ? undefined : see}
    />
  )
}

// Edges resize something of the canvas, unless it is pinned.
function Edges({ item, width, height }: { item: CanvasItem; width: number; height: number }) {
  const board = useBoard()
  if (item.pinned) return null
  return (
    <NodeResizer
      minWidth={width}
      minHeight={height}
      onResizeStart={() => board.sizing(item.id, null)}
      onResize={(_, p) => board.sizing(item.id, p)}
      onResizeEnd={(_, p) => board.sizing(item.id, p, true)}
    />
  )
}

// PinButton keeps something where it is, for everyone.
function PinButton({ item }: { item: CanvasItem }) {
  const board = useBoard()
  return (
    <IconButton
      label={item.pinned ? t('Unpin') : t('Pin: it stays where it is, with its size')}
      icon={item.pinned ? PinOff : Pin}
      aria-pressed={item.pinned}
      className="size-7 text-muted-foreground aria-pressed:text-ocre"
      onClick={() => board.save(item.id, { pinned: !item.pinned })}
    />
  )
}

// Colors is what a note or an area may be.
function Colors({ item }: { item: CanvasItem }) {
  const board = useBoard()
  return (
    <div className="grid grid-cols-6 gap-1.5 px-1 py-0.5">
      {noteColors.map((c) => (
        <button
          key={c || 'plain'}
          type="button"
          title={t(c || 'plain')}
          aria-label={t(c || 'plain')}
          aria-pressed={item.color === c}
          className={`note-${c || 'plain'} size-5 rounded-full border border-paper/20 aria-pressed:outline-2 aria-pressed:outline-offset-1 aria-pressed:outline-paper/70`}
          onClick={() => board.save(item.id, { color: c })}
        />
      ))}
    </div>
  )
}

// Area is a named ground behind windows and notes: what has its middle in it
// goes along when it is moved, by its name. The rest of it is the canvas.
function AreaNode({ data, selected }: NodeProps<ItemNode>) {
  const board = useBoard()
  const zoom = useZoom()
  const item = data.item
  const writing = board.naming === item.id
  // The name is read from afar too.
  const scale = Math.min(8, Math.max(1, 1 / zoom))
  const done = (text: string) => {
    board.name(null)
    if (text.trim() !== item.text) board.save(item.id, { text: text.trim() })
  }
  const title = 'h-8 max-w-full truncate rounded-xl px-3 text-sm leading-8 font-medium'
  return (
    <div className={`canvas-area note-${item.color || 'plain'} size-full rounded-3xl ${selected ? 'canvas-area-chosen' : ''}`}>
      <Edges item={item} width={200} height={150} />
      <NodeToolbar isVisible={selected && !writing} position={Position.Top} offset={46} className="glass-pill flex items-center gap-1 p-1">
        <Colors item={item} />
        <IconButton label={t('Rename')} icon={Pencil} className="size-7" onClick={() => board.name(item.id)} />
        <IconButton label={t('Go to the area')} icon={Scan} className="size-7" onClick={() => board.see(item)} />
        <PinButton item={item} />
        <IconButton label={t('Delete the area')} hint={t('Delete the area: what is in it stays')} icon={Trash2} className="size-7" onClick={() => board.remove(item.id)} />
      </NodeToolbar>
      <div className="absolute bottom-full left-0 pb-1.5" style={{ width: item.w / scale, transform: `scale(${scale})`, transformOrigin: '0 100%' }}>
        {writing ? (
          <input
            autoFocus
            aria-label={t('Name of the area')}
            placeholder={t('Name of the area')}
            defaultValue={item.text}
            maxLength={60}
            className={`nodrag canvas-area-name pointer-events-auto w-60 outline-none placeholder:text-current/50 ${title}`}
            onBlur={(e) => done(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') e.currentTarget.blur()
              if (e.key === 'Escape') board.name(null)
            }}
          />
        ) : (
          <div
            className={`canvas-area-name pointer-events-auto w-fit ${item.pinned ? '' : 'canvas-handle cursor-grab active:cursor-grabbing'} ${title}`}
            onDoubleClick={() => board.name(item.id)}
          >
            {item.text || t('Area')}
          </div>
        )}
      </div>
    </div>
  )
}

// Note is text on the canvas, saved as it is written.
function NoteNode({ data, selected }: NodeProps<ItemNode>) {
  const board = useBoard()
  const item = data.item
  const [text, setText] = useState(item.text)
  const [focused, setFocused] = useState(false)
  const writing = useRef(false)
  const timer = useRef(0)
  useEffect(() => {
    if (!writing.current) setText(item.text)
  }, [item.text])
  const change = (value: string) => {
    setText(value)
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => board.adjust(item.id, { text: value }), 400)
  }
  return (
    <div className={`canvas-note note-${item.color || 'plain'} flex size-full flex-col rounded-2xl px-1 pb-1 shadow-lg ${selected ? 'ring-1 ring-paper/50' : ''}`}
      // The text takes no mouse when the note is a card: two clicks bring it near.
      onDoubleClick={(e) => (e.target as HTMLElement).closest('.desk')?.matches('[data-far], [data-held]') && board.see(item)}
    >
      <Edges item={item} width={120} height={80} />
      <NodeToolbar isVisible={selected || focused} position={Position.Top} className="glass-pill flex items-center gap-1 p-1">
        <Colors item={item} />
        <PinButton item={item} />
        <IconButton
          label={t('Delete the note')}
          icon={Trash2}
          className="size-7"
          onClick={() => board.discard(item)}
        />
      </NodeToolbar>
      <div className={`h-4 shrink-0 ${item.pinned ? '' : 'cursor-grab active:cursor-grabbing'}`} aria-hidden />
      <textarea
        aria-label={t('Note')}
        placeholder={t('Write here')}
        value={text}
        onChange={(e) => change(e.target.value)}
        onFocus={() => {
          writing.current = true
          setFocused(true)
        }}
        onBlur={() => {
          writing.current = false
          window.setTimeout(() => setFocused(false), 200) // a click on the colors comes first
          window.clearTimeout(timer.current)
          if (text !== item.text) board.adjust(item.id, { text })
        }}
        className="nodrag nowheel min-h-0 flex-1 resize-none rounded-xl bg-transparent px-2.5 pb-2.5 text-sm leading-relaxed outline-none placeholder:text-current/40"
      />
    </div>
  )
}

const nodeTypes = { window: WindowNode, note: NoteNode, area: AreaNode }

// Access is which agents see the desk, and which also change it.
function Access({ agents, given, onClose }: { agents: Agent[]; given: Canvas['agents']; onClose: () => void }) {
  const client = useQueryClient()
  const [access, setAccess] = useState<Record<string, '' | 'see' | 'change'>>(() =>
    Object.fromEntries(given.map((g) => [g.agent_slug, g.can_change ? 'change' : 'see'])),
  )
  const [saving, setSaving] = useState(false)
  const save = () => {
    setSaving(true)
    api('PUT', '/canvas/agents', {
      agents: Object.entries(access)
        .filter(([, v]) => v)
        .map(([agent, v]) => ({ agent, change: v === 'change' })),
    })
      .then(() => {
        client.invalidateQueries({ queryKey: ['canvas'] })
        onClose()
      })
      .catch((e: Error) => toast.error(e.message))
      .finally(() => setSaving(false))
  }
  return (
    <Modal
      title={t('Agents on the desk')}
      description={t('Who sees it knows what is open and where; who changes it also opens, moves and closes windows and notes. People always do both.')}
      onClose={onClose}
    >
      <div className="grid gap-1">
        {agents.map((a) => (
          <label key={a.slug} className="flex items-center gap-3 border-b py-2">
            <Mark name={a.slug} size={24} />
            <span className="min-w-0 flex-1 truncate text-sm">{a.name}</span>
            <NativeSelect size="sm" value={access[a.slug] ?? ''} onChange={(e) => setAccess({ ...access, [a.slug]: e.target.value as '' | 'see' | 'change' })}>
              <option value="">{t('Nothing')}</option>
              <option value="see">{t('Sees')}</option>
              <option value="change">{t('Sees and changes')}</option>
            </NativeSelect>
          </label>
        ))}
        {agents.length === 0 && <p className="text-sm text-muted-foreground">{t('No agents yet.')}</p>}
      </div>
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('Cancel')}
        </Button>
        <Button onClick={save} disabled={saving}>
          {t('Save')}
        </Button>
      </div>
    </Modal>
  )
}

// WindowMenu is what can open in a window: the things of Nexus that are one
// each, and every agent, browser, phone and environment. One that is open
// already is gone to.
function WindowMenu({ groups }: { groups: Group[] }) {
  const [open, setOpen] = useState(false)
  const [find, setFind] = useState('')
  const shown = finding(groups, find)
  const choose = (x: Group['things'][number]) => {
    setOpen(false)
    x.go()
  }
  return (
    <Popover.Root
      open={open}
      onOpenChange={(now) => {
        setOpen(now)
        setFind('')
      }}
    >
      <Popover.Trigger asChild>
        <Button size="sm" className="rounded-full">
          <Plus /> {t('Window')}
        </Button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          side="top"
          sideOffset={14}
          collisionPadding={12}
          aria-label={t('Open a window')}
          className="glass-float z-40 flex max-h-[min(34rem,var(--radix-popover-content-available-height))] w-[min(34rem,calc(100vw-1.5rem))] flex-col rounded-3xl p-3 text-sm text-paper duration-150 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:slide-in-from-bottom-2"
        >
          <Input
            autoFocus
            placeholder={t('Find')}
            aria-label={t('Find')}
            value={find}
            onChange={(e) => setFind(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && shown[0] && choose(shown[0].things[0])}
          />
          <div className="mt-2 grid min-h-0 gap-3 overflow-y-auto">
            {shown.map((group) => (
              <section key={group.name} className="grid gap-1">
                <div className="flex h-8 items-center gap-1 px-2 text-muted-foreground">
                  <h3 className="label-caps">{group.name}</h3>
                  {group.add && (
                    <IconButton
                      label={group.add.label}
                      icon={Plus}
                      className="size-7"
                      onClick={() => {
                        setOpen(false)
                        group.add?.go()
                      }}
                    />
                  )}
                </div>
                <div className="grid grid-cols-2 gap-0.5 sm:grid-cols-3">
                  {group.things.map((x) => (
                    <div key={x.key} className="flex h-9 min-w-0 items-center rounded-xl hover:bg-ink-3">
                      <button type="button" onClick={() => choose(x)} className="flex h-full min-w-0 flex-1 items-center gap-2.5 rounded-xl px-2 text-left outline-none focus-visible:bg-ink-3">
                        <span className="grid w-5 shrink-0 place-items-center text-muted-foreground">{x.face}</span>
                        <span className="min-w-0 truncate">{x.name}</span>
                        <span className="ml-auto flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
                          {x.note}
                          {x.sign && <Sign kind={x.sign} />}
                        </span>
                      </button>
                      {x.mine && (
                        <IconButton
                          label={t('{name}, only for me', { name: x.name })}
                          hint={t('Only for me: fixed on my screen')}
                          icon={PictureInPicture2}
                          className="size-7 shrink-0 text-muted-foreground"
                          onClick={() => {
                            setOpen(false)
                            x.mine?.()
                          }}
                        />
                      )}
                    </div>
                  ))}
                </div>
              </section>
            ))}
            {shown.length === 0 && <p className="px-2 py-3 text-muted-foreground">{t('Nothing with that name.')}</p>}
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}

// QuestionsButton opens what waits for the person, in a window of their own,
// and says how much does.
function QuestionsButton() {
  const { count } = useWaiting()
  return (
    <span className="relative inline-flex">
      <IconButton label={t('Questions')} icon={CircleHelp} onClick={() => openOwn('/questions')} hint={count ? t('Questions: {n} waiting for you', { n: count }) : undefined} />
      {count > 0 && (
        <span className="pointer-events-none absolute -top-1 -right-1 grid h-4.5 min-w-4.5 place-items-center rounded-full bg-ocre px-1 text-[10px] font-semibold text-ink-0">
          {count > 99 ? '99+' : count}
        </span>
      )}
    </span>
  )
}

// AgentsBar is the agents, always at hand, each with how it is: a click goes
// to its window.
function AgentsBar({ agents }: { agents: Agent[] }) {
  const now = useNow(30_000)
  const mobile = useIsMobile()
  if (agents.length === 0) return null
  return (
    <nav
      aria-label={t('Agents')}
      className="glass-float absolute inset-x-0 top-3 z-20 mx-auto flex w-fit max-w-[calc(100%-1.5rem)] gap-1 overflow-auto rounded-3xl p-1.5 [scrollbar-width:none] md:inset-x-auto md:top-1/2 md:left-3 md:mx-0 md:max-h-[calc(100%-8rem)] md:-translate-y-1/2 md:flex-col"
    >
      {agents.map((a) => {
        const state = turnState(a, now)
        return (
          <Tooltip key={a.slug}>
            <TooltipTrigger asChild>
              <button
                type="button"
                aria-label={`${a.name}: ${state.word}`}
                onClick={() => openWindow('/agents/' + a.slug)}
                className="relative shrink-0 rounded-2xl p-1 outline-none hover:bg-ink-3 focus-visible:bg-ink-3"
              >
                <Mark name={a.slug} size={34} className={a.enabled ? undefined : 'opacity-40'} />
                {state.sign !== 'off' && (
                  <span className="absolute right-0 bottom-0 grid size-4 place-items-center rounded-full bg-ink-1">
                    <Sign kind={state.sign} />
                  </span>
                )}
              </button>
            </TooltipTrigger>
            <TooltipContent side={mobile ? 'bottom' : 'right'} className="max-w-72">
              <span className="font-medium">{a.name}</span> · {state.word}
              {state.detail && ` · ${state.detail}`}
            </TooltipContent>
          </Tooltip>
        )
      })}
    </nav>
  )
}
