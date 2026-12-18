import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { MessageCircle, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Choice } from '@/components/choices'
import { Field, FormDialog, NameSlug } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, type EvolutionInstance, type Integration, type Whatsapp, type Whatsapps } from '@/lib/api'
import { locale, T, t, tn } from '@/lib/i18n'
import { toggle } from '@/lib/utils'
import { ask } from '@/components/confirm'
import type { IntegrationKind } from './index'

// What each kind of event is, in the words of the page.
const kindNames: Record<string, string> = {
  mensagem: 'received messages',
  enviada: 'messages sent by the number',
  leitura: 'delivery and read receipts',
  presenca: 'online and typing',
  conversa: 'archived chats',
  historico: 'synced history',
  chamada: 'calls',
  conexao: "the number's connection",
  etiqueta: 'labels',
  contato: 'contacts and names',
  perfil: 'photos and status messages',
  grupo: 'groups',
  canal: 'channels',
}

function formatTime(time: string | null) {
  return time ? new Date(time).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : '-'
}

// WhatsApp: numbers of an Evolution Go server, whose messages become events.
export const whatsapp: IntegrationKind = {
  kind: 'evolution',
  name: 'WhatsApp',
  by: 'Evolution Go',
  icon: MessageCircle,
  summary: 'WhatsApp numbers, through an Evolution Go server: messages become events, and agents answer with events.',
  url: 'https://evolution.example.com',
  key: 'Global key',
  keyHint: "The server's GLOBAL_API_KEY. Nexus tests it before saving, and never shows it.",
  Info,
  Status,
  Page: WhatsappSection,
}

const useNumbers = (refetch?: number) =>
  useQuery({ queryKey: ['whatsapps'], queryFn: () => api<Whatsapps>('GET', '/whatsapps'), refetchInterval: refetch })

// Status is how the integration is, in a line, for its card.
function Status({ integration }: { integration: Integration }) {
  const numbers = useNumbers()
  if (!numbers.data) return null
  const list = numbers.data.numbers.filter((w) => w.integration === integration.slug)
  const listening = list.filter((w) => w.enabled && w.listening).length
  return (
    <span className="text-muted-foreground">
      {tn(list.length, '1 number', '{n} numbers')}
      {list.length > 0 && ` · ${tn(listening, '1 listening', '{n} listening')}`}
    </span>
  )
}

// Info is what the page of a WhatsApp integration explains.
function Info() {
  return (
    <>
      <p>
        <T
          text="Each number is an instance that already exists on the Evolution Go server, already linked: Nexus doesn't create, link or delete instances. It turns what happens into {kindType} events, only of the kinds ticked on each number. The event keeps what matters in the message and leaves out what only the WhatsApp app uses (keys, hashes, thumbnails). HD video and album photos come from WhatsApp as separate messages: each becomes an event with its own file, saying which message it is part of. To answer, create a {send} event with the text: it goes to the chat of the message it answers (each incoming message already tells agents this), even when the answer goes out later, because of the result of a command or of an alarm that came from that message; or with {to}. To send a file, use {file} or {url}: it goes as a photo (JPEG, PNG, WebP), video (MP4), audio (any kind, it becomes a voice message) or document, by the file's type, or by the {type} given. A file from the files can be up to 20 MB. If it fails, it tries again after 1 and 2 minutes, and the event is left pending; what has no way to go (no chat to answer, a file that doesn't exist) is left pending at once. The agent that asked is told with a {notSent} event, and what is wrong from the start is refused before it becomes an event. For everything else, such as polls, stickers, reactions, groups and labels, use {call}, which calls any Evolution route as that number. Details in {docs}."
          nodes={{
            kindType: <span className="font-mono">{t('whatsapp.<slug>.<kind>')}</span>,
            send: <span className="font-mono">whatsapp.&lt;slug&gt;.enviar</span>,
            to: <span className="font-mono">{'{"to": ..., "text": ...}'}</span>,
            file: <span className="font-mono">{t('{"file": "<path in the files>", "caption": ...}')}</span>,
            url: <span className="font-mono">{'{"url": ..., "caption": ...}'}</span>,
            type: <span className="font-mono">type</span>,
            notSent: <span className="font-mono">whatsapp.&lt;slug&gt;.nao-enviada</span>,
            call: <span className="font-mono">POST /api/whatsapps/&lt;slug&gt;/call</span>,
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
          "To get the events, Nexus turns on sending by WebSocket on the instance and adds the event categories the ticked kinds need. The instance's webhook, RabbitMQ and NATS stay as they are, but a webhook of its own also starts getting the added categories. It checks the instances every 30 seconds.",
        )}
      </p>
      <p>
        <T
          text="Limits: what comes in while Nexus isn't listening (off, restarting or without a connection to the server) is lost. An event over 100 KB keeps only the small fields (chat, id, text, file), without the message's raw JSON. Media goes to the files, never to the event, and is up to 20 MB. If the download fails, the event says why and keeps the whole message; you can fetch it again with {media} while WhatsApp still has the media (a few weeks). There is no button for that. The HD version of a video comes as another event, with its own file and a note that it is the same video. The body of a call is up to 1 MB, so media goes by URL. An agent subscribed to {all} also gets what it sent itself, as {sent}. It is an unofficial API: WhatsApp may ban numbers that send many messages to people who don't expect them."
          nodes={{
            media: <span className="font-mono">POST /api/events/&lt;id&gt;/media</span>,
            all: <span className="font-mono">whatsapp.&lt;slug&gt;.*</span>,
            sent: <span className="font-mono">enviada</span>,
          }}
        />
      </p>
    </>
  )
}

function WhatsappSection({ integration }: { integration: Integration }) {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Whatsapp | 'new'>()
  const numbers = useNumbers(5000) // for the state of each number
  const mine = numbers.data?.numbers.filter((w) => w.integration === integration.slug)
  const refresh = () => client.invalidateQueries({ queryKey: ['whatsapps'] })
  const save = useMutation({
    mutationFn: ({ w, ...changes }: { w: Whatsapp } & Partial<Whatsapp>) => {
      const { name, kinds, enabled } = { ...w, ...changes }
      return api('PUT', '/whatsapps/' + w.slug, { name, kinds, enabled })
    },
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/whatsapps/' + slug),
    onSuccess: () => {
      toast.success(t('WhatsApp removed from Nexus'))
      refresh()
    },
  })

  return (
    <section className="space-y-3">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-base font-semibold">{t('Numbers')}</h2>
        <Button onClick={() => setEditing('new')}>
          <Plus /> {t('Add WhatsApp')}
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
          {mine?.map((w) => (
            <TableRow key={w.slug}>
              <TableCell className="space-y-1 whitespace-normal">
                <p>
                  {w.name} <span className="text-muted-foreground">{w.slug}</span>
                </p>
                {w.phone && <p className="font-mono text-xs text-muted-foreground">+{w.phone}</p>}
              </TableCell>
              <TableCell className="max-w-xs space-y-1 whitespace-normal">
                <div className="flex flex-wrap gap-1">
                  {w.connected ? <Badge variant="secondary">{t('connected')}</Badge> : <Badge variant="outline">{t('disconnected')}</Badge>}
                  {w.enabled &&
                    (w.listening ? (
                      <Badge variant="secondary">{t('listening')}</Badge>
                    ) : w.last_error ? (
                      <Badge variant="destructive">{t('not listening')}</Badge>
                    ) : (
                      <Badge variant="outline">{t('connecting')}</Badge>
                    ))}
                </div>
                {w.last_error && <p className="line-clamp-2 text-xs break-words text-destructive">{w.last_error}</p>}
              </TableCell>
              <TableCell className="whitespace-normal">
                <div className="flex flex-wrap gap-1">
                  {w.kinds.map((k) => (
                    <Badge key={k} variant="outline">
                      {k}
                    </Badge>
                  ))}
                </div>
              </TableCell>
              <TableCell>{formatTime(w.last_event_at)}</TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(w)} />
                  <IconButton
                    label={t('Remove from Nexus')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() =>
                      ask(t('Remove {name} from Nexus? The instance stays on Evolution, as it is.', { name: w.name })).then((yes) => yes && remove.mutate(w.slug))
                    }
                  />
                </div>
              </TableCell>
              <TableCell>
                <Switch
                  aria-label={w.name}
                  checked={w.enabled}
                  disabled={save.isPending}
                  onCheckedChange={(enabled) => save.mutate({ w, enabled })}
                />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {mine?.length === 0 && <p className="text-sm text-muted-foreground">{t('No WhatsApp yet.')}</p>}
      {editing && numbers.data && (
        <WhatsappForm
          integration={integration.slug}
          number={editing === 'new' ? undefined : editing}
          kinds={numbers.data.kinds}
          defaultKinds={numbers.data.default_kinds}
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

function WhatsappForm(props: {
  integration: string
  number?: Whatsapp
  kinds: string[]
  defaultKinds: string[]
  onSaved: () => void
  onClose: () => void
}) {
  const [kinds, setKinds] = useState(props.number?.kinds ?? props.defaultKinds)
  const [instance, setInstance] = useState('')
  const instances = useQuery({
    queryKey: ['integration-instances', props.integration],
    queryFn: () => api<EvolutionInstance[]>('GET', `/integrations/${props.integration}/instances`),
    enabled: !props.number,
  })
  const free = instances.data?.filter((i) => !i.used_by) ?? []
  const chosen = instances.data?.find((i) => i.id === instance)
  const save = useMutation({
    mutationFn: async ({ slug, name }: Record<string, string>) => {
      if (props.number) {
        return api('PUT', '/whatsapps/' + props.number.slug, { name, kinds, enabled: props.number.enabled })
      }
      return api('POST', '/whatsapps', { slug, name, integration: props.integration, instance, kinds })
    },
    onSuccess: () => {
      toast.success(t('WhatsApp saved'))
      props.onSaved()
    },
  })
  return (
    <FormDialog
      title={props.number ? props.number.name : t('Add WhatsApp')}
      submit={t('Save')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={props.onClose}
    >
      {!props.number && (
        <>
          <Field
            label={t('Instance')}
            hint={
              instances.isPending
                ? t("Loading the server's instances...")
                : chosen?.webhook
                  ? t('It has a webhook of another system: that webhook will also get the event categories Nexus adds.')
                  : t("The server's instances that aren't in Nexus yet.")
            }
          >
            <NativeSelect className="w-full" value={instance} onChange={(e) => setInstance(e.target.value)} required>
              <NativeSelectOption value="">{t('Choose')}</NativeSelectOption>
              {free.map((i) => {
                const name = i.phone ? `${i.name} (+${i.phone})` : i.name
                return (
                  <NativeSelectOption key={i.id} value={i.id}>
                    {i.connected ? name : t('{instance}, disconnected', { instance: name })}
                  </NativeSelectOption>
                )
              })}
            </NativeSelect>
          </Field>
        </>
      )}
      <NameSlug isNew={!props.number} name={props.number?.name} slugHint={t("Goes in the event types, as in whatsapp.<slug>.mensagem, and doesn't change later.")} />
      <div className="grid gap-1.5">
        <p className="text-sm font-medium">{t('Become events')}</p>
        <div className="flex flex-wrap gap-1">
          {props.kinds.map((k) => (
            <Choice key={k} selected={kinds.includes(k)} onClick={() => setKinds(toggle(kinds, k))}>
              {k}
            </Choice>
          ))}
        </div>
        <ul className="grid gap-0.5 text-xs text-muted-foreground sm:grid-cols-2">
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
