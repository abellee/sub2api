uniform highp sampler3D volume;
uniform float uClock, uCharge, uFlash;
varying vec3 local;
void main(){
  vec2 p=local.xz;
  float d=length(p*vec2(.6,1.));
  float a=.57*uClock-2.6*d;
  vec2 flow=mat2(cos(a),sin(a),-sin(a),cos(a))*p;
  float n=texture(volume,vec3(flow*.35,uClock*.052)).r;
  float f=texture(volume,vec3(p*.65+vec2(n,-n)*.23,-uClock*.08)).r;
  float veins=exp(-abs(f-.5)*22.);
  vec3 dark=vec3(.064,.009,.006), light=vec3(2.55,.75,.042);
  vec3 energy=mix(dark,light,smoothstep(.35,.8,n+.12*f)) + vec3(1.5,.84,.15)*veins;
  gl_FragColor=vec4(energy*(.06+uCharge+uFlash*.48)*exp(-d*.92),1.);
}
