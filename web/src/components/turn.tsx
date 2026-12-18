import { useMutation } from '@tanstack/react-query'
import { Play, Square } from 'lucide-react'
import { toast } from 'sonner'
import { Sign } from '@/components/brand'
import { IconButton } from '@/components/icon-button'
import { type Agent, api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { isOpen, turnState, useNow } from '@/lib/turns'
import { cn } from '@/lib/utils'

// TurnLine says how an agent is right now: what it is doing, why it waits,
// or how its last turn ended.
export function TurnLine({ agent, className }: { agent: Pick<Agent, 'enabled' | 'turn' | 'jobs' | 'wake'>; className?: string }) {
  const state = turnState(agent, useNow())
  return (
    <span className={cn('flex min-w-0 items-center gap-1.5 text-xs', className)}>
      <Sign kind={state.sign} />
      <span className={cn('shrink-0 font-medium', state.tone)}>{state.word}</span>
      {state.detail && <span className="truncate text-muted-foreground">{state.detail}</span>}
    </span>
  )
}

// TurnControls stop an agent's turn, or make one that waits try again now.
export function TurnControls({ agent }: { agent: Pick<Agent, 'slug' | 'name' | 'turn'> }) {
  const stop = useMutation({
    mutationFn: () => api('POST', `/agents/${agent.slug}/turn/stop`),
    onSuccess: () => toast.success(t('{name} stops after the step it is on', { name: agent.name })),
  })
  const hurry = useMutation({
    mutationFn: () => api('POST', `/agents/${agent.slug}/turn/continue`),
    onSuccess: () => toast.success(t('{name} tries again now', { name: agent.name })),
  })
  if (!isOpen(agent.turn)) return null
  return (
    <>
      {agent.turn?.status === 'waiting' && (
        <IconButton label={t('Try now')} icon={Play} onClick={() => hurry.mutate()} disabled={hurry.isPending} />
      )}
      <IconButton
        label={t('Stop')}
        hint={agent.turn?.stop ? t('About to stop, after the step it is on') : undefined}
        icon={Square}
        danger
        onClick={() => stop.mutate()}
        disabled={stop.isPending || !!agent.turn?.stop}
      />
    </>
  )
}
