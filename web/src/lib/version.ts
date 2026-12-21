import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'

export type Version = { version: string; checking: boolean; outdated: boolean; latest: { version: string; url: string } }

// useVersion is the version of this Nexus, and whether a newer one was
// released.
export function useVersion() {
  return useQuery({
    queryKey: ['version'],
    queryFn: () => api<Version>('GET', '/version'),
    staleTime: 60 * 60_000,
    refetchInterval: 60 * 60_000,
  })
}
