import { Fragment, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

// Markdown draws the little of it that agents write in a message: bold, code,
// links, lists, titles and blocks of code. The rest stays as it was written,
// line breaks included. It makes elements, never HTML, so nothing in a
// message can be more than text.
export function Markdown({ text, className }: { text: string; className?: string }) {
  return <div className={cn('grid min-w-0 gap-2 [overflow-wrap:anywhere]', className)}>{blocks(text)}</div>
}

const item = /^(\s*)([-*•]|\d{1,3}[.)])\s+(.*)$/
const title = /^#{1,6}\s+(.*)$/

function blocks(text: string) {
  const out: ReactNode[] = []
  let plain: string[] = []
  let list: { depth: number; mark: string; text: string }[] = []
  const flush = () => {
    if (plain.length) {
      out.push(
        <p key={out.length} className="whitespace-pre-wrap">
          {inline(plain.join('\n'))}
        </p>,
      )
    }
    if (list.length) {
      out.push(
        <ul key={out.length} className="grid list-none gap-1">
          {list.map((x, i) => (
            <li key={i} className="flex gap-2" style={x.depth ? { paddingLeft: `${x.depth}rem` } : undefined}>
              <span className="shrink-0 tabular-nums opacity-60">{x.mark}</span>
              <span className="min-w-0 whitespace-pre-wrap">{inline(x.text)}</span>
            </li>
          ))}
        </ul>,
      )
    }
    plain = []
    list = []
  }
  const lines = text.split('\n')
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (/^\s*```/.test(line)) {
      const end = lines.findIndex((l, j) => j > i && /^\s*```\s*$/.test(l))
      if (end > 0) {
        flush()
        out.push(
          <pre key={out.length} className="overflow-x-auto rounded-xl bg-current/10 px-3 py-2 text-xs whitespace-pre-wrap">
            {lines.slice(i + 1, end).join('\n')}
          </pre>,
        )
        i = end
        continue
      }
    }
    const li = line.match(item)
    const head = line.match(title)
    if (!line.trim()) {
      flush()
    } else if (li) {
      if (plain.length) flush()
      list.push({ depth: Math.min(3, Math.floor(li[1].length / 2)), mark: /\d/.test(li[2]) ? li[2] : '•', text: li[3] })
    } else if (list.length && /^\s{2,}\S/.test(line)) {
      list[list.length - 1].text += '\n' + line.trim() // the item goes on
    } else if (head) {
      flush()
      out.push(
        <p key={out.length} className="font-semibold">
          {inline(head[1])}
        </p>,
      )
    } else {
      if (list.length) flush()
      plain.push(line)
    }
  }
  flush()
  return out
}

const marks = /(`[^`\n]+`)|\*\*(?=\S)([^\n]+?)(?<=\S)\*\*|\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<>"']+)/g

function inline(text: string): ReactNode {
  const out: ReactNode[] = []
  let at = 0
  for (const m of text.matchAll(marks)) {
    if (m.index > at) out.push(text.slice(at, m.index))
    at = m.index + m[0].length
    if (m[1]) out.push(<span className="font-mono text-[0.9em]">{m[1].slice(1, -1)}</span>)
    else if (m[2]) out.push(<strong className="font-semibold">{inline(m[2])}</strong>)
    else {
      // What ends a sentence isn't of the address.
      const address = m[4] ?? m[5].replace(/[.,;:!?)\]*]+$/, '')
      if (!m[4]) at = m.index + address.length
      out.push(
        <a href={address} target="_blank" rel="noreferrer" className="underline">
          {m[3] ?? address}
        </a>,
      )
    }
  }
  if (at < text.length) out.push(text.slice(at))
  return out.map((x, i) => <Fragment key={i}>{x}</Fragment>)
}
