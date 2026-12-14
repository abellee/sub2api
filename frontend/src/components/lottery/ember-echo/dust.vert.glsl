uniform float time;
attribute vec4 seed;
varying vec3 tint;
varying vec2 offset;
void main(){
  float id=seed.w, phase=id*173.3;
  float a=time*(.11+.15*id)+phase;
  vec3 p=seed.xyz+vec3(sin(a)+.42*cos(a*.53),.57*cos(a*.82),.74*sin(a*1.13));
  vec4 view=modelViewMatrix*vec4(p,1.);
  float d=-view.z, nearBlur=1.-smoothstep(2.,14.,d);
  float radius=(.025+.058*id*id)*(1.+nearBlur*.72);
  offset=position.xy;
  view.xy+=offset*radius;
  gl_Position=projectionMatrix*view;
  vec3 color=mix(vec3(.52,.26,1.),vec3(2.6,1.12,.22),step(.58,fract(id*91.)));
  float fade=smoothstep(1.8,6.,d)*(1.-.89*smoothstep(30.,83.,d));
  tint=color*fade*(.6+.27*sin(phase+a*1.9))*(1.-.87*nearBlur);
}
