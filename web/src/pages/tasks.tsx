import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { Mark } from '@/components/brand'
import { Choice } from '@/components/choices'
import { Field, FormDialog, WindowHead } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Owners } from '@/components/owners'
import { Who } from '@/components/profile'
import { useProfiles } from '@/lib/profiles'
import { Button } from '@/components/ui/button'
import { Modal } from '@/components/modal'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { api, type Profile, type QuestionLine, type Task, type TaskNote, type TaskStatus, type User } from '@/lib/api'
import { locale, T, t } from '@/lib/i18n'
import { cn } from '@/lib/utils'
import { ask, askText } from '@/components/confirm'

const columns: { status: TaskStatus; name: string; empty: string }[] = [
  { status: 'todo', name: 'To do', empty: 'Nothing in the queue.' },
  { status: 'doing', name: 'Doing', empty: 'No one doing anything.' },
  { status: 'waiting', name: 'Waiting', empty: 'Nothing waiting.' },
  { status: 'done', name: 'Finished', empty: 'Nothing done yet.' },
]

// The board of tasks: what was asked of each profile, by column.
export default function Tasks() {
  const client = useQueryClient()
  const me = client.getQueryData<User | null>(['me'])
  const tasks = useQuery({ queryKey: ['tasks'], queryFn: () => api<Task[]>('GET', '/tasks') })
  const profiles = useProfiles()
  const [owner, setOwner] = useState('')
  const [creating, setCreating] = useState(false)
  // The search opens the board at a task: id in its address.
  const [params, setParams] = useSearchParams()
  const [chosen, setChosen] = useState<number>()
  const open = chosen ?? (Number(params.get('id')) || undefined)
  const close = () => {
    setChosen(undefined)
    if (params.has('id')) setParams({}, { replace: true })
  }
  const [dragging, setDragging] = useState<number>()
  const [over, setOver] = useState<TaskStatus>()
  const move = useMutation({
    mutationFn: ({ id, ...fields }: { id: number; status: TaskStatus; waiting_for?: string }) => api('PUT', `/tasks/${id}`, fields),
    onSettled: () => client.invalidateQueries({ queryKey: ['tasks'] }),
  })
  const shown = (tasks.data ?? []).filter((t) => !owner || t.owner === owner)
  const drop = (status: TaskStatus) => {
    const task = tasks.data?.find((t) => t.id === dragging)
    setDragging(undefined)
    setOver(undefined)
    if (!task || task.status === status) return
    if (status === 'waiting') {
      askText(t('T-{id} is waiting', { id: task.id }), { label: t('Waiting for what, or whom?'), submit: t('Move') }).then(
        (what) => what && move.mutate({ id: task.id, status, waiting_for: what }),
      )
    } else {
      move.mutate({ id: task.id, status })
    }
  }
  return (
    <>
      <WindowHead
        title={t('Tasks')}
        left={
          <div role="group" aria-label={t('Whose')} className="flex flex-wrap gap-2">
            <Choice selected={owner === ''} onClick={() => setOwner('')}>
              {t('All')}
            </Choice>
            {profiles.data?.map((p) => (
              <Choice key={p.handle} selected={owner === p.handle} onClick={() => setOwner(p.handle)}>
                <Mark name={p.handle} size={14} />
                {p.handle === me?.handle ? t('Me') : p.name}
              </Choice>
            ))}
          </div>
        }
        info={
          <>
          <p>
            {t(
              'A task is a piece of work asked of a profile: of you or of an agent. Drag the card to change its column, or open it and change it there (on a phone). The owning agent is told when it gets a task, when someone else changes or comments on it, and whoever asked is told when it ends; agents create and move tasks with the task_list and task_save tools. A task in Waiting always says what for. The Finished column shows the last 30 days, and the board up to 500 tasks.',
            )}
          </p>
          </>
        }
      >
        <Button onClick={() => setCreating(true)}>
          <Plus /> {t('New task')}
        </Button>
      </WindowHead>
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        {columns.map((col) => {
          const cards = shown.filter((t) => t.status === col.status)
          return (
            <section
              key={col.status}
              aria-label={t(col.name)}
              className={cn('glass min-w-0 transition-colors duration-150', over === col.status && 'border-paper')}
              onDragOver={(e) => {
                e.preventDefault()
                setOver(col.status)
              }}
              onDragLeave={() => setOver((now) => (now === col.status ? undefined : now))}
              onDrop={() => drop(col.status)}
            >
              <h2 className="label-caps flex items-center justify-between border-b px-3 py-2 text-muted-foreground">
                {t(col.name)}
                <span>{cards.length}</span>
              </h2>
              <div className="grid gap-2 p-2">
                {cards.map((task) => (
                  <button
                    key={task.id}
                    type="button"
                    draggable
                    onDragStart={() => setDragging(task.id)}
                    onDragEnd={() => setDragging(undefined)}
                    onClick={() => setChosen(task.id)}
                    className={cn(
                      'grid gap-1.5 rounded-2xl border border-[var(--glass-border)] bg-ink-2 p-3 text-left text-sm transition-colors duration-150 hover:bg-ink-3',
                      dragging === task.id && 'opacity-50',
                    )}
                  >
                    <span className="font-medium [overflow-wrap:anywhere]">{task.title}</span>
                    {task.waiting_for && (
                      <span className="text-xs text-ocre [overflow-wrap:anywhere]">{t('waiting: {what}', { what: task.waiting_for })}</span>
                    )}
                    {task.status === 'done' && task.result && (
                      <span className="line-clamp-2 text-xs text-muted-foreground [overflow-wrap:anywhere]">{task.result}</span>
                    )}
                    <span className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                      <Who handle={task.owner} size={16} />
                      <span className="mono shrink-0">T-{task.id}</span>
                    </span>
                  </button>
                ))}
                {tasks.isSuccess && cards.length === 0 && <p className="px-1 py-2 text-xs text-muted-foreground">{t(col.empty)}</p>}
              </div>
            </section>
          )
        })}
      </div>
      {creating && profiles.data && <NewTask profiles={profiles.data} me={me?.handle ?? ''} onClose={() => setCreating(false)} />}
      {open !== undefined && profiles.data && <TaskDialog id={open} profiles={profiles.data} onClose={close} />}
    </>
  )
}

function NewTask({ profiles, me, onClose }: { profiles: Profile[]; me: string; onClose: () => void }) {
  const client = useQueryClient()
  const create = useMutation({
    mutationFn: (fields: object) => api<Task>('POST', '/tasks', fields),
    onSuccess: (task) => {
      client.invalidateQueries({ queryKey: ['tasks'] })
      toast.success(t('Task T-{id} created', { id: task.id }))
      onClose()
    },
  })
  return (
    <FormDialog title={t('New task')} submit={t('Create')} pending={create.isPending} onSubmit={(fields) => create.mutate(fields)} onClose={onClose}>
      <Field label={t('Title')}>
        <Input name="title" required autoFocus />
      </Field>
      <Field label={t('What is to be done')} hint={t('And how to know it is finished.')}>
        <Textarea name="body" rows={4} />
      </Field>
      <Field label={t('For whom')} hint={t('If it is an agent, it is told right away.')}>
        <NativeSelect name="owner" defaultValue={me} className="w-full">
          <Owners profiles={profiles} me={me} />
        </NativeSelect>
      </Field>
    </FormDialog>
  )
}

// TaskDialog shows a task whole, with what was said about it, and changes it.
function TaskDialog({ id, profiles, onClose }: { id: number; profiles: Profile[]; onClose: () => void }) {
  const client = useQueryClient()
  const me = client.getQueryData<User | null>(['me'])?.handle ?? ''
  const whole = useQuery({ queryKey: ['tasks', id], queryFn: () => api<{ task: Task; notes: TaskNote[] }>('GET', `/tasks/${id}`) })
  const questions = useQuery({ queryKey: ['questions', 'task', id], queryFn: () => api<QuestionLine[]>('GET', `/questions?task=${id}`) })
  const refresh = () => client.invalidateQueries({ queryKey: ['tasks'] })
  const save = useMutation({
    mutationFn: (fields: object) => api('PUT', `/tasks/${id}`, fields),
    onSuccess: () => {
      refresh()
      toast.success(t('Task saved'))
    },
  })
  const note = useMutation({ mutationFn: (text: string) => api('POST', `/tasks/${id}/notes`, { text }), onSuccess: refresh })
  const remove = useMutation({
    mutationFn: () => api('DELETE', `/tasks/${id}`),
    onSuccess: () => {
      refresh()
      onClose()
    },
  })
  const task = whole.data?.task
  const [status, setStatus] = useState<TaskStatus>()
  const current = status ?? task?.status
  return (
    <Modal
      size="lg"
      onClose={onClose}
      title={
        <span className="flex items-center gap-2">
          <span className="mono text-muted-foreground">T-{id}</span>
          {task?.title}
        </span>
      }
    >
      {task && (
        <>
          <form
            key={task.updated_at}
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              save.mutate(Object.fromEntries(new FormData(e.currentTarget)))
            }}
          >
            <Field label={t('Title')}>
              <Input name="title" defaultValue={task.title} required />
            </Field>
            <Field label={t('What is to be done')}>
              <Textarea name="body" defaultValue={task.body} rows={4} />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('Whose it is')}>
                <NativeSelect name="owner" defaultValue={task.owner} className="w-full">
                  <Owners profiles={profiles} me={me} />
                </NativeSelect>
              </Field>
              <Field label={t('Column')}>
                <NativeSelect name="status" value={current} onChange={(e) => setStatus(e.target.value as TaskStatus)} className="w-full">
                  {columns.map((c) => (
                    <NativeSelectOption key={c.status} value={c.status}>
                      {t(c.name)}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </Field>
            </div>
            {current === 'waiting' && (
              <Field label={t('Waiting for what, or whom')}>
                <Input name="waiting_for" defaultValue={task.waiting_for} required />
              </Field>
            )}
            {(current === 'done' || task.result) && (
              <Field label={t('Result')} hint={t('What came of it: a short text, or the path of a file.')}>
                <Textarea name="result" defaultValue={task.result} rows={2} />
              </Field>
            )}
            <div className="flex items-center justify-between gap-2">
              <p className="text-xs text-muted-foreground">
                <T
                  text="Asked by {who} on {date}"
                  vars={{ date: new Date(task.created_at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) }}
                  nodes={{ who: <Who handle={task.requester} size={14} /> }}
                />
              </p>
              <Button type="submit" disabled={save.isPending}>
                {t('Save')}
              </Button>
            </div>
          </form>

          {!!questions.data?.length && (
            <section className="grid gap-1 border-t pt-4">
              <h3 className="label-caps mb-1 text-muted-foreground">{t('Questions about it')}</h3>
              {questions.data.map((q) => (
                <Link key={q.id} to={'/questions?id=' + q.id} className="flex min-w-0 items-center gap-2 py-1 text-sm hover:underline">
                  <span className="mono shrink-0 text-xs text-muted-foreground">Q-{q.id}</span>
                  <span className={cn('min-w-0 flex-1 truncate', q.status !== 'waiting' && 'text-muted-foreground')}>{q.title}</span>
                  {q.status === 'waiting' && <Who handle={q.waiting_for} size={14} className="shrink-0 text-xs text-ocre" />}
                </Link>
              ))}
            </section>
          )}

          <section className="grid gap-3 border-t pt-4">
            <h3 className="label-caps text-muted-foreground">{t('What was said')}</h3>
            {whole.data?.notes.length === 0 && <p className="text-sm text-muted-foreground">{t('Nothing yet.')}</p>}
            {whole.data?.notes.map((n) => (
              <div key={n.id} className="grid gap-1 text-sm">
                <span className="flex items-center gap-2 text-xs text-muted-foreground">
                  <Who handle={n.author} size={14} />
                  {new Date(n.created_at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' })}
                </span>
                <p className="break-words whitespace-pre-wrap">{n.text}</p>
              </div>
            ))}
            <form
              className="flex gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                const form = e.currentTarget
                const text = String(new FormData(form).get('text') ?? '').trim()
                if (text) note.mutate(text, { onSuccess: () => form.reset() })
              }}
            >
              <Input name="text" placeholder={t('Say something about the task')} aria-label={t('Say something about the task')} />
              <Button type="submit" variant="outline" disabled={note.isPending}>
                {t('Say')}
              </Button>
            </form>
          </section>

          <div className="mt-2 flex justify-end border-t pt-3">
            <IconButton
              label={t('Delete the task')}
              icon={Trash2}
              danger
              disabled={remove.isPending}
              onClick={() => ask(t("Delete the task T-{id}? It can't be undone.", { id })).then((yes) => yes && remove.mutate())}
            />
          </div>
        </>
      )}
    </Modal>
  )
}
