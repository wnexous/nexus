import { useQuery } from '@tanstack/react-query'
import { api, type Profile } from '@/lib/api'

// useProfiles has every profile: the people's and the agents'.
export function useProfiles() {
  return useQuery({ queryKey: ['profiles'], queryFn: () => api<Profile[]>('GET', '/profiles') })
}
