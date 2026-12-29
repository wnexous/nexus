import { FileText, Mic, Square, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { toast } from 'sonner'
import { IconButton } from '@/components/icon-button'
import { Picture } from '@/components/viewer'
import { type Pending, pending, type Sent, typeOf } from '@/lib/attachments'
import { t } from '@/lib/i18n'
import { rawURL, saveFile } from '@/lib/viewer'
import { fileSize, type Upload, useUploads } from '@/lib/uploads'
import { cn } from '@/lib/utils'

// How the chat shows files: in a message, waiting to be sent, and while a
// voice message is recorded. See lib/attachments.

// Attachment shows a file of a message: a picture, a player or a link.
export function Attachment({ file }: { file: Sent }) {
  const type = file.file_type || typeOf(file.file)
  const url = rawURL(file.file)
  const name = file.name || file.file.split('/').pop()
  if (type.startsWith('image/'))
    return (
      <Picture file={file.file} name={name}>
        <img src={url} alt={name} loading="lazy" className="max-h-56 max-w-full rounded-2xl border border-[var(--glass-border)] object-contain" />
      </Picture>
    )
  if (type.startsWith('audio/'))
    return (
      <div className="grid gap-1">
        <audio controls preload="none" src={url} className="h-9 w-64 max-w-full" />
        {file.transcript && <p className="text-xs whitespace-pre-wrap text-paper-dim">“{file.transcript}”</p>}
        {file.transcript_error && <p className="text-xs text-muted-foreground">{t('Not transcribed: {why}', { why: file.transcript_error })}</p>}
      </div>
    )
  if (type.startsWith('video/')) return <video controls preload="metadata" src={url} className="max-h-56 max-w-full rounded-2xl" />
  const look = 'inline-flex max-w-full items-center gap-2 rounded-2xl border border-[var(--glass-border)] bg-ink-2 px-3 py-2 text-sm text-paper-dim hover:text-paper'
  const inside = (
    <>
      <FileText className="size-4 shrink-0" />
      <span className="truncate">{name}</span>
      {file.file_size ? <span className="shrink-0 text-xs text-muted-foreground">{fileSize(file.file_size)}</span> : null}
    </>
  )
  // Text is read in Files; what Nexus doesn't show is saved.
  if (file.file.startsWith('files/') && isText(file.file, type) && (file.file_size ?? 0) <= 100_000) {
    const dir = file.file.slice(0, file.file.lastIndexOf('/') + 1)
    return (
      <Link to={'/files?' + new URLSearchParams({ dir, file: file.file })} className={look}>
        {inside}
      </Link>
    )
  }
  return (
    <button type="button" title={t('Download')} onClick={() => saveFile({ file: file.file, name })} className={look}>
      {inside}
    </button>
  )
}

const isText = (path: string, type: string) => type.startsWith('text/') || /\.(md|txt|csv|json|log|ya?ml|toml|xml|html?|css|jsx?|tsx?|py|go|sh|sql)$/i.test(path)

const clock = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`

// Went is how much of a file went, once it goes.
function Went({ upload }: { upload?: Upload }) {
  if (!upload) return null
  return <span className="shrink-0 tabular-nums text-paper-dim">{Math.floor((100 * upload.sent) / upload.size)}%</span>
}

// Chips are the files waiting to go, each with a way out.
export function Chips({ list, onRemove }: { list: Pending[]; onRemove: (id: string) => void }) {
  const uploads = useUploads()
  if (list.length === 0) return null
  return (
    <ul data-unsent className="flex flex-wrap gap-1.5" aria-label={t('Files to send')}>
      {list.map((p) => (
        <li key={p.id} className="flex h-10 max-w-[13rem] items-center gap-2 rounded-xl border border-[var(--glass-border)] bg-ink-2 pr-1 pl-1.5 text-xs">
          {p.type.startsWith('image/') ? (
            <img src={p.preview} alt="" className="size-7 shrink-0 rounded-md object-cover" />
          ) : p.type.startsWith('audio/') ? (
            <Mic className="size-4 shrink-0 text-paper-dim" />
          ) : (
            <FileText className="size-4 shrink-0 text-paper-dim" />
          )}
          <span className="min-w-0 flex-1 truncate">{p.seconds !== undefined ? t('Voice message {time}', { time: clock(p.seconds) }) : p.name}</span>
          <Went upload={uploads.find((u) => u.id === p.id)} />
          <IconButton label={t('Remove {name}', { name: p.name })} icon={X} className="size-7" onClick={() => onRemove(p.id)} />
        </li>
      ))}
    </ul>
  )
}

// Recorder records a voice message: pressed, it records, and pressed again it
// stops and hands it over. Where the browser can't record, it isn't there.
export function Recorder({ onDone }: { onDone: (p: Pending) => void }) {
  const [since, setSince] = useState<number | null>(null)
  const [now, setNow] = useState(0)
  const recorder = useRef<MediaRecorder | null>(null)
  useEffect(() => {
    if (since === null) return
    const tick = window.setInterval(() => setNow(Date.now()), 250)
    return () => window.clearInterval(tick)
  }, [since])
  useEffect(() => () => recorder.current?.stream.getTracks().forEach((track) => track.stop()), [])
  if (typeof MediaRecorder === 'undefined' || !navigator.mediaDevices?.getUserMedia) return null
  const start = async () => {
    let stream: MediaStream
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: true })
    } catch {
      toast.error(t("The browser didn't let the page use the microphone"))
      return
    }
    const type = ['audio/webm;codecs=opus', 'audio/ogg;codecs=opus', 'audio/mp4'].find((m) => MediaRecorder.isTypeSupported(m)) ?? ''
    const r = new MediaRecorder(stream, type ? { mimeType: type } : undefined)
    const parts: Blob[] = []
    const began = Date.now()
    r.ondataavailable = (e) => e.data.size > 0 && parts.push(e.data)
    r.onstop = () => {
      stream.getTracks().forEach((track) => track.stop())
      const mime = (r.mimeType || 'audio/webm').split(';')[0]
      const ext = mime === 'audio/mp4' ? 'm4a' : mime.split('/')[1]
      const p = pending(new Blob(parts, { type: mime }), `voz-${new Date().toLocaleTimeString('sv-SE').replaceAll(':', '')}.${ext}`, (Date.now() - began) / 1000)
      if (p) onDone(p)
      setSince(null)
    }
    r.start()
    recorder.current = r
    setSince(began)
    setNow(began)
  }
  if (since === null) return <IconButton label={t('Record a voice message')} icon={Mic} onClick={start} />
  return (
    <button
      type="button"
      onClick={() => recorder.current?.stop()}
      aria-label={t('Stop recording')}
      className={cn('inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full bg-tijolo px-2.5 text-xs font-medium text-ink-0 tabular-nums')}
    >
      <Square className="size-3 fill-current" />
      {clock((now - since) / 1000)}
    </button>
  )
}
