import { useQuery } from '@tanstack/react-query'
import { api, type Approval } from '@/lib/api'

// useApprovals are what agents asked that waits for a person, and the
// latest decided.
export function useApprovals() {
  return useQuery({ queryKey: ['approvals'], queryFn: () => api<Approval[]>('GET', '/approvals') })
}
