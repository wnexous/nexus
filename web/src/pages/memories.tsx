import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, Plus, Trash2, Unplug } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { FileBrowser, filePath } from '@/components/file-browser'
import { toast } from 'sonner'
import { Mark } from '@/components/brand'
import { Empty, Field, FormDialog, PageTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { About } from '@/components/memory'
import { CardFace, memoryHref, memoryName } from '@/components/memory-card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { type Agent, type AgentMemory, api, type Card, memoryCover, type MemoryCard } from '@/lib/api'
import { t, tn } from '@/lib/i18n'
import { ask } from '@/components/confirm'

// Memories are the memory cards: every one there is, and one opened.
export default function Memories() {
  const [params] = useSearchParams()
  const folder = params.get('m')
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  if (folder) return <MemoryPage key={folder} folder={folder} agents={agents.data ?? []} />
  return <All agents={agents.data ?? []} />
}

function All({ agents }: { agents: Agent[] }) {
  const [creating, setCreating] = useState(false)
  const memories = useQuery({ queryKey: ['memories'], queryFn: () => api<MemoryCard[]>('GET', '/memories'), refetchInterval: 15_000 })
  return (
    <>
      <PageTitle title={t('Memories')} info={<About />}>
        <Button onClick={() => setCreating(true)}>
          <Plus /> {t('New memory')}
        </Button>
      </PageTitle>
      {memories.isError && <p className="text-sm text-destructive">{memories.error.message}</p>}
      {memories.data &&
        (memories.data.length === 0 ? (
          <Empty>{t('None yet. A memory is a folder with a cover: create one in "New memory" and plug it into agents.')}</Empty>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {memories.data.map((m) => (
              <CardFace key={m.folder} memory={m} agents={agents} link />
            ))}
          </div>
        ))}
      {creating && <NewMemory taken={memories.data?.map((m) => m.folder) ?? []} onClose={() => setCreating(false)} />}
    </>
  )
}

// NewMemory makes a memory: a folder of memory/ with a cover.
// onCreated, if given, is told the new memory's folder, instead of going to it.
export function NewMemory({ taken, onClose, onCreated }: { taken: string[]; onClose: () => void; onCreated?: (folder: string) => void }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const create = useMutation({
    mutationFn: async ({ name }: { name: string }) => {
      const slug = name
        .trim()
        .toLowerCase()
        .normalize('NFD')
        .replace(/[̀-ͯ]/g, '')
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-+|-+$/g, '')
      if (!slug) throw new Error(t('Give it a name with letters or numbers'))
      const folder = `memory/${slug}/`
      if (taken.includes(folder)) throw new Error(t('The memory {folder} already exists', { folder }))
      await api('PUT', filePath(folder + 'MEMORY.md'), { content: memoryCover(name.trim()), version: '' })
      return folder
    },
    onSuccess: (folder) => {
      client.invalidateQueries({ queryKey: ['memories'] })
      if (onCreated) onCreated(folder)
      else navigate(memoryHref(folder))
    },
  })
  return (
    <FormDialog title={t('New memory')} submit={t('Create')} pending={create.isPending} onClose={onClose} onSubmit={(v) => create.mutate({ name: v.name })}>
      <Field
        label={t('Name')}
        hint={t('Becomes the folder memory/<name>/, with a cover (MEMORY.md) to write what every agent with it plugged in needs to know.')}
      >
        <Input name="name" placeholder={t('customers')} autoComplete="off" required autoFocus />
      </Field>
    </FormDialog>
  )
}

// MemoryPage is one memory opened: its card, where it is plugged, and its
// folder as a bucket of its own, to read and write.
function MemoryPage({ folder, agents }: { folder: string; agents: Agent[] }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const one = useQuery({
    queryKey: ['memories', folder],
    queryFn: () => api<MemoryCard[]>('GET', '/memories?' + new URLSearchParams({ folder })),
    refetchInterval: 10_000,
  })
  const m = one.data?.[0]
  const refresh = () => client.invalidateQueries({ queryKey: ['memories'] })
  const remove = useMutation({
    mutationFn: () => api('DELETE', '/folders/' + folder.split('/').map(encodeURIComponent).join('/')),
    onSuccess: () => {
      toast.success(t('Memory deleted'))
      refresh()
      navigate('/memories', { replace: true })
    },
  })
  const back = (
    <Link to="/memories" className="mb-4 inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-paper">
      <ChevronLeft className="size-4" /> {t('Memories')}
    </Link>
  )
  if (one.isError) return <>{back}<p className="text-sm text-destructive">{one.error.message}</p></>
  if (!one.data) return back
  if (!m) return <>{back}<Empty>{t("{folder} isn't a memory: a memory is a folder of memory/, like memory/<name>/.", { folder })}</Empty></>
  const name = memoryName(m)
  const cover = new Set((m.contents ?? []).filter((f) => f.prompt).map((f) => f.path))
  return (
    <>
      {back}
      <div className="grid items-start gap-6 lg:grid-cols-[18rem_minmax(0,1fr)]">
        <div className="grid gap-6">
          <CardFace memory={m} agents={agents}>
            <IconButton
              label={t('Delete memory')}
              hint={m.plugged.length ? t('Unplug it from every agent before deleting it') : t('Deletes the whole folder')}
              icon={Trash2}
              danger
              disabled={remove.isPending || m.plugged.length > 0}
              onClick={() =>
                ask(
                  tn(
                    m.files,
                    'Delete the memory {name}, with its 1 file? There is no undo.',
                    'Delete the memory {name}, with its {n} files? There is no undo.',
                    { name },
                  ),
                ).then((yes) => yes && remove.mutate())
              }
            />
          </CardFace>
          <Plugs memory={m} name={name} agents={agents} onChange={refresh} />
        </div>
        <div className="min-w-0">
          <FileBrowser root={m.folder} label={name} narrow inPrompt={(path) => cover.has(path) || path === m.folder + 'MEMORY.md'} />
        </div>
      </div>
    </>
  )
}

// Plugs are the agents a memory is plugged into, each read only or read and
// write. It is plugged on an agent's page.
function Plugs({ memory: m, name, agents, onChange }: { memory: MemoryCard; name: string; agents: Agent[]; onChange: () => void }) {
  const client = useQueryClient()
  // An agent's cards change whole: read them, change, write them back.
  const replug = useMutation({
    mutationFn: async ({ agent, change }: { agent: string; change: (cards: Card[]) => Card[] }) => {
      const now = await api<AgentMemory>('GET', `/agents/${agent}/memory`)
      return api<AgentMemory>('PUT', `/agents/${agent}/cards`, { cards: change(now.cards) })
    },
    onSuccess: (data, { agent }) => {
      client.setQueryData(['memory', agent], data)
      onChange()
    },
  })
  const nameOf = (slug: string) => agents.find((a) => a.slug === slug)?.name ?? slug
  return (
    <section>
      <h2 className="label-caps mb-2 text-muted-foreground">{t('Plugged into')}</h2>
      <ul className="glass-list">
        {m.plugged.map((p) => (
          <li key={p.agent} className="flex min-h-12 items-center gap-2 py-2 text-sm">
            <Mark name={p.agent} size={22} />
            <Link to={`/agents/${p.agent}`} className="min-w-0 flex-1 truncate hover:underline">
              {nameOf(p.agent)}
            </Link>
            <NativeSelect
              aria-label={t('How {memory} is plugged into {agent}', { memory: name, agent: nameOf(p.agent) })}
              size="sm"
              value={p.writable ? 'write' : 'read'}
              disabled={replug.isPending}
              onChange={(e) =>
                replug.mutate({ agent: p.agent, change: (cards) => cards.map((c) => (c.folder === m.folder ? { ...c, writable: e.target.value === 'write' } : c)) })
              }
            >
              <NativeSelectOption value="read">{t('reads only')}</NativeSelectOption>
              <NativeSelectOption value="write">{t('reads and writes')}</NativeSelectOption>
            </NativeSelect>
            <IconButton
              label={t('Unplug from {agent}', { agent: nameOf(p.agent) })}
              icon={Unplug}
              danger
              disabled={replug.isPending}
              onClick={() => replug.mutate({ agent: p.agent, change: (cards) => cards.filter((c) => c.folder !== m.folder) })}
            />
          </li>
        ))}
        {m.plugged.length === 0 && <li className="py-3 text-sm text-muted-foreground">{t("In no agent yet. Plug it in on the agent's page.")}</li>}
      </ul>
    </section>
  )
}
