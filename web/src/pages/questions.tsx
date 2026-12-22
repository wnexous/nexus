import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Ban, Check, Plus, SquareKanban } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { ApprovalRow } from '@/components/approvals'
import { Chips } from '@/components/attachments'
import { Mark, Sign } from '@/components/brand'
import { Bubble, Day, dayOf, groupGap } from '@/components/bubble'
import { AttachButtons, Composer, pasting, useDraft } from '@/components/composer'
import { askText } from '@/components/confirm'
import { Empty, Field, FormDialog, WindowHead } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Owners } from '@/components/owners'
import { Who } from '@/components/profile'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { api, type Question, type QuestionLine, type QuestionMessage, type Task } from '@/lib/api'
import type { Sent } from '@/lib/attachments'
import { locale, T, t } from '@/lib/i18n'
import { useProfiles } from '@/lib/profiles'
import { useWaiting } from '@/lib/questions'
import { span, turnState, useNow } from '@/lib/turns'
import { cn } from '@/lib/utils'

type Whole = { question: Question; messages: QuestionMessage[]; task: Task | null }

// Questions is all that someone needs of someone else, in one place: what
// waits for me, what waits for others and what was settled, each question
// with a conversation of its own. On a phone, or in a narrow window, the
// conversation takes the place of the list.
export default function Questions() {
  const [params, setParams] = useSearchParams()
  const id = Number(params.get('id')) || undefined
  const choose = (id?: number) => setParams(id ? { id: String(id) } : {}, { replace: true })
  const [creating, setCreating] = useState(false)
  const waiting = useWaiting()
  const now = useNow(30_000)
  const row = (q: QuestionLine) => <Row key={q.id} question={q} me={waiting.me} chosen={q.id === id} onChoose={() => choose(q.id)} />
  return (
    <section className="fixed inset-0 flex">
      <div className={cn('flex min-w-0 flex-1 flex-col md:max-w-sm md:border-r', id && 'max-md:hidden')}>
        <div className="px-4 pt-4">
          <WindowHead
            title={t('Questions')}
            left={<p className="text-sm text-muted-foreground">{waiting.count ? t('{n} waiting for you', { n: waiting.count }) : t('Nothing waits for you.')}</p>}
            info={
              <>
                <p>
                  {t(
                    'What someone needs of someone else to go on: a doubt, a choice, an approval. Agents open questions to you or to one another, and you open them to an agent or to a person. Each has a conversation of its own, with files and voice, and waits for one of the two until it is resolved or cancelled.',
                  )}
                </p>
                <p>
                  {t(
                    'An agent closes the questions it opened; you may close any, and writing in a closed one opens it again. When the owner of a task opens a question about it, the task waits by itself, and goes on when the question closes.',
                  )}
                </p>
                <p>{t('Here too is what only a person approves, the browsers where an agent stopped at a login or a captcha, and the agents that failed or wait for their provider.')}</p>
              </>
            }
          >
            <Button onClick={() => setCreating(true)}>
              <Plus /> {t('Ask')}
            </Button>
          </WindowHead>
        </div>
        <div className="grid min-h-0 flex-1 content-start gap-5 overflow-y-auto px-4 pb-6">
          {waiting.approvals.length + waiting.browsers.length + waiting.mine.length > 0 && (
            <Group name={t('Waiting for you')}>
              {waiting.approvals.map((a) => (
                <ApprovalRow key={a.id} approval={a} agents={waiting.agents} />
              ))}
              {waiting.browsers.map(({ browser, request }) => (
                <Link key={request.id} to={`/browsers/${browser.slug}`} className="flex min-w-0 items-center gap-3 border-b px-2 py-2.5 hover:bg-ink-2">
                  <Mark name={request.agent_slug} size={28} />
                  <span className="grid min-w-0 flex-1 gap-0.5">
                    <span className="truncate text-sm font-medium">{t('Help in the browser {browser}', { browser: browser.name })}</span>
                    <span className="line-clamp-2 text-xs text-muted-foreground">{request.reason}</span>
                  </span>
                </Link>
              ))}
              {waiting.mine.map(row)}
            </Group>
          )}
          {waiting.stopped.length > 0 && (
            <Group name={t('Agents that stopped')}>
              {waiting.stopped.map((a) => {
                const state = turnState(a, now)
                return (
                  <Link key={a.slug} to={`/agents/${a.slug}`} className="flex min-w-0 items-center gap-3 border-b px-2 py-2.5 hover:bg-ink-2">
                    <Mark name={a.slug} size={28} />
                    <span className="grid min-w-0 flex-1 gap-0.5">
                      <span className="flex min-w-0 items-center gap-2 text-sm">
                        <span className="truncate font-medium">{a.name}</span>
                        <Sign kind={state.sign} />
                        <span className={cn('shrink-0 text-xs', state.tone)}>{state.word}</span>
                      </span>
                      <span className="line-clamp-2 text-xs text-muted-foreground [overflow-wrap:anywhere]">{state.detail}</span>
                    </span>
                  </Link>
                )
              })}
            </Group>
          )}
          {waiting.others.length > 0 && <Group name={t('Waiting for others')}>{waiting.others.map(row)}</Group>}
          {waiting.closed.length > 0 && <Closed>{waiting.closed.map(row)}</Closed>}
          {waiting.loaded && waiting.count + waiting.stopped.length + waiting.others.length + waiting.closed.length === 0 && (
            <Empty>{t('No questions yet. When an agent needs you to decide something, it shows here.')}</Empty>
          )}
        </div>
      </div>
      <div className={cn('min-w-0 flex-1 flex-col', id ? 'flex' : 'hidden md:flex')}>
        {id ? (
          <Conversation key={id} id={id} me={waiting.me} onLeave={() => choose()} />
        ) : (
          <p className="m-auto px-6 text-center text-sm text-muted-foreground">{t('Choose a question to see its conversation.')}</p>
        )}
      </div>
      {creating && (
        <Ask
          me={waiting.me}
          onClose={(made) => {
            setCreating(false)
            if (made) choose(made)
          }}
        />
      )}
    </section>
  )
}

function Group({ name, children }: { name: string; children: ReactNode }) {
  return (
    <section className="min-w-0">
      <h2 className="label-caps mb-1 text-muted-foreground">{name}</h2>
      <div className="border-t">{children}</div>
    </section>
  )
}

const fewClosed = 5

// Closed is what was settled lately: a few, and all of it if asked.
function Closed({ children }: { children: ReactNode[] }) {
  const [all, setAll] = useState(false)
  return (
    <Group name={t('Closed')}>
      {all ? children : children.slice(0, fewClosed)}
      {!all && children.length > fewClosed && (
        <Button variant="ghost" size="sm" className="mt-2" onClick={() => setAll(true)}>
          {t('Show all {n}', { n: children.length })}
        </Button>
      )}
    </Group>
  )
}

const filesText = (files: Sent[]) => files.map((f) => f.name || f.file.split('/').pop()).join(', ')

// Row is a question in the list: the other one in it, what it is about and
// the last thing said.
function Row({ question: q, me, chosen, onChoose }: { question: QuestionLine; me: string; chosen: boolean; onChoose: () => void }) {
  const now = useNow(60_000)
  const profiles = useProfiles().data
  const nameOf = (handle: string) => (handle === me ? t('You') : (profiles?.find((p) => p.handle === handle)?.name ?? handle))
  return (
    <button
      type="button"
      aria-pressed={chosen}
      onClick={onChoose}
      className={cn('flex w-full min-w-0 items-center gap-3 border-b px-2 py-2.5 text-left hover:bg-ink-2', chosen && 'bg-ink-2')}
    >
      <Mark name={q.asker === me ? q.asked : q.asker} size={28} />
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className={cn('truncate text-sm', q.waiting_for === me && 'font-medium')}>{q.title}</span>
        <span className="truncate text-xs text-muted-foreground">
          {nameOf(q.last_author)}
          {q.last_text || q.last_files.length > 0 ? ': ' + (q.last_text || filesText(q.last_files)) : ''}
        </span>
      </span>
      <span className="grid shrink-0 justify-items-end gap-0.5 text-xs text-muted-foreground">
        <time dateTime={q.updated_at}>{span(Math.max(0, now - Date.parse(q.updated_at)))}</time>
        <State question={q} me={me} />
      </span>
    </button>
  )
}

// State is whom a question waits for, or how it ended.
function State({ question: q, me }: { question: Question; me: string }) {
  const profiles = useProfiles().data
  if (q.status === 'resolved') return <span>{t('resolved')}</span>
  if (q.status === 'cancelled') return <span>{t('cancelled')}</span>
  if (q.waiting_for === me)
    return (
      <span className="inline-flex items-center gap-1 text-ocre">
        <Sign kind="waiting" /> {t('your turn')}
      </span>
    )
  return <span className="truncate">{t('waiting for {name}', { name: profiles?.find((p) => p.handle === q.waiting_for)?.name ?? q.waiting_for })}</span>
}

// Conversation is one question: what was said in it, the answers ready to be
// chosen, and where to write.
function Conversation({ id, me, onLeave }: { id: number; me: string; onLeave: () => void }) {
  const client = useQueryClient()
  const profiles = useProfiles().data
  const whole = useQuery({ queryKey: ['questions', id], queryFn: () => api<Whole>('GET', `/questions/${id}`), retry: false })
  const draft = useDraft('Q-' + id)
  const changed = (now: Whole) => {
    client.setQueryData(['questions', id], now)
    client.invalidateQueries({ queryKey: ['questions'] })
  }
  const say = useMutation({
    mutationFn: async (option?: string) =>
      api<Whole>('POST', `/questions/${id}/messages`, option ? { text: option } : { text: draft.text, files: await draft.keep() }),
    onSuccess: (now, option) => {
      if (!option) draft.clear()
      changed(now)
    },
  })
  const close = useMutation({
    mutationFn: (fields: { status: 'resolved' | 'cancelled'; text?: string }) => api<Whole>('POST', `/questions/${id}/close`, fields),
    onSuccess: (now) => {
      changed(now)
      client.invalidateQueries({ queryKey: ['tasks'] })
    },
  })
  const back = <IconButton label={t('Back to the list')} icon={ArrowLeft} className="md:hidden" onClick={onLeave} />
  if (whole.isError)
    return (
      <div className="grid gap-3 p-4">
        {back}
        <Empty>{t('This question is not here.')}</Empty>
      </div>
    )
  if (!whole.data || !profiles) return <div className="p-4">{back}</div>
  const { question: q, messages, task } = whole.data
  const isAgent = (handle: string) => profiles.find((p) => p.handle === handle)?.kind !== 'person' // one that was deleted was an agent
  const people = !isAgent(q.asker) && !isAgent(q.asked)
  const open = q.status === 'waiting'
  const last = messages[messages.length - 1]
  const busy = say.isPending || close.isPending
  const other = q.asker === me ? q.asked : q.asker
  // The newest first, as the log is reversed.
  const rows: ReactNode[] = []
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i]
    const older = messages[i - 1]
    const sameDay = !!older && dayOf(older.created_at) === dayOf(m.created_at)
    const first = !sameDay || older.author !== m.author || Date.parse(m.created_at) - Date.parse(older.created_at) > groupGap
    const agent = isAgent(m.author)
    rows.push(
      <Bubble
        key={m.id}
        mine={people ? m.author === me : !agent}
        first={first}
        source={agent ? 'agent:' + m.author : 'user'}
        person={agent ? undefined : m.author}
        at={m.created_at}
        text={m.text || (m.files.length ? '' : q.title)}
        files={m.files}
      >
        {open && m === last && m.author !== me && m.options.length > 0 && (
          <div role="group" aria-label={t('Ready answers')} className="mt-1 flex flex-wrap gap-2">
            {m.options.map((option) => (
              <Button key={option} variant="outline" size="sm" className="rounded-full" disabled={busy} onClick={() => say.mutate(option)}>
                {option}
              </Button>
            ))}
          </div>
        )}
      </Bubble>,
    )
    if (!sameDay) rows.push(<Day key={'day-' + m.id} at={m.created_at} />)
  }
  return (
    <>
      <header className="grid gap-1.5 border-b px-4 py-3">
        <div className="flex min-w-0 items-start gap-1">
          {back}
          <h2 className="min-w-0 flex-1 pt-1 text-base leading-snug font-semibold [overflow-wrap:anywhere]">{q.title}</h2>
          {open && (
            <>
              <IconButton label={t('Resolve')} icon={Check} disabled={busy} onClick={() => close.mutate({ status: 'resolved' })} />
              <IconButton
                label={t('Cancel the question')}
                icon={Ban}
                danger
                disabled={busy}
                onClick={() =>
                  askText(t('Cancel Q-{id}', { id }), { label: t('Want to say why? (optional)'), submit: t('Cancel the question'), optional: true }).then(
                    (text) => text !== null && close.mutate({ status: 'cancelled', text }),
                  )
                }
              />
            </>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span className="mono">Q-{id}</span>
          <span className="inline-flex min-w-0 items-center gap-1.5">
            <T text="{asker} asked {asked}" nodes={{ asker: <Who handle={q.asker} size={14} />, asked: <Who handle={q.asked} size={14} /> }} />
          </span>
          <State question={q} me={me} />
          {task && (
            <Link to={'/tasks?id=' + task.id} className="inline-flex min-w-0 items-center gap-1 hover:text-paper hover:underline">
              <SquareKanban className="size-3.5 shrink-0" />
              <span className="truncate">
                T-{task.id} · {task.title}
              </span>
            </Link>
          )}
        </div>
      </header>
      <div {...draft.drop} role="log" aria-label={t('Conversation')} className="flex min-h-0 flex-1 flex-col-reverse gap-1 overflow-y-auto px-3 py-3">
        {!open && (
          <p className="mt-3 text-center text-xs text-muted-foreground">
            <T
              text={q.status === 'resolved' ? 'Resolved by {who} on {date}. Writing opens it again.' : 'Cancelled by {who} on {date}. Writing opens it again.'}
              vars={{ date: new Date(q.closed_at ?? q.updated_at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) }}
              nodes={{ who: <Who handle={q.closed_by} size={14} /> }}
            />
          </p>
        )}
        {rows}
      </div>
      <Composer
        draft={draft}
        placeholder={t('Message {name}', { name: profiles.find((p) => p.handle === other)?.name ?? other })}
        sending={busy}
        onSend={() => say.mutate(undefined)}
      />
    </>
  )
}

// Ask opens a question to an agent or to another person.
function Ask({ me, onClose }: { me: string; onClose: (made?: number) => void }) {
  const client = useQueryClient()
  const profiles = useProfiles().data
  const tasks = useQuery({ queryKey: ['tasks'], queryFn: () => api<Task[]>('GET', '/tasks') })
  const draft = useDraft('Q-new')
  const create = useMutation({
    mutationFn: async (fields: Record<string, string>) => api<Whole>('POST', '/questions', { ...fields, text: draft.text, files: await draft.keep() }),
    onSuccess: ({ question }) => {
      draft.clear()
      client.invalidateQueries({ queryKey: ['questions'] })
      toast.success(t('Question Q-{id} opened', { id: question.id }))
      onClose(question.id)
    },
  })
  if (!profiles) return null
  return (
    <FormDialog title={t('New question')} submit={t('Ask')} pending={create.isPending} onSubmit={(fields) => create.mutate(fields)} onClose={() => onClose()}>
      <Field label={t('For whom')}>
        <NativeSelect name="to" required defaultValue="" className="w-full">
          <NativeSelectOption value="" disabled>
            {t('Choose')}
          </NativeSelectOption>
          <Owners profiles={profiles.filter((p) => p.handle !== me)} me={me} />
        </NativeSelect>
      </Field>
      <Field label={t('Question')}>
        <Input name="title" required maxLength={200} autoFocus />
      </Field>
      <div className="grid gap-2" {...draft.drop}>
        <Field label={t('Details')}>
          <Textarea rows={4} maxLength={10_000} value={draft.text} onChange={(e) => draft.setText(e.target.value)} onPaste={pasting(draft)} />
        </Field>
        <Chips list={draft.files} onRemove={draft.remove} />
        <div className="flex items-center gap-1">
          <AttachButtons draft={draft} />
        </div>
      </div>
      <Field label={t('Task it is about')}>
        <NativeSelect name="task" defaultValue="" className="w-full">
          <NativeSelectOption value="">{t('No task')}</NativeSelectOption>
          {(tasks.data ?? [])
            .filter((task) => task.status !== 'done')
            .map((task) => (
              <NativeSelectOption key={task.id} value={String(task.id)}>
                T-{task.id} · {task.title}
              </NativeSelectOption>
            ))}
        </NativeSelect>
      </Field>
    </FormDialog>
  )
}
