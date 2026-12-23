import { useEffect, useState } from 'react'

// plain is a text without accents nor capitals, as people type it to find.
export const plain = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

// wordsOf are the words that were typed to find something, plain.
export const wordsOf = (find: string) => plain(find).split(/\s+/).filter(Boolean)

// useLate is a value once it stopped changing, so that typing asks once.
export function useLate<T>(value: T, after = 250) {
  const [late, setLate] = useState(value)
  useEffect(() => {
    const timer = window.setTimeout(() => setLate(value), after)
    return () => clearTimeout(timer)
  }, [value, after])
  return late
}

// around is the part of a text where the first of some words is, cut in
// pieces that say whether each is one of the words. The words are found at the
// start of a word, as the search does.
export function around(text: string, words: string[], before = 40, size = 180) {
  const flat = text.replace(/\s+/g, ' ').trim()
  // Letter by letter, so that the places are the same with and without accents.
  const letters = [...flat]
  const bare = letters.map((c) => plain(c).slice(0, 1) || ' ')
  const starts = bare.map((c, i) => /[\p{L}\p{N}]/u.test(c) && (i === 0 || !/[\p{L}\p{N}]/u.test(bare[i - 1])))
  // A word that isn't there as typed was found by its root: with less of its end.
  const roots = words.map((w) => [...w.replace(/^[^\p{L}\p{N}]+|[^\p{L}\p{N}]+$/gu, '')]).filter((w) => w.length > 0)
  const marks = new Array<boolean>(letters.length).fill(false)
  let first = -1
  for (const root of roots) {
    const least = Math.max(3, root.length - 3)
    for (let n = root.length; n >= Math.min(least, root.length); n--) {
      const at = starts.flatMap((start, i) => (start && root.slice(0, n).every((c, k) => bare[i + k] === c) ? [i] : []))
      if (at.length === 0) continue
      for (const i of at) marks.fill(true, i, i + n)
      first = first < 0 ? at[0] : Math.min(first, at[0])
      break
    }
  }
  const from = first > before ? first - before : 0
  const to = Math.min(letters.length, from + size)
  const pieces: { text: string; found: boolean }[] = []
  if (from > 0) pieces.push({ text: '…', found: false })
  for (let i = from; i < to; i++) {
    const last = pieces[pieces.length - 1]
    if (last && last.found === marks[i]) last.text += letters[i]
    else pieces.push({ text: letters[i], found: marks[i] })
  }
  if (to < letters.length) pieces.push({ text: '…', found: false })
  return pieces
}

// sayingIn is what of an event's content has the words: of one in JSON, as a
// message of WhatsApp, the text in it that has the most of them, for a person
// to read; undefined if no text there has any.
export function sayingIn(context: string, words: string[]) {
  let data: unknown
  try {
    data = JSON.parse(context)
  } catch {
    return undefined
  }
  if (typeof data !== 'object' || data === null) return undefined
  const texts: string[] = []
  const gather = (x: unknown) => {
    if (typeof x === 'string') texts.push(x)
    else if (typeof x === 'object' && x !== null) Object.values(x).forEach(gather)
  }
  gather(data)
  let best: string | undefined
  let most = 0
  for (const text of new Set(texts)) {
    const n = words.filter((w) => around(text, [w], 0, text.length).some((piece) => piece.found)).length
    // Of two with as many, the one that is a sentence, not a name or a path.
    if (n > most || (n === most && n > 0 && best && !best.trim().includes(' ') && text.trim().includes(' '))) [best, most] = [text, n]
  }
  return best
}

// says tells whether a text has every one of the words, whole or in part.
export const says = (text: string, words: string) => {
  const has = plain(text)
  return plain(words).split(/\s+/).every((w) => has.includes(w))
}
