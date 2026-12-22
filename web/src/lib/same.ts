import { useLayoutEffect, useRef, useState } from 'react'

// useSame gives functions that are always the same ones and do what the
// newest do: who takes them isn't drawn again because they were made again.
// They are for what happens, not to be called while something is drawn.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export function useSame<T extends Record<string, (...args: any[]) => any>>(functions: T): T {
  const newest = useRef(functions)
  useLayoutEffect(() => {
    newest.current = functions
  })
  const [same] = useState(
    () => Object.fromEntries(Object.keys(functions).map((name) => [name, (...args: unknown[]) => newest.current[name](...args)])) as T,
  )
  return same
}
