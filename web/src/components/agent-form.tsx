import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { RotateCcw } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { toast } from 'sonner'
import { Field, FormDialog, Info, NameSlug } from '@/components/form'
import { Listens } from '@/components/listens'
import { LookFields, useLook } from '@/components/profile'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { type Agent, api, type Engine, type Environment, type Profile, type Settings } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useProfiles } from '@/lib/profiles'

// AgentForm is everything an agent is, in one place, wherever it is edited
// from: how it shows itself, what it is told, what makes it think, where it
// works and what it hears. Without agent, it makes a new one.
export function AgentForm({ agent, onClose }: { agent?: Agent; onClose: () => void }) {
  const engines = useQuery({ queryKey: ['engines'], queryFn: () => api<Engine[]>('GET', '/engines') })
  const environments = useQuery({ queryKey: ['environments'], queryFn: () => api<Environment[]>('GET', '/environments') })
  const profiles = useProfiles()
  if (!engines.data || !environments.data || !profiles.data) return null
  return (
    <Form
      agent={agent}
      profile={profiles.data.find((p) => p.handle === agent?.slug)}
      engines={engines.data}
      environments={environments.data}
      onClose={onClose}
    />
  )
}

function Part({ title, info, children }: { title: string; info?: string; children: ReactNode }) {
  return (
    <section className="grid gap-4 border-t pt-4 first:border-t-0 first:pt-0">
      <h3 className="label-caps flex items-center gap-1 text-muted-foreground">
        {title}
        {info && (
          <Info title={title}>
            <p>{info}</p>
          </Info>
        )}
      </h3>
      {children}
    </section>
  )
}

function Form(props: { agent?: Agent; profile?: Profile; engines: Engine[]; environments: Environment[]; onClose: () => void }) {
  const { agent, engines, environments, onClose } = props
  const client = useQueryClient()
  const settings = useQuery({ queryKey: ['settings'], queryFn: () => api<Settings>('GET', '/settings') })
  const [slug, setSlug] = useState('')
  const look = useLook(props.profile, agent?.slug ?? slug)
  const [rules, setRules] = useState(agent?.rules)
  const [environment, setEnvironment] = useState(agent?.environment_slug ?? '')
  const [service, setService] = useState(agent?.service ?? false)
  const save = useMutation({
    mutationFn: async (fields: Record<string, string>) => {
      const { event_types, workdir, ...rest } = fields
      delete rest.slug
      const body = {
        ...rest,
        rules,
        service,
        environment_slug: service ? '' : environment,
        workdir: environment && !service ? (workdir ?? '').trim() : '',
        event_types: event_types.split(/[\s,]+/).filter(Boolean),
      }
      const handle = agent?.slug ?? slug
      if (agent) await api('PUT', '/agents/' + handle, { ...body, enabled: agent.enabled })
      else await api('POST', '/agents', { ...body, slug: handle })
      if (look.changed) await api('PUT', '/profiles/' + handle, look.body())
    },
    onSuccess: () => {
      look.tidy()
      for (const key of ['agents', 'engines', 'environments', 'profiles']) client.invalidateQueries({ queryKey: [key] })
      toast.success(t('Agent saved'))
      onClose()
    },
  })
  return (
    <FormDialog
      wide
      title={agent ? agent.name : t('New agent')}
      submit={t('Save')}
      pending={save.isPending || look.upload.isPending}
      onSubmit={save.mutate}
      onClose={onClose}
    >
      <Part title={t('Profile')}>
        <LookFields look={look}>
          <NameSlug
            isNew={!agent}
            name={agent?.name}
            nameMax={80}
            slugHint={t('Identifies the agent and does not change later. Lowercase letters, numbers, hyphen and _.')}
            onSlug={setSlug}
          />
        </LookFields>
      </Part>

      <Part title={t('Who it is')}>
        <Field
          label="Prompt"
          hint={
            agent &&
            t(
              'Changes to the prompt, the rules or the engine apply from the next turn, in the same conversation. A running turn ends as it began; one waiting for the provider goes on at once with the new engine.',
            )
          }
        >
          <Textarea name="prompt" defaultValue={agent?.prompt} rows={8} />
        </Field>
        <Field
          label={t('Rules')}
          hint={t('They come before the prompt above, in the system prompt. A new agent starts with a copy of the default rules, from Settings.')}
        >
          <Textarea
            value={rules ?? settings.data?.agent_rules ?? ''}
            onChange={(e) => setRules(e.target.value)}
            rows={12}
            className="font-mono text-xs"
              required
          />
        </Field>
        <div className="-mt-2">
          <Button type="button" variant="outline" size="sm" disabled={!settings.data} onClick={() => setRules(settings.data?.agent_rules)}>
            <RotateCcw /> {t('Use the default rules')}
          </Button>
        </div>
        {agent?.preamble && (
          <details className="-mt-1 text-sm">
            <summary className="cursor-pointer text-muted-foreground">
              {t("What Nexus says before the rules (you don't edit it: it changes with its environments and numbers)")}
            </summary>
            <pre className="mono mt-2 max-h-80 overflow-auto border-l border-ink-4 pl-3 text-xs whitespace-pre-wrap text-paper-dim">{agent.preamble}</pre>
          </details>
        )}
      </Part>

      <Part title={t('How and where it works')}>
        <Field
          label={t('Engine')}
          hint={t('What makes it think: the model, the provider and the effort belong to the engine, and are changed in Engines.')}
        >
          <NativeSelect name="engine_slug" className="w-full" defaultValue={agent ? (agent.engine_slug ?? '') : engines[0]?.slug} required={!agent}>
            {agent && <NativeSelectOption value="">{t('None: it waits, with what comes for it')}</NativeSelectOption>}
            {engines.map((e) => (
              <NativeSelectOption key={e.slug} value={e.slug}>
                {e.name} ({e.model}
                {e.effort && ', ' + e.effort})
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Field>
        <label className="flex items-start justify-between gap-4">
          <span className="grid gap-1">
            <span className="text-sm font-medium">{t('Serves customers')}</span>
            <span className="text-xs text-muted-foreground">
              {t(
                "For who talks with strangers, as in Chatwoot: it reads only the memories plugged into it, without writing in them, and speaks only in the conversations that reach it. It has no environment, API, browser, wallet or other file. Turning it on or off starts a new conversation with it. The default rules tell of what it doesn't have: write short ones for serving.",
              )}
            </span>
          </span>
          <Switch checked={service} onCheckedChange={setService} />
        </label>
        {!service && (
          <Field
            label={t('Environment')}
            hint={t(
              "Where it works: only one. Several agents can work in the same one. With no environment, it has only Nexus's files and the environments it is allowed to use.",
            )}
          >
            <NativeSelect className="w-full" value={environment} onChange={(e) => setEnvironment(e.target.value)}>
              <NativeSelectOption value="">{t('None')}</NativeSelectOption>
              {environments.map((e) => (
                <NativeSelectOption key={e.slug} value={e.slug}>
                  {e.name}
                  {!e.enabled && ` ${t('(off)')}`}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
        )}
        {environment && !service && (
          <Field
            label={t('Working folder')}
            hint={t(
              'Its commands in this environment start here, like a program opened in a folder. It locks nothing: it can leave. Empty is the home folder. The folder must exist on the server. With an engine of the Claude Agent SDK, the CLAUDE.md and the .claude folder there also apply to it, hooks included.',
            )}
          >
            <Input
              name="workdir"
              className="font-mono text-xs"
              defaultValue={agent?.environment_slug === environment ? agent.workdir : ''}
              placeholder={t('~/project')}
              maxLength={500}
            />
          </Field>
        )}
      </Part>

      <Part
        title={t('Listens to')}
        info={t(
          'The events that reach it, besides those directed to it: each line is an event, of anyone or of one person or agent only. chat from an agent is what it says in the chat. Takes *, as in order.*, or just * for all of them. Each event is a call to the model.',
        )}
      >
        <Listens listens={agent?.event_types} />
      </Part>
    </FormDialog>
  )
}
