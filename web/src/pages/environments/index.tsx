import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'
import { Choice } from '@/components/choices'
import { Empty, Field, FormDialog, NameSlug, PageTitle } from '@/components/form'
import { Button } from '@/components/ui/button'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Modal } from '@/components/modal'
import { type Agent, api, type EngineKind, type EngineThere, type Environment, type EnvironmentCheck } from '@/lib/api'
import { t } from '@/lib/i18n'
import { toggle } from '@/lib/utils'
import { kinds } from './kinds'
import { Cpu, Pencil, PlugZap, Plus, Trash2 } from 'lucide-react'
import { IconButton } from '@/components/icon-button'
import { ask } from '@/components/confirm'

// body is what saving an environment sends, without changing its secret.
function body(c: Environment, changes: Partial<Environment>) {
  const { name, enabled, config, agents, all_agents } = { ...c, ...changes }
  return { name, enabled, config, agents, all_agents, secret: '' }
}

export default function Environments() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Environment | 'new'>()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const environments = useQuery({ queryKey: ['environments'], queryFn: () => api<Environment[]>('GET', '/environments') })
  const refresh = () => {
    client.invalidateQueries({ queryKey: ['environments'] })
    client.invalidateQueries({ queryKey: ['agents'] })
  }
  const enable = useMutation({
    mutationFn: ({ c, enabled }: { c: Environment; enabled: boolean }) =>
      api('PUT', '/environments/' + c.slug, body(c, { enabled })),
    onSettled: refresh,
  })
  const [installing, setInstalling] = useState<Environment>()
  // The kinds of engine that need something installed where an agent works.
  const kinds_ = useQuery({ queryKey: ['engine-kinds'], queryFn: () => api<EngineKind[]>('GET', '/engine-kinds') })
  const installable = kinds_.data?.filter((k) => k.ready && k.installs) ?? []
  const test = useMutation({
    mutationFn: (slug: string) => api<EnvironmentCheck>('POST', `/environments/${slug}/test`),
    onSuccess: ({ ok, result, engines }) => {
      if (ok) toast.success([result || t('Connected'), ...engines.map(there)].join('\n'))
      else toast.error(t("Didn't connect: {result}", { result }))
      refresh()
    },
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/environments/' + slug),
    onSuccess: () => {
      refresh()
      toast.success(t('Environment deleted'))
    },
  })
  const nameOf = (slug: string) => agents.data?.find((a) => a.slug === slug)?.name ?? slug

  return (
    <>
      <PageTitle title={t('Environments')} info={<About />}>
        <Button onClick={() => setEditing('new')} disabled={!agents.data}>
          <Plus /> {t('New environment')}
        </Button>
      </PageTitle>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('Where')}</TableHead>
            <TableHead>{t('Who works here')}</TableHead>
            <TableHead>{t('Who can use it')}</TableHead>
            <TableHead />
            <TableHead>{t('Active')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {environments.data?.map((c) => {
            const kind = kinds[c.kind]
            return (
              <TableRow key={c.slug}>
                <TableCell className="space-y-1">
                  <p>
                    {c.name} <span className="mono text-muted-foreground">{c.slug}</span>
                  </p>
                  {kind && <kind.Info environment={c} />}
                </TableCell>
                <TableCell className="font-mono text-xs">{kind?.summary(c)}</TableCell>
                <TableCell className="whitespace-normal">
                  {c.homes.length === 0 ? (
                    <span className="text-muted-foreground">-</span>
                  ) : (
                    <ul className="grid gap-0.5">
                      {c.homes.map((h) => (
                        <li key={h.agent} className="flex flex-wrap items-baseline gap-x-2">
                          <span>{nameOf(h.agent)}</span>
                          <span className="mono text-xs break-all text-muted-foreground">{h.dir || '~'}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </TableCell>
                <TableCell className="whitespace-normal">
                  {c.all_agents ? t('All') : c.agents.map(nameOf).join(', ') || <span className="text-muted-foreground">-</span>}
                </TableCell>
                <TableCell>
                  <div className="flex justify-end gap-1">
                    <IconButton label={t('Test the connection')} icon={PlugZap} disabled={test.isPending} onClick={() => test.mutate(c.slug)} />
                    {installable.length > 0 && <IconButton label={t('Install engine')} icon={Cpu} onClick={() => setInstalling(c)} />}
                    <IconButton label={t('Edit')} icon={Pencil} disabled={!agents.data || !kind} onClick={() => setEditing(c)} />
                    <IconButton
                      label={t('Delete')}
                      icon={Trash2}
                      danger
                      disabled={remove.isPending}
                      onClick={() =>
                        ask(t('Delete {name}? Whoever works in it is left with no environment. The server itself is not touched.', { name: c.name })).then(
                          (yes) => yes && remove.mutate(c.slug),
                        )
                      }
                    />
                  </div>
                </TableCell>
                <TableCell>
                  <Switch
                    aria-label={c.name}
                    checked={c.enabled}
                    disabled={enable.isPending}
                    onCheckedChange={(enabled) => enable.mutate({ c, enabled })}
                  />
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
      {environments.data?.length === 0 && (
        <Empty>{t('No environments yet. An environment is a Linux where agents run commands and keep their work.')}</Empty>
      )}
      {installing && <InstallEngine environment={installing} kinds={installable} onClose={() => setInstalling(undefined)} />}
      {editing && agents.data && (
        <EnvironmentForm
          environment={editing === 'new' ? undefined : editing}
          agents={agents.data}
          onSaved={() => {
            refresh()
            toast.success(t('Environment saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
    </>
  )
}

// there says what an engine finds in an environment, in a line.
function there(e: EngineThere) {
  if (e.ok) return t('Engine {name}: installed ({has})', { name: e.name, has: e.has })
  if (e.has) return t('Engine {name}: has {has}, needs {needs} or newer', { name: e.name, has: e.has, needs: e.needs })
  return t('Engine {name}: not installed (needs {needs})', { name: e.name, needs: e.needs })
}

// InstallEngine installs in an environment what an engine needs to run
// there, when the person asks: Nexus never does it by itself.
function InstallEngine(props: { environment: Environment; kinds: EngineKind[]; onClose: () => void }) {
  const { environment } = props
  const [kind, setKind] = useState(props.kinds[0]?.kind ?? '')
  const chosen = props.kinds.find((k) => k.kind === kind)
  const install = useMutation({
    mutationFn: () => api<EnvironmentCheck>('POST', `/environments/${environment.slug}/engines/${kind}`),
  })
  const done = install.data
  return (
    <Modal title={t('Install engine in {name}', { name: environment.name })} locked={install.isPending} onClose={props.onClose}>
      <div className="grid gap-4 text-sm">
        <p className="text-muted-foreground">
          {t("Some engines run inside the agent's environment, and need to be installed there. The Nexus engine needs nothing: it runs in Nexus itself.")}
        </p>
        <div className="grid gap-1.5">
          <span className="leading-none font-medium">{t('Engine')}</span>
          <div role="group" aria-label={t('Engine')} className="flex flex-wrap gap-2">
            {props.kinds.map((k) => (
              <Choice key={k.kind} selected={k.kind === kind} onClick={() => !install.isPending && setKind(k.kind)}>
                {k.name}
              </Choice>
            ))}
          </div>
          {chosen && (
            <p className="max-w-[68ch] text-xs text-muted-foreground">
              {t(
                "Installs {what} in the SSH user's home, with Anthropic's official installer. The machine needs curl, bash and internet. It takes a minute or two. If it is already there, it updates it.",
                { what: chosen.installs },
              )}
            </p>
          )}
        </div>
        {install.isError && <p className="break-words text-destructive">{t("It didn't work: {error}", { error: install.error.message })}</p>}
        {done && (
          <div className="grid gap-2">
            <p className={done.ok ? 'text-paper' : 'text-destructive'}>
              {done.ok
                ? t('Installed.')
                : done.engines.length === 0
                  ? t("I couldn't run the installer on this machine:")
                  : t("The installer ran, but the engine didn't get ready.")}{' '}
              {done.engines.map(there).join(' ')}
            </p>
            {done.result && <pre className="mono max-h-48 overflow-auto text-xs whitespace-pre-wrap text-paper-dim">{done.result}</pre>}
          </div>
        )}
        <Button onClick={() => (done?.ok ? props.onClose() : install.mutate())} disabled={install.isPending || !chosen}>
          {install.isPending ? t('Installing… it takes a minute or two') : done?.ok ? t('Close') : done ? t('Try again') : t('Install')}
        </Button>
      </div>
    </Modal>
  )
}

// About says what an environment is and where it stops.
function About() {
  const items: [string, string][] = [
    [
      'What it is',
      'Where the agent actually works: a Linux that Nexus reaches by SSH. The agent is who it is (name, rules, memory), the engine is what makes it think, and the environment is the place. Any of the three can be swapped without touching the others. Today every environment is connected: a machine that already exists, with host, user and key or password. Creating an isolated Linux from Nexus itself does not exist yet.',
    ],
    [
      'Working folder',
      "Each agent works in one environment, in a folder, which it chooses in its form, on the agents page. Several agents can work in the same environment. The agent's commands in that environment start in that folder, like a program opened in a directory. It isn't a lock: it can go to other folders, and use the other environments it has. It takes a full path (/srv/shop), one inside the home (~/shop or shop) or empty, which is the home. If the folder doesn't exist on the server, the command fails and the error says so: Nexus doesn't create the folder.",
    ],
    [
      'Who can use it',
      'An environment counts for the agents chosen in "who can use it", for whoever works in it, and only while it is active. "All" includes the agents created later.',
    ],
    [
      'Commands',
      "Every command runs detached on the server, in a folder ~/.nexus/jobs/: the agent waits up to 2 minutes; past that it moves on, and the result arrives as an ssh.<environment>.resultado event. A deploy or an outage of Nexus doesn't kill the command. A command has up to 24 hours: after that Nexus kills it and the event says so; if the server restarts and the command is gone, the event says it is gone. Of each output the agent gets up to 20 KB (of a larger one, the start and the end), and the whole output stays in the command's folder for 7 days. The server needs sh, nohup and a home it can write to.",
    ],
    [
      'Files',
      'The agent copies files of any type, up to 20 MB, between the Nexus files and the environment, with ssh_upload and ssh_download. The copy replaces whatever is at the destination. The paths of these copies start from the home, not from the working folder.',
    ],
    [
      'Install engine',
      'The Nexus engine runs in Nexus itself and needs nothing in the environment. The Claude Agent SDK engine runs inside the environment of the agent, and needs Claude Code installed there, at the version of the engine or newer. The "Install engine" button does that when you click it: it runs the official Anthropic installer over SSH, in the home of the connection user. The machine needs curl, bash and internet. Nexus never installs anything by itself. The test button says whether the engine is already installed.',
    ],
    [
      'Limits',
      'Nexus isolates nothing in a connected environment: the agent does there everything the SSH user can do. The password or the key is kept in Nexus and never shown. In the tools and events the agent still calls the environment "connection" or "SSH server".',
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

export function EnvironmentForm(props: {
  environment?: Environment
  agents: Agent[]
  onSaved: () => void
  onClose: () => void
}) {
  const { environment } = props
  const [kind, setKind] = useState(environment?.kind ?? 'ssh')
  const [agents, setAgents] = useState(environment?.agents ?? [])
  const [all, setAll] = useState(environment?.all_agents ?? false)
  const { Fields, read } = kinds[kind]
  const save = useMutation({
    mutationFn: async (fields: Record<string, string>) => {
      const { config, secret } = read(fields)
      const common = { name: fields.name, config, secret, agents, all_agents: all }
      const slug = environment?.slug ?? fields.slug
      if (environment) await api('PUT', '/environments/' + slug, { ...common, enabled: environment.enabled })
      else await api('POST', '/environments', { ...common, slug, kind })
    },
    onSuccess: props.onSaved,
  })
  return (
    <FormDialog
      title={environment ? environment.name : t('New environment')}
      submit={t('Save')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={props.onClose}
    >
      {!environment && (
        <>
          <Field label={t('Type')}>
            <NativeSelect className="w-full" value={kind} onChange={(e) => setKind(e.target.value)}>
              {Object.entries(kinds).map(([slug, k]) => (
                <NativeSelectOption key={slug} value={slug}>
                  {k.name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
        </>
      )}
      <NameSlug isNew={!environment} name={environment?.name} slugHint={t("It doesn't change later. It is how agents call the environment.")} />
      <Fields key={kind} environment={environment} />
      <div className="grid gap-1.5">
        <span className="text-sm leading-none font-medium">{t('Who can use it')}</span>
        <div role="group" aria-label={t('Who can use it')} className="flex flex-wrap gap-2">
          <Choice selected={all} onClick={() => setAll(!all)}>
            {t('All')}
          </Choice>
          {!all &&
            props.agents.map((a) => (
              <Choice key={a.slug} selected={agents.includes(a.slug)} onClick={() => setAgents(toggle(agents, a.slug))}>
                {a.name}
              </Choice>
            ))}
        </div>
        {all && <p className="text-sm text-muted-foreground">{t('Including the agents created later.')}</p>}
        <p className="max-w-[68ch] text-xs text-muted-foreground">
          {t('Where each agent works, and in which folder, is chosen on the agent itself, in its form. Whoever works here can already use this environment.')}
        </p>
      </div>
    </FormDialog>
  )
}
