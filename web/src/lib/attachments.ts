import { toast } from 'sonner'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'

// What the chat sends besides text: files of any kind, kept in Arquivos
// first, under files/chat/<date>/, and named in the event, for the agents to
// look at with their fs tools. A voice message goes with what it says.

export const maxUpload = 20 << 20 // what /api/uploads takes

// Pending is a file chosen, pasted, dropped or recorded, not sent yet.
export type Pending = { id: string; blob: Blob; name: string; type: string; preview: string; seconds?: number }

// Sent is a file as an event names it: its path in the files, and what
// helps to show it and to use it.
export type Sent = {
  file: string
  name?: string
  file_type?: string
  file_size?: number
  transcript?: string
  transcript_error?: string
  note?: string
}

export function pending(blob: Blob, name: string, seconds?: number): Pending | null {
  if (blob.size > maxUpload) {
    toast.error(t('{name} is over 20 MB, the most a file can have', { name }))
    return null
  }
  const type = blob.type || typeOf(name)
  return { id: crypto.randomUUID(), blob, name, type, preview: URL.createObjectURL(blob), seconds }
}

// typeOf guesses a type by a name's extension, for what came without one.
export function typeOf(name: string) {
  const ext = name.toLowerCase().split('.').pop() ?? ''
  const known: Record<string, string> = {
    png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', webp: 'image/webp', gif: 'image/gif',
    mp3: 'audio/mpeg', ogg: 'audio/ogg', oga: 'audio/ogg', opus: 'audio/ogg', m4a: 'audio/mp4', wav: 'audio/wav', webm: 'audio/webm',
    mp4: 'video/mp4', mov: 'video/quicktime', pdf: 'application/pdf',
  }
  return known[ext] ?? ''
}

const safe = (name: string) =>
  name
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .replace(/[^\w.-]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(-80) || 'arquivo'

// send keeps a pending file in the files, transcribes it if it is audio, and
// answers it as the event names it.
export async function send(p: Pending): Promise<Sent> {
  const day = new Date().toLocaleDateString('sv-SE') // 2026-12-18
  const path = `files/chat/${day}/${crypto.randomUUID().slice(0, 8)}-${safe(p.name)}`
  const response = await fetch('/api/uploads/' + path.split('/').map(encodeURIComponent).join('/'), {
    method: 'PUT',
    body: p.blob,
    headers: p.type ? { 'Content-Type': p.type } : undefined,
  })
  if (!response.ok) {
    const why = await response.json().then(
      (e: { error: string }) => e.error,
      () => t('Error {status}', { status: response.status }),
    )
    throw new Error(t("{name} wasn't sent: {why}", { name: p.name, why }))
  }
  const out: Sent = { file: path, name: p.name, file_type: p.type || undefined, file_size: p.blob.size }
  if (p.type.startsWith('audio/')) {
    try {
      out.transcript = (await api<{ text: string }>('POST', '/transcribe', { path })).text
    } catch (e) {
      out.transcript_error = e instanceof Error ? e.message : String(e)
    }
  } else if (p.type.startsWith('image/') || p.type === 'application/pdf') {
    out.note = 'See it with fs_see, or ask about it with fs_look.'
  }
  return out
}

const known = new Set(['text', 'files', 'file', 'name', 'file_type', 'file_size', 'transcript', 'transcript_error', 'note', 'file_note'])

// message reads an event's content: its text, and the files it names, in
// files (what the chat sends) or file (what arrives by WhatsApp). The text is
// all of it, unless the content is only text and files.
export function message(context: string): { text: string; files: Sent[]; plain?: boolean } {
  let value: unknown
  try {
    value = JSON.parse(context)
  } catch {
    return { text: context, files: [] }
  }
  if (!value || typeof value !== 'object' || Array.isArray(value)) return { text: context, files: [] }
  const o = value as Record<string, unknown>
  const files: Sent[] = []
  if (Array.isArray(o.files)) for (const f of o.files) if (f && typeof f === 'object' && typeof (f as Sent).file === 'string') files.push(f as Sent)
  if (typeof o.file === 'string') files.push({ file: o.file, file_type: o.file_type as string, transcript: o.transcript as string })
  const plain = Object.keys(o).every((k) => known.has(k))
  return { text: plain ? (typeof o.text === 'string' ? o.text : '') : context, files, plain }
}

// preview is an event's content in a line of a list: a message of text and
// files is its text and the names of its files; anything else, as it is.
export function preview(context: string) {
  const m = message(context)
  if (!m.plain || m.files.length === 0) return m.text
  const names = m.files.map((f) => f.name || f.file.split('/').pop()).join(', ')
  return m.text ? `${m.text} · ${names}` : names
}

