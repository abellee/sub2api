import * as T from 'three'
import { KTX2Loader } from 'three/examples/jsm/loaders/KTX2Loader.js'

export async function materialLibrary(renderer: T.WebGLRenderer, base: string, manager: T.LoadingManager) {
  const ktx = new KTX2Loader(manager)
    .setTranscoderPath(base + 'basis/')
    .detectSupport(renderer)
    .setWorkerLimit(3)
  const jpg = new T.TextureLoader(manager)
  async function load(id: string, channel: string, packed: boolean) {
    const ultra =
      id === 'dark_rock_02' &&
      channel === 'color' &&
      renderer.capabilities.maxTextureSize >= 8192 &&
      renderer.domElement.clientWidth >= 1200
    const path = `${base}textures/${id}/${channel}${ultra ? '8k' : ''}`
    const tex = await (packed ? ktx.loadAsync(path + '.ktx2') : jpg.loadAsync(path + '.jpg'))
    tex.colorSpace = channel === 'color' ? T.SRGBColorSpace : T.NoColorSpace
    tex.wrapS = tex.wrapT = T.RepeatWrapping
    tex.flipY = false
    tex.anisotropy = 8
    return tex
  }
  async function stone(id: string, tint: number, rough: number) {
    const [map, normalMap, arm] = await Promise.all(
      ['color', 'normal', 'arm'].map((key) => load(id, key, true))
    )
    return new T.MeshStandardMaterial({
      map,
      normalMap,
      roughnessMap: arm,
      aoMap: arm,
      normalScale: new T.Vector2(0.85, 0.85),
      color: tint,
      roughness: rough,
      metalness: 0.13
    })
  }
  async function lightmap(name: string) {
    const t = await jpg.loadAsync(`${base}models/sanctum/${name}.jpg`)
    t.flipY = false
    t.channel = 1
    return t
  }
  try {
    const [Basalt, Paving, metal, steel, gold, Sentinel, Sanctuary] = await Promise.all([
      stone('dark_rock_02', 0x8e8ea8, 0.94),
      stone('monastery_stone_floor', 0x40405a, 0.85),
      Promise.all(['color', 'normal', 'roughness', 'metalness'].map((key) => load('Metal017', key, false))),
      load('Metal046B', 'color', false),
      load('Metal048C', 'color', false),
      lightmap('Sentinel'),
      lightmap('Sanctuary')
    ])
    const [map, normalMap, roughnessMap, metalnessMap] = metal
    const Bronze = new T.MeshStandardMaterial({
      map,
      normalMap,
      roughnessMap,
      metalnessMap,
      color: 0xffb868,
      metalness: 0.85,
      roughness: 0.78
    })
    const Solar = Bronze.clone(),
      Filigree = Bronze.clone()
    for (const m of [Solar, Filigree]) {
      m.emissive.set(0xff852b)
      m.emissiveMap = map
      m.emissiveIntensity = m === Solar ? 14 : 2.8
    }
    const surfaces: Record<string, T.MeshStandardMaterial> = { Basalt, Paving, Bronze, Solar, Filigree }
    const bakes: Record<string, T.Texture> = { Sentinel, Sanctuary }
    const cache = new Map<string, T.MeshStandardMaterial>()
    return (model: string, source: T.MeshStandardMaterial, assembly = '') => {
      const name = source.name
      const key = model + assembly + name
      if (!cache.has(key)) {
        const mat = model === 'Eclipse' ? source.clone() : surfaces[name].clone()
        if (model === 'Eclipse') {
          mat.envMapIntensity = 1.05
          if (['Ancient bronze', 'Patinated recess', 'Obsidian | blued steel', 'Gilt edges', 'Bright chased gold'].includes(name)) {
            mat.metalnessMap = metalnessMap
            mat.normalMap = normalMap
            mat.normalScale.setScalar(0.24)
            mat.roughnessMap = roughnessMap
            mat.roughness = 0.7
          }
          if (name === 'Ancient bronze' || name === 'Patinated recess') {
            mat.map = map
            mat.roughness = 0.78
          } else if (name === 'Obsidian | blued steel') {
            mat.map = steel
          } else if (name === 'Gilt edges' || name === 'Bright chased gold') {
            mat.map = gold
          } else if (name === 'Amethyst') {
            // HDR reflections and bloom were tinting the gem green and breaking its highlight into blocks.
            mat.color.set(0xb18aff)
            mat.emissive.set(0x6b25ee)
            mat.emissiveIntensity = 0.55
            mat.metalness = 0
            mat.roughness = 0.62
            mat.envMapIntensity = 0
          }
        }
        mat.name = name
        if (bakes[model]) {
          mat.lightMap = bakes[model]
          mat.lightMapIntensity = 4.2
        }
        cache.set(key, mat)
      }
      return cache.get(key)!
    }
  } finally {
    ktx.dispose()
  }
}
