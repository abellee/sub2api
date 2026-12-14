attribute vec3 traits;
uniform float time,resolution;
varying vec3 tint;
varying float radius,halo;
void main(){
  gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);
  gl_Position.z=.999*gl_Position.w;
  float s=traits.x, hot=pow(s,72.);
  halo=smoothstep(.996,1.,s);
  radius=(.54+.56*s*s+hot*.82)*resolution;
  gl_PointSize=ceil(radius*(4.+halo*15.));
  radius=gl_PointSize/radius;
  float t=time*(.48+traits.y*1.64)+traits.z*764.;
  float flicker=1.+step(.72,traits.y)*(.13*sin(t)+.064*sin(t*1.84));
  tint=mix(vec3(.55,.68,1.4),vec3(1.3,.98,.76),traits.z*traits.z);
  tint*=flicker*(.065+.46*pow(s,5.)+hot*3.4);
}
