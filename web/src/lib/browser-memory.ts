import { useQuery } from '@tanstack/react-query'
import { api, type BrowserMemory } from '@/lib/api'
import { locale } from '@/lib/i18n'

export function megabytes(bytes: number) {
  return bytes >= 1 << 30
    ? (bytes / (1 << 30)).toLocaleString(locale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 }) + ' GB'
    : Math.round(bytes / (1 << 20)) + ' MB'
}

// useMemory is how much memory the browsers used in the last hours. The
// samples come every two minutes, so asking more often shows nothing new.
export function useMemory(hours: number) {
  return useQuery({
    queryKey: ['browser-memory', hours],
    queryFn: () => api<BrowserMemory>('GET', '/browser-memory?hours=' + hours),
    refetchInterval: 120_000,
  })
}
