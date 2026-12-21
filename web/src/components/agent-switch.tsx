import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Switch } from '@/components/ui/switch'
import { type Agent, agentBody, api } from '@/lib/api'

// AgentSwitch turns an agent on and off: off, it takes no events.
export function AgentSwitch({ agent }: { agent: Agent }) {
  const client = useQueryClient()
  const enable = useMutation({
    mutationFn: (enabled: boolean) => api('PUT', '/agents/' + agent.slug, agentBody(agent, { enabled })),
    onSettled: () => client.invalidateQueries({ queryKey: ['agents'] }),
  })
  return <Switch className="ml-2" aria-label={agent.name} checked={agent.enabled} disabled={enable.isPending} onCheckedChange={(on) => enable.mutate(on)} />
}
