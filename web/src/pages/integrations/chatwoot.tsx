import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Headset, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ask } from '@/components/confirm'
import { Field, FormDialog, NameSlug } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, type Chatwoot, type ChatwootInbox, type Integration } from '@/lib/api'
import { locale, T, t, tn } from '@/lib/i18n'
import type { IntegrationKind } from './index'

function formatTime(time: string | null) {
  return time ? new Date(time).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : '-'
}

// Chatwoot: inboxes of an account, whose customers agents serve as a robot.
export const chatwoot: IntegrationKind = {
  kind: 'chatwoot',
  name: 'Customer service',
  by: 'Chatwoot',
  icon: Headset,
  summary: 'Inboxes of a Chatwoot account, through a robot: what customers write becomes events, and agents answer, hand over to the team or close with events.',
  url: 'https://app.chatwoot.com',
  key: 'Access token',
  keyHint: 'Of an administrator of the account: in Chatwoot, at the end of their profile settings. Nexus makes the robots with it, and never shows it.',
  Fields: AccountNumber,
  Info,
  Status,
  Page: ChatwootSection,
}

function AccountNumber({ integration }: { integration?: Integration }) {
  return (
    <Field label={t('Account number')} hint={t("The one after /accounts/ in Chatwoot's address.")}>
      <Input name="app_id" defaultValue={integration?.app_id ?? '1'} inputMode="numeric" pattern="[0-9]+" autoComplete="off" required />
    </Field>
  )
}

const useInboxes = (refetch?: number) =>
  useQuery({ queryKey: ['chatwoots'], queryFn: () => api<Chatwoot[]>('GET', '/chatwoots'), refetchInterval: refetch })

// Status is how the integration is, in a line, for its card.
function Status({ integration }: { integration: Integration }) {
  const inboxes = useInboxes()
  if (!inboxes.data) return null
  const list = inboxes.data.filter((c) => c.integration === integration.slug)
  return (
    <span className="text-muted-foreground">
      {tn(list.length, '1 inbox', '{n} inboxes')}
      {list.length > 0 && ` · ${tn(list.filter((c) => c.enabled).length, '1 on', '{n} on')}`}
    </span>
  )
}

// Info is what the page of an account explains.
function Info() {
  return (
    <>
      <p>
        <T
          text="Each inbox gets a robot, which Nexus makes in Chatwoot, and new conversations there are the robot's. What the customer writes becomes a {message} event, for the agents that listen to it. To answer, an agent creates a {send} event with the text; it can also leave a note only the team sees, hand the conversation over to the team or close it. A conversation of the team, open, is no matter of the agents: they don't hear of it nor write to the customer, until someone makes it pending again, and then it is a {returned} event. When someone of the team answers in a conversation of the robot, it becomes the team's. Details in {docs}."
          nodes={{
            message: <span className="font-mono">chatwoot.&lt;slug&gt;.message</span>,
            send: <span className="font-mono">chatwoot.&lt;slug&gt;.send</span>,
            returned: <span className="font-mono">chatwoot.&lt;slug&gt;.returned</span>,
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
          'Limits: it needs Chatwoot 4.18 or newer, and an inbox has one robot. On channels like WhatsApp, a customer can only be answered within 24 hours of their last message. While Nexus is out, as when it is updated, Chatwoot gives the conversations where a customer writes to the team.',
        )}
      </p>
    </>
  )
}

function ChatwootSection({ integration }: { integration: Integration }) {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Chatwoot | 'new'>()
  const inboxes = useInboxes(10_000) // for the state of each
  const mine = inboxes.data?.filter((c) => c.integration === integration.slug)
  const refresh = () => client.invalidateQueries({ queryKey: ['chatwoots'] })
  const save = useMutation({
    mutationFn: ({ c, enabled }: { c: Chatwoot; enabled: boolean }) =>
      api('PUT', '/chatwoots/' + c.slug, { name: c.name, bot_name: c.bot_name, enabled }),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/chatwoots/' + slug),
    onSuccess: () => {
      toast.success(t('Inbox removed from Nexus'))
      refresh()
    },
  })

  return (
    <section className="space-y-5">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-base font-semibold">{t('Inboxes')}</h2>
        <Button onClick={() => setEditing('new')}>
          <Plus /> {t('Add inbox')}
        </Button>
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('Inbox')}</TableHead>
            <TableHead>{t('Robot')}</TableHead>
            <TableHead>{t('Last event')}</TableHead>
            <TableHead />
            <TableHead>{t('Active')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {mine?.map((c) => (
            <TableRow key={c.slug}>
              <TableCell className="space-y-1 whitespace-normal">
                <p>
                  {c.name} <span className="text-muted-foreground">{c.slug}</span>
                </p>
                {c.last_error && <p className="line-clamp-2 text-xs break-words text-destructive">{c.last_error}</p>}
              </TableCell>
              <TableCell className="whitespace-normal">
                <span className="flex flex-wrap items-center gap-1">
                  {c.inbox_name} <Badge variant="outline">{c.channel}</Badge>
                </span>
              </TableCell>
              <TableCell className="whitespace-normal">{c.bot_name}</TableCell>
              <TableCell>{formatTime(c.last_event_at)}</TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(c)} />
                  <IconButton
                    label={t('Remove from Nexus')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() =>
                      ask(t('Remove {name} from Nexus? Its robot goes out of Chatwoot; the inbox and its conversations stay.', { name: c.name })).then(
                        (yes) => yes && remove.mutate(c.slug),
                      )
                    }
                  />
                </div>
              </TableCell>
              <TableCell>
                <Switch aria-label={c.name} checked={c.enabled} disabled={save.isPending} onCheckedChange={(enabled) => save.mutate({ c, enabled })} />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {mine?.length === 0 && <p className="text-sm text-muted-foreground">{t('No inbox yet.')}</p>}
      {editing && (
        <InboxForm
          integration={integration}
          inbox={editing === 'new' ? undefined : editing}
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

function InboxForm(props: { integration: Integration; inbox?: Chatwoot; onSaved: () => void; onClose: () => void }) {
  const old = props.inbox
  const [chosen, setChosen] = useState('')
  const inboxes = useQuery({
    queryKey: ['chatwoot-inboxes', props.integration.slug],
    queryFn: () => api<ChatwootInbox[]>('GET', `/integrations/${props.integration.slug}/inboxes`),
    enabled: !old,
    staleTime: 0,
  })
  const save = useMutation({
    mutationFn: ({ slug, name, bot_name }: Record<string, string>) =>
      old
        ? api('PUT', '/chatwoots/' + old.slug, { name, bot_name, enabled: old.enabled })
        : api('POST', '/chatwoots', { slug, name, bot_name, integration: props.integration.slug, inbox_id: Number(chosen) }),
    onSuccess: () => {
      toast.success(t('Inbox saved'))
      props.onSaved()
    },
  })
  return (
    <FormDialog title={old ? old.name : t('Add inbox')} submit={t('Save')} pending={save.isPending} onSubmit={save.mutate} onClose={props.onClose}>
      {!old && (
        <Field label={t('Inbox')} hint={t("Its new conversations are the robot's from now on. An inbox with another robot is refused.")}>
          <NativeSelect className="w-full" value={chosen} onChange={(e) => setChosen(e.target.value)} required>
            <NativeSelectOption value="">{inboxes.isPending ? t('Loading...') : t('Choose')}</NativeSelectOption>
            {inboxes.data?.map((i) => (
              <NativeSelectOption key={i.id} value={i.id} disabled={i.used_by !== ''}>
                {`${i.name} · ${i.channel}${i.used_by ? ` · ${i.used_by}` : ''}`}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Field>
      )}
      <NameSlug isNew={!old} name={old?.name} slugHint={t("Goes in the event types, as in chatwoot.<slug>.message, and doesn't change later.")} />
      <Field label={t("Robot's name")} hint={t('Customers see it. Empty is the name above.')}>
        <Input name="bot_name" defaultValue={old?.bot_name} autoComplete="off" required={!!old} />
      </Field>
    </FormDialog>
  )
}
