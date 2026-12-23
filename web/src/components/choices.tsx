import type { ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import type { Agent } from '@/lib/api'
import { t } from '@/lib/i18n'
import { cn, toggle } from '@/lib/utils'

export function Choice(props: { selected: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      className={cn(
        'rounded-full px-3 font-semibold',
        props.selected ? 'border-transparent bg-paper text-ink-0 hover:bg-paper hover:text-ink-0 dark:bg-paper dark:hover:bg-paper' : 'text-muted-foreground',
      )}
      aria-pressed={props.selected}
      onClick={props.onClick}
    >
      {props.children}
    </Button>
  )
}

// UsersField chooses which agents may use something: all, some, or none.
export function UsersField(props: {
  agents: Agent[]
  all?: boolean
  selected: string[]
  onAll?: (all: boolean) => void // without it, each is chosen by name
  onChange: (selected: string[]) => void
  none: string // what it means to choose none
  hint?: string
}) {
  const label = t('Agents that can use it')
  const said = props.all ? t('Including agents created later.') : props.selected.length === 0 ? props.none : ''
  return (
    <div className="grid gap-1.5">
      <span className="text-sm leading-none font-medium">{label}</span>
      <div role="group" aria-label={label} className="flex flex-wrap gap-2">
        {props.onAll && (
          <Choice selected={!!props.all} onClick={() => props.onAll?.(!props.all)}>
            {t('All')}
          </Choice>
        )}
        {!props.all &&
          props.agents.map((a) => (
            <Choice key={a.slug} selected={props.selected.includes(a.slug)} onClick={() => props.onChange(toggle(props.selected, a.slug))}>
              {a.name}
            </Choice>
          ))}
      </div>
      {said && <p className="text-xs text-muted-foreground">{said}</p>}
      {props.hint && <p className="max-w-[68ch] text-xs text-muted-foreground">{props.hint}</p>}
    </div>
  )
}

// AgentChoices chooses who an event is directed to, besides its subscribers.
export function AgentChoices(props: {
  agents: Agent[]
  selected: string[]
  onChange: (selected: string[]) => void
}) {
  return (
    <div className="grid gap-1.5">
      <span className="text-sm leading-none font-medium">{t('Direct to')}</span>
      <div
        role="group"
        aria-label={t('Direct to')}
        className="flex max-h-24 flex-wrap gap-2 overflow-y-auto"
      >
        <Choice selected={props.selected.length === 0} onClick={() => props.onChange([])}>
          {t('Only the subscribers')}
        </Choice>
        {props.agents.map((a) => (
          <Choice
            key={a.slug}
            selected={props.selected.includes(a.slug)}
            onClick={() => props.onChange(toggle(props.selected, a.slug))}
          >
            {a.name}
          </Choice>
        ))}
      </div>
    </div>
  )
}
