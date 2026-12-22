import { useQuery } from '@tanstack/react-query'
import { CircleHelp, FileText, List, SquareKanban } from 'lucide-react'
import { useNavigate } from 'react-router'
import { Mark } from '@/components/brand'
import { Source } from '@/components/event'
import type { Group, Thing } from '@/components/search'
import { api, type Event, memoryOf, type QuestionLine, type Task } from '@/lib/api'
import { preview } from '@/lib/attachments'
import { locale, t } from '@/lib/i18n'
import { openWindow } from '@/lib/places'
import { useProfiles } from '@/lib/profiles'
import { around, sayingIn, useLate, wordsOf } from '@/lib/words'

const least = 3 // letters: less finds almost everything
const most = 5 // of each kind

type Found = { results: { path: string; title: string; text: string; lines: string }[] }

// useSaid is what was said in the events, and is written in the tasks,
// the questions and the files, with the words of find: each kind comes when it is ready.
export function useSaid(find: string): { groups: Group[]; searching: boolean } {
  const typed = find.trim()
  const asked = useLate(typed)
  const enabled = asked.length >= least
  const ask = <T,>(kind: string, path: string) => ({
    queryKey: ['said', kind, asked],
    queryFn: () => api<T>('GET', path + new URLSearchParams({ q: asked, limit: String(most) })),
    enabled,
    staleTime: 30_000,
    retry: false,
    meta: { quiet: true }, // what can't be searched is just not there
  })
  const events = useQuery(ask<Event[]>('events', '/events?'))
  const tasks = useQuery(ask<Task[]>('tasks', '/tasks?'))
  const questions = useQuery(ask<QuestionLine[]>('questions', '/questions?'))
  const files = useQuery(ask<Found>('files', '/search?'))
  const profiles = useProfiles()
  const navigate = useNavigate()
  if (typed.length < least) return { groups: [], searching: false }
  if (typed !== asked) return { groups: [], searching: true }

  const words = wordsOf(asked)
  const text = (said: string) =>
    around(said, words).map((piece, i) =>
      piece.found ? (
        <mark key={i} className="bg-transparent font-medium text-paper">
          {piece.text}
        </mark>
      ) : (
        piece.text
      ),
    )
  const nameOf = (handle: string) => profiles.data?.find((p) => p.handle === handle)?.name ?? handle
  const who = (e: Event) => (e.source === 'user' ? (e.person ? nameOf(e.person) : t('user')) : nameOf(e.source.replace(/^[^:]*:/, '')))
  const handleOf = (e: Event) => (e.source === 'user' ? e.person : e.source.startsWith('agent:') ? e.source.slice(6) : '')
  const when = (at: string) => new Date(at).toLocaleString(locale(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })

  const said = (events.data ?? []).map(
    (e): Thing => ({
      key: 'event-' + e.id,
      name: `${who(e)} · ${e.event_type}`,
      face: handleOf(e) ? <Mark name={handleOf(e)} size={20} /> : (
        <span className="-m-2 grid size-9 place-items-center">
          <Source source={e.source} bare />
        </span>
      ),
      note: when(e.created_at),
      text: text(sayingIn(e.context, words) ?? preview(e.context)),
      go: () => openWindow('/events?' + new URLSearchParams({ q: asked, id: e.id })),
    }),
  )
  if (said.length === most) {
    said.push({ key: 'events-all', name: t('All that say it'), face: <List className="size-4" />, go: () => openWindow('/events?' + new URLSearchParams({ q: asked })) })
  }
  return {
    searching: events.isFetching || tasks.isFetching || questions.isFetching || files.isFetching,
    groups: [
      { name: t('Conversations'), things: said },
      {
        name: t('Tasks'),
        things: (tasks.data ?? []).slice(0, most).map((task) => ({
          key: 'task-' + task.id,
          name: task.title,
          face: <SquareKanban className="size-4" />,
          note: `T-${task.id} · ${nameOf(task.owner)}`,
          text: text([task.body, task.result].filter(Boolean).join(' · ')),
          go: () => openWindow('/tasks?id=' + task.id),
        })),
      },
      {
        name: t('Questions'),
        things: (questions.data ?? []).slice(0, most).map((q) => ({
          key: 'question-' + q.id,
          name: q.title,
          face: <CircleHelp className="size-4" />,
          note: `Q-${q.id} · ${nameOf(q.asker)}`,
          text: text(q.last_text),
          go: () => openWindow('/questions?id=' + q.id),
        })),
      },
      {
        name: t('Files'),
        things: (files.data?.results ?? []).map((f, i) => {
          const memory = memoryOf(f.path)
          const place = new URLSearchParams({ ...(memory && { m: memory }), dir: f.path.slice(0, f.path.lastIndexOf('/') + 1), file: f.path })
          return {
            key: `file-${i}-${f.path}`,
            name: f.path,
            face: <FileText className="size-4" />,
            text: text(f.text),
            go: () => (memory ? navigate('/memories?' + place) : openWindow('/files?' + place)), // memories are in the settings
          }
        }),
      },
    ],
  }
}
