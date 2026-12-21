import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Grid2x2, Mail, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { Choice } from '@/components/choices'
import { ask } from '@/components/confirm'
import { Field } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Modal } from '@/components/modal'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { type Account, type Accounts, api, type Integration } from '@/lib/api'
import { locale, T, t, tn } from '@/lib/i18n'
import { toggle } from '@/lib/utils'
import type { IntegrationKind } from './index'
import { Copyable } from './instagram'

// What each service gives, by kind: the products it is, as people know them.
const serviceNames: Record<string, string> = {
  mail: 'Read emails',
  mail_send: 'Send emails',
  files: 'Read files',
  files_write: 'Change files',
  calendar: 'Read calendar',
  calendar_write: 'Change calendar',
  contacts: 'Read contacts',
}
const products: Record<string, Record<string, string>> = {
  google: { mail: 'Gmail', files: 'Drive', calendar: 'Google Calendar', contacts: 'Google Contacts' },
  microsoft: { mail: 'Outlook', files: 'OneDrive', calendar: 'Outlook Calendar', contacts: 'Outlook Contacts' },
}
const productOf = (kind: string, service: string) => products[kind]?.[service.replace(/_(send|write)$/, '')] ?? ''

function formatTime(time: string | null) {
  return time ? new Date(time).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : '-'
}

const useAccounts = (refetch?: number) => useQuery({ queryKey: ['accounts'], queryFn: () => api<Accounts>('GET', '/accounts'), refetchInterval: refetch })

// ClientID is what else the form of an OAuth app asks.
function ClientID({ integration }: { integration?: Integration }) {
  return (
    <Field label={t('Client ID')} hint={t("The OAuth client's ID, beside its secret.")}>
      <Input name="app_id" defaultValue={integration?.app_id} autoComplete="off" required={!integration} />
    </Field>
  )
}

// Status is how the integration is, in a line, for its card.
function Status({ integration }: { integration: Integration }) {
  const accounts = useAccounts()
  if (!accounts.data) return null
  const list = accounts.data.accounts.filter((a) => a.integration === integration.slug)
  return <span className="text-muted-foreground">{tn(list.length, '1 account', '{n} accounts')}</span>
}

function Info() {
  return (
    <>
      <p>
        <T
          text="The integration is an OAuth app of yours, and each account is one that logged in to it, giving the services ticked: Nexus keeps its tokens, never shown, and refreshes them. Agents call the services' APIs through Nexus, which adds the token: {call}. Each new email in the inbox of an account that gave its emails becomes an {email} event within a minute, with who sent it, the subject and the text. Details in {docs}."
          nodes={{
            call: <span className="font-mono">POST /api/accounts/&lt;slug&gt;/call</span>,
            email: <span className="font-mono">account.&lt;slug&gt;.email</span>,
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
          "An app that wasn't verified by Google shows a warning on login, and takes up to 100 accounts: to go on, choose Advanced and go to the app. Removing an account only takes it out of Nexus: it stays connected to the app until its owner removes it in the account's settings.",
        )}
      </p>
    </>
  )
}

// AccountsSection is the app's accounts, and how to connect one.
function AccountsSection({ integration }: { integration: Integration }) {
  const client = useQueryClient()
  const accounts = useAccounts(15_000)
  const [connecting, setConnecting] = useState<Account | 'new'>()
  const [params, setParams] = useSearchParams()
  const mine = accounts.data?.accounts.filter((a) => a.integration === integration.slug)
  const refresh = () => client.invalidateQueries({ queryKey: ['accounts'] })
  const save = useMutation({
    mutationFn: ({ a, enabled }: { a: Account; enabled: boolean }) => api('PUT', '/accounts/' + a.slug, { name: a.name, enabled }),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/accounts/' + slug),
    onSuccess: () => {
      toast.success(t('Account removed from Nexus'))
      refresh()
    },
  })

  // A login comes back here, saying how it went.
  const connected = params.get('account')
  const failed = params.get('account_error')
  useEffect(() => {
    if (!connected && !failed) return
    if (connected) toast.success(t('Account {slug} connected', { slug: connected }))
    if (failed) toast.error(failed, { duration: 15_000 })
    client.invalidateQueries({ queryKey: ['accounts'] })
    setParams({}, { replace: true })
  }, [connected, failed, client, setParams])

  return (
    <section className="space-y-5">
      <div className="glass grid gap-3 p-4">
        <p className="text-sm">
          {integration.kind === 'google'
            ? t('In Google Cloud, in Google Auth Platform > Clients > the client, add this as an authorized redirect URI.')
            : t('In Microsoft Entra, in App registrations > the app > Authentication, add this as a Web redirect URI.')}
        </p>
        {integration.callback ? (
          <Copyable label={t('Redirect URI')} value={integration.callback} />
        ) : (
          <p className="text-sm text-destructive">
            <T
              text="Logins come back to Nexus at its public address: set {url} on its server first."
              nodes={{ url: <span className="font-mono">NEXUS_PUBLIC_URL</span> }}
            />
          </p>
        )}
        {integration.privacy_url && <Copyable label={t('Privacy Policy URL')} value={integration.privacy_url} />}
        <p className="text-xs text-muted-foreground">{t('Client ID: {id}', { id: integration.app_id ?? '-' })}</p>
      </div>

      <div className="flex items-center justify-between gap-3">
        <h2 className="text-base font-semibold">{t('Accounts')}</h2>
        <Button onClick={() => setConnecting('new')} disabled={!integration.callback}>
          <Plus /> {t('Connect account')}
        </Button>
      </div>
      {mine?.length === 0 && <p className="text-sm text-muted-foreground">{t('No account yet.')}</p>}
      <ul className="grid gap-2">
        {mine?.map((a) => (
          <li key={a.slug} className="glass flex flex-wrap items-center gap-3 p-4">
            <div className="grid min-w-0 flex-1 gap-1">
              <p className="truncate">
                {a.name} <span className="text-muted-foreground">{a.slug}</span>
              </p>
              <p className="truncate font-mono text-xs text-muted-foreground">{a.email}</p>
              <div className="flex flex-wrap gap-1">
                {a.services.map((s) => (
                  <Badge key={s} variant="outline" title={productOf(a.kind, s)}>
                    {t(serviceNames[s] ?? s)}
                  </Badge>
                ))}
              </div>
              <p className="text-xs text-muted-foreground">
                {a.services.includes('mail')
                  ? t('Emails looked at {checked} · last event {event}', { checked: formatTime(a.mail_checked_at), event: formatTime(a.last_event_at) })
                  : t('Connected {date}', { date: formatTime(a.created_at) })}
              </p>
              {a.last_error && <p className="line-clamp-3 text-xs break-words text-destructive">{a.last_error}</p>}
            </div>
            <div className="flex items-center gap-1">
              <IconButton label={t('Connect again')} icon={RefreshCw} onClick={() => setConnecting(a)} />
              <IconButton
                label={t('Remove from Nexus')}
                icon={Trash2}
                danger
                disabled={remove.isPending}
                onClick={() =>
                  ask(t('Remove {name} from Nexus? The account stays connected to the app until its owner removes it there.', { name: a.email })).then(
                    (yes) => yes && remove.mutate(a.slug),
                  )
                }
              />
              <Switch aria-label={a.name} checked={a.enabled} disabled={save.isPending} onCheckedChange={(enabled) => save.mutate({ a, enabled })} />
            </div>
          </li>
        ))}
      </ul>
      {connecting && accounts.data && (
        <Connect
          integration={integration}
          account={connecting === 'new' ? undefined : connecting}
          services={accounts.data.services}
          onClose={() => setConnecting(undefined)}
        />
      )}
    </section>
  )
}

// Connect asks which services to give, and goes to the app's login.
function Connect(props: { integration: Integration; account?: Account; services: string[]; onClose: () => void }) {
  const [chosen, setChosen] = useState(props.account?.services ?? ['mail'])
  const go = useMutation({
    mutationFn: () =>
      api<{ url: string }>('POST', '/accounts/connect', {
        integration: props.integration.slug,
        services: chosen,
        slug: props.account?.slug,
        back: window.location.origin + '/integrations/' + props.integration.slug,
      }),
    onSuccess: ({ url }) => {
      window.location.href = url
    },
  })
  const kind = props.integration.kind
  return (
    <Modal
      title={props.account ? props.account.email : t('Connect account')}
      description={t('Choose what the account gives to Nexus. Then log in to it, and it comes back here.')}
      onClose={props.onClose}
    >
      <div className="grid gap-4">
        <div className="flex flex-wrap gap-1">
          {props.services.map((s) => (
            <Choice key={s} selected={chosen.includes(s)} onClick={() => setChosen(toggle(chosen, s))}>
              {t(serviceNames[s] ?? s)}
            </Choice>
          ))}
        </div>
        <ul className="grid gap-0.5 text-xs text-muted-foreground">
          {props.services.map((s) => (
            <li key={s}>
              {t(serviceNames[s] ?? s)}: {productOf(kind, s)}
            </li>
          ))}
        </ul>
        <div className="flex justify-end">
          <Button disabled={chosen.length === 0 || go.isPending} onClick={() => go.mutate()}>
            {t('Go to login')}
          </Button>
        </div>
      </div>
    </Modal>
  )
}

// Google and Microsoft: OAuth apps whose accounts log in giving the
// services chosen; agents use them through Nexus, and new emails become events.
export const google: IntegrationKind = {
  kind: 'google',
  name: 'Google accounts',
  by: 'Google',
  icon: Mail,
  summary: 'Gmail, Drive, Calendar and Contacts of Google accounts, through an OAuth app of yours: connect an account choosing what to give, and agents use it; new emails become events.',
  key: 'Client secret',
  keyHint:
    'Of an OAuth client of the kind Web application, in Google Cloud (Google Auth Platform > Clients), in a project with the Gmail, Drive, Calendar and People APIs on. Nexus checks it, and never shows it.',
  Fields: ClientID,
  Info,
  Status,
  Page: AccountsSection,
}

export const microsoft: IntegrationKind = {
  kind: 'microsoft',
  name: 'Microsoft accounts',
  by: 'Microsoft',
  icon: Grid2x2,
  summary: 'Outlook, OneDrive and Calendar of Microsoft accounts, personal or work, through an app registration of yours: connect an account choosing what to give, and agents use it; new emails become events.',
  key: 'Client secret',
  keyHint:
    'Of an app registration in Microsoft Entra (App registrations > Certificates & secrets), for accounts in any organization and personal Microsoft accounts, with a Web redirect URI. Nexus never shows it.',
  Fields: ClientID,
  Info,
  Status,
  Page: AccountsSection,
}
