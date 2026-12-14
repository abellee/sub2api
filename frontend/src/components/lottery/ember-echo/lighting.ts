import * as T from 'three'
import type { ChestUniforms } from './chest'

export function illuminate(renderer: T.WebGLRenderer, scene: T.Scene, hdr: T.DataTexture, chest: T.Group, energy: ChestUniforms) {
  const pmrem = new T.PMREMGenerator(renderer)
  const reflections = pmrem.fromEquirectangular(hdr)
  pmrem.dispose()
  hdr.dispose()
  scene.environment = reflections.texture
  scene.environmentIntensity = 0.24
  scene.add(new T.HemisphereLight(0xa696fc, 0x7764ab, 0.74))
  const key = new T.DirectionalLight(0xffd596, 2.15)
  key.position.set(1, 34, -10)
  key.target.position.set(0, 0, -6)
  key.castShadow = true
  key.shadow.mapSize.set(3072, 3072)
  Object.assign(key.shadow.camera, { left: -18, right: 18, top: 26, bottom: -26, near: 0.5, far: 64 })
  key.shadow.camera.updateProjectionMatrix()
  key.shadow.normalBias = 0.024
  key.shadow.bias = -0.00018
  scene.add(key, key.target)
  const rim = new T.DirectionalLight(0x7b9afa, 1.53)
  rim.position.set(-12, 10, -14)
  scene.add(rim)
  const fill = new T.DirectionalLight(0xa9baff, 0.83)
  fill.position.set(7, 6, 13)
  scene.add(fill)
  function point(x: number, y: number, z: number, tint: number, intensity: number, distance: number) {
    const p = new T.PointLight(tint, intensity, distance)
    p.position.set(x, y, z)
    scene.add(p)
    return p
  }
  // Light offsets are in model units. Compensate for inverse-square falloff as the prop scales.
  const scale = chest.scale.x
  function chestLight(x: number, y: number, z: number, tint: number, intensity: number, range: number) {
    const p = new T.PointLight(tint, intensity * scale * scale, range * scale)
    p.position.set(x, y, z)
    chest.add(p)
    return p
  }
  const beacon = chestLight(0.05, 3.96, 0.48, 0xffb34a, 26, 7.3)
  const seal = chestLight(0.05, 1.13, 2.16, 0xff9933, 1.5, 3)
  chestLight(-1.85, 2.46, 2.82, 0xffce82, 9.6, 5.5)
  chestLight(2.68, 2.83, 0.9, 0x9c79ff, 13.6, 4.8)
  const inside = chestLight(0, 2.2, 0.33, 0xffb549, 0, 5.8)
  const spill = chestLight(0, 0.84, 2.4, 0xffa640, 0, 6.6)
  const flare = point(0, 2.55, 1.15, 0x9462ff, 6, 9)
  for (const s of [-1, 1]) {
    point(s * 6.65, 1.94, 15.17, 0xff8326, 37, 6.2)
    point(s * 5.53, 1.74, 14.55, 0x8942ff, 6.8, 4)
    point(s * 4.21, 0.96, 1.86, 0xff8d28, 11, 4.2)
  }
  return {
    key,
    update(t: number) {
      const charge = energy.uCharge.value, open = energy.uOpen.value, flash = energy.uFlash.value
      const pulse = Math.sin(energy.uClock.value * 4.6 + charge * 2)
      beacon.position.y = energy.uContact.value + 0.86
      beacon.intensity = (2.8 + (12 + pulse) * energy.uBeam.value) * scale * scale
      seal.intensity = (0.07 + charge * (1.15 + 0.24 * pulse)) * scale * scale
      inside.intensity = (charge * 0.55 + open * (3.1 + pulse * 0.43) + flash * 8) * scale * scale
      spill.intensity = (open * 2.85 + flash * 9.5) * scale * scale
      flare.intensity = 6 + 2 * Math.sin(t * 0.6)
    },
    dispose() {
      reflections.dispose()
      key.shadow.dispose()
    }
  }
}
