import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { Mark, Sign, type SignKind } from '@/components/brand'
import type { Agent } from '@/lib/api'
import { t } from '@/lib/i18n'
import { cn } from '@/lib/utils'

// UnitCard is something of Nexus that is turned on and off, in a card: an
// environment, a browser, a phone. All are drawn the same way: its picture if
// it has one, its name, how it is, what is worth knowing of it, which agents
// may use it, and what is done to it, with the switch last.
export function UnitCard(props: {
  to: string // its window
  name: string
  picture?: ReactNode
  state: { sign: SignKind; text: string; tone?: string }
  about?: string // what it is for, or where it is
  mono?: boolean // about is an address
  children?: ReactNode // its facts
  users: ReactNode
  controls: ReactNode
}) {
  return (
    <article className="glass flex min-w-0 flex-col overflow-hidden rounded-3xl">
      {props.picture && (
        <Link to={props.to} className="block p-2 pb-0" aria-label={t('Watch live')}>
          {props.picture}
        </Link>
      )}
      <div className="flex min-w-0 flex-1 flex-col gap-2 p-4 pt-3">
        <div className="flex min-w-0 items-baseline justify-between gap-3">
          <Link to={props.to} className="truncate font-medium hover:underline">
            {props.name}
          </Link>
          <span className={cn('flex min-w-0 shrink-0 items-center gap-1.5 text-xs', props.state.tone ?? 'text-paper-dim')}>
            <Sign kind={props.state.sign} /> <span className="max-w-48 truncate">{props.state.text}</span>
          </span>
        </div>
        {props.about && <p className={cn('line-clamp-2 text-xs text-muted-foreground', props.mono && 'mono break-all')}>{props.about}</p>}
        {props.children}
        <div className="mt-auto flex flex-wrap items-center justify-between gap-x-3 gap-y-1 pt-1">
          {props.users}
          <div className="ml-auto flex shrink-0 items-center gap-1">{props.controls}</div>
        </div>
      </div>
    </article>
  )
}

const most = 6 // the marks that fit in a card

// CanUse is which agents may use something, by their marks.
export function CanUse({ all, slugs, agents }: { all: boolean; slugs: string[]; agents: Agent[] }) {
  const names = slugs.map((slug) => agents.find((a) => a.slug === slug)?.name ?? slug)
  const said = all ? t('All agents') : names.join(', ') || t('only you')
  return (
    <span className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground" title={t('Agents that can use it') + ': ' + said}>
      {all || slugs.length === 0 ? (
        said
      ) : (
        <>
          {slugs.slice(0, most).map((slug) => (
            <Mark key={slug} name={slug} size={20} />
          ))}
          {slugs.length > most && `+${slugs.length - most}`}
          <span className="sr-only">{said}</span>
        </>
      )}
    </span>
  )
}
