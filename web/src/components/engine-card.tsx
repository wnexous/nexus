import type { ReactNode } from 'react'
import { Mark } from '@/components/brand'
import type { Agent, Engine } from '@/lib/api'
import { t } from '@/lib/i18n'
import { cn } from '@/lib/utils'

// EngineChip draws an engine as a chip: legs at its sides, lit while an agent
// thinks with it, the model engraved on its face with the maker over it, and
// under it who it moves.
export function EngineChip(props: { engine: Engine; kind: string; provider: string | null; agents: Agent[]; children?: ReactNode }) {
  const { engine: e, agents } = props
  const lit = e.agents.length > 0 && !!e.provider_slug
  const names = e.agents.map((slug) => agents.find((a) => a.slug === slug)?.name ?? slug)
  return (
    <article className="flex min-w-0">
      <Legs lit={lit} side="left" />
      <div className="glass flex min-w-0 flex-1 flex-col gap-3 rounded-2xl p-3.5">
        <div className="flex items-start gap-1">
          <div className="min-w-0 flex-1">
            <h3 className="truncate text-base leading-tight font-semibold text-paper" title={e.name}>
              {e.name}
            </h3>
            <p className="mono truncate text-xs text-muted-foreground">{e.slug}</p>
          </div>
          <div className="-mt-1 -mr-1 flex shrink-0">{props.children}</div>
        </div>
        <div className="relative grid min-h-24 content-center gap-1 rounded-xl border border-ink-4 bg-ink-0/70 px-4 py-3 text-center shadow-[inset_0_1px_8px_rgb(0_0_0/0.5)]">
          {/* The mark that says which leg is the first. */}
          <span className={cn('absolute top-2.5 left-2.5 size-1.5 rounded-full', lit ? 'bg-paper-dim' : 'bg-ink-5')} aria-hidden />
          <span className="truncate text-xs text-muted-foreground">{props.kind}</span>
          <span className={cn('mono text-sm leading-snug [overflow-wrap:anywhere]', lit ? 'text-paper' : 'text-paper-dim')}>{e.model}</span>
          {e.effort && <span className="mono text-xs text-muted-foreground">{e.effort}</span>}
        </div>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5 text-xs text-muted-foreground">
          <p className="truncate" title={props.provider ?? undefined}>
            {props.provider ? t('on {provider}', { provider: props.provider }) : t('without a provider: its agents wait')}
            {e.instructions && ` · ${t('own instructions')}`}
          </p>
          <div className="flex h-5 min-w-0 items-center gap-1.5" title={names.join(', ')}>
            {names.length === 0 ? (
              <span className="truncate">{t('No agent uses it')}</span>
            ) : (
              <>
                <span className="flex shrink-0 -space-x-1">
                  {e.agents.slice(0, 6).map((slug) => (
                    <Mark key={slug} name={slug} size={18} className="ring-2 ring-ink-1" />
                  ))}
                </span>
                <span className="min-w-0 truncate">{names.join(', ')}</span>
              </>
            )}
          </div>
        </div>
      </div>
      <Legs lit={lit} side="right" />
    </article>
  )
}

function Legs({ lit, side }: { lit: boolean; side: 'left' | 'right' }) {
  return (
    <div className="flex w-2.5 shrink-0 flex-col justify-evenly py-5" aria-hidden>
      {Array.from({ length: 8 }, (_, i) => (
        <span key={i} className={cn('h-2', side === 'left' ? 'rounded-l-[3px]' : 'rounded-r-[3px]', lit ? 'bg-paper-dim/55' : 'bg-ink-4')} />
      ))}
    </div>
  )
}
