import * as T from 'three'
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js'
import { MeshoptDecoder } from 'three/examples/jsm/libs/meshopt_decoder.module.js'
import { HDRLoader } from 'three/examples/jsm/loaders/HDRLoader.js'
import { materialLibrary } from './materials'

const base = '/campaign/ember-echo/assets/'
const paths = {
  Sentinel: 'sanctum/Sentinel',
  Astrolabe: 'sanctum/Astrolabe',
  Sanctuary: 'sanctum/Sanctuary',
  Eclipse: 'sanctum/Eclipse',
  cliff: 'scans/boulder_01',
  shard: 'scans/rock_07',
  farCliff: 'scans/boulder_01-far',
  abbey: 'ruins/ruined-gothic-abbey-far',
  broken: 'ruins/ancient-ruins-far',
  colonnade: 'ruins/ancient-ruins',
  bridge: 'ruins/roman-aqueduct-far',
  quartz: 'ruins/quartz-crystal-cluster'
}
export type Model = keyof typeof paths
export type Assets = Awaited<ReturnType<typeof loadAssets>>
export async function loadAssets(renderer: T.WebGLRenderer, onProgress?: (progress: number) => void) {
  const manager = new T.LoadingManager()
  manager.setURLModifier(url => url.endsWith('/basis_transcoder.js') ? `${url}?v=csp1` : url)
  manager.onProgress = (_url, loaded, total) => onProgress?.(Math.round((loaded / total) * 100))
  manager.onError = (url) => console.error('遗迹资源加载失败', url)
  const gltf = new GLTFLoader(manager).setMeshoptDecoder(MeshoptDecoder)
  const [surfaces, entries, hdr, bytes, backdrop] = await Promise.all([
    materialLibrary(renderer, base, manager),
    Promise.all(
      (Object.keys(paths) as Model[]).map(
        async (name) => [name, (await gltf.loadAsync(`${base}models/${paths[name]}.glb`)).scene] as const
      )
    ),
    new HDRLoader(manager).loadAsync(base + 'hdri/studio_small_03.hdr'),
    new T.FileLoader(manager)
      .setResponseType('arraybuffer')
      .loadAsync(base + 'environment/perlin-worley-96.raw'),
    new T.TextureLoader(manager).loadAsync(base + 'environment/carina-nebula-nasa.jpg')
  ])
  const models = {} as Record<Model, T.Group>
  for (const [name, model] of entries) {
    const root = new T.Group()
    models[name] = root
    root.add(model)
    const local = paths[name].startsWith('sanctum/')
    if (local) {
      if (name === 'Sentinel' || name === 'Astrolabe') model.position.x = -18
    } else {
      const bounds = new T.Box3().setFromObject(model),
        size = bounds.getSize(new T.Vector3())
      model.position.copy(bounds.getCenter(new T.Vector3())).negate()
      model.position.y = -bounds.min.y
      root.scale.set(1 / size.x, 1 / size.y, 1 / size.z)
    }
    model.traverse((o) => {
      if (!(o instanceof T.Mesh)) return
      o.castShadow = o.receiveShadow = true
      const m = o.material as T.MeshStandardMaterial
      if (local) {
        o.material = surfaces(name, m, name === 'Eclipse' ? o.parent!.name : '')
        m.dispose()
        return
      }
      if (name === 'quartz') {
        const gem = new T.MeshPhysicalMaterial({
          map: m.map,
          normalMap: m.normalMap,
          color: 0x9652ff,
          roughness: 0.21,
          metalness: 0.23,
          ior: 1.54,
          clearcoat: 0.7,
          iridescence: 0.32,
          emissiveMap: m.map,
          emissive: 0x6720e8,
          emissiveIntensity: 0.8
        })
        o.material = gem
        m.dispose()
      } else {
        m.color.set(paths[name].startsWith('scans') ? 0x444157 : 0x373249)
        m.roughness = 1
        if (name === 'shard') {
          // Wet scan highlights should not turn loose, dry rubble into mirrors.
          m.onBeforeCompile = (shader: T.WebGLProgramParametersWithUniforms) => {
            shader.fragmentShader = shader.fragmentShader.replace(
              '#include <roughnessmap_fragment>',
              `#include <roughnessmap_fragment>
     roughnessFactor=.65+.35*roughnessFactor;`
            )
          }
        }
        if (m.roughnessMap && paths[name].startsWith('scans')) m.aoMap = m.roughnessMap
      }
    })
  }
  hdr.mapping = T.EquirectangularReflectionMapping
  backdrop.colorSpace = T.SRGBColorSpace
  const noise = new T.Data3DTexture(new Uint8Array(bytes as ArrayBuffer), 96, 96, 96)
  noise.format = T.RedFormat
  noise.minFilter = noise.magFilter = T.LinearFilter
  noise.wrapR = noise.wrapS = noise.wrapT = T.RepeatWrapping
  noise.needsUpdate = true
  return { models, hdr, noise, backdrop }
}
