import { Vector3, type PerspectiveCamera } from 'three'

export const AIRDROP_FLIGHT_MS = 6000
const smooth = (value: number) => { const t = Math.min(1, Math.max(0, value)); return t * t * (3 - 2 * t) }
export function descentProgress(progress: number) { return Math.max(0, Math.min(1, (progress - 0.2) / 0.8)) }

export function setAirdropCamera(camera: PerspectiveCamera, fit: number, progress: number, settle = 0, open = 0, height = 10) {
  const retreat = smooth((progress - 0.2) / 0.4), approach = smooth((settle - 0.18) / 0.72)
  const walking = progress > 0.2 && progress < 0.6 ? Math.sin((progress - 0.2) / 0.4 * Math.PI) : Math.sin(approach * Math.PI)
  const bob = Math.sin((progress * 6 + settle * 3.2) * 12) * walking * 0.018
  camera.position.set(1.8 * approach * fit, 1.65 + 0.55 * approach + bob + open * 0.08, (0.8 + 5.6 * retreat - 1.6 * approach + open) * fit)
  const head = smooth(progress / 0.2)
  camera.lookAt(0, (4.3 * (1 - head) + Math.max(1.05, height + 0.8) * head) * (1 - open) + 1.6 * open, -6 * (1 - head))
  camera.zoom = 1
  camera.fov = 55
  camera.updateProjectionMatrix(); camera.updateMatrixWorld()
}

export function offscreenDropHeight(camera: PerspectiveCamera) {
  camera.updateMatrixWorld()
  let low = 0, high = 30
  for (let step = 0; step < 24; step++) {
    const height = (low + high) / 2
    let bottom = Infinity
    for (const x of [-1.3, 1.3]) for (const z of [-1.1, 1.1]) {
      bottom = Math.min(bottom, new Vector3(x, height - 0.04, z).project(camera).y)
    }
    if (bottom > 1.15) high = height
    else low = height
  }
  return high
}
