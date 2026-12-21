import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { Mark } from '@/components/brand'
import { Empty, PageTitle } from '@/components/form'
import { TurnControls, TurnLine } from '@/components/turn'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { type Agent, agentBody, api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { BrowserList } from '@/pages/browsers'
import { EnvironmentList } from '@/pages/environments'
import { PhoneList } from '@/pages/phones'

// The control is all that works in Nexus, in one place: the agents, the
// environments, the browsers and the phones, each with how it is and what
// turns it on and off.
export default function Control() {
  return (
    <div className="grid gap-12">
      <section>
        <AgentSwitches />
      </section>
      <section>
        <EnvironmentList />
      </section>
      <section>
        <BrowserList />
      </section>
      <section>
        <PhoneList />
      </section>
    </div>
  )
}

function AgentSwitches() {
  const client = useQueryClient()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const enable = useMutation({
    mutationFn: ({ a, enabled }: { a: Agent; enabled: boolean }) => api('PUT', '/agents/' + a.slug, agentBody(a, { enabled })),
    onSettled: () => client.invalidateQueries({ queryKey: ['agents'] }),
  })
  return (
    <>
      <PageTitle title={t('Agents')}>
        <Button variant="outline" asChild>
          <Link to="/agents">{t('Create and change')}</Link>
        </Button>
      </PageTitle>
      {agents.data?.length ? (
        <ul className="glass-list">
          {agents.data.map((a) => (
            <li key={a.slug} className="flex items-center gap-3 py-2.5">
              <Link to={'/agents/' + a.slug} className="group flex min-w-0 flex-1 items-center gap-3">
                <Mark name={a.slug} size={32} />
                <span className="grid min-w-0">
                  <span className="truncate font-medium group-hover:underline">{a.name}</span>
                  <TurnLine agent={a} />
                </span>
              </Link>
              <TurnControls agent={a} />
              <Switch aria-label={a.name} checked={a.enabled} disabled={enable.isPending} onCheckedChange={(enabled) => enable.mutate({ a, enabled })} />
            </li>
          ))}
        </ul>
      ) : (
        agents.isSuccess && <Empty>{t('No agents yet.')}</Empty>
      )}
    </>
  )
}
