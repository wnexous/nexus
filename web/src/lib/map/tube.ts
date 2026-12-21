import * as THREE from 'three'

const T = new THREE.Vector3()
const prev = new THREE.Vector3()
const N = new THREE.Vector3()
const B = new THREE.Vector3()
const q = new THREE.Quaternion()

// tube is a tube of radius r through points, open at its ends, with sides
// faces round. Given a geometry it made before for as many points, it moves
// that one's vertices, in the buffers it has, instead of making another: a
// hose follows its rope so, frame by frame, at little cost. Its faces wind as
// three's TubeGeometry's do.
export function tube(pts: THREE.Vector3[], r: number, sides: number, geo?: THREE.BufferGeometry) {
  const n = pts.length
  const count = n * (sides + 1)
  let pos = geo?.getAttribute('position') as THREE.BufferAttribute | undefined
  let nor = geo?.getAttribute('normal') as THREE.BufferAttribute | undefined
  if (!geo || !pos || !nor || pos.count !== count) {
    geo?.dispose()
    geo = new THREE.BufferGeometry()
    pos = new THREE.BufferAttribute(new Float32Array(count * 3), 3)
    nor = new THREE.BufferAttribute(new Float32Array(count * 3), 3)
    const uv = new Float32Array(count * 2)
    const index: number[] = []
    for (let i = 0; i < n; i++)
      for (let j = 0; j <= sides; j++) {
        uv[(i * (sides + 1) + j) * 2] = i / Math.max(1, n - 1)
        uv[(i * (sides + 1) + j) * 2 + 1] = j / sides
        if (i === 0 || j === 0) continue
        const a = (sides + 1) * (i - 1) + (j - 1)
        const b = (sides + 1) * i + (j - 1)
        const c = (sides + 1) * i + j
        const d = (sides + 1) * (i - 1) + j
        index.push(a, b, d, b, c, d)
      }
    geo.setIndex(index)
    geo.setAttribute('position', pos)
    geo.setAttribute('normal', nor)
    geo.setAttribute('uv', new THREE.BufferAttribute(uv, 2))
  }
  const P = pos.array as Float32Array
  const M = nor.array as Float32Array
  const round = Array.from({ length: sides + 1 }, (_, j) => [-Math.cos((j / sides) * Math.PI * 2), Math.sin((j / sides) * Math.PI * 2)])
  for (let i = 0; i < n; i++) {
    // Along the tube, from the point before to the one after; round it, a
    // frame carried from point to point, so that it does not twist.
    T.subVectors(pts[Math.min(n - 1, i + 1)], pts[Math.max(0, i - 1)]).normalize()
    if (i === 0) {
      const ax = Math.abs(T.x) <= Math.abs(T.y) && Math.abs(T.x) <= Math.abs(T.z) ? 0 : Math.abs(T.y) <= Math.abs(T.z) ? 1 : 2
      N.set(ax === 0 ? 1 : 0, ax === 1 ? 1 : 0, ax === 2 ? 1 : 0)
    } else N.applyQuaternion(q.setFromUnitVectors(prev, T))
    N.addScaledVector(T, -N.dot(T)).normalize()
    B.crossVectors(T, N)
    prev.copy(T)
    const p = pts[i]
    for (let j = 0; j <= sides; j++) {
      const [cos, sin] = round[j]
      const nx = cos * N.x + sin * B.x
      const ny = cos * N.y + sin * B.y
      const nz = cos * N.z + sin * B.z
      const o = (i * (sides + 1) + j) * 3
      M[o] = nx
      M[o + 1] = ny
      M[o + 2] = nz
      P[o] = p.x + r * nx
      P[o + 1] = p.y + r * ny
      P[o + 2] = p.z + r * nz
    }
  }
  pos.needsUpdate = true
  nor.needsUpdate = true
  geo.boundingSphere = null
  geo.boundingBox = null
  return geo
}
