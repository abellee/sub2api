import {
  DepthTexture, Mesh, OrthographicCamera, PlaneGeometry, Scene, ShaderMaterial,
  Vector2, WebGLRenderTarget, type PerspectiveCamera, type WebGLRenderer
} from 'three'

// Depth-based blur keeps the crate sharp and feathers transparent scenery into the page.
export function createMilitaryFocus(renderer: WebGLRenderer, camera: PerspectiveCamera) {
  const target = new WebGLRenderTarget(1, 1, { depthBuffer: true })
  target.depthTexture = new DepthTexture(1, 1)
  const material = new ShaderMaterial({
    depthTest: false, depthWrite: false, transparent: true,
    uniforms: {
      colorMap: { value: target.texture }, depthMap: { value: target.depthTexture },
      resolution: { value: new Vector2(1, 1) }, focus: { value: 10 },
      near: { value: camera.near }, far: { value: camera.far }
    },
    vertexShader: 'varying vec2 vUv; void main(){ vUv=uv; gl_Position=vec4(position.xy,0.,1.); }',
    fragmentShader: `
      #include <packing>
      varying vec2 vUv;
      uniform sampler2D colorMap, depthMap;
      uniform vec2 resolution;
      uniform float focus, near, far;
      void main(){
        float depth = texture2D(depthMap,vUv).x;
        float distanceToCamera = -perspectiveDepthToViewZ(depth,near,far);
        float blur = min(7., max(0.,abs(distanceToCamera-focus)-1.4)*1.5);
        vec4 center = texture2D(colorMap,vUv);
        vec4 sum = center;
        float weight = 1.;
        for(int i=0;i<16;i++){
          float angle = float(i)*2.39996323;
          vec2 offset = vec2(cos(angle),sin(angle))*sqrt((float(i)+.5)/16.)*blur/resolution;
          float sampleDepth = -perspectiveDepthToViewZ(texture2D(depthMap,vUv+offset).x,near,far);
          float w = step(distanceToCamera-1.2,sampleDepth);
          vec4 sampleColor = texture2D(colorMap,vUv+offset);
          sum += sampleColor*w;
          weight += w;
        }
        gl_FragColor = vec4(sum.rgb/max(sum.a,.00001),sum.a/weight);
        #include <tonemapping_fragment>
        #include <colorspace_fragment>
      }`
  })
  const quad = new Mesh(new PlaneGeometry(2, 2), material), screen = new Scene()
  const screenCamera = new OrthographicCamera(-1, 1, 1, -1, 0, 1); screen.add(quad)
  return {
    resize(width: number, height: number) {
      target.setSize(width, height); material.uniforms.resolution!.value.set(width, height)
    },
    render(scene: Scene, distance: number) {
      material.uniforms.focus!.value = distance
      renderer.setRenderTarget(target); renderer.clear(); renderer.render(scene, camera)
      renderer.setRenderTarget(null); renderer.clear(); renderer.render(screen, screenCamera)
    },
    dispose() { target.depthTexture?.dispose(); target.dispose(); quad.geometry.dispose(); material.dispose() }
  }
}
