import { useQuery } from '@tanstack/react-query'
import { Globe, type LucideIcon, Server, Smartphone } from 'lucide-react'
import type { ReactNode } from 'react'
import { Mark } from '@/components/brand'
import { type Agent, api, type Browsers, type Environment, type Phones } from '@/lib/api'
import { t } from '@/lib/i18n'

// useThings tells the name and the picture of what a window shows, by its
// address: a page of Nexus, or an agent, a browser, a phone or an environment.
export function useThings(pages: { path: string; name: string; icon: LucideIcon }[]) {
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') }).data
  const browsers = useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers') }).data
  const phones = useQuery({ queryKey: ['phones'], queryFn: () => api<Phones>('GET', '/phones') }).data
  const environments = useQuery({ queryKey: ['environments'], queryFn: () => api<Environment[]>('GET', '/environments') }).data
  const partsOf = (path: string) => path.split(/[?#]/)[0].split('/').slice(1)
  const pageOf = (first: string) => pages.find((p) => p.path === '/' + first)
  const nameOf = (path: string): string => {
    const [first, slug] = partsOf(path)
    const of = (list: { slug: string; name: string }[] | undefined) => list?.find((x) => x.slug === slug)?.name ?? slug
    if (slug && first === 'agents') return of(agents)
    if (slug && first === 'browsers') return of(browsers?.browsers)
    if (slug && first === 'phones') return of(phones?.phones)
    if (slug && first === 'environments') return of(environments)
    const page = pageOf(first)
    return page ? t(page.name) : path
  }
  const faceOf = (path: string, size = 18): ReactNode => {
    const [first, slug] = partsOf(path)
    if (slug && first === 'agents') return <Mark name={slug} size={size} />
    const kinds: Record<string, LucideIcon> = { browsers: Globe, phones: Smartphone, environments: Server }
    const Icon = pageOf(first)?.icon ?? kinds[first]
    return Icon && <Icon className="size-4" />
  }
  return { nameOf, faceOf }
}
