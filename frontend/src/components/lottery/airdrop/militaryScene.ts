import {
  ACESFilmicToneMapping, HemisphereLight, BoxGeometry, BufferAttribute, BufferGeometry,
  CanvasTexture, CylinderGeometry, DirectionalLight, DoubleSide, Group,
  Line, LineBasicMaterial, Mesh, MeshStandardMaterial, PerspectiveCamera,
  PCFSoftShadowMap, PlaneGeometry, Scene, SRGBColorSpace,
  Plane, PointLight, Raycaster, SphereGeometry, TextureLoader, Vector2, Vector3, WebGLRenderer, type Material, type Texture
} from 'three'
import { RoundedBoxGeometry } from 'three/addons/geometries/RoundedBoxGeometry.js'
import type { AirdropPhase } from './effects'
import { addMilitaryEnvironment } from './militaryEnvironment'
import { loadMilitaryMaterials } from './militaryMaterials'
import { createMilitaryFocus } from './militaryFocus'
import { canopyPoint, CLOTH_COLS, CLOTH_ROWS, createLandingCloth, createLooseRope, flutterCloth, LANDING_SECONDS, type ClothGrab } from './landingPhysics'
import { offscreenDropHeight, setAirdropCamera } from './militaryFraming'

const clamp = (v: number) => Math.min(1, Math.max(0, v))
const smooth = (v: number) => { const t = clamp(v); return t * t * (3 - 2 * t) }

export async function createMilitaryScene(host: HTMLElement, lidImageUrl?: string) {
  const textures: Texture[] = []
  const maps = await loadMilitaryMaterials(textures)
  const renderer = new WebGLRenderer({ alpha: true, antialias: true, powerPreference: 'low-power' })
  renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.75))
  renderer.outputColorSpace = SRGBColorSpace
  renderer.toneMapping = ACESFilmicToneMapping
  renderer.toneMappingExposure = 1.1
  renderer.shadowMap.enabled = true
  renderer.shadowMap.type = PCFSoftShadowMap
  renderer.setClearColor(0x000000, 0)
  host.appendChild(renderer.domElement)
  const scene = new Scene()
  const camera = new PerspectiveCamera(42, 1, 0.2, 60)
  const focusPass = createMilitaryFocus(renderer, camera)
  let fitScale = 1, entryHeight = 10, flightProgress = 0
  camera.position.set(5.5, 3.7, 7)
  camera.lookAt(0, 2.02, 0)
  scene.add(new HemisphereLight(0xc9d9e3, 0x57432b, 2))
  const key = new DirectionalLight(0xffe9c9, 3.6)
  key.position.set(-3, 7, 5); key.castShadow = true
  key.shadow.mapSize.set(1024, 1024)
  key.shadow.camera.left = -4; key.shadow.camera.right = 4
  key.shadow.camera.top = 6; key.shadow.camera.bottom = -4
  key.shadow.normalBias = 0.025
  scene.add(key)
  const rim = new DirectionalLight(0xb4d9ec, 2.2)
  rim.position.set(4, 4, -4); scene.add(rim)
  const environment = await addMilitaryEnvironment(scene, maps, textures)
  function texture(base: string, fabric: boolean) {
    const canvas = document.createElement('canvas'); canvas.width = 512; canvas.height = 512
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('Canvas texture unavailable')
    ctx.fillStyle = base; ctx.fillRect(0, 0, 512, 512)
    let seed = 2917
    const random = () => { seed = (seed * 1664525 + 1013904223) >>> 0; return seed / 4294967296 }
    for (let i = 0; i < 14000; i++) {
      ctx.fillStyle = random() > 0.5 ? 'rgba(255,245,218,.055)' : 'rgba(0,8,3,.07)'
      ctx.fillRect(random() * 512, random() * 512, fabric ? 1 : 2, fabric ? 3 : 2)
    }
    if (fabric) {
      ctx.strokeStyle = 'rgba(15,24,16,.12)'; ctx.lineWidth = 0.7
      for (let i = 0; i < 512; i += 4) {
        ctx.beginPath(); ctx.moveTo(i, 0); ctx.lineTo(i, 512); ctx.stroke()
        ctx.beginPath(); ctx.moveTo(0, i); ctx.lineTo(512, i); ctx.stroke()
      }
      for (let x = 32; x < 512; x += 96) {
        ctx.fillStyle = 'rgba(16,22,16,.18)'; ctx.fillRect(x, 0, 3, 512)
        ctx.setLineDash([2, 3]); ctx.strokeStyle = 'rgba(225,219,178,.27)'
        ctx.beginPath(); ctx.moveTo(x + 5, 0); ctx.lineTo(x + 5, 512); ctx.stroke()
      }
    } else {
      for (let i = 0; i < 130; i++) {
        const x = random() * 512, y = random() * 512
        ctx.strokeStyle = random() > 0.5 ? 'rgba(203,181,141,.35)' : 'rgba(31,26,16,.4)'
        ctx.lineWidth = 0.5 + random() * 1.2
        ctx.beginPath(); ctx.moveTo(x, y); ctx.lineTo(x + 1 + random() * 14, y + random() * 2); ctx.stroke()
      }
    }
    const map = new CanvasTexture(canvas); map.colorSpace = SRGBColorSpace
    map.anisotropy = Math.min(4, renderer.capabilities.getMaxAnisotropy()); textures.push(map)
    return map
  }
  const redMap = texture('#a53a2b', false), blueMap = texture('#27678b', true)
  const khakiMap = texture('#7b7c5c', true), chuteMap = texture('#a8a184', true)
  function material(color: number, roughness = 0.8, metalness = 0.05, map?: Texture) {
    return new MeshStandardMaterial({ color, roughness, metalness, ...(map ? { map, bumpMap: map, bumpScale: 0.018 } : {}) })
  }
  const red = material(0xffffff, 0.79, 0.25, redMap)
  red.normalMap = maps.metalNormal || null; red.roughnessMap = maps.metalRough || null
  const metal = material(0x4c5046, 0.65, 0.65)
  const edge = material(0x8c8972, 0.6, 0.65)
  const strap = material(0xffffff, 0.98, 0, khakiMap)
  const dark = material(0x141b17, 1)
  const interior = material(0x414831, 0.98)
  const blue = material(0xffffff, 0.93, 0, blueMap); blue.side = DoubleSide
  const clothMat = material(0xffffff, 0.95, 0, chuteMap); clothMat.side = DoubleSide
  for (const fabric of [blue, clothMat, strap]) { fabric.normalMap = maps.fabricNormal || null; fabric.normalScale.set(0.45, 0.45) }
  const box = new Group(); scene.add(box)
  function block(parent: Group, w: number, h: number, d: number, mat: Material, x: number, y: number, z: number, bevel = 0.02) {
    const mesh = new Mesh(bevel ? new RoundedBoxGeometry(w, h, d, 2, bevel) : new BoxGeometry(w, h, d), mat)
    mesh.position.set(x, y, z); mesh.castShadow = true; mesh.receiveShadow = true; parent.add(mesh)
    return mesh
  }
  // Hollow container: results reveal an actual cavity rather than a solid cube.
  block(box, 2.28, 0.13, 1.8, metal, 0, 0.12, 0)
  block(box, 2.23, 1.28, 0.12, red, 0, 0.84, 0.86)
  block(box, 2.23, 1.28, 0.12, red, 0, 0.84, -0.86)
  block(box, 0.12, 1.28, 1.7, red, -1.08, 0.84, 0)
  block(box, 0.12, 1.28, 1.7, red, 1.08, 0.84, 0)
  block(box, 2.03, 0.08, 1.55, interior, 0, 0.23, 0)
  for (const x of [-1.12, 1.12]) for (const z of [-0.91, 0.91]) {
    block(box, 0.095, 1.38, 0.095, metal, x, 0.85, z)
    for (const y of [0.25, 0.7, 1.43]) {
      const bolt = new Mesh(new CylinderGeometry(0.025, 0.025, 0.022, 8), edge)
      bolt.rotation.x = Math.PI / 2; bolt.position.set(x, y, z + Math.sign(z) * 0.049); box.add(bolt)
    }
  }
  for (const y of [0.27, 1.44]) {
    block(box, 2.34, 0.065, 0.06, edge, 0, y, 0.943)
    block(box, 2.34, 0.065, 0.06, metal, 0, y, -0.943)
    for (const x of [-1.16, 1.16]) block(box, 0.06, 0.065, 1.9, metal, x, y, 0)
  }
  for (const y of [0.48, 0.84, 1.17]) {
    block(box, 2, 0.023, 0.017, metal, 0, y, 0.93)
    for (const x of [-1.15, 1.15]) block(box, 0.016, 0.025, 1.53, metal, x, y, 0)
  }
  for (const x of [-0.8, 0.8]) {
    block(box, 0.22, 0.12, 0.045, metal, x, 0.8, 0.96)
    block(box, 0.13, 0.06, 0.053, dark, x, 0.8, 0.984)
  }
  for (const x of [-0.9, 0.9]) block(box, 0.28, 0.14, 1.52, metal, x, 0.04, 0)
  const beacons: { material: MeshStandardMaterial; light: PointLight }[] = []
  for (const x of [-1.12, 1.12]) for (const z of [-0.92, 0.92]) {
    block(box, 0.16, 0.15, 0.1, dark, x, 0.17, z, 0.025)
    const lensMat = new MeshStandardMaterial({ color: 0xf3a723, emissive: 0xff9500, emissiveIntensity: 3, roughness: 0.28, metalness: 0.1 })
    const lens = new Mesh(new SphereGeometry(0.06, 12, 8), lensMat); lens.scale.set(1, 0.65, 0.7); lens.position.set(x, 0.17, z + Math.sign(z) * 0.06); box.add(lens)
    block(box, 0.18, 0.018, 0.15, metal, x, 0.25, z + Math.sign(z) * 0.025)
    const light = new PointLight(0xffa429, 1.2, 1.5, 2); light.position.set(x, 0.18, z + Math.sign(z) * 0.16); box.add(light)
    beacons.push({ material: lensMat, light })
  }
  // Faded stencilling / shipping label, generated locally.
  const labelCanvas = document.createElement('canvas'); labelCanvas.width = 512; labelCanvas.height = 160
  const labelCtx = labelCanvas.getContext('2d')!
  labelCtx.fillStyle = '#c9bea3'; labelCtx.fillRect(0, 0, 512, 160)
  labelCtx.fillStyle = '#3e4535'; labelCtx.font = 'bold 64px sans-serif'; labelCtx.textAlign = 'center'; labelCtx.fillText('TokenFree', 256, 82)
  labelCtx.font = '21px monospace'; labelCtx.fillText('RESOURCE SUPPLY · PROVIDED BY TOKENFREE', 256, 124)
  const labelTex = new CanvasTexture(labelCanvas); labelTex.colorSpace = SRGBColorSpace; textures.push(labelTex)
  const labelMat = material(0xffffff, 1, 0, labelTex)
  block(box, 1.12, 0.35, 0.006, labelMat, 0, 0.64, 0.94, 0)

  const lid = new Group(); lid.position.set(0, 1.5, -0.87); box.add(lid)
  block(lid, 2.28, 0.1, 1.85, metal, 0, 0, 0.87)
  block(lid, 2.08, 0.06, 1.64, interior, 0, -0.07, 0.87)
  if (lidImageUrl) {
    try {
      const source = await new TextureLoader().loadAsync(lidImageUrl)
      const canvas = document.createElement('canvas'); canvas.width = 1024; canvas.height = 768
      const ctx = canvas.getContext('2d')!, image = source.image as HTMLImageElement
      ctx.fillStyle = '#333b28'; ctx.fillRect(0, 0, canvas.width, canvas.height)
      const scale = Math.min(canvas.width / image.width, canvas.height / image.height)
      ctx.drawImage(image, (canvas.width - image.width * scale) / 2, (canvas.height - image.height * scale) / 2, image.width * scale, image.height * scale)
      const map = new CanvasTexture(canvas); map.colorSpace = SRGBColorSpace; textures.push(map); source.dispose()
      const picture = new Mesh(new PlaneGeometry(1.98, 1.48), material(0xffffff, 0.9, 0, map))
      picture.rotation.x = Math.PI / 2; picture.position.set(0, -0.106, 0.87); lid.add(picture)
    } catch { /* Leave the original liner visible if a stored image cannot be loaded. */ }
  }
  // Blue tarp: folded mesh that drapes over the actual box edges.
  const tarpGeom = new PlaneGeometry(2.5, 2.04, 30, 26)
  tarpGeom.rotateX(-Math.PI / 2)
  const tp = tarpGeom.getAttribute('position')
  for (let i = 0; i < tp.count; i++) {
    const x = tp.getX(i), z = tp.getZ(i)
    const drop = Math.max(0, Math.abs(x) - 1.08) + Math.max(0, Math.abs(z) - 0.84)
    tp.setY(i, 0.09 - drop * 0.95 + 0.016 * Math.sin(x * 21 + z * 7) + 0.012 * Math.cos(z * 27 - x * 8))
  }
  tarpGeom.computeVertexNormals()
  const tarp = new Mesh(tarpGeom, blue); tarp.position.z = 0.87; tarp.castShadow = true; tarp.receiveShadow = true; lid.add(tarp)
  block(lid, 1.12, 0.006, 0.35, labelMat, 0, 0.14, 0.87, 0)
  const strapsGroup = new Group(); box.add(strapsGroup)
  for (const x of [-0.65, 0.65]) {
    for (const z of [-0.96, 0.96]) {
      block(strapsGroup, 0.12, 1.3, 0.028, strap, x, 0.85, z)
      block(strapsGroup, 0.18, 0.2, 0.04, metal, x, 1.01, z * 1.02)
      block(strapsGroup, 0.1, 0.13, 0.05, strap, x, 1.01, z * 1.04)
      block(strapsGroup, 0.018, 0.2, 0.06, edge, x, 1.01, z * 1.05)
    }
    block(lid, 0.12, 0.025, 1.96, strap, x, 0.13, 0.87)
  }
  const supplies = new Group(); box.add(supplies)
  const pack = block(supplies, 0.64, 0.48, 0.55, material(0x6b7450, 1), -0.35, 0.7, -0.08, 0.09)
  pack.rotation.z = -0.13
  block(supplies, 0.47, 0.2, 0.04, strap, -0.35, 0.72, 0.22)
  block(supplies, 0.52, 0.36, 0.4, material(0x8a7853, 0.9, 0.15), 0.42, 0.51, 0.17)
  supplies.visible = false

  const canopy = new Group(); scene.add(canopy)
  const cols = CLOTH_COLS, rows = CLOTH_ROWS
  const vertices = new Float32Array((cols + 1) * (rows + 1) * 3)
  const uv = new Float32Array((cols + 1) * (rows + 1) * 2), indices: number[] = []
  for (let j = 0; j <= rows; j++) for (let i = 0; i <= cols; i++) {
    const n = j * (cols + 1) + i; uv[n * 2] = i / cols; uv[n * 2 + 1] = j / rows
    if (i < cols && j < rows) { indices.push(n, n + cols + 1, n + 1, n + 1, n + cols + 1, n + cols + 2) }
  }
  const canopyGeom = new BufferGeometry()
  canopyGeom.setAttribute('position', new BufferAttribute(vertices, 3)); canopyGeom.setAttribute('uv', new BufferAttribute(uv, 2)); canopyGeom.setIndex(indices)
  const canopyMesh = new Mesh(canopyGeom, clothMat); canopyMesh.castShadow = true; canopyMesh.receiveShadow = true; canopy.add(canopyMesh)
  const seamMaterial = new LineBasicMaterial({ color: 0x676a53, transparent: true, opacity: 0.7 })
  const seams: Line[] = []
  for (let k = 0; k < 16; k++) {
    const geometry = new BufferGeometry().setFromPoints(Array.from({ length: rows + 1 }, () => new Vector3()))
    const line = new Line(geometry, seamMaterial); canopy.add(line); seams.push(line)
  }
  const ropeMat = new LineBasicMaterial({ color: 0xc6ba9c })
  const ropes: Line[] = []
  for (let k = 0; k < 16; k++) {
    const rope = new Line(new BufferGeometry().setFromPoints(Array.from({ length: 13 }, () => new Vector3())), ropeMat)
    scene.add(rope); ropes.push(rope)
  }
  let phase: AirdropPhase = 'airborne', phaseAt = 0, dropHeight = 10, impactRotation = 0
  let cloth: ReturnType<typeof createLandingCloth> | undefined
  let looseRopes: ReturnType<typeof createLooseRope>[] = []
  const raycaster = new Raycaster(), dragPlane = new Plane(new Vector3(0, 1, 0))
  let grab: ClothGrab | undefined, reducedMotion = false, lastClothAt = 0, ropeElapsed = 0
  const grabOrigin = new Vector3(), grabOffset = new Vector3()
  function pointer(x: number, y: number, action: 'move' | 'down' | 'up' | 'leave') {
    if (action === 'up' || action === 'leave') { grab = undefined; return false }
    if (phase !== 'landed' || reducedMotion) return false
    raycaster.setFromCamera(new Vector2(x, y), camera)
    if (grab) {
      const point = raycaster.ray.intersectPlane(dragPlane, new Vector3())
      if (point) {
        point.add(grabOffset).sub(grabOrigin).clampLength(0, 1.6).add(grabOrigin)
        grab.x = point.x; grab.y = point.y; grab.z = point.z
      }
      return true
    }
    const hit = raycaster.intersectObject(canopyMesh)[0]
    if (!hit || action !== 'down') return false
    const face = hit.face!, attr = canopyGeom.getAttribute('position')
    const vertex = [face.a, face.b, face.c].sort((a, b) => new Vector3(attr.getX(a), attr.getY(a), attr.getZ(a)).distanceToSquared(hit.point) - new Vector3(attr.getX(b), attr.getY(b), attr.getZ(b)).distanceToSquared(hit.point))[0]!
    grabOrigin.set(attr.getX(vertex), attr.getY(vertex), attr.getZ(vertex)); grabOffset.copy(grabOrigin).sub(hit.point)
    grab = { index: vertex, x: grabOrigin.x, y: grabOrigin.y, z: grabOrigin.z }
    dragPlane.setFromNormalAndCoplanarPoint(camera.getWorldDirection(new Vector3()), hit.point)
    return true
  }
  function updateCloth(elapsed: number, airborne: boolean, windTime: number, delta: number) {
    const attr = canopyGeom.getAttribute('position')
    if (!airborne && cloth) {
      const rest = phase === 'landing' ? cloth.advanceTo(elapsed) : cloth.simulate(delta, lid.rotation.x, grab)
      flutterCloth(rest, windTime, attr.array as Float32Array, lid.rotation.x)
    }
    else for (let j = 0; j <= rows; j++) for (let i = 0; i <= cols; i++) {
      const p = canopyPoint(i / cols, j / rows); attr.setXYZ(j * (cols + 1) + i, p.x, p.y, p.z)
    }
    attr.needsUpdate = true; canopyGeom.computeVertexNormals(); canopyGeom.computeBoundingSphere()
    seams.forEach((line, k) => {
      const position = line.geometry.getAttribute('position')
      for (let j = 0; j <= rows; j++) {
        const n = j * (cols + 1) + k * cols / 16
        position.setXYZ(j, attr.getX(n), attr.getY(n) + 0.006, attr.getZ(n))
      }
      position.needsUpdate = true; line.geometry.computeBoundingSphere()
    })
  }
  function setPhase(value: AirdropPhase, now: number) {
    if (phase === value) return
    phase = value; phaseAt = now
    if (value !== 'airborne' && (!cloth || value === 'landing')) {
      impactRotation = box.rotation.z
      cloth = createLandingCloth(canopy.rotation.z)
      looseRopes = ropes.map(rope => {
        const p = rope.geometry.getAttribute('position')
        return createLooseRope(new Vector3(p.getX(0), p.getY(0), p.getZ(0)), new Vector3(p.getX(12), p.getY(12), p.getZ(12)))
      })
    }
    if (value === 'won' || value === 'empty') grab = undefined
  }
  function render(now: number, reduced = false) {
    reducedMotion = reduced
    environment.update(reduced ? 0 : now / 1000)
    const elapsed = Math.max(0, now - phaseAt)
    const delta = lastClothAt ? Math.max(0, Math.min(0.1, (now - lastClothAt) / 1000)) : 0
    lastClothAt = now
    const collapse = phase === 'airborne' ? 0 : phase === 'landing' ? (reduced ? 1 : smooth(elapsed / (LANDING_SECONDS * 1000))) : 1
    const air = phase === 'airborne' && !reduced
    const landingTime = reduced || phase === 'landed' ? LANDING_SECONDS : elapsed / 1000
    box.rotation.z = air ? Math.sin(now / 1400) * 0.0122 : phase === 'landing' && !reduced ? impactRotation * Math.exp(-landingTime * 9) + 0.018 * Math.sin(landingTime * 23) * Math.exp(-landingTime * 9) : 0
    box.position.y = air ? dropHeight : 1.16 * Math.abs(Math.sin(box.rotation.z)) + (phase === 'landing' && landingTime < 0.15 && !reduced ? 0.025 * Math.sin(landingTime / 0.15 * Math.PI) : 0)
    canopy.rotation.z = air ? Math.sin(now / 1400) * 0.0061 : 0
    canopy.position.y = air ? dropHeight : 0
    const result = phase === 'won' || phase === 'empty'
    const opening = result ? (reduced ? 1 : smooth(elapsed / 1800)) : 0
    setAirdropCamera(camera, fitScale, air ? flightProgress : 1, collapse, opening, air ? dropHeight : 0)
    lid.rotation.x = -opening * 1.9
    strapsGroup.visible = !result
    canopy.visible = true
    supplies.visible = phase === 'won'
    supplies.position.y = result ? 0.65 * (reduced ? 1 : smooth(elapsed / 700)) : 0
    beacons.forEach((beacon, index) => {
      const on = !result && (reduced || (now / 1000 + (index % 2) * 0.5) % 1 < 0.42)
      beacon.material.emissiveIntensity = on ? (reduced ? 0.7 : 3.5) : 0.03
      beacon.light.intensity = on ? (reduced ? 0.15 : 1.1) : 0
    })
    updateCloth(landingTime, phase === 'airborne', reduced ? 0 : now / 1000, delta)
    if (phase !== 'airborne' && phase !== 'landing') ropeElapsed += delta
    box.updateMatrixWorld(true); canopy.updateMatrixWorld(true)
    ropes.forEach((rope, k) => {
      rope.visible = true
      const angle = k / 16 * Math.PI * 2
      const attr = canopyGeom.getAttribute('position'), n = rows * (cols + 1) + k * cols / 16
      const upper = canopy.localToWorld(new Vector3(attr.getX(n), attr.getY(n), attr.getZ(n)))
      const scale = Math.max(Math.abs(Math.cos(angle)), Math.abs(Math.sin(angle)))
      const lower = box.localToWorld(new Vector3(Math.cos(angle) * 1.29 / scale, 1.55, Math.sin(angle) * 1.05 / scale))
      if (result) lower.lerp(new Vector3(upper.x + Math.cos(angle) * 0.12, Math.max(0.02, upper.y - 1.5), upper.z + Math.sin(angle) * 0.12), smooth(opening * 3))
      const p = rope.geometry.getAttribute('position')
      if (phase !== 'airborne' && looseRopes[k]) {
        const rest = looseRopes[k]!.advanceTo(phase === 'landing' ? landingTime : LANDING_SECONDS + ropeElapsed, upper, lower), positions = p.array as Float32Array
        positions.set(rest)
        p.setXYZ(0, upper.x, upper.y, upper.z)
        for (let i = 1; i < 12; i++) {
          const flutter = reduced ? 0 : Math.sin(now / 700 + k + i / 3) * Math.sin(i / 12 * Math.PI) * 0.01
          p.setXYZ(i, rest[i * 3]! + flutter, rest[i * 3 + 1]!, rest[i * 3 + 2]! + flutter * 0.4)
        }
      }
      else for (let i = 0; i <= 12; i++) { const v = upper.clone().lerp(lower, i / 12); p.setXYZ(i, v.x, v.y, v.z) }
      p.needsUpdate = true; rope.geometry.computeBoundingSphere()
    })
    focusPass.render(scene, camera.position.distanceTo(new Vector3(0, air ? 2.5 + dropHeight : 1.1, 0)))
  }
  function resize(width: number, height: number) {
    camera.aspect = width / Math.max(1, height); fitScale = Math.max(1, 0.8 / camera.aspect)
    setAirdropCamera(camera, fitScale, 0)
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.5, Math.sqrt(2000000 / Math.max(1, width * height))))
    renderer.setSize(width, height, false)
    const size = renderer.getDrawingBufferSize(new Vector2())
    focusPass.resize(size.x, size.y)
  }
  function dispose() {
    const materials = new Set<Material>(), geometries = new Set<BufferGeometry>()
    scene.traverse(node => {
      if (node instanceof DirectionalLight) node.shadow.dispose()
      if (node instanceof Mesh || node instanceof Line) {
        geometries.add(node.geometry)
        for (const mat of Array.isArray(node.material) ? node.material : [node.material]) materials.add(mat)
      }
    })
    geometries.forEach(geometry => geometry.dispose()); materials.forEach(mat => mat.dispose())
    textures.forEach(map => map.dispose()); focusPass.dispose(); renderer.dispose(); renderer.forceContextLoss(); renderer.domElement.remove()
  }
  return { setPhase, setFlightProgress: (progress: number) => { flightProgress = progress }, setDropHeight: (height: number) => { dropHeight = Math.max(0, height) }, getEntryHeight: () => { entryHeight = Math.max(10, offscreenDropHeight(camera)); return entryHeight }, pointer, render, resize, dispose, canvas: renderer.domElement }
}
