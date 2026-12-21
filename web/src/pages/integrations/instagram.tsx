import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Camera, Copy, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Choice } from '@/components/choices'
import { ask } from '@/components/confirm'
import { Field, FormDialog, NameSlug } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, type Instagram, type Instagrams, type Integration } from '@/lib/api'
import { locale, T, t, tn } from '@/lib/i18n'
import { toggle } from '@/lib/utils'
import type { IntegrationKind } from './index'

// What each kind of event, a field of Meta's webhooks, is.
const kindNames: Record<string, string> = {
  comment_poll_response: "an answer to a poll in a comment (not in Meta's docs)",
  comments: "comments on the account's posts",
  follow: "someone followed the account (not in Meta's docs)",
  live_comments: "comments on the account's live videos, while they are live",
  mentions: 'the account @mentioned in a comment or caption',
  message_edit: 'a direct message edited',
  message_reactions: 'reactions to direct messages',
  messages: 'direct messages to the account',
  messaging_handover: "a conversation passed between apps (only the app's dashboard subscribes to it)",
  messaging_optins: "someone agreed to get the account's notification messages (not in Meta's docs)",
  messaging_postbacks: 'a button or ice breaker tapped',
  messaging_referral: 'someone came to a conversation by a link or an ad',
  messaging_seen: 'the account\'s direct messages seen',
  onboarding_welcome_message_series: "a welcome message series (not in Meta's docs)",
  share_to_story: "a post of the account shared to a story (not in Meta's docs)",
  standby: 'direct messages while another app has the conversation',
  story_insights: "a story's numbers, when it expires (needs instagram_manage_insights)",
  story_poll_response: "an answer to a poll in a story (not in Meta's docs)",
}

function formatTime(time: string | null) {
  return time ? new Date(time).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : '-'
}

// Instagram: professional accounts of a Meta app, whose direct messages and
// comments become events.
export const instagram: IntegrationKind = {
  kind: 'instagram',
  name: 'Instagram',
  by: 'Meta',
  icon: Camera,
  summary: 'Instagram professional accounts, through a Meta app: direct messages, comments and the rest of its webhooks become events, and agents answer with events.',
  key: 'App secret',
  keyHint:
    "On Meta's app dashboard: with Unified Login, the Meta app's secret (App settings > Basic); with Instagram Login, the Instagram app's. It checks the webhooks, and Nexus never shows it.",
  Fields: MetaApp,
  Info,
  Status,
  Page: InstagramSection,
}

// The ways a Meta app's accounts log in, as its app dashboard calls them.
const logins: Record<string, string> = {
  unified: 'Unified Login',
  instagram: 'Instagram Login',
}

// MetaApp is what else the form of a Meta app asks: how its accounts log in,
// which doesn't change later, and its ID.
function MetaApp({ integration }: { integration?: Integration }) {
  return (
    <>
      {!integration && (
        <Field
          label={t('Login')}
          hint={t("As the API setup is called on Meta's app dashboard. New Meta apps only have Unified Login. It doesn't change later.")}
        >
          <NativeSelect name="login" className="w-full" defaultValue="unified">
            {Object.entries(logins).map(([login, name]) => (
              <NativeSelectOption key={login} value={login}>
                {t(name)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Field>
      )}
      <Field label={t('App ID')} hint={t("On Meta's app dashboard, beside the secret: the Meta app's, or with Instagram Login, the Instagram app's.")}>
        <Input name="app_id" defaultValue={integration?.app_id} inputMode="numeric" autoComplete="off" required={!integration} />
      </Field>
    </>
  )
}

const useAccounts = (refetch?: number) =>
  useQuery({ queryKey: ['instagrams'], queryFn: () => api<Instagrams>('GET', '/instagrams'), refetchInterval: refetch })

// Status is how the integration is, in a line, for its card.
function Status({ integration }: { integration: Integration }) {
  const accounts = useAccounts()
  if (!accounts.data) return null
  const list = accounts.data.accounts.filter((a) => a.integration === integration.slug)
  const receiving = list.filter((a) => a.enabled && a.subscribed).length
  return (
    <span className="text-muted-foreground">
      {tn(list.length, '1 account', '{n} accounts')}
      {list.length > 0 && ` · ${tn(receiving, '1 receiving', '{n} receiving')}`}
    </span>
  )
}

// Info is what the page of an Instagram integration explains.
function Info() {
  return (
    <>
      <p>
        <T
          text="The integration is a Meta app, and each account is a professional account (business or creator) that logged in to it: with Unified Login, by a token of a system user it is assigned to, which doesn't expire; with Instagram Login, by its own token. Nexus turns what Meta's webhooks send of it into {kindType} events, a kind for each webhook field, as Meta names it, of the fields ticked on each account. To answer, create a {send} event with the text: it answers what it follows from, a public reply under a comment, or else a direct message back to who wrote, reacted or tapped. Or say whom: {to} for a direct message, {comment} for a public reply, with {private} for a direct message to who wrote the comment. If it fails, it tries again after 1 and 2 minutes, and then the event is left pending; what Meta refuses as it is is left pending at once, and the agent that asked is told with a {notSent} event. Details in {docs}."
          nodes={{
            kindType: <span className="font-mono">{t('instagram.<slug>.<kind>')}</span>,
            send: <span className="font-mono">instagram.&lt;slug&gt;.send</span>,
            to: <span className="font-mono">{'{"to": ..., "text": ...}'}</span>,
            comment: <span className="font-mono">{'{"comment": ..., "text": ...}'}</span>,
            private: <span className="font-mono">{'"private": true'}</span>,
            notSent: <span className="font-mono">instagram.&lt;slug&gt;.send_failed</span>,
            docs: (
              <a className="underline" href="/api/docs" target="_blank" rel="noreferrer">
                /api/docs
              </a>
            ),
          }}
        />
      </p>
      <p>
        {t(
          "Limits, Meta's: a direct message has up to 1000 bytes, and goes only within 24 hours of the person's last message; a private reply to a comment is one, within 7 days of it. Comments and mentions only arrive for a public account, and once the app has Advanced Access to comments. Meta sends no webhook until the app is Live. A field the token has no permission for makes Meta refuse the account's subscription. Meta sends again what Nexus didn't get, for 36 hours; what it sends twice becomes one event. A token of Instagram Login lasts 60 days, and Nexus refreshes it every week: if that fails, the account says so, and needs a new token.",
        )}
      </p>
    </>
  )
}

// Copyable is a value to give Meta, with a button that copies it.
export function Copyable({ label, value }: { label: string; value: string }) {
  return (
    <div className="grid min-w-0 gap-1">
      <p className="text-xs text-muted-foreground">{label}</p>
      <div className="flex min-w-0 items-center gap-1">
        <code className="min-w-0 flex-1 truncate rounded-lg border border-[var(--glass-border)] bg-ink-2 px-2.5 py-1.5 font-mono text-xs">{value}</code>
        <IconButton
          label={t('Copy {what}', { what: label })}
          icon={Copy}
          onClick={() =>
            navigator.clipboard.writeText(value).then(
              () => toast.success(t('Copied')),
              () => toast.error(t("The browser didn't let it copy: select and copy it by hand")),
            )
          }
        />
      </div>
    </div>
  )
}

function InstagramSection({ integration }: { integration: Integration }) {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Instagram | 'new'>()
  const accounts = useAccounts(10_000) // for the state of each account
  const mine = accounts.data?.accounts.filter((a) => a.integration === integration.slug)
  const refresh = () => client.invalidateQueries({ queryKey: ['instagrams'] })
  const save = useMutation({
    mutationFn: ({ a, ...changes }: { a: Instagram } & Partial<Instagram>) => {
      const { name, kinds, enabled } = { ...a, ...changes }
      return api('PUT', '/instagrams/' + a.slug, { name, kinds, enabled })
    },
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/instagrams/' + slug),
    onSuccess: () => {
      toast.success(t('Instagram account removed from Nexus'))
      refresh()
    },
  })
  const subscribe = useMutation({
    mutationFn: (slug: string) => api<Instagram>('POST', `/instagrams/${slug}/subscribe`),
    onSuccess: (a) => {
      if (a.subscribed) toast.success(t('Meta sends its events again'))
      else toast.error(a.last_error)
      refresh()
    },
  })

  return (
    <section className="space-y-5">
      <div className="glass grid gap-3 p-4">
        <p className="text-sm">
          {integration.login === 'unified'
            ? t(
                "On Meta's app dashboard, in Use cases > Manage messaging & content on Instagram > API setup with Unified login > Configure webhooks, set these two, and subscribe to the fields the accounts take.",
              )
            : t(
                "On Meta's app dashboard, in Use cases > Manage messaging & content on Instagram > API setup with Instagram login > Configure webhooks, set these two, and subscribe to the fields the accounts take.",
              )}
        </p>
        <div className="grid gap-3 sm:grid-cols-2">
          <Copyable label={t('Callback URL')} value={integration.callback ?? ''} />
          <Copyable label={t('Verify token')} value={integration.verify_token ?? ''} />
        </div>
        <p className="text-xs text-muted-foreground">
          {t('App ID: {id}', { id: integration.app_id ?? '-' })} · {t(logins[integration.login ?? ''] ?? integration.login ?? '')}
        </p>
      </div>

      <div className="glass grid gap-3 p-4">
        {integration.privacy_url && integration.data_deletion_url ? (
          <>
            <p className="text-sm">
              {t(
                "Meta asks for these two before the app goes Live. On Meta's app dashboard, in App settings > Basic, set the first as the Privacy Policy URL, and the second as the Data deletion instructions URL, under User data deletion. They name the operator of this Nexus, and are in English or Portuguese, as the reader's browser.",
              )}
            </p>
            <div className="grid gap-3 sm:grid-cols-2">
              <Copyable label={t('Privacy Policy URL')} value={integration.privacy_url} />
              <Copyable label={t('Data deletion instructions URL')} value={integration.data_deletion_url} />
            </div>
          </>
        ) : (
          <p className="text-sm text-muted-foreground">
            <T
              text="Meta asks for a privacy policy and for data deletion instructions before the app goes Live. Nexus serves both, naming who runs it, once its server has {name} and {email}."
              nodes={{
                name: <span className="font-mono">NEXUS_OPERATOR_NAME</span>,
                email: <span className="font-mono">NEXUS_OPERATOR_EMAIL</span>,
              }}
            />
          </p>
        )}
      </div>

      <div className="flex items-center justify-between gap-3">
        <h2 className="text-base font-semibold">{t('Accounts')}</h2>
        <Button onClick={() => setEditing('new')}>
          <Plus /> {t('Add account')}
        </Button>
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('State')}</TableHead>
            <TableHead>{t('Events')}</TableHead>
            <TableHead>{t('Last event')}</TableHead>
            <TableHead />
            <TableHead>{t('Active')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {mine?.map((a) => (
            <TableRow key={a.slug}>
              <TableCell className="space-y-1 whitespace-normal">
                <p>
                  {a.name} <span className="text-muted-foreground">{a.slug}</span>
                </p>
                {a.username && <p className="font-mono text-xs text-muted-foreground">@{a.username}</p>}
              </TableCell>
              <TableCell className="max-w-xs space-y-1 whitespace-normal">
                <div className="flex flex-wrap gap-1">
                  {a.subscribed ? <Badge variant="secondary">{t('receiving')}</Badge> : <Badge variant="destructive">{t('not receiving')}</Badge>}
                </div>
                <p className="text-xs text-muted-foreground">
                  {integration.login === 'unified'
                    ? t("token doesn't expire")
                    : a.token_expires_at
                      ? t('token until {date}', { date: formatTime(a.token_expires_at) })
                      : t('token from {date}', { date: formatTime(a.token_at) })}
                </p>
                {a.last_error && <p className="line-clamp-2 text-xs break-words text-destructive">{a.last_error}</p>}
              </TableCell>
              <TableCell className="whitespace-normal">
                <div className="flex flex-wrap gap-1">
                  {accounts.data && a.kinds.length === accounts.data.kinds.length && <Badge variant="outline">{t('all fields')}</Badge>}
                  {a.kinds
                    .filter((k) => a.refused.includes(k) || a.kinds.length !== accounts.data?.kinds.length)
                    .map((k) =>
                      a.refused.includes(k) ? (
                        <Badge key={k} variant="destructive" title={t("Meta didn't subscribe the account to it")}>
                          {k}
                        </Badge>
                      ) : (
                        <Badge key={k} variant="outline">
                          {k}
                        </Badge>
                      ),
                    )}
                </div>
              </TableCell>
              <TableCell>{formatTime(a.last_event_at)}</TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  <IconButton
                    label={t('Have Meta send its events again')}
                    icon={RefreshCw}
                    disabled={subscribe.isPending}
                    onClick={() => subscribe.mutate(a.slug)}
                  />
                  <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(a)} />
                  <IconButton
                    label={t('Remove from Nexus')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() =>
                      ask(t("Remove {name} from Nexus? The account stays in Meta's app, as it is.", { name: a.name })).then((yes) => yes && remove.mutate(a.slug))
                    }
                  />
                </div>
              </TableCell>
              <TableCell>
                <Switch aria-label={a.name} checked={a.enabled} disabled={save.isPending} onCheckedChange={(enabled) => save.mutate({ a, enabled })} />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {mine?.length === 0 && <p className="text-sm text-muted-foreground">{t('No Instagram account yet.')}</p>}
      {editing && accounts.data && (
        <InstagramForm
          integration={integration}
          account={editing === 'new' ? undefined : editing}
          kinds={accounts.data.kinds}
          defaultKinds={accounts.data.default_kinds}
          onSaved={() => {
            refresh()
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
    </section>
  )
}

function InstagramForm(props: {
  integration: Integration
  account?: Instagram
  kinds: string[]
  defaultKinds: string[]
  onSaved: () => void
  onClose: () => void
}) {
  const [kinds, setKinds] = useState(props.account?.kinds ?? props.defaultKinds)
  const all = kinds.length === props.kinds.length
  const unified = props.integration.login === 'unified'
  const save = useMutation({
    mutationFn: async ({ slug, name, token, account }: Record<string, string>) => {
      if (props.account) {
        return api('PUT', '/instagrams/' + props.account.slug, { name, kinds, enabled: props.account.enabled, token })
      }
      return api('POST', '/instagrams', { slug, name, integration: props.integration.slug, token, account, kinds })
    },
    onSuccess: () => {
      toast.success(t('Instagram account saved'))
      props.onSaved()
    },
  })
  return (
    <FormDialog
      title={props.account ? props.account.name : t('Add Instagram account')}
      submit={t('Save')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={props.onClose}
    >
      <NameSlug isNew={!props.account} name={props.account?.name} slugHint={t("Goes in the event types, as in instagram.<slug>.messages, and doesn't change later.")} />
      <Field
        label={t('Access token')}
        hint={
          props.account
            ? unified
              ? t('Empty keeps the current one. A new one must be of the same account. Nexus never shows it.')
              : t('Empty keeps the current one. Nexus refreshes it every week, and never shows it.')
            : unified
              ? t(
                  "The system user's token, which the app's Facebook Login for Business configuration makes (API setup with Unified login > Generate token), with the account assigned. It doesn't expire. Nexus checks whose it is, has Meta send the account's events, and never shows it.",
                )
              : t(
                  "The account's long-lived token, which Meta's app dashboard makes when the account is added there. Nexus checks whose it is, has Meta send its events, and never shows it.",
                )
        }
      >
        <Input name="token" type="password" autoComplete="off" required={!props.account} />
      </Field>
      {unified && !props.account && (
        <Field label={t('Instagram account')} hint={t('Its username, when the token is of several accounts. Empty takes the only one.')}>
          <Input name="account" placeholder="@username" autoComplete="off" />
        </Field>
      )}
      <div className="grid gap-1.5">
        <p className="text-sm font-medium">{t('Become events')}</p>
        <div className="flex flex-wrap gap-1">
          <Choice selected={all} onClick={() => setKinds(all ? [] : props.kinds)}>
            {t('All')}
          </Choice>
          {props.kinds.map((k) => (
            <Choice key={k} selected={kinds.includes(k)} onClick={() => setKinds(toggle(kinds, k))}>
              {k}
            </Choice>
          ))}
        </div>
        <ul className="grid gap-0.5 text-xs text-muted-foreground">
          {props.kinds.map((k) => (
            <li key={k}>
              <span className="font-mono">{k}</span>: {kindNames[k] ? t(kindNames[k]) : k}
            </li>
          ))}
        </ul>
      </div>
    </FormDialog>
  )
}
