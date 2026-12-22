// The video of a live screen: frames in H.264, as Nexus sends them, each with
// a byte in front that is 1 for a whole frame and 0 for one that says only
// what changed.

// What Nexus's live screens are in, or plainer than it, asked of the browser before any frame comes.
const usual = 'avc1.42c029'

// playsFilm tells if this browser plays such a video.
export async function playsFilm() {
  try {
    return 'VideoDecoder' in window && !!(await VideoDecoder.isConfigSupported({ codec: usual, optimizeForLatency: true })).supported
  } catch {
    return false
  }
}

// codecOf reads the codec's name in the start of a whole frame: the profile
// and level that come right after the byte that says what follows them, 7.
function codecOf(frame: Uint8Array) {
  for (let i = 0; i + 6 < Math.min(frame.length, 256); i++) {
    if (frame[i] === 0 && frame[i + 1] === 0 && frame[i + 2] === 1 && (frame[i + 3] & 31) === 7)
      return 'avc1.' + [frame[i + 4], frame[i + 5], frame[i + 6]].map((n) => n.toString(16).padStart(2, '0')).join('')
  }
  return ''
}

// projector draws a video in a canvas: every frame is decoded, since each
// needs the one before it, and the newest is drawn when the browser draws.
// failed is called once, if it can't go on.
export function projector(canvas: () => HTMLCanvasElement | null, drawn: (width: number, height: number) => void, failed: () => void) {
  let decoder: VideoDecoder | null = null
  let codec = ''
  let count = 0
  let next: VideoFrame | null = null
  let drawing = 0
  let stopped = false
  const stop = () => {
    stopped = true
    cancelAnimationFrame(drawing)
    next?.close()
    next = null
    if (decoder && decoder.state !== 'closed') decoder.close()
  }
  const fail = () => {
    if (stopped) return
    stop()
    failed()
  }
  const draw = () => {
    drawing = 0
    const frame = next
    const c = canvas()
    next = null
    if (!frame) return
    if (c) {
      const [width, height] = [frame.displayWidth, frame.displayHeight]
      if (c.width !== width || c.height !== height) {
        c.width = width
        c.height = height
      }
      c.getContext('2d')?.drawImage(frame, 0, 0)
      drawn(width, height)
    }
    frame.close()
  }
  return {
    show: (message: ArrayBuffer) => {
      if (stopped) return
      const whole = new Uint8Array(message, 0, 1)[0] === 1
      const data = new Uint8Array(message, 1)
      try {
        if (whole) {
          const now = codecOf(data)
          if (!decoder || now !== codec) {
            if (decoder) decoder.close()
            decoder = new VideoDecoder({
              output: (frame) => {
                next?.close()
                next = frame
                if (stopped) stop()
                else drawing ||= requestAnimationFrame(draw)
              },
              error: fail,
            })
            decoder.configure({ codec: now || usual, optimizeForLatency: true })
            codec = now
          }
        }
        decoder?.decode(new EncodedVideoChunk({ type: whole ? 'key' : 'delta', timestamp: count++ * 1000, data }))
      } catch {
        fail()
      }
    },
    stop,
  }
}
