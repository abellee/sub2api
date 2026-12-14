import * as T from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
const shots = [
  [0, 5.1, 33, 0, 2.25, -3, 38],
  [1, 6.3, 39, 0, 2, -3, 40],
  [-4.73, 3.81, 18.15, -7.4, 3.87, 13.5, 34],
  [2.32, 5.28, 1.15, 0, 3.81, -7.91, 33],
  [-6.7, 4.39, 12, 0.2, 3.09, -4.8, 38],
  [0, 5.1, 33, 4.6, 10.6, -3, 14],
  [0, 5.1, 33, -6.5, 10, -3, 12],
  [2.8, 5.65, 10.6, 0, 5.85, -7.91, 26]
]
export function director(canvas: HTMLCanvasElement, camera: T.PerspectiveCamera) {
  const controls = new OrbitControls(camera, canvas)
  controls.enablePan = false
  controls.enableDamping = true
  controls.rotateSpeed = 0.34
  let shot = 0, travel = 0, idle = 6, interacting = false
  const drift = new T.Vector3(), previous = new T.Vector3()
  let push = 0
  controls.addEventListener('start', () => { interacting = true })
  controls.addEventListener('end', () => {
    interacting = false
    idle = 0
  })
  function update(dt: number, charge: number) {
    // Apply only the rail's incremental travel so releasing a drag preserves the new framing.
    if (!interacting) {
      idle += dt
      const motion = dt * T.MathUtils.smoothstep(idle, 3, 5)
      travel += motion
      const scale = shot < 2 ? 1 : shot < 5 ? 0.14 : 0.29
      const distance = shot === 0 ? (shots[0][2] - shots[0][5]) * 0.1 : shot === 1 ? 1.45 : shot === 3 ? 0.32 : shot === 7 ? 0.64 : 0
      const nextPush = T.MathUtils.damp(push, distance * charge, 2.4, motion)
      drift.set(0.76 * Math.sin(travel * 0.16), 0.14 * Math.sin(travel * 0.21),
        -(distance ? 0.18 : 1.02) * Math.sin(travel * 0.105))
      drift.multiplyScalar(scale)
      drift.z -= nextPush
      // Lift the aim slightly so both column capitals stay in frame during the push.
      if (shot < 2) controls.target.y += (nextPush - push) * 0.15
      push = nextPush
      camera.position.sub(previous).add(drift)
      controls.target.x += (drift.x - previous.x) * 0.12
      controls.target.y += (drift.y - previous.y) * 0.32
      previous.copy(drift)
    }
    controls.update(dt)
  }
  function resize() {
    camera.aspect = canvas.clientWidth / canvas.clientHeight
    const scale = Math.min(1, camera.aspect / (16 / 9))
    camera.fov = T.MathUtils.radToDeg(2 * Math.atan(Math.tan((shots[shot][6] * Math.PI) / 360) / scale))
    camera.updateProjectionMatrix()
  }
  function frame(index: number) {
    shot = index
    travel = 0
    push = 0
    previous.set(0, 0, 0)
    idle = 6
    const [x, y, z, tx, ty, tz] = shots[index]
    camera.position.set(x, y, z)
    controls.target.set(tx, ty, tz)
    const offset = camera.position.clone().sub(controls.target),
      polar = new T.Spherical().setFromVector3(offset)
    controls.minAzimuthAngle = polar.theta - 0.115
    controls.maxAzimuthAngle = polar.theta + 0.115
    controls.minPolarAngle = polar.phi - 0.081
    controls.maxPolarAngle = polar.phi + 0.048
    controls.minDistance = polar.radius * 0.86
    controls.maxDistance = polar.radius * 1.13
    controls.update()
    resize()
  }
  function key(e: KeyboardEvent) {
    if (!e.ctrlKey && !e.altKey && !e.metaKey && /^[1-8]$/.test(e.key)) frame(Number(e.key) - 1)
  }
  function reset() {
    frame(0)
  }
  window.addEventListener('keydown', key)
  canvas.addEventListener('dblclick', reset)
  reset()
  return {
    resize,
    update,
    dispose() {
      controls.dispose()
      window.removeEventListener('keydown', key)
      canvas.removeEventListener('dblclick', reset)
    }
  }
}
