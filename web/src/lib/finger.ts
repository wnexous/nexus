// A finger on the live picture of a browser's page, which only knows a mouse.
// A tap clicks. Going up or down scrolls, as on any page. Going sideways, or
// anywhere after holding still for a moment, drags: a slider, a map, a piece
// of a puzzle.

type Point = { x: number; y: number }

/** What a finger does, in points of the page. */
export type Hand = {
  /** Where on the page a point of the screen is. */
  point: (e: { clientX: number; clientY: number }) => Point
  move: (at: Point, pressed: boolean) => void
  press: (at: Point, clicks: number) => void
  release: (at: Point, clicks: number) => void
  scroll: (at: Point, dx: number, dy: number) => void
  tapped: () => void
}

const far = 8 // pixels of the screen a finger moves when it only taps
const hold = 350 // ms still before it drags
const pace = 40 // ms between two moves that are sent

/** finger follows the fingers on an element, one at a time. */
export function finger() {
  type Down = { id: number; from: PointerEvent; last: PointerEvent; does: '' | 'drag' | 'scroll'; timer: number; sent: number; scrolled: Point; hand: Hand }
  let down: Down | null = null
  let tap = { at: 0, x: 0, y: 0, clicks: 0 }

  const drag = (d: Down) => {
    clearTimeout(d.timer)
    d.does = 'drag'
    d.hand.move(d.hand.point(d.from), false)
    d.hand.press(d.hand.point(d.from), 1)
  }
  const scroll = (d: Down) => {
    const to = d.hand.point(d.last)
    if (to.x !== d.scrolled.x || to.y !== d.scrolled.y) d.hand.scroll(d.hand.point(d.from), d.scrolled.x - to.x, d.scrolled.y - to.y)
    d.scrolled = to
  }
  return {
    down(e: PointerEvent, hand: Hand) {
      if (down) return
      const d: Down = { id: e.pointerId, from: e, last: e, does: '', timer: 0, sent: 0, scrolled: hand.point(e), hand }
      d.timer = window.setTimeout(() => drag(d), hold)
      down = d
    },
    move(e: PointerEvent, hand: Hand) {
      const d = down
      if (d?.id !== e.pointerId) return
      d.last = e
      d.hand = hand
      if (!d.does) {
        const x = Math.abs(e.clientX - d.from.clientX)
        const y = Math.abs(e.clientY - d.from.clientY)
        if (Math.hypot(x, y) < far) return
        if (x > y) drag(d)
        else {
          clearTimeout(d.timer)
          d.does = 'scroll'
        }
      }
      if (e.timeStamp - d.sent < pace) return
      d.sent = e.timeStamp
      if (d.does === 'drag') hand.move(hand.point(e), true)
      else scroll(d)
    },
    up(e: PointerEvent, hand: Hand) {
      const d = down
      if (d?.id !== e.pointerId) return
      clearTimeout(d.timer)
      down = null
      d.last = e
      d.hand = hand
      if (d.does === 'scroll') return scroll(d)
      const at = hand.point(e)
      if (d.does === 'drag') {
        hand.move(at, true)
        hand.release(at, 1)
        return
      }
      const again = e.timeStamp - tap.at < 400 && Math.hypot(e.clientX - tap.x, e.clientY - tap.y) < 24
      tap = { at: e.timeStamp, x: e.clientX, y: e.clientY, clicks: again ? tap.clicks + 1 : 1 }
      hand.move(at, false)
      hand.press(at, tap.clicks)
      hand.release(at, tap.clicks)
      hand.tapped()
    },
    /** The finger is gone without going up: what it held is let go. */
    lost(e: PointerEvent, hand: Hand) {
      const d = down
      if (d?.id !== e.pointerId) return
      clearTimeout(d.timer)
      down = null
      if (d.does === 'drag') hand.release(hand.point(d.last), 1)
    },
  }
}
