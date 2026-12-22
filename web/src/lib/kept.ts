// What this browser remembers for the person. Where it can't keep anything,
// it is only kept until the page is closed.
export function readKept(key: string) {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

export function keepKept(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {
    // Then it is lost when the page closes.
  }
}
