import * as T from 'three'
import type { ChestSequence } from './chestSequence'
import reservoir from './reservoir.glsl?raw'
import inlay from './inlay.glsl?raw'
import { addEnergy } from './energy'

const smooth = T.MathUtils.smoothstep

export function animateChest(chest: T.Group, sequence: ChestSequence, noise: T.Data3DTexture) {
  const parts = ['Vessel', 'Dial', 'Seal', 'Lid', 'LeftClasp', 'RightClasp'].map((name) => {
    const part = chest.getObjectByName(name)
    if (!part) throw new Error(`Eclipse.glb 缺少 ${name}`)
    return part
  })
  const [, dial, seal, lid, left, right] = parts
  // Shake only the six rigid pieces. The incoming beam and its particles use the stable root.
  const mechanism = lid.parent!
  const base = mechanism.position.clone()
  const uniforms = {
    uClock: { value: 0 }, uCharge: { value: 0 }, uUnlock: { value: 0 }, uOpen: { value: 0 },
    uFlash: { value: 0 }, uWave: { value: 0 }, uRelease: { value: -1 }, uBeam: { value: 0 }, uBeamWidth: { value: 1 }, uContact: { value: 3.05 }
  }
  const radiance: T.MeshStandardMaterial[][] = parts.map(() => [])
  // Keep shared PBR textures, but give each rigid assembly independent emissive control.
  parts.forEach((part, i) => {
    part.traverse((child) => {
      if (!(child instanceof T.Mesh)) return
      const m = child.material as T.MeshStandardMaterial
      if (m.name === 'Stored radiance') {
        child.material = new T.ShaderMaterial({
          uniforms: { ...uniforms, volume: { value: noise } },
          vertexShader: `varying vec3 local;
            void main(){local=position;gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);}`,
          fragmentShader: reservoir
        })
        m.dispose()
      }
      if (['Solar core', 'Amber', 'Amethyst'].includes(m.name)) {
        radiance[i].push(m)
      }
      if (m.name === 'Gilt edges' || m.name === 'Bright chased gold') {
        m.onBeforeCompile = (shader) => {
          Object.assign(shader.uniforms, uniforms, { uInlay: { value: i === 0 ? 1 : 0.42 } })
          shader.vertexShader = 'varying vec3 vRelief;\n' + shader.vertexShader.replace(
            '#include <begin_vertex>', '#include <begin_vertex>\nvRelief = position;'
          )
          shader.fragmentShader = 'varying vec3 vRelief; uniform float uClock,uCharge,uUnlock,uInlay;\n' +
            shader.fragmentShader.replace('#include <emissivemap_fragment>', '#include <emissivemap_fragment>\n' + inlay)
        }
      }
    })
  })
  const energy = addEnergy(chest, uniforms, sequence.config.particles, noise)
  return {
    uniforms,
    resize: energy.resize,
    update() {
      const t = sequence.time, c = sequence.charge, u = sequence.unlock, o = sequence.opening
      const burst = smooth(sequence.release, 0, 0.1) * (1 - smooth(sequence.release, 0.1, 0.89))
      const pulse = 0.5 + 0.5 * Math.sin(t * 4.6 + c * 2)
      const peak = smooth(c, 0.68, 1) * (1 - smooth(u, 0.55, 1))
      const shake = peak * (0.62 + pulse * 0.38)
      mechanism.position.copy(base)
      mechanism.position.x += shake * 0.024 * Math.sin(t * 53)
      mechanism.position.y += shake * 0.015 * Math.sin(t * 42)
      mechanism.rotation.z = shake * 0.006 * Math.sin(t * 38)
      dial.rotation.z = -u * Math.PI * 0.5 - 0.035 * shake * Math.sin(t * 21)
      seal.position.z = 1.64 + 0.1 * Math.sin(u * Math.PI)
      const l = smooth(u, 0.16, 0.54), r = smooth(u, 0.42, 0.8)
      left.rotation.x = 2.78 * l
      right.rotation.x = 2.78 * r
      const loosen = 4 * smooth(u, 0.8, 1) + peak * (0.42 + 0.39 * Math.sin(t * 26))
      lid.rotation.x = -T.MathUtils.degToRad(T.MathUtils.lerp(loosen, sequence.config.angle, o))
      uniforms.uClock.value = t
      uniforms.uCharge.value = c
      uniforms.uUnlock.value = u * (1 - o * 0.77)
      uniforms.uOpen.value = o
      uniforms.uFlash.value = burst
      uniforms.uWave.value = sequence.release
      uniforms.uRelease.value = sequence.releaseTime
      const injection = 1 - smooth(o, 0, 0.74)
      uniforms.uBeamWidth.value = 0.66 + (2.1 * c + 0.66 * c * c) * injection
      uniforms.uBeam.value = sequence.config.beam * (0.085 + c * 1.48) * (0.06 + 0.94 * injection)
      uniforms.uContact.value = 3.05 + Math.sin(-lid.rotation.x) * 1.12 - smooth(o, 0.38, 0.74) * 1.36
      for (let i = 0; i < parts.length; i++) {
        for (const mat of radiance[i]) {
          if (mat.name === 'Amethyst') mat.emissiveIntensity = 0.55 + c * 1.55
          else if (i >= 4) {
            const local = i === 4 ? l : r
            mat.emissiveIntensity = 0.05 + c * 0.9 + 9 * Math.sin(local * Math.PI) + 1.4 * local
          } else mat.emissiveIntensity = 0.05 + (i === 2 ? 4.4 : 2.1) * c * (0.78 + pulse * 0.36) + 3 * burst
        }
      }
      energy.update()
    }
  }
}
export type ChestUniforms = ReturnType<typeof animateChest>['uniforms']
