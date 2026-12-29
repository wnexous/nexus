import { useSyncExternalStore } from 'react'
import { api } from '@/lib/api'
import { locale, t } from '@/lib/i18n'

// Files of any size go to Arquivos in parts: what is before Nexus may refuse
// a long body, as Cloudflare does from 100 MB on, and a part that fails is
// sent again alone, even over a restart of Nexus.

export const maxUpload = 5 * 2 ** 30 // like the server
const whole = 16 * 2 ** 20 // up to this, a file goes in one request
const together = 3 // parts sent at once
const waits = [1, 2, 4, 8, 15, 30, 30] // seconds before each new try

// fileSize is how much a file has, to read.
export function fileSize(bytes: number) {
  const units: [number, string][] = [[1e9, 'GB'], [1e6, 'MB'], [1e3, 'KB']]
  const [n, unit] = units.find(([n]) => bytes >= n) ?? [1, 'B']
  return `${(bytes / n).toLocaleString(locale(), { maximumFractionDigits: 1 })} ${unit}`
}

export type Upload = { id: string; name: string; sent: number; size: number; cancel: () => void }

// Cancelled is what an upload ends with when a person gave it up.
export class Cancelled extends Error {}

let list: Upload[] = []
const watchers = new Set<() => void>()
function change(next: Upload[]) {
  if (list.length === 0 && next.length > 0) window.addEventListener('beforeunload', hold)
  if (next.length === 0) window.removeEventListener('beforeunload', hold)
  list = next
  for (const watch of watchers) watch()
}
const hold = (e: BeforeUnloadEvent) => e.preventDefault()

// useUploads are the files on their way, of this page.
export const useUploads = () =>
  useSyncExternalStore(
    (changed) => {
      watchers.add(changed)
      return () => watchers.delete(changed)
    },
    () => list,
  )

export const cancelUpload = (id: string) => list.find((u) => u.id === id)?.cancel()

const address = (path: string) => '/api/uploads/' + path.split('/').map(encodeURIComponent).join('/')

class Refused extends Error {
  status: number // 0 if there was no answer
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

// put sends a body, telling how much of it went, which fetch doesn't.
function put(url: string, body: Blob, signal: AbortSignal, went: (bytes: number) => void) {
  return new Promise<void>((done, fail) => {
    if (signal.aborted) return fail(new Cancelled())
    const x = new XMLHttpRequest()
    const stop = () => x.abort()
    signal.addEventListener('abort', stop)
    x.upload.onprogress = (e) => went(e.loaded)
    x.onloadend = () => {
      signal.removeEventListener('abort', stop)
      if (x.status >= 200 && x.status < 300) return done()
      if (signal.aborted) return fail(new Cancelled())
      let why = x.status ? t('Error {status}', { status: x.status }) : t('no connection to Nexus')
      try {
        why = (JSON.parse(x.responseText) as { error: string }).error || why
      } catch {
        // not of Nexus: the status says it
      }
      fail(new Refused(x.status, why))
    }
    x.open('PUT', url)
    x.send(body)
  })
}

const pause = (seconds: number, signal: AbortSignal) =>
  new Promise<void>((done, fail) => {
    const stop = () => {
      clearTimeout(timer)
      fail(new Cancelled())
    }
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', stop)
      done()
    }, seconds * 1000)
    signal.addEventListener('abort', stop, { once: true })
  })

// insist tries again what failed on the way, and not what Nexus refused.
async function insist(signal: AbortSignal, job: () => Promise<void>) {
  for (let n = 0; ; n++) {
    try {
      return await job()
    } catch (e) {
      const passing = e instanceof Refused && (e.status === 0 || e.status === 429 || e.status >= 500)
      if (!passing || n >= waits.length) throw e
      await pause(waits[n], signal)
    }
  }
}

// upload keeps a file at a path, replacing the one there. While it goes it is
// in useUploads, under id.
export async function upload(path: string, file: Blob, { id = crypto.randomUUID() as string, name }: { id?: string; name: string }) {
  if (file.size > maxUpload) throw new Error(t('{name} is over 5 GB, the most a file can have', { name }))
  const stop = new AbortController()
  const { signal } = stop
  change([...list, { id, name, sent: 0, size: file.size, cancel: () => stop.abort() }])
  const parts = new Map<number, number>() // how much of each went
  const went = (part: number, bytes: number) => {
    parts.set(part, bytes)
    const sent = Math.min(file.size, [...parts.values()].reduce((a, b) => a + b, 0))
    change(list.map((u) => (u.id === id ? { ...u, sent } : u)))
  }
  const url = address(path)
  try {
    if (file.size <= whole) return await insist(signal, () => put(url, file, signal, (n) => went(1, n)))
    await inParts(url, path, file, signal, went, () => stop.abort())
  } finally {
    change(list.filter((u) => u.id !== id))
  }
}

async function inParts(url: string, path: string, file: Blob, signal: AbortSignal, went: (part: number, bytes: number) => void, stop: () => void) {
  const route = url.slice('/api'.length)
  const begun = await api<{ upload: string; part_size: number }>('POST', route, { size: file.size })
  const query = (part?: number) => '?' + new URLSearchParams({ upload: begun.upload, ...(part ? { part: String(part) } : {}) })
  const count = Math.ceil(file.size / begun.part_size)
  let next = 1
  const worker = async () => {
    while (next <= count) {
      const part = next++
      const bytes = file.slice((part - 1) * begun.part_size, part * begun.part_size)
      await insist(signal, () => put(url + query(part), bytes, signal, (n) => went(part, n)))
      went(part, bytes.size)
    }
  }
  try {
    await Promise.all(Array.from({ length: together }, worker))
    let lost = false
    await insist(signal, async () => {
      const answer = await fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ upload: begun.upload, size: file.size }),
        signal,
      }).catch(() => null)
      if (signal.aborted) throw new Cancelled()
      if (answer?.ok) return
      // An answer that was lost: the file may have been made then.
      if (lost && answer?.status === 404 && (await made(path, file.size))) return
      lost = true
      const why = await answer?.json().then(
        (e: { error: string }) => e.error,
        () => '',
      )
      throw new Refused(answer?.status ?? 0, why || (answer ? t('Error {status}', { status: answer.status }) : t('no connection to Nexus')))
    })
  } catch (e) {
    stop() // the other parts too
    fetch(url + query(), { method: 'DELETE' }).catch(() => {}) // or it goes by itself, a day later
    throw e
  }
}

async function made(path: string, size: number) {
  const answer = await fetch('/api/files/' + path.split('/').map(encodeURIComponent).join('/') + '?raw', { method: 'HEAD' }).catch(() => null)
  return !!answer?.ok && Number(answer.headers.get('Content-Length')) === size
}
