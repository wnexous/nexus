// The service worker of Nexus: it shows notifications, also with Nexus
// closed, and takes a touch on one to its place. It keeps no pages.
self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()))

// The pages of Nexus itself, not the windows of its canvas.
const pages = async () => (await self.clients.matchAll({ type: 'window', includeUncontrolled: true })).filter((c) => c.frameType === 'top-level')

// Apple takes the permission back from who gets one and shows nothing.
const apple = /AppleWebKit/.test(self.navigator.userAgent) && !/Chrome\//.test(self.navigator.userAgent)

self.addEventListener('push', (event) => {
  const { title = 'Nexus', body = '', path = '/', tag } = event.data?.json() ?? {}
  event.waitUntil(
    (async () => {
      // Who is looking at Nexus on this device sees it there.
      if (!apple && tag !== 'test' && (await pages()).some((c) => c.focused)) return
      await self.registration.showNotification(title, { body, tag, icon: '/icon-192.png', data: { path } })
    })(),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const path = event.notification.data?.path ?? '/'
  event.waitUntil(
    (async () => {
      const [open] = await pages()
      if (!open) return self.clients.openWindow(path)
      await open.focus()
      open.postMessage({ nexus: 'notification', path })
    })(),
  )
})

// The browser changed this device's address: Nexus gets the new one.
self.addEventListener('pushsubscriptionchange', (event) => {
  event.waitUntil(
    (async () => {
      const key = event.oldSubscription?.options.applicationServerKey
      const now = event.newSubscription ?? (key && (await self.registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key })))
      if (now) await fetch('/api/me/push', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(now) })
    })(),
  )
})
