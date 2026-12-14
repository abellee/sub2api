import * as T from 'three'
import type { ChestUniforms } from './chest'
import { EffectComposer } from 'three/examples/jsm/postprocessing/EffectComposer.js'
import { RenderPass } from 'three/examples/jsm/postprocessing/RenderPass.js'
import { ShaderPass } from 'three/examples/jsm/postprocessing/ShaderPass.js'
import { UnrealBloomPass } from 'three/examples/jsm/postprocessing/UnrealBloomPass.js'
import { OutputPass } from 'three/examples/jsm/postprocessing/OutputPass.js'
import { scattering, fullscreen } from './volumetricLighting'
import type { Assets } from './assets'
import { nebula } from './nebula'
import { starfield } from './environment'
import type { Quality } from './quality'
import rift from './rift.glsl?raw'
import screen from './screen.glsl?raw'
import finish from './finish.glsl?raw'

export function postProcessing(
  renderer: T.WebGLRenderer,
  camera: T.PerspectiveCamera,
  scene: T.Scene,
  key: T.DirectionalLight,
  a: Assets,
  energy: ChestUniforms
) {
  const depth = new T.DepthTexture(1, 1)
  const hdr = new T.WebGLRenderTarget(1, 1, { type: T.HalfFloatType, depthTexture: depth, samples: 4 })
  const renderPass = new RenderPass(scene, camera)
  const air = scattering(camera, key, a.noise, depth, a.models.Eclipse, energy)
  const clouds = nebula(camera, a)
  const stars = starfield(camera)
  const composer = new EffectComposer(
    renderer,
    new T.WebGLRenderTarget(1, 1, { type: T.HalfFloatType, depthBuffer: false })
  )
  const time = { value: 0 }
  const uniforms = {
    ...energy,
    chestSpace: air.chestSpace,
    beauty: { value: hdr.texture },
    shafts: { value: air.texture },
    tDepth: { value: depth },
    volume: { value: a.noise },
    skyMap: { value: clouds.texture },
    starMap: { value: stars.texture },
    time,
    toWorld: { value: camera.matrixWorld },
    unproject: { value: camera.projectionMatrixInverse },
    projectView: { value: camera.projectionMatrix }
  }
  composer.addPass(
    new ShaderPass(
      new T.ShaderMaterial({
        vertexShader: fullscreen,
        fragmentShader: rift + screen,
        uniforms,
        depthTest: false,
        depthWrite: false
      })
    )
  )
  composer.addPass(new UnrealBloomPass(new T.Vector2(1, 1), 0.34, 0.61, 0.95))
  composer.addPass(
    new ShaderPass({
      vertexShader: fullscreen,
      fragmentShader: finish,
      uniforms: { tDiffuse: { value: null } }
    })
  )
  composer.addPass(new OutputPass())
  return {
    resize(w: number, h: number, q: Quality) {
      hdr.setSize(w, h)
      air.resize(w, h, q)
      stars.resize(w, h, q)
      clouds.resize(w, h, q.sky)
      composer.setSize(w, h)
    },
    render(t: number) {
      time.value = t
      renderPass.render(renderer, hdr, hdr, 0, false)
      clouds.render(renderer, t)
      stars.render(renderer, t)
      air.render(renderer)
      renderer.setRenderTarget(null)
      composer.render()
    },
    dispose() {
      hdr.dispose()
      air.dispose()
      stars.dispose()
      clouds.dispose()
      renderPass.dispose()
      for (const pass of composer.passes) pass.dispose()
      composer.dispose()
    }
  }
}
