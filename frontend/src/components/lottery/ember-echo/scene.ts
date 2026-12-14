import * as T from 'three'
import { animateChest } from './chest'
import type { ChestSequence } from './chestSequence'
import { loadAssets } from './assets'
import { qualityControl } from './quality'
import { stardust } from './environment'
import { buildCosmos } from './cosmic'
import { director } from './camera'
import { illuminate } from './lighting'
import { postProcessing } from './postProcessing'

export function mountCosmicRuins(
  canvas: HTMLCanvasElement,
  sequence: ChestSequence,
  updateAudio: () => void,
  events: {
    progress: (value: number) => void
    ready: () => void
    error: () => void
    stageChanged: (stage: ChestSequence['state']) => void
  }
) {
  const scene = new T.Scene(),
    camera = new T.PerspectiveCamera(38, 1, 0.15, 170)
  const renderer = new T.WebGLRenderer({ canvas, powerPreference: 'high-performance' })
  renderer.toneMapping = T.AgXToneMapping
  renderer.toneMappingExposure = 1.13
  renderer.shadowMap.enabled = true
  renderer.shadowMap.type = T.PCFSoftShadowMap
  const quality = qualityControl()
  const dust = stardust(scene)
  const rig = director(canvas, camera)
  let frame = 0,
    disposed = false
  const resources = loadAssets(renderer, events.progress)
  let chest: ReturnType<typeof animateChest>
  let light: ReturnType<typeof illuminate>, post: ReturnType<typeof postProcessing>
  function resize() {
    const w = canvas.clientWidth,
      h = canvas.clientHeight
    if (!w || !h) return
    const scale = Math.min(window.devicePixelRatio, 2, Math.sqrt(quality.current.pixels / (w * h)))
    renderer.setSize(Math.round(w * scale), Math.round(h * scale), false)
    rig.resize()
    chest.resize(canvas.width, canvas.height)
    dust.resize(quality.current)
    post.resize(canvas.width, canvas.height, quality.current)
    canvas.dataset.quality = quality.current.name
  }
  void resources
    .then((a) => {
      if (disposed) return
      const animateCosmos = buildCosmos(scene, a)
      chest = animateChest(a.models.Eclipse, sequence, a.noise)
      light = illuminate(renderer, scene, a.hdr, a.models.Eclipse, chest.uniforms)
      post = postProcessing(renderer, camera, scene, light.key, a, chest.uniforms)
      resize()
      window.addEventListener('resize', resize)
      let previous = performance.now(), t = 0
      function animate(now: number) {
        const elapsed = (now - previous) * 0.001
        previous = now
        const dt = Math.min(Math.max(elapsed, 0), 0.1)
        if (!document.hidden && quality.sample(elapsed)) resize()
        t += dt
        sequence.update(dt)
        updateAudio()
        chest.update()
        rig.update(dt, sequence.charge)
        camera.updateMatrixWorld()
        animateCosmos(t)
        dust.update(t)
        light.update(t)
        post.render(t)
        if (canvas.dataset.stage !== sequence.state) {
          canvas.dataset.stage = sequence.state
          events.stageChanged(sequence.state)
        }
        frame = requestAnimationFrame(animate)
      }
      animate(previous)
      canvas.dataset.ready = 'true'
      events.ready()
    })
    .catch((error) => {
      if (disposed) return
      console.error('暗紫宇宙遗迹场景加载失败', error)
      events.error()
    })
  return () => {
    disposed = true
    cancelAnimationFrame(frame)
    window.removeEventListener('resize', resize)
    rig.dispose()
    post?.dispose()
    light?.dispose()
    void resources.then(
      (a) => {
        const geometries = new Set<T.BufferGeometry>(),
          materials = new Set<T.Material>(),
          textures = new Set<T.Texture>([a.hdr, a.noise, a.backdrop])
        for (const root of [scene, ...Object.values(a.models)])
          root.traverse((o) => {
            if (o instanceof T.InstancedMesh) o.dispose()
            if (o instanceof T.Mesh || o instanceof T.Points) {
              geometries.add(o.geometry)
              for (const m of Array.isArray(o.material) ? o.material : [o.material]) materials.add(m)
            }
          })
        for (const m of materials)
          for (const v of Object.values(m)) if (v instanceof T.Texture) textures.add(v)
        for (const g of geometries) g.dispose()
        for (const m of materials) m.dispose()
        for (const t of textures) t.dispose()
      },
      () => {}
    )
    renderer.dispose()
    delete canvas.dataset.stage
    delete canvas.dataset.quality
    delete canvas.dataset.ready
  }
}
