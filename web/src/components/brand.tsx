import { type CSSProperties, useContext } from 'react'
import { hash, Looks, markColors, photoURL } from '@/lib/marks'
import { cn } from '@/lib/utils'

// The brand is an identity program: Nexus's mark, every profile's mark and the
// signs of state are built from one kit of discs, quarter discs and squares.

// Logo is Nexus's mark: an N of two stems, each with a quarter disc for a
// shoulder, and between them the nexus, an ochre disc.
export function Logo({ size = 24, className }: { size?: number; className?: string }) {
  return (
    <svg viewBox="0 0 32 32" width={size} height={size} className={className} role="img" aria-label="Nexus">
      <path d="M3 3h6a7 7 0 0 1 7 7H9v19H3zM29 29h-6a7 7 0 0 1-7-7h7V3h6z" fill="var(--paper)" />
      <circle cx="16" cy="16" r="3.6" fill="var(--ocre)" />
    </svg>
  )
}

export function Wordmark({ className }: { className?: string }) {
  return (
    <span className={cn('font-bold tracking-[-0.04em] text-paper lowercase', className)}>Nexus</span>
  )
}

// The kit, drawn in a cell of 10 by 10: quarter discs by their corner, a
// disc, a square, a small disc and nothing.
const kit = [
  'M0 0h10A10 10 0 0 1 0 10z',
  'M10 0v10A10 10 0 0 1 0 0z',
  'M10 10H0A10 10 0 0 1 10 0z',
  'M0 10V0a10 10 0 0 1 10 10z',
  'M5 .6a4.4 4.4 0 1 0 0 8.8a4.4 4.4 0 1 0 0-8.8z',
  'M0 0h10v10H0z',
  'M5 2.6a2.4 2.4 0 1 0 0 4.8a2.4 2.4 0 1 0 0-4.8z',
  '',
]

// cells are the four modules of a name's mark. A mark that came out too
// empty gets a disc, so that every mark has weight.
function cells(name: string) {
  const h = hash(name)
  const out = [0, 1, 2, 3].map((i) => (h >>> (i * 3)) & 7)
  if (out.filter((c) => c < 6).length < 2) out[h % 4] = 4
  return out
}

// Mark is the face of a profile, a person's or an agent's: its photo, if it
// has one, or else four modules of the kit in the profile's colour, the same
// at every size. color and seed draw the mark as it would be with them,
// before they are saved; photo, the photo of a path, or none for "".
export function Mark(props: { name: string; size?: number; quiet?: boolean; className?: string; color?: number; seed?: string; photo?: string }) {
  const { name, size = 20, quiet, className } = props
  const look = useContext(Looks).get(name)
  const photo = quiet ? '' : (props.photo ?? look?.photo ?? '')
  if (photo) {
    return (
      <img
        src={photoURL(photo)}
        width={size}
        height={size}
        alt=""
        loading="lazy"
        className={cn('shrink-0 rounded-[26%] bg-ink-3 object-cover', className)}
        style={{ width: size, height: size }}
      />
    )
  }
  // quiet: nobody's yet, so in ink and always the same four modules.
  const color = quiet ? 'var(--ink-6)' : `var(--mark-${props.color ?? look?.color ?? (hash(name) >>> 13) % markColors})`
  const modules = quiet ? [3, 4, 6, 1] : cells(props.seed ?? look?.seed ?? name)
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      aria-hidden
      className={cn('shrink-0 rounded-[26%]', className)}
      style={{ background: quiet ? 'var(--ink-3)' : `color-mix(in oklch, ${color} 15%, var(--ink-1))` }}
    >
      <g transform="translate(2 2)" fill={color}>
        {modules.map((c, i) => (
          <path key={i} d={kit[c]} transform={`translate(${(i % 2) * 10} ${i > 1 ? 10 : 0})`} />
        ))}
      </g>
    </svg>
  )
}

export type SignKind = 'new' | 'reading' | 'waiting' | 'done' | 'pending' | 'live' | 'down' | 'off'

// Sign shows a state by shape, not only by colour: a ring is new, a turning
// half disc is being read, a disc is done, a square is stuck.
export function Sign({ kind, className }: { kind: SignKind; className?: string }) {
  const common = { viewBox: '0 0 12 12', width: 10, height: 10, 'aria-hidden': true, className: cn('shrink-0', className) }
  switch (kind) {
    case 'new':
      return (
        <svg {...common}>
          <circle cx="6" cy="6" r="4.2" fill="none" stroke="var(--paper)" strokeWidth="1.8" />
        </svg>
      )
    case 'reading':
      // Hatched, as work in progress, and turning.
      return (
        <svg {...common} width={12} height={12} style={{ animation: 'sign-turn 3.2s linear infinite' }}>
          <circle cx="6" cy="6" r="5" fill="none" stroke="var(--ocre)" strokeWidth="1.4" />
          <path d="M2.2 6.4 6.4 2.2M3.6 9 9 3.6M6 10.2l4.2-4.2" stroke="var(--ocre)" strokeWidth="1.4" strokeLinecap="round" />
        </svg>
      )
    case 'waiting':
      // The hatched disc, still: work that will go on.
      return (
        <svg {...common} width={12} height={12} style={{ animation: 'sign-breathe 2.8s ease-in-out infinite' }}>
          <circle cx="6" cy="6" r="5" fill="none" stroke="var(--ocre)" strokeWidth="1.4" strokeDasharray="2.6 2.2" />
          <path d="M2.2 6.4 6.4 2.2M3.6 9 9 3.6M6 10.2l4.2-4.2" stroke="var(--ocre)" strokeWidth="1.4" strokeLinecap="round" />
        </svg>
      )
    case 'done':
      return (
        <svg {...common}>
          <circle cx="6" cy="6" r="5" fill="var(--ink-6)" />
        </svg>
      )
    case 'pending':
      return (
        <svg {...common}>
          <path d="M1.5 1.5h9v9h-9z" fill="var(--tijolo)" />
        </svg>
      )
    case 'live':
      return (
        <svg {...common} style={{ animation: 'sign-breathe 2.8s ease-in-out infinite' }}>
          <circle cx="6" cy="6" r="5" fill="var(--ocre)" />
        </svg>
      )
    case 'down':
      return (
        <svg {...common} style={{ animation: 'sign-breathe 1.2s ease-in-out infinite' }}>
          <path d="M1.5 1.5h9v9h-9z" fill="var(--tijolo)" />
        </svg>
      )
    case 'off':
      return (
        <svg {...common}>
          <circle cx="6" cy="6" r="4.2" fill="none" stroke="var(--ink-5)" strokeWidth="1.8" strokeDasharray="2.2 2.2" />
        </svg>
      )
  }
}

// rand is a small seeded generator (mulberry32), for the composition.
function rand(seed: number) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

// Composition is the family of marks before anyone has a name: whole marks,
// each of one colour, most of them still in ink. One ochre disc is the nexus.
export function Composition({ cols, rows, className, style }: { cols: number; rows: number; className?: string; style?: CSSProperties }) {
  const next = rand(1971)
  const step = 26 // a mark of 20 and its gap
  const nexus = Math.floor(rows / 2) * cols + Math.floor(cols / 3)
  const marks = []
  for (let y = 0; y < rows; y++) {
    for (let x = 0; x < cols; x++) {
      const tone = next()
      const color = tone < 0.34 ? 'var(--ink-3)' : tone < 0.62 ? 'var(--ink-4)' : `var(--mark-${Math.floor(next() * markColors)})`
      const modules = [0, 1, 2, 3].map(() => Math.floor(next() * 8))
      marks.push(
        <g key={`${x}-${y}`} transform={`translate(${x * step + 3} ${y * step + 3})`} fill={color}>
          {y * cols + x === nexus ? (
            <circle cx="10" cy="10" r="7" fill="var(--ocre)" />
          ) : (
            modules.map((m, i) => <path key={i} d={kit[m]} transform={`translate(${(i % 2) * 10} ${i > 1 ? 10 : 0})`} />)
          )}
        </g>,
      )
    }
  }
  return (
    <svg viewBox={`0 0 ${cols * step} ${rows * step}`} preserveAspectRatio="xMidYMid slice" aria-hidden className={className} style={style}>
      {marks}
    </svg>
  )
}
