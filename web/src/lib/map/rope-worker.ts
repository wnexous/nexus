import { Sim, type SimInit } from './rope-sim'

// The ropes fall here, off the page's own thread: sixty steps a second, each
// sent back as where the beads are, until they lie still.

const scope = self as unknown as {
  onmessage: ((e: MessageEvent<SimInit>) => void) | null
  postMessage(m: { p: Float32Array; awake: boolean }, transfer: Transferable[]): void
}

let timer = 0

scope.onmessage = (e) => {
  clearTimeout(timer)
  const sim = new Sim(e.data)
  const run = () => {
    const t0 = performance.now()
    sim.tick()
    const p = sim.p.slice()
    scope.postMessage({ p, awake: sim.awake }, [p.buffer])
    if (sim.awake) timer = setTimeout(run, Math.max(0, 1000 / 60 - (performance.now() - t0)))
  }
  run()
}
