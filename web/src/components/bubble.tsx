import type { ReactNode } from 'react'
import { Attachment } from '@/components/attachments'
import { Mark } from '@/components/brand'
import { Source } from '@/components/event'
import { Markdown } from '@/components/markdown'
import type { Sent } from '@/lib/attachments'
import { locale, t } from '@/lib/i18n'
import { useProfiles } from '@/lib/profiles'
import { useNow } from '@/lib/turns'
import { cn } from '@/lib/utils'

// How a conversation shows what was said, the same in the chat and in a
// question.

// groupGap is how far apart two messages of the same one may be and still go
// together, under one name.
export const groupGap = 5 * 60_000

export const dayOf = (at: string) => new Date(at).toDateString()

// Day is the line over the first message of a day.
export function Day({ at }: { at: string }) {
  const date = new Date(at)
  const now = useNow(60_000)
  const today = new Date(now)
  const yesterday = new Date(now - 86_400_000)
  const label =
    date.toDateString() === today.toDateString()
      ? t('Today')
      : date.toDateString() === yesterday.toDateString()
        ? t('Yesterday')
        : date.toLocaleDateString(locale(), { weekday: 'short', day: 'numeric', month: 'short' })
  return (
    <p className="my-2 flex items-center gap-3 text-[11px] font-medium tracking-wide text-muted-foreground uppercase" role="separator">
      <span className="h-px flex-1 bg-[var(--glass-border)]" />
      {label}
      <span className="h-px flex-1 bg-[var(--glass-border)]" />
    </p>
  )
}

// Face is who wrote, as a round picture: an agent's or a person's photo or
// mark, or the icon of what else it was (a cron, a sentinel, WhatsApp...).
export function Face({ source, person, size }: { source: string; person?: string; size: number }) {
  const at = source.indexOf(':')
  const kind = at < 0 ? source : source.slice(0, at)
  const handle = kind === 'agent' ? source.slice(at + 1) : kind === 'user' ? (person ?? '') : ''
  return (
    <span className="grid shrink-0 place-items-center overflow-hidden rounded-full bg-ink-3 text-muted-foreground" style={{ width: size, height: size }}>
      {handle ? <Mark name={handle} size={size} className="rounded-none" /> : <Source source={source} size={size} bare />}
    </span>
  )
}

// Bubble is one thing someone said: at the right what is mine, at the left
// the rest, with who said it once for a group of messages.
export function Bubble(props: {
  mine: boolean
  first: boolean // of its group
  source: string // as an event's: user, agent:<slug>, ...
  person?: string // who, when it is a person
  at: string
  type?: string // of its event, when it isn't the usual one
  text: string
  data?: boolean // it isn't a message, but data: it shows as it is
  files: Sent[]
  children?: ReactNode // under it
}) {
  const { mine, first, source, person, text, files } = props
  const profiles = useProfiles().data
  const nameOf = (handle: string) => profiles?.find((p) => p.handle === handle)?.name ?? handle
  const at = source.indexOf(':')
  const handle = at < 0 ? '' : source.slice(at + 1)
  // Who wrote it, when a person did: several people may use Nexus.
  const name = person ? nameOf(person) : source.startsWith('agent:') ? nameOf(handle) : source === 'user' ? '' : handle || source
  const face = <Face source={source} person={person} size={28} />
  return (
    <div className={cn('flex max-w-[88%] min-w-0 gap-2', mine ? 'self-end' : 'self-start', first && 'mt-2.5')}>
      {!mine && <span className="w-7 shrink-0">{first && face}</span>}
      <div className={cn('grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1 text-sm', mine && 'justify-items-end')}>
        {first && (
          <p className="flex min-w-0 flex-wrap items-baseline gap-x-2 text-xs text-muted-foreground">
            {name && <span className="truncate font-medium text-paper-dim">{name}</span>}
            {props.type && <span className="mono text-[11px]">{props.type}</span>}
            <time dateTime={props.at} title={new Date(props.at).toLocaleString(locale())}>
              {new Date(props.at).toLocaleTimeString(locale(), { timeStyle: 'short' })}
            </time>
          </p>
        )}
        {(text || files.length === 0) && (
          <div
            className={cn(
              'w-fit max-w-full min-w-0 rounded-[1.25rem] px-3.5 py-2 whitespace-pre-wrap [overflow-wrap:anywhere]',
              mine ? 'bg-paper text-ink-0' : 'border border-[var(--glass-border)] bg-ink-2',
              first && (mine ? 'rounded-tr-md' : 'rounded-tl-md'),
            )}
          >
            {!text ? t('(no content)') : props.data ? text : <Markdown text={text} className="whitespace-normal" />}
          </div>
        )}
        {files.map((f) => (
          <Attachment key={f.file} file={f} />
        ))}
        {props.children}
      </div>
      {mine && person && <span className="w-7 shrink-0">{first && face}</span>}
    </div>
  )
}
