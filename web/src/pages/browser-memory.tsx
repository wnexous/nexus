import { type PointerEvent, useEffect, useRef, useState } from 'react'
import { Choice } from '@/components/choices'
import type { Browser, BrowserMemory, Browsers } from '@/lib/api'
import { megabytes, useMemory } from '@/lib/browser-memory'
import { locale, t, tn } from '@/lib/i18n'
import { cn } from '@/lib/utils'

// What each browser takes of the container's memory, since one kept open
// once grew to 1.1 GB of 2 GB with nobody using it: the samples Nexus takes
// every two minutes, drawn.

type Line = [number, number][] // [unix seconds, bytes], the oldest first

// A browser takes a lot from 30% of the container, too much from 50%; the
// container is near its limit from 75%, at it from 90%, when Chrome starts to
// lose pages. A lot shows brighter, too much in red: the look has no other
// colours.
const browserLevel = (memory: number, limit: number) => (!limit ? 0 : memory >= limit * 0.5 ? 2 : memory >= limit * 0.3 ? 1 : 0)
const containerLevel = (memory: number, limit: number) => (!limit ? 0 : memory >= limit * 0.9 ? 2 : memory >= limit * 0.75 ? 1 : 0)
const tones = ['', 'text-paper', 'text-tijolo']
const sparks = ['stroke-ink-6', 'stroke-paper', 'stroke-tijolo']
const strokes = ['stroke-paper', 'stroke-paper', 'stroke-tijolo']
const fills = ['fill-paper/5', 'fill-paper/10', 'fill-tijolo/15']
const bars = ['bg-ink-6', 'bg-paper', 'bg-tijolo']

// path draws a line, broken where the browser was closed: a gap longer than
// the step between points.
function path(line: Line, step: number, x: (at: number) => number, y: (bytes: number) => number) {
  let d = ''
  line.forEach(([at, bytes], i) => {
    const gap = i === 0 || at - line[i - 1][0] > step * 2.5
    d += `${gap ? 'M' : 'L'}${x(at).toFixed(1)},${y(bytes).toFixed(1)}`
  })
  return d
}

// area is the same, filled down to the floor.
function area(line: Line, step: number, x: (at: number) => number, y: (bytes: number) => number, floor: number) {
  let d = ''
  let start = 0
  const close = (end: number) => {
    if (end > start) d += `L${x(line[end - 1][0]).toFixed(1)},${floor}L${x(line[start][0]).toFixed(1)},${floor}Z`
  }
  line.forEach(([at, bytes], i) => {
    if (i > 0 && at - line[i - 1][0] > step * 2.5) {
      close(i)
      start = i
    }
    d += `${i === start ? 'M' : 'L'}${x(at).toFixed(1)},${y(bytes).toFixed(1)}`
  })
  close(line.length)
  return d
}

// Spark is a browser's memory in the last day, small, beside its number. Its
// top is half the container, or more when it went above that.
export function Spark({ line, step, limit, now }: { line: Line; step: number; limit: number; now: number }) {
  const W = 88
  const H = 22
  if (line.length < 2) return <span className="inline-block w-[88px]" />
  const top = Math.max(limit / 2, ...line.map((p) => p[1] * 1.1), 1)
  const from = now - 24 * 3600
  const x = (at: number) => ((at - from) / (now - from)) * W
  const y = (bytes: number) => H - 1 - (bytes / top) * (H - 2)
  const level = browserLevel(line[line.length - 1][1], limit)
  return (
    <svg width={W} height={H} viewBox={`0 0 ${W} ${H}`} className="shrink-0 overflow-visible" aria-hidden>
      <path d={area(line, step, x, y, H)} className={fills[level]} />
      <path d={path(line, step, x, y)} className={cn('fill-none', sparks[level])} strokeWidth={1.25} strokeLinejoin="round" />
    </svg>
  )
}

// Usage is a browser's memory in the list: the last day and now.
export function Usage({ browser, memory, limit, now }: { browser: Browser; memory?: BrowserMemory; limit: number; now: number }) {
  const line = memory?.browsers[browser.slug] ?? []
  return (
    <div className="space-y-0.5">
      {browser.state && (
        <div className="flex items-center gap-2" title={t('Memory in the last 24 hours')}>
          {memory && <Spark line={line} step={memory.step} limit={limit} now={now} />}
          <span className={cn('tabular-nums', tones[browserLevel(browser.memory, limit)])}>{megabytes(browser.memory)}</span>
        </div>
      )}
      <p>
        {[browser.state && tn(browser.state.tabs.length, '1 tab', '{n} tabs'), browser.disk > 0 && t('{size} on disk', { size: megabytes(browser.disk) })]
          .filter(Boolean)
          .join(' · ') || '-'}
      </p>
    </div>
  )
}

// Share is the container's memory as a bar: each open browser, the rest
// (the host's own program and the disk cache), and what is left up to the
// limit.
export function Share({ data }: { data: Browsers }) {
  const host = data.host
  if (!host) return null
  const limit = host.memory_limit > 0 && host.memory_limit < 2 ** 40 ? host.memory_limit : 0
  const open = data.browsers.filter((b) => b.state && b.memory > 0)
  const used = open.reduce((n, b) => n + b.memory, 0)
  const rest = Math.max(0, host.memory - used)
  const whole = limit || host.memory || 1
  const level = containerLevel(host.memory, limit)
  // Browsers that take little are grey, each a little darker than the one
  // before, so that two side by side still part.
  const shade = (b: Browser, i: number) => {
    const level = browserLevel(b.memory, limit)
    return level ? bars[level] : ['bg-ink-6', 'bg-ink-6/70', 'bg-ink-6/50'][i % 3]
  }
  return (
    <div className="mt-2 max-w-xl space-y-1.5">
      <div className="flex items-baseline justify-between gap-3 text-xs">
        <span>{t('Memory of the container')}</span>
        <span className={cn('tabular-nums', tones[level])}>
          {limit ? t('{used} of {limit}', { used: megabytes(host.memory), limit: megabytes(limit) }) : megabytes(host.memory)}
        </span>
      </div>
      <div
        className={cn('flex h-2 overflow-hidden rounded-full bg-ink-3', level === 2 && 'ring-1 ring-tijolo/60')}
        role="img"
        aria-label={t('Memory of the container')}
      >
        {open.map((b, i) => (
          <span key={b.slug} className={cn('h-full border-r border-ink-1 last:border-r-0', shade(b, i))} style={{ width: `${(b.memory / whole) * 100}%` }} />
        ))}
        <span className="h-full bg-ink-5" style={{ width: `${(rest / whole) * 100}%` }} />
      </div>
      <p className="flex flex-wrap gap-x-3 text-xs">
        {open.map((b, i) => (
          <span key={b.slug} className="flex items-center gap-1.5">
            <span className={cn('size-2 rounded-full', shade(b, i))} />
            {b.name} {megabytes(b.memory)}
          </span>
        ))}
        <span className="flex items-center gap-1.5" title={t("The browsers' host program and the disk cache, which the system frees when memory runs short.")}>
          <span className="size-2 rounded-full bg-ink-5" />
          {t('the rest {size}', { size: megabytes(rest) })}
        </span>
      </p>
    </div>
  )
}

const periods = [
  { hours: 6, label: () => t('6 hours') },
  { hours: 24, label: () => t('24 hours') },
  { hours: 48, label: () => t('2 days') },
  { hours: 168, label: () => t('7 days') },
]

function useWidth() {
  const ref = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const watch = new ResizeObserver(([e]) => setWidth(e.contentRect.width))
    watch.observe(el)
    return () => watch.disconnect()
  }, [])
  return [ref, width] as const
}

// Chart is a browser's memory over some hours, with the whole container's
// beside it and the container's limit on top.
export function Chart({ browser }: { browser: Browser }) {
  const [hours, setHours] = useState(24)
  const [hover, setHover] = useState<number>()
  const memory = useMemory(hours)
  const [box, width] = useWidth()
  const data = memory.data
  const line = data?.browsers[browser.slug] ?? []
  const whole = data?.container ?? []
  const limit = data?.limit ?? 0
  const now = memory.dataUpdatedAt / 1000
  const from = now - hours * 3600

  const H = 168
  const left = 52
  const pad = 8
  const W = Math.max(width, 200)
  const top = limit || Math.max(...whole.map((p) => p[1]), ...line.map((p) => p[1]), 1 << 28) * 1.2
  const x = (at: number) => left + ((at - from) / (now - from)) * (W - left - pad)
  const y = (bytes: number) => pad + (1 - bytes / top) * (H - pad * 2 - 16)
  const floor = y(0)

  const time = (at: number) =>
    new Date(at * 1000).toLocaleString(
      locale(),
      hours <= 24 ? { hour: '2-digit', minute: '2-digit' } : hours <= 48 ? { weekday: 'short', hour: '2-digit', minute: '2-digit' } : { day: '2-digit', month: '2-digit' },
    )
  const highest = line.reduce<[number, number] | undefined>((h, p) => (!h || p[1] > h[1] ? p : h), undefined)
  const change = line.length >= 2 ? line[line.length - 1][1] - line[0][1] : undefined
  const at = (list: Line, when: number) => {
    let best: [number, number] | undefined
    for (const p of list) if (Math.abs(p[0] - when) <= (data?.step ?? 120) * 1.5 && (!best || Math.abs(p[0] - when) < Math.abs(best[0] - when))) best = p
    return best
  }
  const point = hover === undefined ? undefined : at(line, hover)
  const pointWhole = hover === undefined ? undefined : at(whole, point?.[0] ?? hover)
  const move = (e: PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    const px = e.clientX - r.left
    if (px < left) return setHover(undefined)
    setHover(from + ((px - left) / (W - left - pad)) * (now - from))
  }
  const level = browserLevel(browser.memory, limit)

  return (
    <div className="space-y-3 border-y py-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h3 className="text-sm font-medium">{t('Memory')}</h3>
        <div role="group" aria-label={t('Period')} className="flex flex-wrap gap-2">
          {periods.map((p) => (
            <Choice key={p.hours} selected={hours === p.hours} onClick={() => setHours(p.hours)}>
              {p.label()}
            </Choice>
          ))}
        </div>
      </div>
      <dl className="flex flex-wrap gap-x-6 gap-y-1 text-sm">
        <div>
          <dt className="text-xs text-muted-foreground">{t('Now')}</dt>
          <dd className={cn('tabular-nums', tones[level])}>{browser.state ? megabytes(browser.memory) : t('closed')}</dd>
        </div>
        {highest && (
          <div>
            <dt className="text-xs text-muted-foreground">{t('Highest')}</dt>
            <dd className={cn('tabular-nums', tones[browserLevel(highest[1], limit)])}>
              {megabytes(highest[1])} <span className="text-xs text-muted-foreground">{time(highest[0])}</span>
            </dd>
          </div>
        )}
        {change !== undefined && (
          <div>
            <dt className="text-xs text-muted-foreground">{t('Change in the period')}</dt>
            <dd className="tabular-nums">{(change >= 0 ? '+' : '−') + megabytes(Math.abs(change))}</dd>
          </div>
        )}
        {limit > 0 && browser.state && (
          <div>
            <dt className="text-xs text-muted-foreground">{t('Of the container')}</dt>
            <dd className={cn('tabular-nums', tones[level])}>{Math.round((browser.memory / limit) * 100)}%</dd>
          </div>
        )}
      </dl>
      <div ref={box} className="relative">
        {data && line.length === 0 ? (
          <p className="py-6 text-sm text-muted-foreground">{t('No samples in this period. Nexus takes one every 2 minutes while the browser is open.')}</p>
        ) : (
          width > 0 && (
            <svg width={W} height={H} className="block touch-none select-none" onPointerMove={move} onPointerLeave={() => setHover(undefined)} role="img" aria-label={t('Memory')}>
              {[0, 0.25, 0.5, 0.75, 1].map((f) => (
                <g key={f}>
                  <line x1={left} x2={W - pad} y1={y(top * f)} y2={y(top * f)} className={f === 1 && limit ? 'stroke-tijolo/50' : 'stroke-ink-4'} strokeDasharray={f === 1 && limit ? '4 4' : undefined} />
                  <text x={left - 6} y={y(top * f) + 3.5} textAnchor="end" className="fill-ink-6 text-[10px] tabular-nums">
                    {f === 1 && limit ? t('limit') : megabytes(top * f)}
                  </text>
                </g>
              ))}
              {[0, 1, 2, 3].map((i) => {
                const when = from + ((now - from) * (i + 0.5)) / 4
                return (
                  <text key={i} x={x(when)} y={H - 2} textAnchor="middle" className="fill-ink-6 text-[10px]">
                    {time(when)}
                  </text>
                )
              })}
              {data && (
                <>
                  <path d={path(whole, data.step, x, y)} className="fill-none stroke-ink-6" strokeWidth={1} strokeDasharray="3 3" />
                  <path d={area(line, data.step, x, y, floor)} className={fills[level]} />
                  <path d={path(line, data.step, x, y)} className={cn('fill-none', strokes[level])} strokeWidth={1.5} strokeLinejoin="round" />
                </>
              )}
              {point && (
                <g>
                  <line x1={x(point[0])} x2={x(point[0])} y1={pad} y2={floor} className="stroke-paper/40" />
                  <circle cx={x(point[0])} cy={y(point[1])} r={3} className="fill-paper" />
                </g>
              )}
            </svg>
          )
        )}
      </div>
      <p className="flex flex-wrap gap-x-4 text-xs text-muted-foreground">
        {point ? (
          <span className="text-paper">
            {time(point[0])}: {megabytes(point[1])}
            {pointWhole && ' · ' + t('container {size}', { size: megabytes(pointWhole[1]) })}
          </span>
        ) : (
          <>
            <span className="flex items-center gap-1.5">
              <span className={cn('h-0.5 w-4 rounded-full', level === 2 ? 'bg-tijolo' : 'bg-paper')} />
              {browser.name}
            </span>
            <span className="flex items-center gap-1.5">
              <span className="w-4 border-t border-dashed border-ink-6" />
              {t('the whole container')}
            </span>
          </>
        )}
      </p>
    </div>
  )
}
