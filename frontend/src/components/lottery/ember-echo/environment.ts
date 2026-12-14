import * as T from 'three'
import dustVertex from './dust.vert.glsl?raw'
import dustFragment from './dust.frag.glsl?raw'
import starVertex from './stars.vert.glsl?raw'
import starFragment from './stars.frag.glsl?raw'
import { levels, type Quality } from './quality'

function randomSequence(seed: number) {
  return () => (seed = (seed * 16807) % 2147483647) / 2147483647
}

export function stardust(scene: T.Scene) {
  const random = randomSequence(719)
  const count = levels[2].dust
  const geometry = new T.InstancedBufferGeometry()
  geometry.setAttribute('position', new T.Float32BufferAttribute([-1, -1, 0, 1, -1, 0, 1, 1, 0, -1, 1, 0], 3))
  geometry.setIndex([0, 1, 2, 0, 2, 3])
  const data = new Float32Array(count * 4)
  for (let i = 0; i < count; i++) {
    const depth = 3 + 95 * Math.sqrt(random())
    data.set([(random() - 0.5) * depth * 1.7, 5 + (random() - 0.6) * depth, 33 - depth, random()], i * 4)
  }
  geometry.setAttribute('seed', new T.InstancedBufferAttribute(data, 4))
  const time = { value: 0 }
  const material = new T.ShaderMaterial({
    uniforms: { time },
    transparent: true,
    blending: T.AdditiveBlending,
    depthWrite: false,
    vertexShader: dustVertex,
    fragmentShader: dustFragment
  })
  const particles = new T.Mesh(geometry, material)
  particles.frustumCulled = false
  scene.add(particles)
  return {
    resize(q: Quality) { geometry.instanceCount = q.dust },
    update(t: number) { time.value = t }
  }
}

// Keep stars at native resolution so a subpixel star survives the nebula upscale.
export function starfield(camera: T.PerspectiveCamera) {
  const random = randomSequence(2513)
  const geometry = new T.BufferGeometry()
  const positions: number[] = [], traits: number[] = []
  while (traits.length < levels[2].stars * 3) {
    const x = random() * 2.6 - 1.3, y = random() * 1.9 - 0.95
    const lane = y - 0.31 * x - 0.1 + 0.08 * Math.cos(9 * x)
    const density = 0.22 + 0.15 * Math.sin(x * 17 + y * 9) + 0.61 * Math.exp(-lane * lane * 48)
    if (random() > density) continue
    const depth = 310 + random() ** 2 * 1950
    positions.push(x * depth, 5.1 + y * depth, 33 - depth)
    traits.push(random(), random(), random())
  }
  geometry.setAttribute('position', new T.Float32BufferAttribute(positions, 3))
  geometry.setAttribute('traits', new T.Float32BufferAttribute(traits, 3))
  const uniforms = { time: { value: 0 }, resolution: { value: 1 } }
  const material = new T.ShaderMaterial({
    uniforms, vertexShader: starVertex, fragmentShader: starFragment,
    transparent: true, blending: T.AdditiveBlending, depthTest: false, depthWrite: false
  })
  const stars = new T.Points(geometry, material)
  stars.frustumCulled = false
  const target = new T.WebGLRenderTarget(1, 1, { type: T.HalfFloatType, depthBuffer: false })
  return {
    texture: target.texture,
    resize(w: number, h: number, q: Quality) {
      target.setSize(w, h)
      uniforms.resolution.value = Math.max(0.75, h / 900)
      geometry.setDrawRange(0, q.stars)
    },
    render(renderer: T.WebGLRenderer, t: number) {
      uniforms.time.value = t
      renderer.setRenderTarget(target)
      renderer.render(stars, camera)
    },
    dispose() {
      geometry.dispose()
      material.dispose()
      target.dispose()
    }
  }
}
