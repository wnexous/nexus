import { Fragment, type ReactNode } from 'react'

// Nexus speaks English, and each person's profile may choose another
// language. The text in the code is the English one; each other language has
// a dictionary from that English text to its own, in
// lib/dictionaries/<language>/, one file per part of the app. A text a
// dictionary lacks shows in English.

export type Language = 'en' | 'pt-BR'

export const languages: { code: Language; name: string }[] = [
  { code: 'en', name: 'English' },
  { code: 'pt-BR', name: 'Português (Brasil)' },
]

// Every file of every dictionary, merged by language.
const files = import.meta.glob<{ default: Record<string, string> }>('./dictionaries/*/*.ts', { eager: true })
const dictionaries: Partial<Record<Language, Record<string, string>>> = {}
for (const [path, file] of Object.entries(files)) {
  const code = path.split('/')[2] as Language
  dictionaries[code] = { ...dictionaries[code], ...file.default }
}

function first(): Language {
  try {
    const saved = localStorage.getItem('language')
    if (saved === 'en' || saved === 'pt-BR') return saved
  } catch {
    // no storage: the browser's
  }
  return navigator.language?.toLowerCase().startsWith('pt') ? 'pt-BR' : 'en'
}

let current: Language = first()

// setLanguage is the language of who is reading, from their profile. It is
// kept in this browser, for the login page.
export function setLanguage(language: Language) {
  current = language
  try {
    localStorage.setItem('language', language)
  } catch {
    // then only until the page closes
  }
  document.documentElement.lang = language
}

export function language() {
  return current
}

// locale is what dates and numbers are written by.
export function locale() {
  return current === 'pt-BR' ? 'pt-BR' : 'en-US'
}

function fill(text: string, vars?: Record<string, string | number>) {
  if (!vars) return text
  return text.replace(/\{(\w+)\}/g, (all, key: string) => (key in vars ? String(vars[key]) : all))
}

// t is an English text in the language of who reads it, with each {name}
// filled from vars.
export function t(text: string, vars?: Record<string, string | number>): string {
  const dictionary = current === 'en' ? undefined : dictionaries[current]
  return fill(dictionary?.[text] ?? text, vars)
}

// tn picks the text by a number: one, or many. Both may use {n}.
export function tn(n: number, one: string, many: string, vars?: Record<string, string | number>): string {
  return t(n === 1 ? one : many, { n, ...vars })
}

// T is a text with parts that are not text, as a link: each {name} in it is
// the node of that name in nodes, or else its value in vars.
export function T({ text, vars, nodes = {} }: { text: string; vars?: Record<string, string | number>; nodes?: Record<string, ReactNode> }) {
  const out = t(text, vars)
  const parts = out.split(/\{(\w+)\}/g)
  return (
    <>
      {parts.map((part, i) => (
        <Fragment key={i}>{i % 2 ? (nodes[part] ?? `{${part}}`) : part}</Fragment>
      ))}
    </>
  )
}
