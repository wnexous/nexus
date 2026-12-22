import { useQuery, useQueryClient } from '@tanstack/react-query'
import { type Agent, api, type Browser, type Browsers, type QuestionLine, type User } from '@/lib/api'
import { useApprovals } from '@/lib/approvals'
import { turnState, useNow } from '@/lib/turns'

// What waits for someone, in one place: questions, what agents asked to do,
// the browsers where one asked for help, and the agents that stopped.

export const useQuestions = () => useQuery({ queryKey: ['questions'], queryFn: () => api<QuestionLine[]>('GET', '/questions') })

export function useWaiting() {
  const me = useQueryClient().getQueryData<User | null>(['me'])?.handle ?? ''
  const questions = useQuestions()
  const approvals = useApprovals()
  const browsers = useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers') })
  const now = useNow(30_000)
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const stopped = (agents.data ?? []).filter((a) => turnState(a, now).needsYou)
  const open = (questions.data ?? []).filter((q) => q.status === 'waiting')
  const mine = open.filter((q) => q.waiting_for === me)
  const asked = (approvals.data ?? []).filter((a) => a.status === 'waiting')
  const stuck = (browsers.data?.browsers ?? []).filter((b): b is Browser & { request: NonNullable<Browser['request']> } => !!b.request)
  return {
    me,
    loaded: questions.isSuccess,
    mine,
    others: open.filter((q) => q.waiting_for !== me),
    closed: (questions.data ?? []).filter((q) => q.status !== 'waiting'),
    approvals: asked,
    browsers: stuck,
    agents: agents.data ?? [],
    stopped,
    // What waits for me. One that waits for its provider goes on by itself.
    count: mine.length + asked.length + stuck.length + stopped.filter((a) => a.turn?.status !== 'waiting').length,
  }
}
