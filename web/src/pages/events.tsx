import { useMutation, useQuery } from '@tanstack/react-query'
import { Fragment, useState } from 'react'
import { useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { AgentChoices } from '@/components/choices'
import { Deliveries, Source, Status } from '@/components/event'
import { Empty, Field, FormDialog, WindowHead } from '@/components/form'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { Attachment } from '@/components/attachments'
import { type Agent, api, type Event } from '@/lib/api'
import { type Filters, isReading, isStopped, isWaiting, statusNames, useEvents, useFresh } from '@/lib/events'
import { locale, t } from '@/lib/i18n'
import { useLate } from '@/lib/words'
import { message, preview } from '@/lib/attachments'
import { Plus } from 'lucide-react'

// The search opens the window at some words, and at one event: q and id in its
// address.
export default function Events() {
  const [params] = useSearchParams()
  return <List key={params.toString()} find={params.get('q') ?? ''} id={params.get('id') ?? undefined} />
}

function List({ find, id }: { find: string; id?: string }) {
  const [filters, setFilters] = useState<Filters>({ types: [], agent: '', status: '', find })
  const [typed, setTyped] = useState(find)
  const late = useLate(typed.trim())
  if (late !== filters.find) setFilters({ ...filters, find: late })
  const [open, setOpen] = useState(id)
  const [creating, setCreating] = useState(false)
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const list = useEvents(filters)
  const { isFresh, see } = useFresh()
  const events = list.data?.pages.flatMap((page) => page.events) ?? []

  return (
    <>
      <WindowHead
        title={t('Events')}
        left={
          <>
            <Input
              type="search"
              className="w-full sm:w-56"
              placeholder={t('Words in the content')}
              aria-label={t('Search in the content')}
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
            />
            <Input
              className="w-full sm:w-44"
              placeholder={t('Type, e.g. order.*')}
              aria-label={t('Filter by type')}
              value={filters.types[0] ?? ''}
              onChange={(e) => setFilters({ ...filters, types: e.target.value.trim() ? [e.target.value.trim()] : [] })}
            />
            <NativeSelect
              aria-label={t('Filter by agent')}
              value={filters.agent}
              onChange={(e) => setFilters({ ...filters, agent: e.target.value })}
            >
              <NativeSelectOption value="">{t('All agents')}</NativeSelectOption>
              {agents.data?.map((a) => (
                <NativeSelectOption key={a.slug} value={a.slug}>
                  {a.name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
            <NativeSelect
              aria-label={t('Filter by status')}
              value={filters.status}
              onChange={(e) => setFilters({ ...filters, status: e.target.value })}
            >
              <NativeSelectOption value="">{t('All statuses')}</NativeSelectOption>
              {Object.entries(statusNames).map(([value, name]) => (
                <NativeSelectOption key={value} value={value}>
                  {name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </>
        }
        info={
          <>
          <p>
            {t(
              "New: no one has taken it yet (if the agent is busy or waiting, it stays in line). Reading: the agent is working on it. Waiting: the turn stopped to wait for the provider and goes on by itself. Pending: the agent left it for later, or the turn failed; you can have it tried again in the event's details. Stopped: someone stopped the turn. Done: it finished. nexus.agent.* events are notices from Nexus itself.",
            )}
          </p>
          </>
        }
      >
        <Button onClick={() => setCreating(true)}>
          <Plus /> {t('New event')}
        </Button>
      </WindowHead>
      <Table data-compact className="table-fixed">
        <TableHeader>
          <TableRow>
            <TableHead className="hidden w-40 sm:table-cell">{t('Source')}</TableHead>
            <TableHead className="sm:w-48">{t('Type')}</TableHead>
            <TableHead className="hidden w-64 lg:table-cell">{t('Content')}</TableHead>
            <TableHead className="hidden w-36 sm:table-cell">{t('When')}</TableHead>
            <TableHead className="w-28">Status</TableHead>
            <TableHead className="hidden w-24 xl:table-cell">ID</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {events.map((e) => (
            <Fragment key={e.id}>
              <TableRow
                className={`cursor-pointer ${isFresh(e.id) ? 'lit' : ''}`}
                onClick={() => {
                  see(e.id)
                  setOpen(open === e.id ? undefined : e.id)
                }}
                onPointerEnter={(event) => event.pointerType === 'mouse' && see(e.id)}
              >
                <TableCell className="hidden sm:table-cell">
                  <Source source={e.source} person={e.person} size={22} />
                </TableCell>
                <TableCell className="truncate">
                  <button
                    type="button"
                    className="max-w-full truncate text-left"
                    aria-expanded={open === e.id}
                    aria-label={t('Details of the event {type}, {id}', { type: e.event_type, id: e.id })}
                  >
                    {e.event_type}
                  </button>
                  {/* On a phone, who and when go under the type. */}
                  <span className="mt-1 flex items-center gap-2 text-xs text-muted-foreground sm:hidden">
                    <Source source={e.source} person={e.person} size={18} />
                    <span className="shrink-0">{when(e.created_at)}</span>
                  </span>
                </TableCell>
                <TableCell className="hidden truncate text-paper-dim lg:table-cell">{preview(e.context)}</TableCell>
                <TableCell className="hidden text-paper-dim sm:table-cell">{when(e.created_at)}</TableCell>
                <TableCell>
                  <Status status={e.status} reading={isReading(e)} waiting={isWaiting(e)} stopped={isStopped(e)} />
                </TableCell>
                <TableCell className="mono hidden text-muted-foreground xl:table-cell">{e.id.slice(0, 8)}</TableCell>
              </TableRow>
              {open === e.id && (
                <TableRow>
                  <TableCell colSpan={6} className="bg-muted/50 whitespace-normal">
                    <Details event={e} />
                  </TableCell>
                </TableRow>
              )}
            </Fragment>
          ))}
        </TableBody>
      </Table>
      {list.isSuccess && events.length === 0 && (
        <Empty>{t('No events with these filters. Everything that happens in Nexus shows up here.')}</Empty>
      )}
      {list.hasNextPage && (
        <div className="py-4 text-center">
          <Button variant="outline" onClick={() => list.fetchNextPage()} disabled={list.isFetchingNextPage}>
            {t('Load more')}
          </Button>
        </div>
      )}
      {creating && <NewEvent agents={agents.data ?? []} onClose={() => setCreating(false)} />}
    </>
  )
}

function when(at: string) {
  return new Date(at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' })
}

function Details({ event }: { event: Event }) {
  return (
    <div className="grid gap-3 py-2">
      <p className="break-words whitespace-pre-wrap">{event.context || t('(no content)')}</p>
      {message(event.context).files.map((f) => (
        <Attachment key={f.file} file={f} />
      ))}
      <p className="font-mono text-xs break-all text-muted-foreground">
        id: {event.id}
        {event.parent_ids.length > 0 && <>, {t('came from: {ids}', { ids: event.parent_ids.join(', ') })}</>}
      </p>
      <Deliveries event={event} />
    </div>
  )
}

function NewEvent({ agents, onClose }: { agents: Agent[]; onClose: () => void }) {
  const [selected, setSelected] = useState<string[]>([])
  const create = useMutation({
    mutationFn: (fields: object) => api<Event>('POST', '/events', { ...fields, agents: selected }),
    onSuccess: (e) => {
      const receivers = Object.keys(e.deliveries)
      if (receivers.length === 0) toast.warning(t('Event created, but no agent receives this type'))
      else toast.success(t('Sent to: {agents}', { agents: receivers.join(', ') }))
      onClose()
    },
  })
  return (
    <FormDialog
      title={t('New event')}
      submit={t('Create')}
      pending={create.isPending}
      onSubmit={create.mutate}
      onClose={onClose}
    >
      <Field label={t('Type')} hint={t('Lowercase letters, numbers, dot, dash and _. It goes to every subscribed agent.')}>
        <Input name="event_type" placeholder={t('order.new')} pattern="[a-z0-9][a-z0-9._\-]*" required autoFocus />
      </Field>
      <Field label={t('Content')}>
        <Textarea name="context" rows={5} />
      </Field>
      <AgentChoices agents={agents} selected={selected} onChange={setSelected} />
    </FormDialog>
  )
}
