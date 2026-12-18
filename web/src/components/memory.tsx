import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Unplug } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Field, FormDialog, Info } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { CardFace, Contacts, memoryName, memoryOfFolder, tokenCount } from '@/components/memory-card'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Input } from '@/components/ui/input'
import { type Agent, type AgentMemory, api, type Card, type MemoryCard, type PromptFile } from '@/lib/api'
import { t } from '@/lib/i18n'

const cardColors = ['var(--mark-0)', 'var(--mark-2)', 'var(--mark-4)', 'var(--mark-5)', 'var(--mark-7)', 'var(--mark-1)', 'var(--mark-3)', 'var(--mark-6)']

// A part of the prompt, as the bar shows it.
type Part = { key: string; name: string; tokens: number; color: string }

// Memory shows what goes in an agent's prompt at every call, part by part,
// and the memories plugged into it as cards, which are plugged and unplugged
// here, all alike: none is the agent's own.
export function Memory({ agent }: { agent: Agent }) {
  const client = useQueryClient()
  const [plugging, setPlugging] = useState(false)
  const memory = useQuery({ queryKey: ['memory', agent.slug], queryFn: () => api<AgentMemory>('GET', `/agents/${agent.slug}/memory`) })
  const memories = useQuery({ queryKey: ['memories'], queryFn: () => api<MemoryCard[]>('GET', '/memories') })
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const save = useMutation({
    mutationFn: (cards: Card[]) => api<AgentMemory>('PUT', `/agents/${agent.slug}/cards`, { cards }),
    onSuccess: (data) => {
      client.setQueryData(['memory', agent.slug], data)
      client.invalidateQueries({ queryKey: ['memories'] })
      setPlugging(false)
    },
  })
  if (!memory.data) return null
  const { cards, files } = memory.data
  const all = agents.data ?? []
  const sum = (match: (f: PromptFile) => boolean) => files.filter(match).reduce((n, f) => n + f.tokens, 0)
  // A memory as listed, or as known from its folder while the list loads.
  const face = (folder: string): MemoryCard => memories.data?.find((m) => m.folder === folder) ?? memoryOfFolder(folder)
  const plugged = cards.map((c, i) => ({ card: c, color: cardColors[i % cardColors.length], tokens: sum((f) => f.card === c.folder) }))
  const parts: Part[] = [
    {
      key: 'rules',
      name: t('Rules and instructions'),
      tokens: Math.ceil((agent.rules.length + agent.prompt.length + agent.preamble.length) / 4),
      color: 'var(--ink-6)',
    },
    ...plugged.map((p) => ({ key: p.card.folder, name: memoryName(p.card), tokens: p.tokens, color: p.color })),
    { key: 'skills', name: 'Skills', tokens: sum((f) => f.path === 'files/skills/'), color: 'var(--ink-5)' },
  ]
  const total = parts.reduce((n, p) => n + p.tokens, 0)
  const set = (next: Card[]) => save.mutate(next)
  return (
    <section className="mb-8">
      <div className="mb-3 flex items-center justify-between gap-2">
        <span className="flex items-center gap-1">
          <h2 className="label-caps text-muted-foreground">{t('Memory in the prompt')}</h2>
          <Info title={t('Memory')}>
            <About />
          </Info>
        </span>
        <span className="text-xs text-muted-foreground">{t('~{n} tokens in every call', { n: tokenCount(total) })}</span>
      </div>
      <div className="flex h-2.5 w-full overflow-hidden rounded-full bg-ink-2" role="img" aria-label={t('Memory in the prompt: about {n} tokens', { n: tokenCount(total) })}>
        {parts
          .filter((p) => p.tokens > 0)
          .map((p) => (
            <span key={p.key} title={`${p.name}: ~${tokenCount(p.tokens)} tokens`} style={{ width: `${(p.tokens / Math.max(total, 1)) * 100}%`, background: p.color }} />
          ))}
      </div>
      <ul className="mt-2.5 flex flex-wrap gap-x-4 gap-y-1">
        {parts.map((p) => (
          <li key={p.key} className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
            <span className="size-2 shrink-0 rounded-full" style={{ background: p.color }} aria-hidden />
            <span className="max-w-40 truncate">{p.name}</span>
            <span className="mono">~{tokenCount(p.tokens)}</span>
          </li>
        ))}
      </ul>
      <div className="mt-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {plugged.map(({ card, color, tokens }) => (
          <CardFace key={card.folder} memory={face(card.folder)} agents={all} link lit dot={color} tokens={tokens}>
            <NativeSelect
              aria-label={t('How {name} is plugged in', { name: memoryName(card) })}
              size="sm"
              value={card.writable ? 'write' : 'read'}
              disabled={save.isPending}
              onChange={(e) => set(cards.map((c) => (c.folder === card.folder ? { ...c, writable: e.target.value === 'write' } : c)))}
            >
              <NativeSelectOption value="read">{t('read only')}</NativeSelectOption>
              <NativeSelectOption value="write">{t('reads and writes')}</NativeSelectOption>
            </NativeSelect>
            <IconButton
              label={t('Unplug from {name}', { name: agent.name })}
              icon={Unplug}
              danger
              disabled={save.isPending}
              onClick={() => set(cards.filter((c) => c.folder !== card.folder))}
            />
          </CardFace>
        ))}
        <button
          type="button"
          onClick={() => setPlugging(true)}
          className="flex min-h-48 flex-col overflow-hidden rounded-[var(--radius-card)] border border-dashed border-ink-5 text-muted-foreground transition-colors hover:border-ink-6 hover:bg-ink-2 hover:text-paper"
        >
          <span className="flex flex-1 flex-col items-center justify-center gap-1.5 text-sm">
            <Plus className="size-5" /> {t('Plug in a memory')}
          </span>
          <Contacts lit={false} />
        </button>
      </div>
      {plugging && (
        <Plug
          agent={agent}
          agents={all}
          memories={memories.data ?? []}
          taken={cards.map((c) => c.folder)}
          pending={save.isPending}
          onClose={() => setPlugging(false)}
          onPlug={(card) => set([...cards, card])}
        />
      )}
    </section>
  )
}

// Plug asks for a memory to plug into an agent: one there is, or a new one.
export function Plug(props: {
  agent: Agent
  agents: Agent[]
  memories: MemoryCard[]
  taken: string[]
  pending: boolean
  onClose: () => void
  onPlug: (card: Card) => void
}) {
  const choices = props.memories.filter((m) => !props.taken.includes(m.folder))
  return (
    <FormDialog
      title={t('Plug a memory into {name}', { name: props.agent.name })}
      submit={t('Plug in')}
      pending={props.pending}
      onClose={props.onClose}
      onSubmit={({ folder, mode }) => {
        let f = folder.trim().replace(/^\/+/, '')
        if (!f.startsWith('memory/')) f = 'memory/' + f
        if (!f.endsWith('/')) f += '/'
        if (props.taken.includes(f)) {
          toast.error(t('That memory is already plugged in'))
          return
        }
        props.onPlug({ folder: f, writable: mode === 'write' })
      }}
    >
      <Field
        label={t('Memory')}
        hint={t('The name of a memory, like clients or wolf. Typing a name that does not exist creates the memory memory/<name>/, with a cover.')}
      >
        <Input name="folder" list="memory-choices" placeholder={t('clients')} autoComplete="off" required autoFocus />
      </Field>
      <datalist id="memory-choices">
        {choices.map((m) => (
          <option key={m.folder} value={m.folder}>
            {memoryName(m)}
          </option>
        ))}
      </datalist>
      <Field label={t('How')} hint={t('Read only: the agent reads and searches it, but does not write in it. Reads and writes: it also takes notes there.')}>
        <NativeSelect name="mode" className="w-full" defaultValue="read">
          <NativeSelectOption value="read">{t('read only')}</NativeSelectOption>
          <NativeSelectOption value="write">{t('reads and writes')}</NativeSelectOption>
        </NativeSelect>
      </Field>
    </FormDialog>
  )
}

export function About() {
  return (
    <>
      <p>
        <strong>{t('What it is.')}</strong>{' '}
        {t(
          'Each memory is a card, like a memory card: a whole folder, like a bucket of its own. Its cover (SOUL.md, IDENTITY.md and MEMORY.md, whichever it has) goes into the prompt of every agent the card is plugged into; the rest of the folder the agent reads and searches when it needs to. The bar shows how much each part takes up in the prompt at every call: the bigger it is, the more each call costs and the less is left for the conversation.',
        )}
      </p>
      <p>
        <strong>{t('No owner.')}</strong>{' '}
        {t(
          "No memory belongs to an agent: a new agent gets a new memory with its name, plugged in, but it can be unplugged, swapped, or plugged into others too. Plugging in another agent's memory brings its manner along (the SOUL). To share one, plug it into several. An agent with no memory plugged in keeps nothing between conversations. The lit contacts at the foot of the card say it is in use. Memory does not show in Files and is never public.",
        )}
      </p>
      <p>
        <strong>{t('Read only, or reads and writes.')}</strong>{' '}
        {t(
          'Read only: Nexus refuses if the agent tries to write in it. Reads and writes: it takes notes there too. When someone changes the cover, the agent is told on its next turn; when the card is unplugged, it is told the card no longer applies.',
        )}
      </p>
      <p>
        <strong>{t('A fact that changes.')}</strong>{' '}
        {t(
          'The agents\' rule says to replace the value in the cover, with the date, and to note on that day "changed from A to B", without deleting the old note.',
        )}
      </p>
      <p>
        <strong>{t('Limits.')}</strong>{' '}
        {t(
          'There is no size limit, only the count. The count is an estimate (one token per 4 characters), and each file goes into the prompt with up to 20 thousand characters. It does not count the tools or the conversation. Up to 30 cards plugged into each agent. An agent that plugs a card into another waits for a person to approve.',
        )}
      </p>
    </>
  )
}
