import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'
import { Choice } from '@/components/choices'
import { Empty, Field, FormDialog, NameSlug, PageTitle } from '@/components/form'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Modal } from '@/components/modal'
import { api, type Engine, type Provider, type ProviderKind, type SignIn } from '@/lib/api'
import { T, t } from '@/lib/i18n'
import { Check, Copy, LogIn, LogOut, Pencil, Plus, Trash2 } from 'lucide-react'
import { IconButton } from '@/components/icon-button'
import { ask } from '@/components/confirm'

export default function Providers() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Provider | 'new'>()
  const kinds = useQuery({ queryKey: ['provider-kinds'], queryFn: () => api<ProviderKind[]>('GET', '/provider-kinds') })
  const providers = useQuery({ queryKey: ['providers'], queryFn: () => api<Provider[]>('GET', '/providers') })
  const engines = useQuery({ queryKey: ['engines'], queryFn: () => api<Engine[]>('GET', '/engines') })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/providers/' + slug),
    onSuccess: () => {
      client.invalidateQueries({ queryKey: ['providers'] })
      toast.success(t('Provider deleted'))
    },
  })
  const [signing, setSigning] = useState<Provider>()
  const signOut = useMutation({
    mutationFn: (slug: string) => api('DELETE', `/providers/${slug}/login`),
    onSuccess: () => {
      client.invalidateQueries({ queryKey: ['providers'] })
      toast.success(t('Signed out of ChatGPT'))
    },
  })
  const kindOf = (p: Provider) => kinds.data?.find((k) => k.kind === p.kind)

  const list = (auth: ProviderKind['auth']) => providers.data?.filter((p) => (kindOf(p)?.auth ?? 'token') === auth) ?? []
  const table = (rows: Provider[]) => (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>{t('Name')}</TableHead>
          <TableHead>{t('Key')}</TableHead>
          <TableHead>{t('Engines')}</TableHead>
          <TableHead />
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((p) => {
          const kind = kindOf(p)
          const users = engines.data?.filter((e) => e.provider_slug === p.slug) ?? []
          return (
            <TableRow key={p.slug}>
              <TableCell>
                {p.name} <span className="mono text-muted-foreground">{p.slug}</span>{' '}
                <Badge variant="outline">{kind?.name ?? t('{kind} (unavailable)', { kind: p.kind })}</Badge>
              </TableCell>
              <TableCell>
                {kind?.sign_in ? (
                  p.connected ? (
                    <Badge>{t('signed in')}</Badge>
                  ) : (
                    <Badge variant="outline">{t('not signed in')}</Badge>
                  )
                ) : kind && !kind.need_key ? (
                  <Badge variant="secondary">{t('not needed')}</Badge>
                ) : p.connected ? (
                  <Badge>{t('connected')}</Badge>
                ) : (
                  <Badge variant="outline">{t('no key')}</Badge>
                )}
              </TableCell>
              <TableCell className="whitespace-normal">{users.map((e) => e.name).join(', ') || '-'}</TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  {kind?.sign_in && (
                    <>
                      <IconButton label={p.connected ? t('Sign in again with ChatGPT') : t('Sign in with ChatGPT')} icon={LogIn} onClick={() => setSigning(p)} />
                      {p.connected && (
                        <IconButton
                          label={t('Sign out of ChatGPT')}
                          icon={LogOut}
                          danger
                          disabled={signOut.isPending}
                          onClick={() => ask(t('Sign out of ChatGPT on {name}? The engines on it stop working until you sign in again.', { name: p.name })).then((yes) => yes && signOut.mutate(p.slug))}
                        />
                      )}
                    </>
                  )}
                  <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(p)} />
                  <IconButton
                    label={t('Delete')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending || !engines.data || users.length > 0}
                    hint={users.length > 0 ? t('To delete it, change the provider of these engines first') : undefined}
                    onClick={() => ask(t('Delete {name}?', { name: p.name })).then((yes) => yes && remove.mutate(p.slug))}
                  />
                </div>
              </TableCell>
            </TableRow>
          )
        })}
      </TableBody>
    </Table>
  )

  return (
    <>
      <PageTitle title="Providers" info={<About />}>
        <Button onClick={() => setEditing('new')} disabled={!kinds.data}>
          <Plus /> {t('New provider')}
        </Button>
      </PageTitle>
      <section className="mb-8">
        <h2 className="label-caps mb-2 text-muted-foreground">{t('API token · billed by use')}</h2>
        {list('token').length > 0 ? table(list('token')) : providers.data && <Empty>{t("No token providers yet. One is the API key the engines' models come from.")}</Empty>}
      </section>
      <section>
        <h2 className="label-caps mb-2 text-muted-foreground">{t('Subscription · only the engine made for it uses it')}</h2>
        {list('subscription').length > 0
          ? table(list('subscription'))
          : providers.data && <Empty>{t('No subscriptions yet. One is your Claude plan (for the Claude Agent SDK) or your ChatGPT plan (for Codex).')}</Empty>}
      </section>
      {signing && (
        <ChatGPTSignIn
          provider={signing}
          onClose={() => {
            setSigning(undefined)
            client.invalidateQueries({ queryKey: ['providers'] })
          }}
        />
      )}
      {editing && kinds.data && (
        <ProviderForm
          provider={editing === 'new' ? undefined : editing}
          kinds={kinds.data}
          onSaved={() => {
            client.invalidateQueries({ queryKey: ['providers'] })
            client.invalidateQueries({ queryKey: ['models'] })
            toast.success(t('Provider saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
    </>
  )
}

// About says what the two kinds of provider are, and where each stops.
function About() {
  const items: [string, string][] = [
    [
      t('What it is'),
      t(
        "The accounts the models run on. What uses a provider is an engine (in Engines), and agents are tied to the engine. There can be more than one provider of the same kind, each with its own key. The key is never shown after it is saved. A provider with engines can't be deleted.",
      ),
    ],
    [
      t('API token'),
      t(
        "An API key (Anthropic, OpenAI, OpenCode, DeepSeek, SubQ, Groq). Use is billed by the provider, per token. The Nexus engine and OpenCode run on all of them except OpenAI's; the Claude Agent SDK only on Anthropic's; Codex only on OpenAI's. When creating one, the page says which engines run on each kind.",
      ),
    ],
    [
      t('Claude subscription'),
      t(
        'Your Claude plan (Pro, Max, Team). Only the Claude Agent SDK engine uses it, because there the token is used by Claude Code itself, which is the use Anthropic allows. The Nexus engine never gets this token: calling the API directly with a subscription token is forbidden and gets you banned, so Nexus refuses that combination on the page and in the API.',
      ),
    ],
    [
      t('How to get the Claude subscription token'),
      t(
        "In a terminal with Claude Code installed and signed in to your account, run: claude setup-token. It shows a token valid for 1 year. Paste it here. Usage comes out of your plan's limit, the same as your Claude Code's.",
      ),
    ],
    [
      t('ChatGPT subscription'),
      t(
        "Your ChatGPT plan (Plus, Pro, Business). Only the Codex engine uses it. There is no key: you click Sign in with ChatGPT, Nexus shows a code, and you type that code on OpenAI's page, signed in to your account. It is Codex's own sign-in by code. What proves the sign-in stays in the motor, in this provider's folder, and never goes through Nexus. Usage comes out of your plan's limit, the same as Codex's.",
      ),
    ],
    [
      t('ChatGPT subscription limits'),
      t(
        "The code is valid for 15 minutes. Your account has to allow sign-in by device code (in ChatGPT's security settings), or OpenAI refuses. If the motor's disk is lost, you have to sign in again. OpenAI documents this way of using Codex on a server, but has no clause saying it may or may not be used on a server of your own, and recommends an API key for automation: this is my reading of the documentation as of Dec 15, 2026, not a guarantee. It is for your own subscription: it forbids sharing the account and reselling access, so it is not for serving other people.",
      ),
    ],
    [
      t('Claude subscription limits'),
      t(
        "It is for your own subscription, for your own agents. Anthropic doesn't allow offering your plan for other people to use through a product. The billing rule for Agent SDK use on the plans changed in 2026 and may change again: this is my reading of the documentation, not a guarantee. With a subscription, Nexus doesn't list the account's models: use opus, sonnet or haiku (the newest of each), or type the model id.",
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

export function ProviderForm(props: {
  provider?: Provider
  kinds: ProviderKind[]
  onSaved: () => void
  onClose: () => void
}) {
  const { provider } = props
  const [kindSlug, setKindSlug] = useState(provider?.kind ?? props.kinds.find((k) => k.need_key && k.auth === 'token')?.kind ?? '')
  const kind = props.kinds.find((k) => k.kind === kindSlug)
  const auth = kind?.auth ?? 'token'
  const choose = (next: ProviderKind['auth']) => setKindSlug(props.kinds.find((k) => k.auth === next && k.need_key)?.kind ?? kindSlug)
  const save = useMutation({
    mutationFn: ({ slug, name, api_key }: Record<string, string>) =>
      provider
        ? api('PUT', '/providers/' + provider.slug, { name, api_key: api_key ?? '' })
        : api('POST', '/providers', { slug, kind: kindSlug, name, api_key: api_key ?? '' }),
    onSuccess: props.onSaved,
  })
  const subscription = auth === 'subscription'
  return (
    <FormDialog
      title={provider ? provider.name : t('New provider')}
      submit={t('Save')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={props.onClose}
    >
      {!provider && (
        <>
          <div className="grid gap-1.5">
            <span className="text-sm leading-none font-medium">{t('Access')}</span>
            <div role="group" aria-label={t('Access')} className="flex flex-wrap gap-2">
              <Choice selected={!subscription} onClick={() => choose('token')}>
                {t('API token')}
              </Choice>
              <Choice selected={subscription} onClick={() => choose('subscription')}>
                {t('Subscription')}
              </Choice>
            </div>
            <p className="max-w-[68ch] text-xs text-muted-foreground">
              {subscription
                ? t('Your Claude or ChatGPT plan. Only the engine made for it uses it.')
                : t('An API key, billed by use.')}
            </p>
          </div>
          <Field
            label={t('Kind')}
            hint={
              kind
                ? kind.engines.length
                  ? t('Engines that run on it: {engines}.', { engines: kind.engines.join(', ') })
                  : t('Engines that run on it: none.')
                : undefined
            }
          >
            <NativeSelect className="w-full" value={kindSlug} onChange={(e) => setKindSlug(e.target.value)}>
              {props.kinds
                .filter((k) => k.auth === auth)
                .map((k) => (
                  <NativeSelectOption key={k.kind} value={k.kind}>
                    {k.name}
                  </NativeSelectOption>
                ))}
            </NativeSelect>
          </Field>
        </>
      )}
      <NameSlug key={kindSlug} isNew={!provider} name={provider?.name ?? kind?.name} slugHint={t("Doesn't change later.")} />
      {kind?.sign_in && !provider && (
        <p className="max-w-[68ch] text-xs text-muted-foreground">
          {t("No key goes here. After saving, click Sign in with ChatGPT in the list: Nexus shows a code for you to type on OpenAI's page.")}
        </p>
      )}
      {kind?.need_key && (
        <Field
          label={subscription ? t('Subscription token') : t('API key')}
          hint={
            (subscription ? t('In a terminal with Claude Code signed in, run claude setup-token and paste the token here. Valid for 1 year.') + ' ' : '') +
            (provider ? t('Leave empty to keep the current one.') : t("Once saved, it isn't shown again."))
          }
        >
          <Input name="api_key" type="password" autoComplete="off" required={!provider} />
        </Field>
      )}
    </FormDialog>
  )
}

// ChatGPTSignIn signs a provider's ChatGPT plan in: it asks for a code,
// shows it with OpenAI's page, and waits for the person to type it there.
function ChatGPTSignIn({ provider, onClose }: { provider: Provider; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  const code = useQuery({
    queryKey: ['provider-sign-in', provider.slug],
    queryFn: () => api<{ url: string; code: string }>('POST', `/providers/${provider.slug}/login`),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    meta: { quiet: true },
  })
  const state = useQuery({
    queryKey: ['provider-signed-in', provider.slug],
    queryFn: () => api<SignIn>('GET', `/providers/${provider.slug}/login`),
    enabled: code.isSuccess,
    refetchInterval: (q) => (q.state.data?.signed_in ? false : 3000),
    gcTime: 0,
    meta: { quiet: true },
  })
  const done = state.data?.signed_in === true
  // The sign-in ended without the person: the code ran out, or OpenAI refused it.
  const lost = code.isSuccess && state.data && !state.data.signed_in && !state.data.signing
  return (
    <Modal title={t('Sign in with ChatGPT on {name}', { name: provider.name })} size="sm" onClose={onClose}>
      {code.isPending && <p className="text-sm text-muted-foreground">{t('Asking Codex for a code...')}</p>}
      {code.isError && <p className="text-sm text-destructive">{t("Couldn't start the sign-in: {error}", { error: code.error.message })}</p>}
      {code.data && !done && (
        <>
          <ol className="grid gap-3 text-sm">
            <li>
              <T
                text="1. Open OpenAI's page and sign in to your account: {link}"
                nodes={{
                  link: (
                    <a className="break-all underline" href={code.data.url} target="_blank" rel="noreferrer">
                      {code.data.url}
                    </a>
                  ),
                }}
              />
            </li>
            <li>{t('2. Type this code there. It is valid for 15 minutes.')}</li>
          </ol>
          <div className="flex items-center justify-center gap-2">
            <span className="rounded-2xl bg-ink-0/60 px-4 py-3 font-mono text-2xl tracking-[0.2em]">{code.data.code}</span>
            <IconButton
              label={copied ? t('Copied') : t('Copy')}
              icon={copied ? Check : Copy}
              onClick={() => navigator.clipboard.writeText(code.data.code).then(() => setCopied(true))}
            />
          </div>
          <p className="text-xs text-muted-foreground" role="status">
            {lost
              ? t('The sign-in ended without signing in. Codex said: {status}. Close and try again.', { status: state.data?.status || t('nothing') })
              : t(
                  "Waiting for you to type the code... Only go on if you are the one who started this sign-in. The account has to allow sign-in by device code, in ChatGPT's security settings.",
                )}
          </p>
        </>
      )}
      {done && (
        <>
          <p className="text-sm">{t('Signed in. {status}', { status: state.data?.status ?? '' })}</p>
          <Button onClick={onClose}>{t('Done')}</Button>
        </>
      )}
    </Modal>
  )
}
