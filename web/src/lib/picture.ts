// painter draws the pictures of a live screen in a canvas, one at each frame
// the browser draws at most: of those that come faster only the newest is
// opened, and while the window is out of sight none is, until it is back.
export function painter(canvas: () => HTMLCanvasElement | null, drawn = () => {}) {
  let next: Blob | null = null
  let busy = false
  let stopped = false
  const draw = async () => {
    const blob = next
    next = null
    try {
      const picture = blob && !stopped && (await createImageBitmap(blob))
      const c = canvas()
      if (picture && c) {
        if (c.width !== picture.width || c.height !== picture.height) {
          c.width = picture.width
          c.height = picture.height
        }
        c.getContext('2d')?.drawImage(picture, 0, 0)
        drawn()
      }
      if (picture) picture.close()
    } catch {
      /* a picture that can't be opened: the next one, then */
    }
    if (next && !stopped) requestAnimationFrame(draw)
    else busy = false
  }
  return {
    show: (picture: Blob) => {
      next = picture
      if (busy) return
      busy = true
      requestAnimationFrame(draw)
    },
    stop: () => {
      stopped = true
      next = null
    },
  }
}
