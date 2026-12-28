// Whether what went wrong with a model is only that this machine is off the
// internet: that passes, and is nobody's sign-in, key or server.
import { lookup } from 'node:dns/promises'
import net from 'node:net'

// cut tells whether an error is of a request that reached no server.
export const cut = (text) =>
  /EAI_AGAIN|ENOTFOUND|ENETUNREACH|EHOSTUNREACH|ENETDOWN|CONNECT_TIMEOUT|(network|host) is unreachable|no such host|failed to lookup address|name resolution|error sending request/i.test(text)

// online tells whether a server of the internet can be reached now.
export async function online(host, port = 443, wait = 5000) {
  let timer
  const late = new Promise((done) => (timer = setTimeout(done, wait, false)))
  const reach = async () => {
    const { address } = await lookup(host)
    return new Promise((done) => {
      const socket = net.connect({ host: address, port, timeout: wait })
      const end = (is) => (socket.destroy(), done(is))
      socket.once('connect', () => end(true)).once('error', () => end(false)).once('timeout', () => end(false))
    })
  }
  try {
    return await Promise.race([reach().catch(() => false), late])
  } finally {
    clearTimeout(timer)
  }
}
