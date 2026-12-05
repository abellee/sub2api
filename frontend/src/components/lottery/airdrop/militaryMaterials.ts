import { RepeatWrapping, SRGBColorSpace, TextureLoader, type Texture } from 'three'
import mudColor from './assets/brown_mud_02-diffuse.webp'
import mudNormal from './assets/brown_mud_02-nor_gl.webp'
import mudRough from './assets/brown_mud_02-rough.webp'
import grassColor from './assets/grass_path_3-diffuse.webp'
import grassNormal from './assets/grass_path_3-nor_gl.webp'
import grassRough from './assets/grass_path_3-rough.webp'
import fabricNormal from './assets/denim_fabric-nor_gl.webp'
import metalNormal from './assets/green_metal_rust-nor_gl.webp'
import metalRough from './assets/green_metal_rust-rough.webp'

export async function loadMilitaryMaterials(textures: Texture[], onProgress?: (progress: number) => void) {
  const loader = new TextureLoader()
  const urls = { mudColor, mudNormal, mudRough, grassColor, grassNormal, grassRough, fabricNormal, metalNormal, metalRough }
  let completed = 0
  const entries = await Promise.all(Object.entries(urls).map(async ([name, url]) => {
    try {
      const map = await loader.loadAsync(url)
      map.wrapS = map.wrapT = RepeatWrapping; map.anisotropy = 4
      if (name.endsWith('Color')) map.colorSpace = SRGBColorSpace
      map.repeat.set(name.startsWith('mud') || name.startsWith('grass') ? 8 : 2, name.startsWith('mud') || name.startsWith('grass') ? 8 : 2)
      textures.push(map)
      return [name, map] as const
    } catch { return [name, undefined] as const }
    finally { onProgress?.(++completed / Object.keys(urls).length) }
  }))
  return Object.fromEntries(entries) as Partial<Record<keyof typeof urls, Texture>>
}
export type MilitaryMaterials = Awaited<ReturnType<typeof loadMilitaryMaterials>>
