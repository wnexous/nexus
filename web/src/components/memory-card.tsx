import { MemoryStick } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { Mark } from '@/components/brand'
import type { Agent, MemoryCard } from '@/lib/api'
import { locale, t } from '@/lib/i18n'
import { cn } from '@/lib/utils'

// The name of a memory: its folder's. A memory has no owner, so it is never
// an agent's name, even when it is the same word.
export function memoryName(m: Pick<MemoryCard, 'folder'>) {
  return m.folder.replace(/\/$/, '').split('/').pop()!
}

// A memory as known from its folder alone, while the list loads.
export const memoryOfFolder = (folder: string): MemoryCard => ({ folder, files: 0, tokens: 0, updated: null, plugged: [] })

export function tokenCount(tokens: number) {
  if (tokens < 1000) return `${tokens}`
  return t('{n}k', { n: (tokens / 1000).toLocaleString(locale(), { maximumFractionDigits: 1 }) })
}

export const memoryHref = (folder: string) => ({ pathname: '/memories', search: new URLSearchParams({ m: folder }).toString() })

// CardFace draws a memory as a memory card: its name on top, what it holds,
// who has it plugged, and the contacts at its foot, lit while it is in use.
export function CardFace(props: {
  memory: MemoryCard
  agents: Agent[]
  link?: boolean // the whole card opens the memory
  dot?: string // its colour in a bar
  tokens?: number // in place of the memory's own count
  note?: string // in place of who has it plugged
  children?: ReactNode // controls, under what it holds
  lit?: boolean // the contacts, lit when it is in use
  className?: string
}) {
  const { memory: m, agents } = props
  const name = memoryName(m)
  // In use while plugged into someone.
  const lit = props.lit ?? m.plugged.length > 0
  const updated = m.updated && new Date(m.updated).toLocaleDateString(locale(), { day: '2-digit', month: '2-digit' })
  const face = (
    <>
      <div className="flex items-center gap-3 px-4 pt-4">
        <span className="grid size-9 shrink-0 place-items-center rounded-[26%] bg-ink-3 text-paper-dim" aria-hidden>
          <MemoryStick className="size-4.5" />
        </span>
        <h3 className="min-w-0 flex-1 truncate text-base leading-tight font-semibold text-paper">{name}</h3>
        {props.dot && <span className="size-2.5 shrink-0 rounded-full" style={{ background: props.dot }} aria-hidden />}
      </div>
      <dl className="grid grid-cols-3 gap-2 px-4 pt-4">
        <div className="min-w-0">
          <dt className="text-xs text-muted-foreground">{t('In the prompt')}</dt>
          <dd className="mono text-sm text-paper">~{tokenCount(props.tokens ?? m.tokens)}</dd>
        </div>
        <div className="min-w-0">
          <dt className="text-xs text-muted-foreground">{t('Files')}</dt>
          <dd className="mono text-sm text-paper">{m.files}</dd>
        </div>
        <div className="min-w-0">
          <dt className="text-xs text-muted-foreground">{t('Changed')}</dt>
          <dd className="mono text-sm text-paper">{updated || '—'}</dd>
        </div>
      </dl>
      <div className="flex min-h-7 items-center gap-1.5 px-4 pt-3 text-xs text-muted-foreground">
        {props.note ? (
          <span className="truncate">{props.note}</span>
        ) : m.plugged.length === 0 ? (
          <span className="truncate">{t('Not plugged in')}</span>
        ) : (
          <>
            <span className="flex shrink-0 -space-x-1">
              {m.plugged.slice(0, 5).map((p) => (
                <Mark key={p.agent} name={p.agent} size={18} className="ring-2 ring-ink-1" />
              ))}
            </span>
            <span className="truncate">
              {t('Plugged into {names}', { names: m.plugged.map((p) => agents.find((a) => a.slug === p.agent)?.name ?? p.agent).join(', ') })}
            </span>
          </>
        )}
      </div>
    </>
  )
  return (
    <article className={cn('glass relative flex min-w-0 flex-col overflow-hidden', props.link && 'transition-colors hover:bg-ink-3', props.className)}>
      {props.link ? (
        <Link to={memoryHref(m.folder)} className="block rounded-[inherit] focus-visible:outline-2" aria-label={t('Open the memory {name}', { name })}>
          {face}
        </Link>
      ) : (
        face
      )}
      {props.children && <div className="flex flex-wrap items-center gap-2 px-4 pt-3">{props.children}</div>}
      <Contacts lit={lit} />
    </article>
  )
}

// Contacts are the pins at the foot of a memory card.
export function Contacts({ lit }: { lit: boolean }) {
  return (
    <div className="mt-auto flex gap-1 px-7 pt-4" aria-hidden>
      {Array.from({ length: 10 }, (_, i) => (
        <span key={i} className={cn('h-2.5 flex-1 rounded-t-[3px]', lit ? 'bg-paper-dim/55' : 'bg-ink-4')} />
      ))}
    </div>
  )
}
