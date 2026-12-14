import * as T from 'three'
import type { ChestUniforms } from './chest'
import { FullScreenQuad } from 'three/examples/jsm/postprocessing/Pass.js'
import type { Quality } from './quality'
import air from './air.glsl?raw'
export const fullscreen = `varying vec2 vUv;
void main(){ vUv=uv; gl_Position=vec4(position.xy,0.,1.); }`
export function scattering(
  camera: T.PerspectiveCamera,
  key: T.DirectionalLight,
  noise: T.Data3DTexture,
  depth: T.DepthTexture,
  chest: T.Group,
  energy: ChestUniforms
) {
  const target = new T.WebGLRenderTarget(1, 1, { type: T.HalfFloatType, depthBuffer: false })
  chest.updateWorldMatrix(true, false)
  const uniforms = {
    ...energy,
    steps: { value: 0 },
    chestSpace: { value: chest.matrixWorld.clone().invert() },
    anchor: { value: chest.localToWorld(new T.Vector3(0, 3.21, 0)) },
    volume: { value: noise },
    time: energy.uClock,
    toWorld: { value: camera.matrixWorld },
    unproject: { value: camera.projectionMatrixInverse },
    tDepth: { value: depth },
    shadowView: { value: key.shadow.matrix },
    shadowTex: { value: null as T.Texture | null }
  }
  const material = new T.ShaderMaterial({
    vertexShader: fullscreen,
    fragmentShader: air,
    uniforms,
    depthTest: false,
    depthWrite: false
  })
  const quad = new FullScreenQuad(material)
  return {
    texture: target.texture,
    chestSpace: uniforms.chestSpace,
    resize(w: number, h: number, q: Quality) {
      uniforms.steps.value = q.steps
      target.setSize(Math.ceil(w * q.air), Math.ceil(h * q.air))
    },
    render(renderer: T.WebGLRenderer) {
      uniforms.chestSpace.value.copy(chest.matrixWorld).invert()
      uniforms.anchor.value.set(0, energy.uContact.value, 0).applyMatrix4(chest.matrixWorld)
      uniforms.shadowTex.value = key.shadow.map!.texture
      renderer.setRenderTarget(target)
      quad.render(renderer)
    },
    dispose() {
      quad.dispose()
      material.dispose()
      target.dispose()
    }
  }
}
