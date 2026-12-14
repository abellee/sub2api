import * as T from 'three'
import type { ChestUniforms } from './chest'
import trailVertex from './trails.vert.glsl?raw'
import trailFragment from './trails.frag.glsl?raw'
import coreFragment from './heart.glsl?raw'

export function addEnergy(chest: T.Group, uniforms: ChestUniforms, count: number, noise: T.Data3DTexture) {
  const resolution = { value: new T.Vector2() }
  const geometry = new T.InstancedBufferGeometry()
  const vertices = [], triangles = []
  for (let i = 0; i <= 16; i++) {
    // Denser sampling around the luminous head.
    const t = (i / 16) ** 2
    vertices.push(t, -1, 0, t, 1, 0)
    const k = i * 2
    if (i) triangles.push(k - 2, k - 1, k, k - 1, k + 1, k)
  }
  geometry.setAttribute('position', new T.Float32BufferAttribute(vertices, 3))
  geometry.setIndex(triangles)
  geometry.instanceCount = count
  const trails = new T.Mesh(geometry, new T.ShaderMaterial({
    uniforms: { ...uniforms, resolution },
    vertexShader: trailVertex,
    fragmentShader: trailFragment,
    blending: T.AdditiveBlending, transparent: true, depthWrite: false, side: T.DoubleSide,
    forceSinglePass: true
  }))
  trails.frustumCulled = false
  chest.add(trails)

  const heart = new T.Group()
  const kernel = new T.Mesh(new T.IcosahedronGeometry(0.306, 5), new T.ShaderMaterial({
    uniforms: { ...uniforms, volume: { value: noise } },
    vertexShader: `varying vec3 local, viewNormal;
      void main(){local=position;viewNormal=normalMatrix*normal;
      gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);}`,
    fragmentShader: coreFragment
  }))
  heart.add(kernel)
  const hoops = [0, 1, 2].map((i) => {
    const ring = new T.Group()
    const gold = new T.MeshStandardMaterial({ color: 0xe7ad66, metalness: 0.86, roughness: 0.25,
      emissive: i === 1 ? 0x7938ff : 0xff9a22, emissiveIntensity: i === 1 ? 2.45 : 1.45 })
    const radius = 0.415 + i * 0.132
    const arc = new T.TorusGeometry(radius, i === 0 ? 0.019 : 0.014, 8, 42, 2.64)
    for (const offset of [0, Math.PI]) {
      const band = new T.Mesh(arc, gold)
      band.rotation.z = offset
      ring.add(band)
    }
    heart.add(ring)
    return ring
  })
  chest.add(heart)
  return {
    resize(w: number, h: number) { resolution.value.set(w, h) },
    update() {
      const t = uniforms.uClock.value, open = uniforms.uOpen.value
      heart.visible = open > 0.02
      heart.position.set(0, 0.81 + 1.97 * T.MathUtils.smoothstep(open, 0.03, 1) + 0.042 * Math.sin(t * 2), 0.26)
      kernel.rotation.y = t * 0.76
      hoops.forEach((ring, i) => {
        ring.rotation.set(0.72 * Math.sin(t * 0.85 + i * 2), 0.72 * Math.cos(t + i * 1.86), t * (i === 1 ? -1.37 : 0.94) + i)
      })
    }
  }
}
