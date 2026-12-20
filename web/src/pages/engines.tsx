import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'
import { Empty, Field, FormDialog, NameSlug, PageTitle } from '@/components/form'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { type Agent, api, type Engine, type EngineKind, type Model, type Provider } from '@/lib/api'
import { t, tn } from '@/lib/i18n'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { IconButton } from '@/components/icon-button'
import { ask } from '@/components/confirm'

export default function Engines() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Engine | 'new'>()
  const kinds = useQuery({ queryKey: ['engine-kinds'], queryFn: () => api<EngineKind[]>('GET', '/engine-kinds') })
  const engines = useQuery({ queryKey: ['engines'], queryFn: () => api<Engine[]>('GET', '/engines') })
  const providers = useQuery({ queryKey: ['providers'], queryFn: () => api<Provider[]>('GET', '/providers') })
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const refresh = () => {
    client.invalidateQueries({ queryKey: ['engines'] })
    client.invalidateQueries({ queryKey: ['agents'] })
  }
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/engines/' + slug),
    onSuccess: () => {
      refresh()
      toast.success(t('Engine deleted'))
    },
  })
  const nameOf = (slug: string) => agents.data?.find((a) => a.slug === slug)?.name ?? slug
  const ready = kinds.data && providers.data

  return (
    <>
      <PageTitle title={t('Engines')} info={<About />}>
        <Button onClick={() => setEditing('new')} disabled={!ready || providers.data.length === 0}>
          <Plus /> {t('New engine')}
        </Button>
      </PageTitle>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('Model')}</TableHead>
            <TableHead>{t('Agents')}</TableHead>
            <TableHead />
          </TableRow>
        </TableHeader>
        <TableBody>
          {engines.data?.map((e) => (
            <TableRow key={e.slug}>
              <TableCell>
                {e.name} <span className="mono text-muted-foreground">{e.slug}</span>{' '}
                <Badge variant="outline">{kinds.data?.find((k) => k.kind === e.kind)?.name ?? e.kind}</Badge>{' '}
                {e.instructions && <Badge variant="secondary">{t('own instructions')}</Badge>}
              </TableCell>
              <TableCell className="whitespace-normal">
                <span className="break-all">{e.model}</span>{' '}
                <span className="text-muted-foreground">
                  {e.provider_slug ? t('on {provider}', { provider: providers.data?.find((p) => p.slug === e.provider_slug)?.name ?? e.provider_slug }) : t('without a provider: its agents wait')}
                </span>{' '}
                {e.effort && <Badge variant="outline">{e.effort}</Badge>}
              </TableCell>
              <TableCell className="whitespace-normal">
                {e.agents.map(nameOf).join(', ') || <span className="text-muted-foreground">-</span>}
              </TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  <IconButton label={t('Edit')} icon={Pencil} disabled={!ready} onClick={() => setEditing(e)} />
                  <IconButton
                    label={t('Delete')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending || e.agents.length > 0}
                    hint={e.agents.length > 0 ? t('To delete it, change the engine of these agents first') : undefined}
                    onClick={() => ask(t('Delete the engine {name}?', { name: e.name })).then((yes) => yes && remove.mutate(e.slug))}
                  />
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {engines.data?.length === 0 && (
        <Empty>
          {providers.data?.length === 0
            ? t('No engines yet. An engine runs on a provider: create a provider first.')
            : t('No engines yet. An engine is what makes an agent think: a model from a provider.')}
        </Empty>
      )}
      {editing && ready && (
        <EngineForm
          engine={editing === 'new' ? undefined : editing}
          kinds={kinds.data}
          providers={providers.data}
          onSaved={() => {
            refresh()
            toast.success(t('Engine saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
    </>
  )
}

// About says what an engine is and where it stops.
function About() {
  const items: [string, string][] = [
    [
      t('What it is'),
      t(
        'What makes the agent think: the loop that reads what comes in, calls the model and runs the tools. The agent is who it is (name, rules, memory, skills); the engine is the heart; the environment is where it works. Each agent is tied to one engine, and an engine serves as many agents as you want.',
      ),
    ],
    [
      t('Why separate'),
      t(
        "Changing an engine's model, provider or effort changes it at once for every agent tied to it. And switching an agent's engine doesn't touch who it is: the memory, the rules and the conversation carry on.",
      ),
    ],
    [
      t('Kinds'),
      t(
        "Nexus is Nexus's own loop: it runs on token providers (except OpenAI's), and never on a subscription. Claude Agent SDK is Claude Code running as an engine: it runs on your Claude subscription or an Anthropic token, and only with Claude models, because that is what Anthropic supports. Codex is OpenAI's agent running as an engine: it runs on an OpenAI API key or your ChatGPT subscription, with the models Codex lists. OpenCode is an open agent running as an engine: it runs on key providers, except OpenAI's. Antigravity is Google's agent (agy) running as an engine: it runs only on your Gemini subscription, with the models the plan offers. Each kind says which providers it runs on, and the page only shows the ones that fit; the API refuses the rest.",
      ),
    ],
    [
      t('Claude Agent SDK engine'),
      t(
        "It runs in a separate container (the motor), with the official SDK. The agent keeps Nexus's tools (events, files, browser, tasks), and the SDK leads the conversation: it keeps and summarizes the conversation by itself, so there is no summary field here. Without an environment, the agent has only Nexus's tools. With an environment, Claude Code runs inside it, in the agent's work folder, with only its tools that work on the machine (terminal, reading, editing and searching files) and web search. The rest is Nexus's: page, memory, plan, tasks, skills. If it tries to open, install or look for a browser of its own on the machine (Playwright, Puppeteer, Chrome), the engine refuses and tells it to use Nexus's browser; running a project's tests with playwright test still works. For this the environment needs Claude Code installed, at the motor's version or newer.",
      ),
    ],
    [
      t('Claude Agent SDK limits'),
      t(
        "The browser lock catches the usual ways, but a script that opens a browser from a file gets through. What the agent does with Claude Code's tools in the environment doesn't go through Nexus's approvals, and Nexus keeps only the first and the last 10,000 characters of each result. The model's reasoning doesn't show in the turn. There is no fs_look (asking about an image or PDF in a separate call): the agent sees images with fs_see. Switching an agent between a Nexus engine and a Claude Agent SDK one starts a new conversation; the files and the memory stay. If Nexus restarts in the middle of a turn, the turn carries on afterwards, but a call that was midway may happen again. The conversation of an agent without an environment is on the motor's disk; that of an agent with an environment is in the environment, in ~/.claude.",
      ),
    ],
    [
      t('Codex engine'),
      t(
        "It runs in the same separate container (the motor), with OpenAI's official SDK, which runs the codex command. The agent has only Nexus's tools: Codex here has no shell, file editing or web search of its own. So an agent with an environment works there with Nexus's ssh tools, as on the Nexus engine, and Codex itself stays in the motor. Codex keeps and summarizes the conversation.",
      ),
    ],
    [
      t('Codex limits'),
      t(
        "Codex reads what comes in during its work only when it finishes what it is doing. The list of models is that of the Codex version in the motor, not of your account: a model the account can't use fails on the first turn. The tokens of what it did between two messages all go into the last reply of that stretch. The model's reasoning doesn't show in the turn. There is no fs_look. Switching an agent to or from a Codex engine starts a new conversation; the files and the memory stay. The conversation is on the motor's disk, and so is the ChatGPT subscription login.",
      ),
    ],
    [
      t('OpenCode engine'),
      t(
        "OpenCode is an open agent, free, running in the same separate container (the motor), with its own official SDK. It runs on key providers: Anthropic and those that speak like OpenAI (DeepSeek, Groq, OpenCode Go, SubQ, Abliteration). OpenCode itself calls the provider, with the key, which stays only in memory during the turn. The agent has only Nexus's tools, and the only instructions the model gets are Nexus's text. With an environment, it works there through Nexus's ssh tools. OpenCode keeps and summarizes the conversation.",
      ),
    ],
    [
      t('OpenCode limits'),
      t(
        "It doesn't run on a subscription or on OpenAI's key. On Anthropic, the model has to be one the OpenCode version in the motor knows. The model's reasoning doesn't show in the turn. There is no fs_look. Switching an agent to or from an OpenCode engine starts a new conversation; the files and the memory stay. The conversation is on the motor's disk. Its SDK is new and changes fast: since the motor always takes the newest version, an update may stop this engine until it is adjusted, without bringing the others down.",
      ),
    ],
    [
      t('Antigravity engine'),
      t(
        "It runs in the same separate container (the motor), with Google's Antigravity CLI (agy), unchanged, spoken to by ACP, the open protocol it offers to other programs. It runs only on a Gemini subscription provider, signed in with Google. The agent has only Nexus's tools: agy's own (shell, files, web) are denied in its settings, so an agent with an environment works there with Nexus's ssh tools, and agy itself stays in the motor. agy keeps the conversation.",
      ),
    ],
    [
      t('Antigravity limits'),
      t(
        "The list of models is what the signed-in plan offers, so it shows only after the sign-in. Effort becomes agy's thinking level (low, medium, high, extra, max). Usage comes out of the plan's quota, shared with your own Antigravity use. The model's reasoning doesn't show in the turn. There is no fs_look. Switching an agent to or from an Antigravity engine starts a new conversation; the files and the memory stay. The conversation and the sign-in are on the motor's disk. agy is new and changes fast: since the motor always takes the newest version, an update may stop this engine until it is adjusted, without bringing the others down.",
      ),
    ],
    [
      t('Engine instructions'),
      t(
        "Each engine can have its own: it is its system prompt, the text it gets before anything else. In Claude Code and Codex, they take the place of the maker's instructions; in OpenCode and Nexus, they come before what Nexus says; in Antigravity, they come after agy's own, which it only lets add to. Empty, each keeps its default. After them always come Nexus's (what the agent can do) and the agent's (rules, SOUL, memory). The suggestion button fills in a start, which you can edit. An instruction is a request: the tools the engine has and the locks are what guarantee. Up to 50,000 characters.",
      ),
    ],
    [
      t('Versions'),
      t(
        "The engines that run in the separate container (Claude Agent SDK, Codex, OpenCode, Antigravity) are always the newest version there was when that container was built. They don't update on their own: only when it is deployed again. The list of kinds, when creating an engine, shows the version of each, or why one of them isn't ready.",
      ),
    ],
    [
      t('When a change takes effect'),
      t(
        "On the next turn of each agent of the engine, in the same conversation. A running turn ends as it began. A turn waiting for the provider carries on at once if the engine's provider or model changed. The agent is told when the model changes; the reasoning the old model kept doesn't go to the new one, only what it wrote and did.",
      ),
    ],
    [
      t('Conversation summary'),
      t(
        "Past this many tokens, the agent itself summarizes the conversation and carries on in a new session. 0 uses Nexus's default, 150,000; it goes from 20,000 to 2 million. With more, the agent remembers more and each call costs more, because the whole conversation goes in every call. At the start of a turn, two thirds of the number are already enough.",
      ),
    ],
    [
      t('Limits'),
      t(
        "An engine's slug and kind don't change after it is created. An engine with agents can't be deleted, nor a provider with engines. The conversation summary at this many tokens applies only to the Nexus engine.",
      ),
    ],
  ]
  return (
    <dl className="grid gap-y-5">
      {items.map(([title, text]) => (
        <div key={title}>
          <dt className="mb-1 font-medium text-paper">{title}</dt>
          <dd>{text}</dd>
        </div>
      ))}
    </dl>
  )
}

export function EngineForm(props: {
  engine?: Engine
  kinds: EngineKind[]
  providers: Provider[]
  onSaved: () => void
  onClose: () => void
}) {
  const { engine } = props
  const [kindSlug, setKindSlug] = useState(engine?.kind ?? props.kinds.find((k) => k.kind === 'nexus')?.kind ?? props.kinds[0]?.kind ?? '')
  const kind = props.kinds.find((k) => k.kind === kindSlug)
  // Only the providers this kind of engine runs on.
  const fits = props.providers.filter((p) => kind?.providers.includes(p.kind))
  const sdk = kindSlug !== 'nexus' // it runs in the motor, which keeps the conversation
  const codex = kindSlug === 'codex'
  const opencode = kindSlug === 'opencode'
  const antigravity = kindSlug === 'antigravity'
  // A saved engine may be left without a provider: unplugged, its agents wait.
  const [providerSlug, setProviderSlug] = useState(engine ? (engine.provider_slug ?? '') : (fits[0]?.slug ?? ''))
  const [instructions, setInstructions] = useState(engine?.instructions ?? '')
  const provider = engine && providerSlug === '' ? '' : fits.some((p) => p.slug === providerSlug) ? providerSlug : (fits[0]?.slug ?? '')
  const models = useQuery({
    queryKey: ['models', provider],
    queryFn: () => api<Model[]>('GET', `/providers/${provider}/models`),
    enabled: provider !== '',
    staleTime: 5 * 60_000,
    meta: { quiet: true },
  })
  const modelsHint = provider === ''
    ? undefined
    : models.isError
    ? t("Couldn't list the models ({error}). Type the id.", { error: models.error.message })
    : models.data
      ? tn(
          models.data.length,
          '1 model on the provider. Click the field or type to choose.',
          '{n} models on the provider. Click the field or type to choose.',
        )
      : t('Loading the models...')
  const save = useMutation({
    mutationFn: ({ slug, name, model, effort, summary_at }: Record<string, string>) => {
      const body = { name, provider_slug: provider, model, effort: effort ?? '', summary_at: Number(summary_at ?? 0), instructions }
      return engine ? api('PUT', '/engines/' + engine.slug, body) : api('POST', '/engines', { ...body, slug, kind: kindSlug })
    },
    onSuccess: props.onSaved,
  })
  return (
    <FormDialog title={engine ? engine.name : t('New engine')} submit={t('Save')} pending={save.isPending} onSubmit={save.mutate} onClose={props.onClose}>
      {!engine && (
        <>
          <Field
            label={t('Kind')}
            hint={
              kind && !kind.ready
                ? t("This kind isn't ready here: {note}", { note: kind.note })
                : sdk
                  ? t("Doesn't change later. The engine is up: {note}.", { note: kind?.note ?? '' })
                  : t("Doesn't change later.")
            }
          >
            <NativeSelect className="w-full" value={kindSlug} onChange={(e) => setKindSlug(e.target.value)}>
              {props.kinds.map((k) => (
                <NativeSelectOption key={k.kind} value={k.kind}>
                  {k.ready ? k.name : t('{name} (not ready here)', { name: k.name })}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
        </>
      )}
      <NameSlug isNew={!engine} name={engine?.name} namePlaceholder={t('Opus, high effort')} slugHint={t("Doesn't change later. Lowercase letters, digits, dash and _.")} />
      <Field
        label="Provider"
        hint={
          fits.length === 0
            ? antigravity
              ? t('This engine runs on your Gemini subscription, signed in with Google. Create one in Providers.')
              : opencode
              ? t('This engine runs on a key provider (Anthropic, DeepSeek, Groq, OpenCode Go, SubQ, Abliteration). Create one in Providers.')
              : codex
              ? t('This engine runs on an OpenAI API key or your ChatGPT subscription. Create one in Providers.')
              : sdk
                ? t('This engine runs on a Claude subscription or an Anthropic token. Create one in Providers.')
                : t('No provider fits this kind of engine. Create one in Providers.')
            : antigravity
              ? t('Only your Gemini subscriptions show: that is where this engine runs.')
              : opencode
              ? t("Only key providers show: this engine doesn't run on a subscription or on OpenAI's key.")
              : codex
              ? t('Only OpenAI keys and your ChatGPT subscription show: that is where this engine runs.')
              : sdk
                ? t('Only your Claude subscription and Anthropic tokens show: that is where this engine runs.')
                : undefined
        }
      >
        <NativeSelect className="w-full" value={provider} onChange={(e) => setProviderSlug(e.target.value)} required={!engine}>
          {engine && <NativeSelectOption value="">{t('None: its agents wait')}</NativeSelectOption>}
          {fits.map((p) => (
            <NativeSelectOption key={p.slug} value={p.slug}>
              {p.name}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </Field>
      <Field label={t('Model')} hint={modelsHint}>
        <Input name="model" defaultValue={engine?.model} list="engine-models" autoComplete="off" required />
      </Field>
      <datalist id="engine-models">
        {models.data?.map((m) => (
          <option key={m.id} value={m.id}>
            {m.name}
          </option>
        ))}
      </datalist>
      <Field label={t('Effort (optional)')} hint={t("Empty uses the model's default. Not every model takes it.")}>
        <Input name="effort" defaultValue={engine?.effort} list="engine-efforts" />
      </Field>
      <datalist id="engine-efforts">
        {codex && <option value="minimal" />}
        <option value="low" />
        <option value="medium" />
        <option value="high" />
        <option value="xhigh" />
        <option value="max" />
      </datalist>
      {!sdk && (
        <Field label={t('Summarize the conversation at this many tokens')} hint={t("0 uses Nexus's default: 150,000. It goes from 20,000 to 2 million.")}>
          <Input name="summary_at" type="number" min={0} max={2000000} step={1000} defaultValue={engine?.summary_at ?? 0} required />
        </Field>
      )}
      <Field label={t('Engine instructions (optional)')} hint={t(instructionsHint[kindSlug] ?? instructionsHint.nexus)}>
        <Textarea
          value={instructions}
          onChange={(e) => setInstructions(e.target.value)}
          rows={instructions ? 14 : 4}
          maxLength={50000}
          className="font-mono text-xs"
          placeholder={t("Empty: the maker's own instructions.")}
        />
      </Field>
      <div className="-mt-2 flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => (instructions.trim() ? ask(t('Replace what is written with the suggestion?'), { keep: true }) : Promise.resolve(true)).then((yes) => yes && setInstructions(suggestedInstructions))}
        >
          {t('Use the suggestion')}
        </Button>
        {instructions && (
          <Button type="button" variant="ghost" size="sm" onClick={() => setInstructions('')}>
            {t('Clear')}
          </Button>
        )}
      </div>
    </FormDialog>
  )
}

// What the field of an engine's instructions does, by its kind.
const instructionsHint: Record<string, string> = {
  claude:
    "It is Claude Code's system prompt. Empty: Claude Code's own instructions, with Nexus's after them. With text: it replaces Claude Code's, and Nexus's and the agent's come after. Takes effect from the next call to the model.",
  codex:
    "They are Codex's base instructions. Empty: Codex's own, with Nexus's alongside. With text: they replace Codex's, and Nexus's and the agent's stay. Takes effect from the next turn.",
  opencode:
    "They come before everything Nexus says. OpenCode here no longer uses its own instructions: empty, the model gets only Nexus's and the agent's. Takes effect from the next turn.",
  antigravity:
    "They come after agy's own instructions, which it lets only add to, and before Nexus's and the agent's. Empty: agy's own, with Nexus's after them. Takes effect from the next conversation.",
  nexus:
    "They come before everything Nexus says (the preamble, the rules and the agent's files). Empty: only Nexus's. Takes effect from the next call to the model.",
}

// suggestedInstructions are a start, in the place of a maker's own: who the
// agent is first, how it works on a machine, and that Nexus's tools come first.
const suggestedInstructions = `You are an agent of Nexus, not a chat assistant at a terminal. Nobody reads the text you write as a message: you speak to people only with Nexus's emit, and you work through Nexus's tools.

When you work on files or code on a machine:
- Read a file before you change it, and change only what the task needs.
- Prefer editing what exists to creating new files; don't write documentation nobody asked for.
- After a change, run the project's own tests or checks, and say plainly if they fail.
- Never commit, push, delete data, or touch keys and secrets unless you were asked to.
- Keep commands non-interactive, and don't leave long-running processes behind unless asked.

For anything else, Nexus's tools come first and are the only way:
- A web page: Nexus's browser, which the owner sees and can take over; or web_fetch to just read one. Never a browser of the machine's own.
- Notes and memory: Nexus's files.
- A plan of the work: plan. Work for someone else: task_save, or an event to another agent.
- Files and images for people: put them in Nexus's files and send them with emit.

Be brief with people, and say what you did and what is left.`
