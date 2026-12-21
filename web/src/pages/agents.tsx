import { Mark } from '@/components/brand'
import { TurnControls, TurnLine } from '@/components/turn'
import { Link } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'
import { AgentForm } from '@/components/agent-form'
import { ask } from '@/components/confirm'
import { Empty, PageTitle } from '@/components/form'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { type Agent, agentBody, api, type Engine, type Environment } from '@/lib/api'
import { t } from '@/lib/i18n'
import { Bell, Cpu, Pencil, Plus, RotateCcw, Server } from 'lucide-react'
import { IconButton } from '@/components/icon-button'
import { DeleteAgent } from '@/components/delete-agent'

export default function Agents() {
  const [editing, setEditing] = useState<Agent | 'new'>()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const engines = useQuery({ queryKey: ['engines'], queryFn: () => api<Engine[]>('GET', '/engines') })
  const environments = useQuery({ queryKey: ['environments'], queryFn: () => api<Environment[]>('GET', '/environments') })
  const client = useQueryClient()
  const ready = engines.data && environments.data
  const enable = useMutation({
    mutationFn: ({ a, enabled }: { a: Agent; enabled: boolean }) => api('PUT', '/agents/' + a.slug, agentBody(a, { enabled })),
    onSettled: () => client.invalidateQueries({ queryKey: ['agents'] }),
  })
  const newSession = useMutation({
    mutationFn: (slug: string) => api('POST', `/agents/${slug}/new-session`),
    onSuccess: () => toast.success(t('The next message starts a new session')),
  })

  return (
    <>
      <PageTitle title={t('Agents')} info={<Limits />}>
        <Button onClick={() => setEditing('new')} disabled={!ready || engines.data.length === 0}>
          <Plus /> {t('New agent')}
        </Button>
      </PageTitle>
      {!!agents.data?.length && (
        <ul className="glass-list">
          {agents.data.map((a) => (
            <li key={a.slug} className="flex flex-wrap items-center gap-x-3 gap-y-2 py-3">
              {/* On a phone the buttons go to a line of their own. */}
              <Link to={`/agents/${a.slug}`} className="group flex min-w-52 flex-1 items-center gap-3">
                <Mark name={a.slug} size={40} />
                <span className="grid min-w-0 flex-1 gap-0.5">
                  <span className="flex min-w-0 items-baseline gap-2">
                    <span className="truncate font-medium group-hover:underline">{a.name}</span>
                    <span className="mono truncate text-xs text-muted-foreground">{a.slug}</span>
                  </span>
                  <TurnLine agent={a} />
                </span>
              </Link>
              <div className="ml-auto flex shrink-0 items-center gap-1">
                <TurnControls agent={a} />
                <IconButton
                  label={t('New session')}
                  icon={RotateCcw}
                  disabled={newSession.isPending}
                  onClick={() =>
                    ask(t('Start a new session? {name} forgets the current conversation.', { name: a.name }), { keep: true }).then(
                      (yes) => yes && newSession.mutate(a.slug),
                    )
                  }
                />
                <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(a)} disabled={!ready} />
                <DeleteAgent agent={a} />
                <Switch
                  className="ml-2"
                  aria-label={a.name}
                  checked={a.enabled}
                  disabled={enable.isPending}
                  onCheckedChange={(enabled) => enable.mutate({ a, enabled })}
                />
              </div>
              <div className="flex w-full min-w-0 flex-wrap items-center gap-x-4 gap-y-1.5 text-xs text-muted-foreground sm:pl-13">
                <span className="flex min-w-0 items-center gap-1.5">
                  <Cpu className="size-3.5 shrink-0" aria-label={t('Engine')} />
                  <span className="truncate">
                    {a.engine_name ?? t('none, unplugged')}
                    {a.effort && ` · ${a.effort}`}
                  </span>
                </span>
                <span className="flex min-w-0 items-center gap-1.5">
                  <Server className="size-3.5 shrink-0" aria-label={t('Environment')} />
                  <span className="truncate" title={a.workdir || undefined}>
                    {a.environment_slug
                      ? `${environments.data?.find((e) => e.slug === a.environment_slug)?.name ?? a.environment_slug} · ${a.workdir || '~'}`
                      : t('no environment')}
                  </span>
                </span>
                {a.event_types.length > 0 && (
                  <span className="flex min-w-0 flex-wrap items-center gap-1">
                    <Bell className="mr-0.5 size-3.5 shrink-0" aria-label={t('Subscriptions')} />
                    {a.event_types.map((type) => (
                      <Badge key={type} variant="secondary" className="max-w-full">
                        <span className="truncate">{type}</span>
                      </Badge>
                    ))}
                  </span>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
      {agents.data?.length === 0 && (
        <Empty>
          {engines.data?.length === 0
            ? t('No agents yet. An agent needs an engine: create one in Engines first.')
            : t('No agents yet. An agent wakes up with the events of the types it is subscribed to.')}
        </Empty>
      )}
      {editing && ready && <AgentForm agent={editing === 'new' ? undefined : editing} onClose={() => setEditing(undefined)} />}
    </>
  )
}

// Limits says what an agent's engine does and where it stops, a subject at a
// time.
function Limits() {
  const items: [string, string][] = [
    [
      'If it goes down midway, it picks up where it stopped',
      "A provider outage, a deploy or a restart doesn't erase what the agent already did. What it already sent doesn't go out again because of the outage. A command on a server doesn't run twice: if Nexus doesn't know whether it ran, it tells the agent to check first. Only the call to the model may repeat.",
    ],
    [
      'Provider down',
      "The call is tried again after 5 s, 20 s, 1 min and 2 min. If it doesn't come back, the turn waits: it tries after 5 min and then every 15 min, until it's back. While it waits, what arrives for the agent stays in the queue. The play button tries now.",
    ],
    [
      'Calls to the model',
      "A turn has no limit on calls to the model, and Nexus doesn't warn when it gets long: how many calls the turn has made shows live in its window. What stops an agent spinning in place is the same call with the same result 6 times in a row (on the 3rd it is warned). An agent that spins with different calls isn't stopped by itself: you stop it, with the square.",
    ],
    [
      'Stop',
      "The square stops the agent after the step it is on, without cutting a step in half. The conversation is kept and the turn's events are marked as stopped. The commands this turn left running on servers are killed.",
    ],
    [
      'When it fails',
      'If the provider refuses the request, or Nexus hits an error, the turn fails once: the conversation is kept, the events stay pending and a notice goes out (nexus.agent.<agent>.failed). Retrying is done on the event. After a restart the turn resumes by itself; if it resumes 3 times without moving forward, it fails.',
    ],
    [
      'Events and conversation',
      "Each turn takes up to 20 events; what arrives during the turn joins it after each round of tools. Each answer from an Anthropic model has up to 64 thousand tokens, reasoning included (16 thousand if the server doesn't say the model's limit); on other providers, the limit is the model's own. Past 150 thousand tokens, the conversation is summarized by the agent itself and goes on in a new session; each engine can have another number, in Engines. At the start of a turn, two thirds of that number are enough, so as not to summarize in the middle of the work. The tokens are those the provider counted on the last call, plus an estimate of what came in after (4 bytes per token, 1,500 per image). If the model refuses the conversation for its size, Nexus summarizes the newest half on the spot. A summary loses detail, so in the middle of a turn Nexus adds what it recorded itself: the events the agent already created in the turn (so they aren't sent again), its commands still running in the background and the last 6 calls, word for word.",
    ],
    [
      'Seeing images',
      "The agent has two ways to look at an image. fs_look asks about it in a separate call and only the answer stays in the conversation: cheap, but the agent works from a description. fs_see puts the image itself in the conversation, and it stays there: the agent sees it, compares and looks again. Each image costs about 1,500 tokens on every following call, until the conversation is summarized. An image larger than 1568 pixels is scaled down. The image is kept apart (scaled down, as JPEG), not in the files. The first time in each turn Nexus checks, in a separate call, whether the model takes images; if it doesn't, nothing goes into the conversation. ssh_see does the same with images on an SSH server, up to 8 per call and 20 MB each, without copying them to the files.",
    ],
    [
      'Check before delivering',
      "In a turn with 20 or more calls to the model in which the agent created some event, Nexus asks once, when the turn was about to end: does what you delivered have a defect you know of, or is part of the request missing? If it can be fixed, it fixes it and tells the person; if not, the person has to know why; if there's nothing, the turn ends. It costs one more call in those turns. Nexus doesn't check the work: it only asks, and the answer is the model's. It doesn't ask in a short turn. A summary in the middle of the turn neither removes the question nor brings it back: Nexus keeps in the turn that it already asked.",
    ],
    [
      'What Nexus tells the agent',
      "Before the rules, every call to the model starts with a fixed text from Nexus: the three kinds of text that arrive (events, tool results and [Nexus] notes), what to do after a pause, and the list of what the agent can do, with the tool and the exact form of each thing (its SSH servers, the connected WhatsApp numbers). It only changes when its environments or numbers change. You can read the whole text in each agent's form.",
    ],
    [
      'Text without an answer',
      "No one sees what the model writes as text: an agent only speaks with emit. If a person wrote to it (in the chat or on WhatsApp, outside a group) and it ends the turn with text, without having emitted anything or left the event pending, Nexus asks once whether it meant to answer. It costs one more call to the model in those turns. Staying silent still counts: it ends again and that's it. It doesn't ask in a group, nor on an event from a cron, a sentinel or another agent.",
    ],
    [
      'Clock and alarm',
      "Every turn starts with a line saying what time it is and how long ago the agent's last turn was, in the server's time zone (the same as the crons'). Instead of waiting inside a turn, the agent sets an alarm with the wake tool: from 1 minute to 1 week, one at a time (the new one replaces the previous). At that time it gets a wake.<slug> event with the note it wrote; Nexus checks every 30 seconds. The alarm shows on the agent's page, and you can cancel it.",
    ],
    [
      'Approvals',
      "The agent does in Nexus everything a person does, except three things, which wait for you to approve them, over the canvas: creating an API token, changing another agent's rules (it changes its own) and creating, changing or testing a sentinel that reads secrets. When you approve, the call runs exactly as it wrote it and it is told the result; when you deny, it is told your reason. Only a person logged in on the web approves: agents and API tokens don't.",
    ],
    [
      'Changing the agent',
      "A new prompt, rules and engine apply from the next turn, without losing the conversation, and the agent is told what changed. The model, the provider and the effort belong to the engine: they change in Engines, for all its agents. When the model changes, the reasoning the old model kept doesn't go to the new one: only what it wrote and did. A turn waiting for the provider goes on right away with the new engine.",
    ],
    [
      'Engine and environment',
      "The agent is who it is: name, rules, memory and skills. The engine is what makes it think, and the environment is the Linux where it works. Each one changes without touching the others. In its environment, commands start in the working folder; it isn't a lock, it can go to other folders and use other environments that let it.",
    ],
    [
      'Remembering by itself',
      "At the start of each turn Nexus searches the files (the agent's memory, the ones plugged into it and the skills) for notes that seem related to what arrived, and shows the agent up to 3 pointers: path, lines and the start of the passage. Only what matches well by meaning gets in, only what people and agents wrote (nothing that came from WhatsApp), and each note once per session. The agent decides whether to read.",
    ],
    [
      'Tools',
      "ssh: every command runs detached on the server, in a folder ~/.nexus/jobs/. The agent waits up to 2 minutes; past that it moves on, and the result arrives as an ssh.<environment>.result event. A deploy or an outage of Nexus doesn't kill the command. A command has up to 24 hours: after that Nexus kills it and the event says so. Of each output the agent gets up to 20 KB (of a larger one, the start and the end); the whole output stays in the command's folder for 7 days. ssh_upload and ssh_download copy files up to 20 MB. web_fetch reads 20 thousand characters at a time, from pages up to 5 MB, or saves up to 20 MB; it doesn't reach the local network. From the API the agent sees up to 20 thousand characters. The ssh tools only show for those who have a server, and the agent is told when its tools change.",
    ],
  ]
  return (
    <dl className="grid gap-y-5">
      {items.map(([title, text]) => (
        <div key={title}>
          <dt className="mb-1 font-medium text-paper">{t(title)}</dt>
          <dd>{t(text)}</dd>
        </div>
      ))}
    </dl>
  )
}
