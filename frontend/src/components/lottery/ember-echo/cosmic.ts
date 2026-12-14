import * as T from 'three'
import type { Assets, Model } from './assets'

export function buildCosmos(scene: T.Scene, a: Assets) {
  let seed = 4783
  const rand = () => {
    seed = (seed * 16807) % 2147483647
    return seed / 2147483647
  }
  const batch = new Map<Model, T.Matrix4[]>()
  const transform = new T.Object3D()
  function put(
    model: Model,
    x: number,
    y: number,
    z: number,
    w = 1,
    h = w,
    d = w,
    yaw = 0,
    roll = 0,
    pitch = 0
  ) {
    transform.position.set(x, y, z)
    transform.scale.set(w, h, d)
    transform.rotation.set(pitch, yaw, roll, 'ZXY')
    transform.updateMatrix()
    if (!batch.has(model)) batch.set(model, [])
    batch.get(model)!.push(transform.matrix.clone())
  }
  function sentinel(x: number, y: number, z: number, s: number, yaw: number, tilt = 0) {
    put('Sentinel', x, y, z, s, s, s, yaw, tilt)
    put('Astrolabe', x, y, z, s, s, s, yaw, tilt)
  }
  put('Sanctuary', 0, 0, 0)
  // Keep the exported hinge hierarchy intact for the awakening animation.
  const chest = a.models.Eclipse
  chest.position.set(0, 2.26, -7.91)
  chest.scale.setScalar(0.87)
  chest.rotation.y = -0.11
  scene.add(chest)
  // Scan clusters: thin fractured lips above broad upper strata and a hanging keel.
  function island(x: number, y: number, z: number, w: number, h: number, d: number, count: number) {
    for (let i = 0; i < count; i++) {
      const angle = (i * 2 * Math.PI) / count
      const px = x + Math.cos(angle) * w * 0.745,
        pz = z + Math.sin(angle) * d * 0.75
      const height = (0.18 + rand() * 0.25) * h
      put('cliff', px, y - height, pz, w * 0.36, height, d * 0.43, rand() * 6, 0.1 * Math.cos(angle))
    }
    put('shard', 0.08, -8.53, -1.92, 1.44, 7.1, 1.25, 1.68, 0.02)
    for (let i = 0; i < 9; i++) {
      const ang = i * 2.4,
        dist = i / 11,
        height = h * (1.04 - 0.85 * dist) * (0.85 + rand() * 0.15)
      put(
        'cliff',
        x + w * dist * 0.53 * Math.cos(ang),
        y - height,
        z + d * dist * 0.6 * Math.sin(ang),
        w * (0.242 + dist * 0.26),
        height,
        d * 0.54,
        ang,
        -0.115 * Math.cos(ang)
      )
    }
  }
  island(0, -0.24, -2, 9.6, 8.24, 8.8, 22)
  for (const s of [-1, 1]) {
    const frontX = s * 7.79
    put('cliff', s * 8, -5.85, 13.85, 8.4, 6.93, 7.8, s * 0.65)
    put('cliff', s * 8.45, -5, 16, 7.3, 5.75, 5.3, s * 1.85)
    put('cliff', s * 8.1, -4.15, 16.3, 5.6, 5.1, 3.25, s * 1.3)
    put('cliff', s * 6.5, -2.05, 14.9, 3.14, 3.02, 3.35, s * 0.6)
    sentinel(frontX, 0.8, 13.5, 0.942, s * 0.19)
    sentinel(s * 4.65, 0.01, 0.65, 0.65, s * 0.12)
    sentinel(s * 7.47, -0.04, -2.74, 0.52, -s * 0.38, s * 0.042)
    put('colonnade', s * 5.41, 2.16, -5.19, 2.88, 2.32, 1.86, s * 0.06)
    put(s < 0 ? 'broken' : 'abbey', s * 14.7, -3.8, -29, 10.8, s < 0 ? 9.6 : 11.3, 10, s * 0.88)
    put('bridge', s * 22, -10, -36, 23, s < 0 ? 14 : 11, 3, s * 0.3)
    put('farCliff', s * 16, -9.2, -29, 17, 6.74, 15, s * 1.3)
    for (let i = 0; i < 5; i++) {
      const x = s * (16 + rand() * 34),
        z = -33 - rand() * 39,
        y = -7.5 + rand() * 7
      put('farCliff', x, y - 5.7, z, 18, 7.35, 16, rand() * 6)
      put(i % 3 === 0 ? 'abbey' : 'broken', x, y, z, 11, 7 + rand() * 12, 9, rand() * 6)
    }
    for (let i = 0; i < 23; i++) {
      const x = s * (5.65 + rand() * 4.9),
        sz = 0.13 + rand() ** 2 * 1.19
      put('shard', x, 0.26, 13 + rand() * 4, sz * 1.7, sz * 0.78, sz * 1.2, rand() * 6, rand() - 0.5)
    }
    put('quartz', s * 6.11, 0.63, 14.77, 0.81, 1.01, 0.74, -s * 0.4)
    put('quartz', s * 6.01, -0.06, 0.37, 0.77, 0.72, 0.79, s * 0.8)
  }
  for (let i = 0; i < 155; i++) {
    const ang = rand() * Math.PI * 2,
      rad = 0.83 + rand() * 0.19,
      sz = 0.15 + rand() ** 2 * 0.94
    put(
      'shard',
      8.91 * rad * Math.cos(ang),
      -0.25,
      8.4 * rad * Math.sin(ang) - 2.25,
      sz * 1.49,
      sz * 0.61,
      sz * 1.04,
      ang,
      rand() * 0.5
    )
  }
  for (let i = 0; i < 27; i++) {
    const x = (rand() - 0.5) * 16.7,
      h = (1.7 + rand() * 3.1) * (1 - Math.abs(x) * 0.066)
    put('shard', x, -h - 0.27, 4.36 - 0.042 * x * x, 0.48 + rand(), h, 1.15, rand() * 6, -x * 0.036)
  }
  for (const [key, matrices] of batch) {
    const model = a.models[key]
    model.updateMatrixWorld(true)
    model.traverse((o) => {
      if (!(o instanceof T.Mesh)) return
      const instances = new T.InstancedMesh(o.geometry, o.material, matrices.length)
      matrices.forEach((mat, i) => instances.setMatrixAt(i, mat.clone().multiply(o.matrixWorld)))
      instances.name = key
      instances.castShadow = key !== 'bridge' && key !== 'Astrolabe'
      instances.receiveShadow = true
      scene.add(instances)
    })
  }
  const debris = a.models.shard.clone()
  const floaters = Array.from({ length: 42 }, () => {
    const rock = debris.clone(),
      x = (rand() > 0.5 ? 1 : -1) * (7 + rand() * 20),
      y = rand() * 14 - 9
    rock.position.set(x, y, -rand() * 26)
    rock.scale.multiplyScalar(0.075 + rand() ** 3 * 0.69)
    rock.rotation.set(rand() * 3, rand() * 6, rand())
    scene.add(rock)
    return { rock, y }
  })
  return (t: number) =>
    floaters.forEach(({ rock, y }, i) => {
      rock.position.y = y + 0.15 * Math.sin(t * 0.28 + i)
      rock.rotation.z = 0.09 * t + i
    })
}
