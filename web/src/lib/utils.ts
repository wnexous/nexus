export { cn } from "cn"

// toggle adds the item to the list, or removes it.
export function toggle(list: string[], item: string) {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item]
}

// matchesType is like type_matches in the database: * is any text.
export function matchesType(type: string, pattern: string) {
  const parts = pattern.split('*').map((part) => part.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&'))
  return new RegExp('^' + parts.join('.*') + '$').test(type)
}

// slugify makes a slug of a name: lowercase letters and digits, without
// accents, joined by dashes. "Evolution do Cliente" is evolution-do-cliente.
export function slugify(name: string, max = 63) {
  return name
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+/, '')
    .slice(0, max)
    .replace(/-+$/, '')
}
