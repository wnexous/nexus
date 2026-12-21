import { api } from '@/lib/api'

// Notifications on this device, by Web Push: public/sw.js shows them, and
// internal/push sends them.

// whyNot is what keeps this device from having them; undefined if it can.
export function whyNot(): 'insecure' | 'install' | 'unsupported' | 'denied' | undefined {
  if (!window.isSecureContext) return 'insecure'
  if (!('serviceWorker' in navigator) || !('PushManager' in window) || !('Notification' in window)) {
    // On an iPhone or iPad only an app on the home screen may.
    const apple = /iPhone|iPad/.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1)
    return apple ? 'install' : 'unsupported'
  }
  return Notification.permission === 'denied' ? 'denied' : undefined
}

async function subscription() {
  if (!('serviceWorker' in navigator)) return null
  const worker = await navigator.serviceWorker.getRegistration('/')
  return (await worker?.pushManager?.getSubscription()) ?? null
}

// Whose they are is kept on the device: another person who logs in here
// chooses for themselves.
const owner = 'notifications'

export async function isOn(handle: string) {
  return localStorage.getItem(owner) === handle && (await subscription()) !== null
}

export async function turnOn(handle: string) {
  if ((await Notification.requestPermission()) !== 'granted') return false
  const { key } = await api<{ key: string }>('GET', '/me/push')
  await navigator.serviceWorker.register('/sw.js')
  const worker = await navigator.serviceWorker.ready
  // An address made for another key, as of another Nexus here, is no use.
  await (await worker.pushManager.getSubscription())?.unsubscribe()
  const given = await worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key })
  await api('PUT', '/me/push', given.toJSON())
  localStorage.setItem(owner, handle)
  return true
}

export async function turnOff() {
  const given = await subscription()
  localStorage.removeItem(owner)
  if (!given) return
  await api('DELETE', '/me/push', { endpoint: given.endpoint })
  await given.unsubscribe()
}

export async function tryOut() {
  const given = await subscription()
  if (given) await api('POST', '/me/push/test', { endpoint: given.endpoint })
}

// stayOn tells Nexus of this device again, since it forgets it when a login
// ends.
export async function stayOn(handle: string) {
  try {
    const given = (await isOn(handle)) && (await subscription())
    if (given) await api('PUT', '/me/push', given.toJSON())
  } catch {
    // the next time it opens
  }
}

// onTouch takes a touch on a notification to its place.
export function onTouch(go: (path: string) => void) {
  if (!('serviceWorker' in navigator)) return () => {}
  const told = (e: MessageEvent) => {
    if (e.data?.nexus === 'notification' && typeof e.data.path === 'string') go(e.data.path)
  }
  navigator.serviceWorker.addEventListener('message', told)
  return () => navigator.serviceWorker.removeEventListener('message', told)
}
