import { useMutation, useQueryClient } from '@tanstack/react-query'
import { memoryName } from '@/components/memory-card'
import { type Agent, agentBody, type AgentMemory, api, type Browser, type Engine, type EngineKind, type Environment, type MemoryCard, type Provider } from '@/lib/api'
import { t } from '@/lib/i18n'

// What a cable on the map means: which two things can be connected, in what
// ways, and how a cable comes off. The map's page asks, and runs them.

// What the map connects: the things, as the page has them.
export type LinkData = {
  agents: Agent[]
  engines: Engine[]
  providers: Provider[]
  environments: Environment[]
  memories: MemoryCard[]
  browsers: Browser[]
  engineKinds: EngineKind[]
}

// A way to connect two things: what it does, what it changes besides, and
// how it is done.
export type Choice = { key: string; label: string; note?: string; run: () => Promise<unknown> }

const split = (id: string) => {
  const at = id.indexOf(':')
  return [id.slice(0, at), id.slice(at + 1)] as const
}

// The two ends of a pair, by their kinds: the agent first, then the engine,
// so that a pair is the same whichever end the cable came from.
const order = ['agent', 'engine', 'provider', 'memory', 'browser', 'env']
function ends(a: string, b: string) {
  const [x, y] = [split(a), split(b)].sort((p, q) => order.indexOf(p[0]) - order.indexOf(q[0]))
  return { pair: `${x[0]}+${y[0]}`, one: x[1], two: y[1] }
}

function environmentBody(e: Environment, changes: Partial<Environment>) {
  const { name, enabled, config, agents, all_agents } = { ...e, ...changes }
  return { name, enabled, config, agents, all_agents, secret: '' }
}

function browserBody(b: Browser, changes: Partial<Browser>) {
  const { name, description, agents, all_agents, idle_minutes, keep_open, notifications, enabled } = { ...b, ...changes }
  return { name, description, agents, all_agents, idle_minutes, keep_open, notifications, enabled }
}

// An agent's memories change whole: read them, change, write them back.
async function replug(agent: string, change: (cards: AgentMemory['cards']) => AgentMemory['cards']) {
  const now = await api<AgentMemory>('GET', `/agents/${agent}/memory`)
  return api<AgentMemory>('PUT', `/agents/${agent}/cards`, { cards: change(now.cards) })
}

// choices are the ways two things on the map can be connected that they are
// not yet; none if they can't be.
export function choices(from: string, to: string, d: LinkData): Choice[] {
  if (from === to) return []
  const { pair, one, two } = ends(from, to)
  const agent = d.agents.find((a) => a.slug === one)
  switch (pair) {
    case 'agent+engine': {
      const e = d.engines.find((x) => x.slug === two)
      if (!agent || !e || agent.engine_slug === e.slug) return []
      const was = d.engines.find((x) => x.slug === agent.engine_slug)
      return [
        {
          key: 'engine',
          label: t('{agent} thinks with {engine}', { agent: agent.name, engine: e.name }),
          note: was ? t('Instead of {old}. It counts from its next turn.', { old: was.name }) : undefined,
          run: () => api('PUT', `/agents/${agent.slug}`, agentBody(agent, { engine_slug: e.slug })),
        },
      ]
    }
    case 'engine+provider': {
      const e = d.engines.find((x) => x.slug === one)
      const p = d.providers.find((x) => x.slug === two)
      if (!e || !p || e.provider_slug === p.slug) return []
      // Only a provider that its kind of engine runs on.
      if (!d.engineKinds.find((k) => k.kind === e.kind)?.providers.includes(p.kind)) return []
      const was = d.providers.find((x) => x.slug === e.provider_slug)
      return [
        {
          key: 'provider',
          label: t('{engine} runs on {provider}', { engine: e.name, provider: p.name }),
          note: was
            ? t('Instead of {old}. The model stays {model}: the provider must have it.', { old: was.name, model: e.model })
            : t('The model stays {model}: the provider must have it.', { model: e.model }),
          run: () =>
            api('PUT', `/engines/${e.slug}`, {
              name: e.name,
              provider_slug: p.slug,
              model: e.model,
              effort: e.effort,
              summary_at: e.summary_at,
              instructions: e.instructions,
            }),
        },
      ]
    }
    case 'agent+memory': {
      const m = d.memories.find((x) => x.folder === two)
      if (!agent || !m || m.plugged.some((p) => p.agent === agent.slug)) return []
      const plug = (writable: boolean) => () => replug(agent.slug, (cards) => [...cards, { folder: m.folder, writable }])
      const vars = { memory: memoryName(m), agent: agent.name }
      return [
        { key: 'read', label: t('Plug {memory} into {agent}, to read only', vars), run: plug(false) },
        { key: 'write', label: t('Plug {memory} into {agent}, to read and write', vars), run: plug(true) },
      ]
    }
    case 'agent+browser': {
      const b = d.browsers.find((x) => x.slug === two)
      if (!agent || !b || b.all_agents || b.agents.includes(agent.slug)) return []
      return [
        {
          key: 'browser',
          label: t('{agent} can use the browser {browser}', { agent: agent.name, browser: b.name }),
          run: () => api('PUT', `/browsers/${b.slug}`, browserBody(b, { agents: [...b.agents, agent.slug] })),
        },
      ]
    }
    case 'agent+env': {
      const e = d.environments.find((x) => x.slug === two)
      if (!agent || !e) return []
      const out: Choice[] = []
      const home = agent.environment_slug === e.slug
      if (!home && !e.all_agents && !e.agents.includes(agent.slug))
        out.push({
          key: 'use',
          label: t('{agent} can use {environment}, without working in it', { agent: agent.name, environment: e.name }),
          run: () => api('PUT', `/environments/${e.slug}`, environmentBody(e, { agents: [...e.agents, agent.slug] })),
        })
      if (!home) {
        const was = d.environments.find((x) => x.slug === agent.environment_slug)
        out.push({
          key: 'home',
          label: t('{agent} works in {environment}', { agent: agent.name, environment: e.name }),
          note: (was ? t('Instead of {old}.', { old: was.name }) + ' ' : '') + t('Its commands start in the home folder there.'),
          run: () => api('PUT', `/agents/${agent.slug}`, agentBody(agent, { environment_slug: e.slug, workdir: '' })),
        })
      }
      return out
    }
  }
  return []
}

// cut is how a cable comes off: what it does, and what follows (warn), or why
// it can't.
export function cut(a: string, b: string, d: LinkData): { run: () => Promise<unknown>; warn?: string } | { why: string } | null {
  const { pair, one, two } = ends(a, b)
  const agent = d.agents.find((x) => x.slug === one)
  switch (pair) {
    case 'agent+engine':
      return agent
        ? {
            run: () => api('PUT', `/agents/${agent.slug}`, agentBody(agent, { engine_slug: '' })),
            warn: t('{agent} is left without an engine: it waits, with what comes for it, until it is plugged into one.', { agent: agent.name }),
          }
        : null
    case 'engine+provider': {
      const e = d.engines.find((x) => x.slug === one)
      if (!e) return null
      return {
        run: () =>
          api('PUT', `/engines/${e.slug}`, {
            name: e.name,
            provider_slug: '',
            model: e.model,
            effort: e.effort,
            summary_at: e.summary_at,
            instructions: e.instructions,
          }),
        warn: t('{engine} is left without a provider: its agents wait, with what comes for them, until it is plugged into one.', { engine: e.name }),
      }
    }
    case 'agent+memory':
      return agent ? { run: () => replug(agent.slug, (cards) => cards.filter((c) => c.folder !== two)) } : null
    case 'agent+browser': {
      const br = d.browsers.find((x) => x.slug === two)
      if (!agent || !br) return null
      if (br.all_agents) return { why: t('The browser is for all agents. To choose who, turn that off on the browser.') }
      return { run: () => api('PUT', `/browsers/${br.slug}`, browserBody(br, { agents: br.agents.filter((s) => s !== agent.slug) })) }
    }
    case 'agent+env': {
      const e = d.environments.find((x) => x.slug === two)
      if (!agent || !e) return null
      if (e.all_agents) return { why: t('The environment is open to all agents. To choose who, turn that off on the environment.') }
      return { run: () => api('PUT', `/environments/${e.slug}`, environmentBody(e, { agents: e.agents.filter((s) => s !== agent.slug) })) }
    }
  }
  return null
}

// useLinks runs a change of connections, and has the map drawn again after.
export function useLinks() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (run: () => Promise<unknown>) => run(),
    onSuccess: () => {
      for (const key of ['agents', 'engines', 'providers', 'environments', 'memories', 'browsers', 'memory']) client.invalidateQueries({ queryKey: [key] })
    },
  })
}

