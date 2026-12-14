import * as T from 'three'
import { FullScreenQuad } from 'three/examples/jsm/postprocessing/Pass.js'
import { fullscreen } from './volumetricLighting'
import type { Assets } from './assets'
import sky from './sky.glsl?raw'

export function nebula(camera: T.PerspectiveCamera, assets: Assets) {
  const target = new T.WebGLRenderTarget(1, 1, { type: T.HalfFloatType, depthBuffer: false })
  const time = { value: 0 }
  const material = new T.ShaderMaterial({
    vertexShader: fullscreen,
    fragmentShader: sky,
    uniforms: {
      time,
      volume: { value: assets.noise },
      nebula: { value: assets.backdrop },
      toWorld: { value: camera.matrixWorld },
      unproject: { value: camera.projectionMatrixInverse }
    },
    depthTest: false, depthWrite: false
  })
  const quad = new FullScreenQuad(material)
  return {
    texture: target.texture,
    resize(w: number, h: number, scale: number) {
      target.setSize(Math.ceil(w * scale), Math.ceil(h * scale))
    },
    render(renderer: T.WebGLRenderer, t: number) {
      time.value = t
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
