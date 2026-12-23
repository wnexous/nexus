import { KeyRound, Plus } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { Mark } from '@/components/brand'
import type { Agent, Wallet, WalletSecret } from '@/lib/api'
import { t, tn } from '@/lib/i18n'
import { cn } from '@/lib/utils'

const most = 5 // the keys that stick out of a wallet, before the rest is asked for

// WalletFace draws a wallet as one: its keys are cards that stick out of the
// pocket, each opening its own form, and on the leather, sewn around, are its
// name, what it is for and who may use it. The clasp is lit while someone may.
export function WalletFace(props: {
  wallet: Wallet
  agents: Agent[]
  onKey: (key: WalletSecret) => void
  onNewKey: () => void
  children?: ReactNode // what is done to it
}) {
  const { wallet: w, agents } = props
  const [all, setAll] = useState(false)
  const users = [...w.agents, ...w.sentinels]
  const keys = all ? w.secrets : w.secrets.slice(0, most)
  const nameOf = (slug: string) => agents.find((a) => a.slug === slug)?.name ?? slug
  const names = w.agents.map(nameOf)
  return (
    <article className="flex min-w-0 flex-col justify-end">
      <ul className="grid grid-cols-1 px-3" aria-label={t('Keys of {name}', { name: w.name })}>
        {keys.map((k, i) => (
          <li key={k.key} className={cn(i > 0 && '-mt-2')}>
            <Slip onClick={() => props.onKey(k)} label={t('Change the key {name}', { name: k.key })}>
              <KeyRound className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />
              <span className="mono min-w-0 flex-1 truncate text-left text-sm text-paper">{k.key}</span>
              {k.used_by.startsWith('agent:') && (
                <span className="shrink-0" title={t('Last used by {name}', { name: nameOf(k.used_by.slice(6)) })}>
                  <Mark name={k.used_by.slice(6)} size={16} />
                </span>
              )}
            </Slip>
          </li>
        ))}
        {keys.length < w.secrets.length && (
          <li className="-mt-2">
            <Slip onClick={() => setAll(true)}>
              <span className="text-xs text-muted-foreground">
                {tn(w.secrets.length - keys.length, 'and 1 more key', 'and {n} more keys')}
              </span>
            </Slip>
          </li>
        )}
        <li className={cn(w.secrets.length > 0 && '-mt-2')}>
          <Slip onClick={props.onNewKey} empty>
            <Plus className="size-3.5 shrink-0" aria-hidden />
            <span className="text-sm">{t('New key')}</span>
          </Slip>
        </li>
      </ul>
      {/* The pocket covers the foot of the last card. */}
      <div className="relative -mt-2 rounded-t-lg rounded-b-3xl border border-ink-4 bg-ink-1 p-1.5 shadow-[0_-6px_14px_rgb(0_0_0/0.35),inset_0_1px_0_rgb(255_255_255/0.12)]">
        <div className="grid grid-cols-1 gap-3 rounded-t-md rounded-b-[1.1rem] border border-dashed border-ink-5 px-3.5 pt-3 pb-2.5">
          <div className="flex min-w-0 items-start gap-2">
            <div className="min-w-0 flex-1">
              <h3 className="truncate text-base leading-tight font-semibold text-paper" title={w.name}>
                {w.name}
              </h3>
              <p className="mt-1 line-clamp-2 min-h-8 text-xs text-muted-foreground" title={w.description || undefined}>
                {w.description || t('No description')}
              </p>
            </div>
            <span
              className="-mr-5 grid h-9 w-12 shrink-0 place-items-center rounded-l-lg border border-r-0 border-ink-5 bg-ink-2 shadow-[0_2px_6px_rgb(0_0_0/0.4)]"
              title={users.length > 0 ? t('In use') : t('Nobody uses it yet')}
              aria-hidden
            >
              <span className={cn('size-3.5 rounded-full border-2', users.length > 0 ? 'border-paper-dim shadow-[0_0_6px_rgb(255_255_255/0.3)]' : 'border-ink-5')} />
            </span>
          </div>
          <div className="flex min-w-0 items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground" title={names.join(', ')}>
              {w.agents.length > 0 && (
                <span className="flex shrink-0 -space-x-1">
                  {w.agents.slice(0, 5).map((slug) => (
                    <Mark key={slug} name={slug} size={18} className="ring-2 ring-ink-1" />
                  ))}
                </span>
              )}
              <span className="truncate">
                {w.agents.length > 0
                  ? names.join(', ')
                  : w.sentinels.length > 0
                    ? tn(w.sentinels.length, 'only 1 sentinel', 'only {n} sentinels')
                    : t('No agent uses it')}
              </span>
            </div>
            <div className="-mr-1.5 flex shrink-0">{props.children}</div>
          </div>
        </div>
      </div>
    </article>
  )
}

// Slip is a card in the wallet: what sticks out of the pocket.
function Slip(props: { onClick: () => void; label?: string; empty?: boolean; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={props.label}
      onClick={props.onClick}
      className={cn(
        'relative flex h-11 w-full min-w-0 items-center gap-2 rounded-t-xl border border-b-0 px-3.5 pb-2 transition-colors focus-visible:z-10 focus-visible:outline-2',
        props.empty
          ? 'border-dashed border-ink-5 bg-ink-0 text-muted-foreground hover:text-paper'
          : 'border-ink-4 bg-[color-mix(in_srgb,var(--ink-0),white_9%)] shadow-[0_-4px_10px_rgb(0_0_0/0.3)] hover:bg-[color-mix(in_srgb,var(--ink-0),white_15%)]',
      )}
    >
      {props.children}
    </button>
  )
}
