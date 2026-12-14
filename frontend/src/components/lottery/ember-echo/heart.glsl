varying vec3 local,viewNormal;
uniform highp sampler3D volume;
uniform float uClock,uFlash;
void main(){
  vec3 q=local*1.64+vec3(0.,-uClock*.19,uClock*.039);
  float gas=texture(volume,q).r;
  float f=texture(volume,q*2.2+gas*.48).r;
  float edge=pow(1.-abs(normalize(viewNormal).z),2.);
  float vein=exp(-abs(f-.53)*24.);
  vec3 gold=mix(vec3(.19,.021,.012),vec3(3.6,1.22,.085),smoothstep(.28,.69,gas));
  gl_FragColor=vec4(gold+vec3(2.,1.37,.42)*(vein+edge*1.57+uFlash*.65),1.);
}
