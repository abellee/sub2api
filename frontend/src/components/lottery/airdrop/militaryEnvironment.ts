import {
  Box3, BufferAttribute, BufferGeometry, Color, DoubleSide, Group, IcosahedronGeometry,
  Mesh, MeshStandardMaterial, PlaneGeometry, Vector2, Vector3, type Scene, type Texture
} from 'three'
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js'
import { MeshoptDecoder } from 'three/addons/libs/meshopt_decoder.module.js'
import type { MilitaryMaterials } from './militaryMaterials'
import firUrl from './assets/fir-sapling.glb?url'
import flowerUrl from './assets/flower-gazania.glb?url'

export function featherTerrain(material: MeshStandardMaterial, grassCover = false, wind?: { value: number }) {
  material.transparent = true
  material.onBeforeCompile = shader => {
    shader.vertexShader = shader.vertexShader.replace('#include <common>', '#include <common>\nvarying vec3 vTerrainWorld;')
      .replace('#include <project_vertex>', '#include <project_vertex>\nvTerrainWorld=(modelMatrix*vec4(transformed,1.)).xyz;')
    if (wind) {
      shader.uniforms.breezeTime = wind
      shader.vertexShader = shader.vertexShader.replace('#include <common>', '#include <common>\nuniform float breezeTime;')
        .replace('#include <begin_vertex>', '#include <begin_vertex>\ntransformed.x += sin(breezeTime*1.6+position.z*2.)*clamp(position.y,0.,2.)*.012;')
    }
    shader.fragmentShader = shader.fragmentShader.replace('#include <common>', '#include <common>\nvarying vec3 vTerrainWorld;')
      .replace('#include <dithering_fragment>', `#include <dithering_fragment>
        float terrainRadius=length(vTerrainWorld.xz);
        gl_FragColor.a *= 1.-smoothstep(3.4,8.5,terrainRadius);
        ${grassCover ? 'gl_FragColor.a *= smoothstep(1.7,3.1,terrainRadius);' : ''}`)
  }
  material.customProgramCacheKey = () => `terrain-feather-${grassCover}-${!!wind}`
  return material
}

export async function addMilitaryEnvironment(scene: Scene, maps: MilitaryMaterials, textures: Texture[]) {
  const breeze = { value: 0 }
  let seed = 84281
  const random = () => { seed = (seed * 1664525 + 1013904223) >>> 0; return seed / 4294967296 }
  const geometry = new PlaneGeometry(20, 20, 100, 100); geometry.rotateX(-Math.PI / 2)
  const vertices = geometry.getAttribute('position')
  for (let i = 0; i < vertices.count; i++) {
    const x = vertices.getX(i), z = vertices.getZ(i), outside = Math.min(1, Math.max(0, Math.hypot(x, z) - 1.7) / 3)
    vertices.setY(i, -0.035 + outside * (Math.sin(x * 0.7) * Math.cos(z * 0.9) * 0.09 + Math.sin(x * 2 + z) * 0.025))
  }
  geometry.computeVertexNormals()
  const ground = new Mesh(geometry, featherTerrain(new MeshStandardMaterial({ color: maps.mudColor ? '#b1a696' : '#574735', map: maps.mudColor, normalMap: maps.mudNormal, normalScale: new Vector2(1.1, 1.1), roughnessMap: maps.mudRough, roughness: 0.97 })))
  ground.receiveShadow = true; scene.add(ground)
  const grassCover = new Mesh(geometry, featherTerrain(new MeshStandardMaterial({ color: '#97967d', map: maps.grassColor, normalMap: maps.grassNormal, roughnessMap: maps.grassRough, normalScale: new Vector2(0.8, 0.8), roughness: 1, depthWrite: false }), true))
  grassCover.position.y = 0.006; grassCover.receiveShadow = true; scene.add(grassCover)

  const grassVertices: number[] = [], colors: number[] = []
  const color = new Color()
  for (let i = 0; i < 2400; i++) {
    const x = (random() - 0.5) * 17, z = (random() - 0.5) * 17
    if (Math.abs(x) < 1.7 && Math.abs(z) < 1.45 || random() < 0.16) continue
    const groundY = -0.02 + Math.min(1, Math.max(0, Math.hypot(x, z) - 1.7) / 3) * (Math.sin(x * 0.7) * Math.cos(z * 0.9) * 0.09 + Math.sin(x * 2 + z) * 0.025)
    for (let b = 0; b < 4; b++) {
      const a = random() * Math.PI * 2, h = 0.15 + random() ** 2 * 0.46, w = 0.015 + random() * 0.025
      const ox = x + (random() - 0.5) * 0.18, oz = z + (random() - 0.5) * 0.18
      const dx = Math.cos(a), dz = Math.sin(a), bend = 0.08 + random() * 0.15
      const base = [ox - dx * w, groundY, oz - dz * w, ox + dx * w, groundY, oz + dz * w]
      const middle = [ox + bend * 0.3 - dx * w * 0.6, groundY + h * 0.6, oz - dz * w * 0.6, ox + bend * 0.3 + dx * w * 0.6, groundY + h * 0.6, oz + dz * w * 0.6]
      grassVertices.push(...base.slice(0, 3), ...base.slice(3), ...middle.slice(0, 3), ...base.slice(3), ...middle.slice(3), ...middle.slice(0, 3), ...middle.slice(0, 3), ...middle.slice(3), ox + bend, groundY + h, oz)
      color.setHSL(0.19 + random() * 0.07, 0.2 + random() * 0.22, 0.14 + random() * 0.12)
      for (let v = 0; v < 9; v++) {
        const shade = v === 8 ? 1.3 : v < 3 ? 0.7 : 1
        colors.push(color.r * shade, color.g * shade, color.b * shade)
      }
    }
  }
  const grassGeometry = new BufferGeometry()
  grassGeometry.setAttribute('position', new BufferAttribute(new Float32Array(grassVertices), 3))
  grassGeometry.setAttribute('color', new BufferAttribute(new Float32Array(colors), 3)); grassGeometry.computeVertexNormals()
  const grass = new Mesh(grassGeometry, featherTerrain(new MeshStandardMaterial({ vertexColors: true, side: DoubleSide, roughness: 1 }), false, breeze))
  grass.receiveShadow = true; scene.add(grass)

  const stones = new Group(), stoneGeometry = new IcosahedronGeometry(1, 0)
  const stoneMaterial = featherTerrain(new MeshStandardMaterial({ color: '#655e4d', roughness: 1 }))
  for (let i = 0; i < 75; i++) {
    const x = (random() - 0.5) * 16, z = (random() - 0.5) * 16
    if (Math.abs(x) < 1.5 && Math.abs(z) < 1.3) continue
    const rock = new Mesh(stoneGeometry, stoneMaterial), size = 0.025 + random() ** 3 * 0.12
    rock.position.set(x, size * 0.25 - 0.02, z); rock.scale.set(size * 1.5, size * 0.6, size)
    rock.rotation.set(random(), random(), random()); rock.castShadow = true; stones.add(rock)
  }
  scene.add(stones)

  const loader = new GLTFLoader().setMeshoptDecoder(MeshoptDecoder)
  const plants = await Promise.allSettled([loader.loadAsync(firUrl), loader.loadAsync(flowerUrl)])
  plants.forEach((result, kind) => {
    if (result.status !== 'fulfilled') return
    const source = result.value.scene
    source.traverse(node => {
      if (!(node instanceof Mesh)) return
      const materials = (Array.isArray(node.material) ? node.material : [node.material]) as MeshStandardMaterial[]
      materials.forEach(mat => {
        featherTerrain(mat, false, breeze)
        for (const key of ['map', 'normalMap', 'roughnessMap', 'metalnessMap', 'aoMap', 'emissiveMap'] as const) {
          const texture = mat[key]; if (texture) textures.push(texture)
        }
      })
      node.castShadow = true; node.receiveShadow = true
    })
    const bounds = new Box3().setFromObject(source), size = bounds.getSize(new Vector3()), center = bounds.getCenter(new Vector3())
    source.position.add(new Vector3(-center.x, -bounds.min.y, -center.z))
    const locations = kind === 0
      ? [[-5.5, -1.8, 3.6], [-4.1, -4.5, 4.2], [-1.4, -6.8, 3.7], [1.6, -7.2, 4.5]]
      : Array.from({ length: 28 }, () => {
        const angle = random() * Math.PI * 2, radius = 2.1 + random() * 3.8
        return [Math.cos(angle) * radius, Math.sin(angle) * radius, 0.2 + random() * 0.3]
      })
    for (const [x, z, height] of locations) {
      const root = new Group(); root.add(source.clone(true)); root.scale.setScalar(height! / Math.max(0.01, size.y))
      root.position.set(x!, -0.025, z!); root.rotation.y = random() * Math.PI * 2; scene.add(root)
      // Keep the entire crown outside the crate's landing / lid clearance.
      if (kind === 0) {
        const clearance = 1.9 + Math.hypot(size.x, size.z) * root.scale.x / 2
        const distance = Math.hypot(root.position.x, root.position.z)
        if (distance < clearance) { root.position.x *= clearance / distance; root.position.z *= clearance / distance }
      }
    }
  })
  return { update: (seconds: number) => { breeze.value = seconds } }
}
